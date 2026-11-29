package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// sqlRows reads the stored values of an eid range in eid order, then CID order, with a row whose cid and value are
// NULL for each live entity with no component value. ?1 and ?2 are the kind's range.
const sqlRows = `SELECT e.id, s.cid, s.value FROM entity e LEFT JOIN state s ON s.id = e.id
WHERE e.id >= ?1 AND e.id < ?2 AND (s.id IS NOT NULL OR e.gone IS NULL) ORDER BY e.id, s.cid`

// sqlEntity reads the stored values of one live entity in CID order, with a row whose cid and value are NULL when it
// holds no component value. ?1 is the eid.
const sqlEntity = `SELECT n.id, s.cid, s.value FROM entity n LEFT JOIN state s ON s.id = n.id
WHERE n.id = ?1 AND (s.id IS NOT NULL OR n.gone IS NULL) ORDER BY s.cid`

// sqlBodyValue reads the stored value of one component of one entity. ?1 is the eid and ?2 the cid.
const sqlBodyValue = `SELECT value FROM state WHERE id = ?1 AND cid = ?2`

// sqlLog reads the committed deeds whose seq is in (?1, ?2], in seq order, then ord order, with each deed's body and
// commit time.
const sqlLog = `SELECT d.seq, d.ord, d.id, d.trace_id, d.span_id, b.body, d.at FROM deed d JOIN deed_body b ON b.id = d.id
WHERE d.seq > ?1 AND d.seq <= ?2 ORDER BY d.seq, d.ord`

// Hydrate loads every All kind of cat into e from one read transaction on a connection of its own, with the reader's
// settings, which Hydrate opens once the reader answers and closes before it returns: it reads the store's seq, then,
// for each All kind in catalog order, the stored values of the kind's eid range in eid order, which e.Hydrate loads at
// that seq. Touched kinds are skipped. When cat has no All kind and the seq is above 0, Hydrate calls e.Start with the
// seq, so that a new engine takes it with no kind loaded. Hydrating an All kind makes the engine serve it from memory;
// a row read from the store allocates nothing, and its Value is valid until the next row, so the engine copies it.
// A row of a body of cat names the body's presence with a nil Value: no body's value is read for the engine, which
// holds a body as a tag, so an entity that holds only bodies is named by their rows and loads. A live entity with no
// component value is named by its presence row, CID 0 and a nil Value, in its eid order, and loads with no component
// (S4).
//
// An error stops, rolls the transaction back and is returned wrapped with its kind, or with "start" for e.Start. A
// busy store answers
// an error that matches store.ErrBusy, as a View and a Commit do. ctx is checked before the transaction begins and
// between kinds, never inside a kind's rows: a ctx done then stops Hydrate with an error that matches ctx.Err(), and
// the kinds loaded before stay loaded. Hydrate returns the seq. A Hydrate from the callback of a View answers an error
// that matches store.ErrNested at once, and one after Close an error that matches store.ErrClosed.
func (s *Store) Hydrate(ctx context.Context, e ecd.Engine, cat *ecd.Catalog) (seq uint64, err error) {
	if cat == nil {
		return 0, errors.New("sqlite: hydrate: catalog is nil")
	}
	if err := s.enter("hydrate"); err != nil {
		return 0, err
	}
	defer s.leave()
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("sqlite: hydrate: %w", err)
	}
	if err := s.r.PingContext(ctx); err != nil { // a closed store refuses, as the reader does
		return 0, fmt.Errorf("sqlite: hydrate: %w", medium(err))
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
		if all > 0 {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("sqlite: hydrate before kind %v: %w", k.Kind, err)
			}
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

// View calls f once with an ecd.View of one read transaction on the reader at one seq, the store's seq when the
// transaction begins, and returns f's error unchanged, never wrapped: the transaction's end never replaces it. ctx
// bounds the start of the view, the wait for the reader connection, the BEGIN and the read of the seq; the reads
// inside the view take no context, and a ctx done while f runs changes nothing they answer. Rows, Scan, Log and Body
// answer the values at v.Seq(), whatever the owner commits while f runs, and a Commit from f runs on the writer and
// succeeds. One read may run inside the callback of another in the same view, as a Body inside a Scan's callback:
// both read the one transaction. A View or a Hydrate from f answers an error that matches store.ErrNested at once,
// since the view holds the one reader connection, and a View after Close an error that matches store.ErrClosed. An
// error of the store, never of f, matches store.ErrBusy when SQLite answered busy. The view is valid only until f
// returns; a read after that answers ecd.ErrView. View implements store.Viewer.
func (s *Store) View(ctx context.Context, f func(v *ecd.View) error) error {
	if err := s.enter("view"); err != nil {
		return err
	}
	defer s.leave()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("sqlite: view: %w", err)
	}
	conn, err := s.r.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sqlite: view: %w", medium(err))
	}
	defer conn.Close() // back to the pool, after the transaction ends
	// The transaction outlives ctx: database/sql would roll back a transaction begun with ctx when ctx is done, under
	// the reads of the view.
	tx, err := conn.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("sqlite: view: %w", medium(err))
	}
	defer tx.Rollback() // the reader writes nothing; the rollback's error never replaces f's
	var seq uint64
	if err := tx.QueryRowContext(ctx, sqlSeq).Scan(&seq); err != nil { // the first read takes the snapshot
		return fmt.Errorf("sqlite: view: %w", medium(err))
	}
	return ecd.RunView(&snapshot{tx: tx, seq: seq}, f)
}

// snapshot is the ecd.Snapshot of a View: the read transaction tx on the reader, at seq. Each read runs a query of
// its own on tx, so a read made inside the callback of another reads the same transaction. Each error of a query
// passes through medium; an error of a callback is returned as it is.
type snapshot struct {
	tx  *sql.Tx
	seq uint64
}

var _ ecd.Snapshot = (*snapshot)(nil)

// Seq returns the store's seq at which the snapshot reads.
func (s *snapshot) Seq() uint64 { return s.seq }

// Rows calls f once with a RowSource of the stored values of the entities ids of kind k, sorted and unique as the
// View hands them, in eid order, then CID order: one query per entity, on a statement prepared once. An entity that
// is not alive yields no row, and one alive with no component value its presence row, CID 0 and a nil Value (S4).
// The source is valid only until f returns. An error of f is returned unchanged.
func (s *snapshot) Rows(k ecd.Kind, ids []eid.ID, f func(src ecd.RowSource) error) error {
	stmt, err := s.tx.Prepare(sqlEntity)
	if err != nil {
		return fmt.Errorf("sqlite: rows: %w", medium(err))
	}
	defer stmt.Close()
	src := &entitySource{stmt: stmt, ids: ids}
	defer src.end()
	return f(src)
}

// Body appends the stored value of component c of entity id to dst and returns the extended slice and true. An
// entity that holds no value of c, which includes an entity that is not alive, answers dst and false; a value stored
// as NULL, of length 0, appends nothing and answers true. Body reads no catalog: it answers the value of any
// component.
func (s *snapshot) Body(id eid.ID, c ecd.CID, dst []byte) ([]byte, bool, error) {
	rows, err := s.tx.Query(sqlBodyValue, id[:], int64(c))
	if err != nil {
		return dst, false, fmt.Errorf("sqlite: body: %w", medium(err))
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return dst, false, fmt.Errorf("sqlite: body: %w", medium(err))
		}
		return dst, false, nil
	}
	var v sql.RawBytes
	if err := rows.Scan(&v); err != nil {
		return dst, false, fmt.Errorf("sqlite: body: %w", medium(err))
	}
	return append(dst, v...), true, nil
}

// Log calls f with each committed deed whose seq is in (after, Seq()], in seq order, then ord order, with the deed's
// commit time in Unix milliseconds, which Commit stored for every deed of its transaction; a stored time of 0 or NULL
// is answered 0, unknown. An error of f stops and is returned unchanged. A deed whose body is malformed is an error
// that matches ecd.ErrDeed and ErrSchema; a malformed eid, ord, trace id or span id one that matches ErrSchema.
func (s *snapshot) Log(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	if after >= s.seq || after >= math.MaxInt64 {
		return nil // no stored seq is above after and at most the snapshot's
	}
	rows, err := s.tx.Query(sqlLog, int64(after), int64(s.seq))
	if err != nil {
		return fmt.Errorf("sqlite: log: %w", medium(err))
	}
	defer rows.Close()
	for rows.Next() {
		var seq, ord int64
		var at sql.NullInt64
		var id, trace, span, body []byte
		if err := rows.Scan(&seq, &ord, &id, &trace, &span, &body, &at); err != nil {
			return fmt.Errorf("sqlite: log: %w", medium(err))
		}
		d, err := storedDeed(id, ord, trace, span, body)
		if err != nil {
			return fmt.Errorf("sqlite: log: seq %d: %w", seq, err)
		}
		if err := f(uint64(seq), at.Int64, d); err != nil { // a NULL time scans as 0
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: log: %w", medium(err))
	}
	return nil
}

// storedDeed rebuilds a deed from its stored eid, its ord, its trace id, its span id and its body, the encoding of
// ecd.AppendOps, which ecd.DecodeOps decodes. A NULL trace id or span id decodes as the zero value, and a value of
// length 0 as nil. An eid of another length than 16, an ord out of range, and a trace id or span id that
// ecd.TraceIDFromBytes or ecd.SpanIDFromBytes refuses each match ErrSchema; a body that ends inside an op or holds a
// value length past its end matches ErrSchema and ecd.ErrDeed.
func storedDeed(id []byte, ord int64, trace, span, body []byte) (ecd.Deed, error) {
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
	if d.Ops, err = ecd.DecodeOps(body); err != nil {
		return ecd.Deed{}, fmt.Errorf("sqlite: deed body: %w: %w", err, ErrSchema)
	}
	return d, nil
}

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
				s.err = fmt.Errorf("sqlite: rows: %w", medium(err))
				break
			}
			s.cur = rows
		}
		ok, err := rowSource{s.cur}.Next(r) // its error has passed through medium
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
// finalized however far e reads it.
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
	return e.Hydrate(k, seq, &cRows{c: c, stmt: stmt})
}

// rowSource yields the rows of one query of sqlEntity or sqlScan. A NULL value yields a nil Value, and a NULL cid,
// sqlEntity's row of a live entity with no component value, the entity's presence row, CID 0 and a nil Value. An
// error of the query passes through medium.
type rowSource struct{ rows *sql.Rows }

func (s rowSource) Next(r *ecd.Row) (bool, error) {
	if !s.rows.Next() {
		return false, medium(s.rows.Err())
	}
	var id, value []byte
	var cid sql.NullInt64
	if err := s.rows.Scan(&id, &cid, &value); err != nil {
		return false, medium(err)
	}
	e, err := entity(id)
	if err != nil {
		return false, err
	}
	if !cid.Valid {
		*r = ecd.Row{Entity: e} // the presence row of a live entity with no component value
		return true, nil
	}
	if cid.Int64 < 0 || cid.Int64 > math.MaxUint16 {
		return false, fmt.Errorf("sqlite: cid %d: %w", cid.Int64, ErrSchema)
	}
	*r = ecd.Row{Entity: e, CID: ecd.CID(cid.Int64), Value: value}
	return true, nil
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
