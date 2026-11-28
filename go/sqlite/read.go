package sqlite

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// sqlRows reads the stored values of an eid range in eid order, then CID order, with a row whose cid and value are
// NULL for each live entity with no component value. ?1 and ?2 are the kind's range.
const sqlRows = `SELECT e.id, s.cid, s.value FROM entity e LEFT JOIN state s ON s.id = e.id
WHERE e.id >= ?1 AND e.id < ?2 AND (s.id IS NOT NULL OR e.gone IS NULL) ORDER BY e.id, s.cid`

const sqlEntity = `SELECT id, cid, value FROM state WHERE id = ?1 ORDER BY cid`

// sqlBodyValue reads the stored value of one component of one entity. ?1 is the eid and ?2 the cid.
const sqlBodyValue = `SELECT value FROM state WHERE id = ?1 AND cid = ?2`

const sqlLog = `SELECT d.seq, d.ord, d.id, d.trace_id, d.span_id, b.body, d.at FROM deed d JOIN deed_body b ON b.id = d.id
WHERE d.seq > ?1 ORDER BY d.seq, d.ord`

// Hydrate loads every All kind of cat into e from one read transaction on a connection of its own, with the reader's
// settings, which Hydrate opens once the reader answers and closes before it returns: it reads the store's seq, then,
// for each All kind in catalog order, the stored values of the kind's eid range in eid order, which e.Hydrate loads at
// that seq. Touched kinds are skipped. When cat has no All kind and the seq is above 0, Hydrate calls e.Start with the
// seq, so that a new engine takes it with no kind loaded. Hydrating an All kind makes the engine serve it from memory;
// a row read from the store allocates nothing, and its Value is valid until the next row, so the engine copies it.
// A row of a body of cat names the body's presence with a nil Value: no body's value is read for the engine, which
// holds a body as a tag, so an entity that holds only bodies is named by their rows and loads.
//
// A kind that holds a live entity with no component value cannot be hydrated, since no Row can name the entity
// (decision 21): its rows end with an error that names the entity and matches ecd.ErrCold, which the engine's Hydrate
// returns with no change to the engine, as for any error of its source (E7), and the kind stays Cold; the host reads
// it with Rows and Scan. An error stops, rolls the transaction back and is returned wrapped with its kind, or with
// "start" for e.Start; for a kind with a live entity with no component value it is that refusal. An error of SQLite
// keeps its result code, as an error of the reader does: errors.As with a target of type interface{ Code() int } finds
// it, SQLITE_BUSY (5) for a busy store. Hydrate returns the seq. A Hydrate from the callback of Rows, Scan, Log or
// LogTime answers an error that matches ErrNested at once.
func (s *Store) Hydrate(e ecd.Engine, cat *ecd.Catalog) (seq uint64, err error) {
	if cat == nil {
		return 0, errors.New("sqlite: hydrate: catalog is nil")
	}
	if err := s.enter("hydrate"); err != nil {
		return 0, err
	}
	defer s.leave()
	if err := s.r.Ping(); err != nil { // a closed store refuses, as the reader does
		return 0, fmt.Errorf("sqlite: hydrate: %w", err)
	}
	c, err := openC(s.path)
	if err != nil {
		return 0, fmt.Errorf("sqlite: hydrate: %w", err)
	}
	defer c.close() // ends the read transaction; the connection writes nothing
	if err := c.exec("BEGIN"); err != nil {
		return 0, fmt.Errorf("sqlite: hydrate: %w", err)
	}
	if seq, err = c.seq(); err != nil {
		return 0, fmt.Errorf("sqlite: hydrate: %w", err)
	}
	all, q := 0, rowsSQL(cat)
	for _, k := range cat.Kinds {
		if k.Residency != ecd.All {
			continue
		}
		if err := hydrate(c, e, k.Kind, seq, q); err != nil {
			return 0, fmt.Errorf("sqlite: hydrate kind %v: %w", k.Kind, err)
		}
		all++
	}
	if all > 0 || seq == 0 {
		return seq, nil
	}
	if err := e.Start(seq); err != nil {
		return 0, fmt.Errorf("sqlite: hydrate: start: %w", err)
	}
	return seq, nil
}

// Rows calls f once, inside one read transaction on the reader, with the store's seq and a RowSource of the stored
// values of the entities ids of kind k, in eid order, then CID order. ids may be in any order and may repeat. An
// eid of another kind than k is an error before f is called. An entity that is not alive in the store, or alive with
// no component value, yields no row. f runs inside the transaction on the one reader connection: a call of Hydrate,
// Rows, Scan, Log, LogTime or Body from f answers an error that matches ErrNested at once, and a Commit from f
// succeeds while the source goes on yielding the values at seq at. The source is valid only until f returns. An error
// of f is returned unchanged.
func (s *Store) Rows(k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	for _, id := range ids {
		if ecd.KindOf(id) != k {
			return fmt.Errorf("sqlite: rows: eid %v is of kind %v, not %v", id, ecd.KindOf(id), k)
		}
	}
	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b eid.ID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	if err := s.enter("rows"); err != nil {
		return err
	}
	defer s.leave()
	tx, err := s.r.Begin()
	if err != nil {
		return fmt.Errorf("sqlite: rows: %w", err)
	}
	defer tx.Rollback() // the reader writes nothing
	var seq uint64
	if err := tx.QueryRow(sqlSeq).Scan(&seq); err != nil {
		return fmt.Errorf("sqlite: rows: %w", err)
	}
	stmt, err := tx.Prepare(sqlEntity)
	if err != nil {
		return fmt.Errorf("sqlite: rows: %w", err)
	}
	defer stmt.Close()
	src := &entitySource{stmt: stmt, ids: ids}
	defer src.end()
	return f(seq, src)
}

// Body appends the stored value of component c of entity id to dst, from one read transaction on the reader, and
// returns the store's seq, the extended slice and true. An entity that holds no value of c, which includes an entity
// that is not alive, answers the seq, dst and false; a value stored as NULL, of length 0, appends nothing and answers
// true. Body reads no catalog: it answers the value of any component, and it is how a host reads a body, the value of
// any length that the store holds whole and no engine holds. A Body from the callback of Rows, Scan, Log or LogTime
// answers an error that matches ErrNested at once. Body implements ecd.BodyReader.
func (s *Store) Body(id eid.ID, c ecd.CID, dst []byte) (at uint64, b []byte, ok bool, err error) {
	if err := s.enter("body"); err != nil {
		return 0, dst, false, err
	}
	defer s.leave()
	tx, err := s.r.Begin()
	if err != nil {
		return 0, dst, false, fmt.Errorf("sqlite: body: %w", err)
	}
	defer tx.Rollback() // the reader writes nothing
	if err := tx.QueryRow(sqlSeq).Scan(&at); err != nil {
		return 0, dst, false, fmt.Errorf("sqlite: body: %w", err)
	}
	rows, err := tx.Query(sqlBodyValue, id[:], int64(c))
	if err != nil {
		return 0, dst, false, fmt.Errorf("sqlite: body: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, dst, false, fmt.Errorf("sqlite: body: %w", err)
		}
		return at, dst, false, nil
	}
	var v sql.RawBytes
	if err := rows.Scan(&v); err != nil {
		return 0, dst, false, fmt.Errorf("sqlite: body: %w", err)
	}
	return at, append(dst, v...), true, nil
}

var _ ecd.BodyReader = (*Store)(nil)

// entitySource yields the rows of sqlEntity for each of its ids in turn. It holds at most one open rows, which it
// closes before it queries the next id. An error is kept and answered by every later call.
type entitySource struct {
	stmt *sql.Stmt
	ids  []eid.ID
	cur  *sql.Rows
	err  error
}

func (s *entitySource) Next(r *ecd.Row) (bool, error) {
	for s.err == nil {
		if s.cur == nil {
			if len(s.ids) == 0 {
				return false, nil
			}
			id := s.ids[0]
			s.ids = s.ids[1:]
			rows, err := s.stmt.Query(id[:])
			if err != nil {
				s.err = fmt.Errorf("sqlite: rows: %w", err)
				break
			}
			s.cur = rows
		}
		ok, err := rowSource{s.cur}.Next(r)
		if err != nil {
			s.err = fmt.Errorf("sqlite: rows: %w", err)
			break
		}
		if ok {
			return true, nil
		}
		s.close()
	}
	s.close()
	return false, s.err
}

// close closes the open rows, if any.
func (s *entitySource) close() {
	if s.cur != nil {
		s.cur.Close()
		s.cur = nil
	}
}

// end closes the open rows and drops the ids left, so that a call after f returns yields no row.
func (s *entitySource) end() {
	s.close()
	s.ids = nil
}

// rowsSQL returns the hydration's query for cat: sqlRows when cat declares no body, and otherwise sqlRows with the
// value of each row of a body read as NULL, so that the row names the body's presence and its value stays in the store.
func rowsSQL(cat *ecd.Catalog) string {
	var list []string
	for _, c := range cat.Components {
		if c.Form == ecd.Body {
			list = append(list, strconv.Itoa(int(c.CID)))
		}
	}
	if len(list) == 0 {
		return sqlRows
	}
	return strings.Replace(sqlRows, "s.value", "CASE WHEN s.cid IN ("+strings.Join(list, ", ")+") THEN NULL ELSE s.value END", 1)
}

// hydrate loads the rows of kind k, read through c with the query q of rowsSQL, into e at seq. The statement is
// finalized however far e reads it. When the rows end with the refusal of a live entity with no component value,
// hydrate returns that refusal, whatever e answers.
func hydrate(c *cconn, e ecd.Engine, k ecd.Kind, seq uint64, q string) error {
	stmt, err := c.prepare(q)
	if err != nil {
		return err
	}
	defer c.finalize(stmt)
	r := ecd.KindRange(k)
	if err := c.bind(stmt, 1, r.Lo[:]); err != nil {
		return err
	}
	if err := c.bind(stmt, 2, r.Hi[:]); err != nil {
		return err
	}
	src := &cRows{c: c, stmt: stmt}
	err = e.Hydrate(k, seq, src)
	if src.empty != nil {
		return src.empty
	}
	return err
}

// rowSource yields the rows of one query of sqlEntity or sqlScan. A NULL value yields a nil Value.
type rowSource struct{ rows *sql.Rows }

func (s rowSource) Next(r *ecd.Row) (bool, error) {
	if !s.rows.Next() {
		return false, s.rows.Err()
	}
	var id, value []byte
	var cid int64
	if err := s.rows.Scan(&id, &cid, &value); err != nil {
		return false, err
	}
	e, err := entity(id)
	if err != nil {
		return false, err
	}
	if cid < 0 || cid > math.MaxUint16 {
		return false, fmt.Errorf("sqlite: cid %d: %w", cid, ErrSchema)
	}
	*r = ecd.Row{Entity: e, CID: ecd.CID(cid), Value: value}
	return true, nil
}

// Log calls f with each committed deed whose seq is above after, in seq order, then ord order, from one read
// transaction on the reader, so a deed committed while Log runs is not yielded. f runs inside that transaction: a
// call of Hydrate, Rows, Scan, Log, LogTime or Body from f answers an error that matches ErrNested at once, and a
// Commit from f succeeds. An error of f stops and is returned unchanged; a malformed deed is an error that matches
// ErrSchema.
func (s *Store) Log(after uint64, f func(seq uint64, d ecd.Deed) error) error {
	return s.log("log", after, func(seq uint64, _ int64, d ecd.Deed) error { return f(seq, d) })
}

// LogTime calls f as Log does, with each deed's commit time as well: the Unix milliseconds that Commit stored for the
// deed, which every deed of one transaction shares. The time is kept for audit; no read of the store depends on it.
func (s *Store) LogTime(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	return s.log("log time", after, f)
}

// log is Log and LogTime, op naming the call in its errors.
func (s *Store) log(op string, after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	if after >= math.MaxInt64 {
		return nil // no stored seq is above it
	}
	if err := s.enter(op); err != nil {
		return err
	}
	defer s.leave()
	tx, err := s.r.Begin()
	if err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, err)
	}
	defer tx.Rollback() // the reader writes nothing
	rows, err := tx.Query(sqlLog, int64(after))
	if err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, err)
	}
	defer rows.Close()
	for rows.Next() {
		var seq, ord, at int64
		var id, trace, span, body []byte
		if err := rows.Scan(&seq, &ord, &id, &trace, &span, &body, &at); err != nil {
			return fmt.Errorf("sqlite: %s: %w", op, err)
		}
		d, err := decodeDeed(id, ord, trace, span, body)
		if err != nil {
			return fmt.Errorf("sqlite: %s: seq %d: %w", op, seq, err)
		}
		if err := f(uint64(seq), at, d); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, err)
	}
	return nil
}

// decodeDeed rebuilds a deed from its stored eid, its ord, its trace id, its span id and its body, the encoding of
// encodeBody. A NULL trace id or span id decodes as the zero value, and a value of length 0 as nil. An eid of another
// length than 16, an ord out of range, a trace id or span id that ecd.TraceIDFromBytes or ecd.SpanIDFromBytes
// refuses, a body that ends inside an op and a value length past the body's end each match ErrSchema.
func decodeDeed(id []byte, ord int64, trace, span, body []byte) (ecd.Deed, error) {
	d := ecd.Deed{}
	var err error
	if d.ID, err = entity(id); err != nil {
		return ecd.Deed{}, err
	}
	if ord < 0 || ord > math.MaxUint32 {
		return ecd.Deed{}, fmt.Errorf("sqlite: ord %d: %w", ord, ErrSchema)
	}
	d.Ord = uint32(ord)
	if trace != nil {
		if d.TraceID, err = ecd.TraceIDFromBytes(trace); err != nil {
			return ecd.Deed{}, fmt.Errorf("sqlite: trace id: %w: %w", err, ErrSchema)
		}
	}
	if span != nil {
		if d.SpanID, err = ecd.SpanIDFromBytes(span); err != nil {
			return ecd.Deed{}, fmt.Errorf("sqlite: span id: %w: %w", err, ErrSchema)
		}
	}
	for b := body; len(b) > 0; {
		if len(b) < opHead {
			return ecd.Deed{}, fmt.Errorf("sqlite: deed body ends inside an op: %w", ErrSchema)
		}
		op := ecd.Op{Code: ecd.OpCode(b[0])}
		copy(op.Entity[:], b[1:17])
		op.CID = ecd.CID(binary.BigEndian.Uint16(b[17:19]))
		n := binary.BigEndian.Uint32(b[19:opHead])
		b = b[opHead:]
		if uint64(n) > uint64(len(b)) {
			return ecd.Deed{}, fmt.Errorf("sqlite: deed body value of %d bytes past its end: %w", n, ErrSchema)
		}
		if n > 0 {
			op.Value = b[:n:n]
		}
		b = b[n:]
		d.Ops = append(d.Ops, op)
	}
	return d, nil
}

// entity copies a stored eid into an eid.ID. A length other than 16 is a malformed store.
func entity(b []byte) (eid.ID, error) {
	var id eid.ID
	if len(b) != len(id) {
		return eid.ID{}, fmt.Errorf("sqlite: eid of %d bytes: %w", len(b), ErrSchema)
	}
	copy(id[:], b)
	return id, nil
}
