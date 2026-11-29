package mem

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// snapshot is the ecd.Snapshot of a View: one state of the store. Every read reads st, which no commit changes, so a
// read made inside the callback of another reads the same values.
type snapshot struct{ st *state }

var _ ecd.Snapshot = (*snapshot)(nil)

// Seq returns the store's seq at which the snapshot reads.
func (s *snapshot) Seq() uint64 { return s.st.seq }

// Rows calls f once with a RowSource of the stored values of the entities ids, sorted and unique as the View hands
// them, in eid order, then CID order. An entity that is not alive, or alive with no component value, yields no row.
// Each row's Value is a copy of its own, nil for a value of length 0. The source is valid only until f returns; after
// that it yields no row. An error of f is returned unchanged.
func (s *snapshot) Rows(k ecd.Kind, ids []eid.ID, f func(src ecd.RowSource) error) error {
	src := &idSource{ents: s.st.ents, ids: ids}
	defer src.end()
	return f(src)
}

// Scan calls f once with a RowSource of the stored values of component c of the entities of kind k whose eid is
// above after, in eid order: one row for each entity that holds c. A destroyed entity holds no value and yields no
// row. Scan reads no catalog: a kind or component of which the store holds no value yields no row and answers nil.
// Each row's Value is a copy of its own, nil for a value of length 0. The source is valid only until f returns. An
// error of f is returned unchanged.
func (s *snapshot) Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(src ecd.RowSource) error) error {
	r := ecd.KindRange(k)
	lo := eid.ID(r.Lo)
	if bytes.Compare(after[:], lo[:]) > 0 {
		lo = after
	}
	src := &scanSource{it: s.st.ents.seek(lo), hi: eid.ID(r.Hi), after: after, cid: c}
	defer src.end()
	return f(src)
}

// Log calls f with each committed deed whose seq is in (after, Seq()], in seq order, then ord order, with the commit
// time of its transaction in Unix milliseconds. Each deed's ops are decoded from a copy of its body, so a caller that
// changes a value changes nothing the store holds. An error of f stops and is returned unchanged.
func (s *snapshot) Log(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	if after >= s.st.seq {
		return nil
	}
	log := s.st.log
	for i := sort.Search(len(log), func(i int) bool { return log[i].seq > after }); i < len(log); i++ {
		rec := &log[i]
		ops, err := ecd.DecodeOps(bytes.Clone(rec.body))
		if err != nil {
			return fmt.Errorf("mem: log: seq %d: deed body: %w", rec.seq, err)
		}
		d := ecd.Deed{ID: rec.id, Ord: rec.ord, TraceID: rec.trace, SpanID: rec.span, Ops: ops}
		if err := f(rec.seq, rec.ms, d); err != nil {
			return err
		}
	}
	return nil
}

// Body appends the stored value of component c of entity id to dst and returns the extended slice and true. An
// entity that holds no value of c, which includes an entity that is not alive, answers dst and false; a value of
// length 0 appends nothing and answers true. Body reads no catalog: it answers the value of any component.
func (s *snapshot) Body(id eid.ID, c ecd.CID, dst []byte) ([]byte, bool, error) {
	e, _ := s.st.ents.get(id)
	v, ok := e.get(c)
	if !ok {
		return dst, false, nil
	}
	return append(dst, v...), true, nil
}

// idSource yields the rows of Rows: the values of each of its ids in turn, in CID order.
type idSource struct {
	ents  tree[entity]
	ids   []eid.ID
	id    eid.ID
	comps []comp // the values of id still to yield
}

func (s *idSource) Next(r *ecd.Row) (bool, error) {
	for len(s.comps) == 0 {
		if len(s.ids) == 0 {
			return false, nil
		}
		s.id, s.ids = s.ids[0], s.ids[1:]
		e, _ := s.ents.get(s.id)
		s.comps = e.comps // none for an entity never spawned, destroyed, or alive with no value
	}
	c := s.comps[0]
	s.comps = s.comps[1:]
	*r = ecd.Row{Entity: s.id, CID: c.cid, Value: value(c.val)}
	return true, nil
}

// end drops what is left, so that a call after f returns yields no row.
func (s *idSource) end() { s.ids, s.comps = nil, nil }

// scanSource yields the rows of Scan: from the entities at lo or above, below hi and above after, in eid order, the
// value of cid of each that holds one.
type scanSource struct {
	it    *iter[entity]
	hi    eid.ID
	after eid.ID
	cid   ecd.CID
}

func (s *scanSource) Next(r *ecd.Row) (bool, error) {
	for s.it != nil {
		n := s.it.next()
		if n == nil || bytes.Compare(n.key[:], s.hi[:]) >= 0 {
			s.it = nil
			break
		}
		if bytes.Compare(n.key[:], s.after[:]) <= 0 {
			continue
		}
		if v, ok := n.val.get(s.cid); ok {
			*r = ecd.Row{Entity: n.key, CID: s.cid, Value: value(v)}
			return true, nil
		}
	}
	return false, nil
}

// end drops the iterator, so that a call after f returns yields no row.
func (s *scanSource) end() { s.it = nil }

// Hydrate loads every All kind of cat into e from one state of the store, at its seq: for each All kind in catalog
// order, the stored values of the kind's eid range in eid order, then CID order, which e.Hydrate loads at that seq.
// Touched kinds are skipped. When cat has no All kind and the seq is above 0, Hydrate calls e.Start with the seq. A
// row of a body of cat has a nil Value, which names the body's presence, and so does a row of a value of length 0; any
// other Value is the source's buffer, valid until the next row, so the engine copies it.
//
// A kind that holds a live entity with no component value cannot be hydrated, since no Row can name the entity
// (decision 21): its rows end with an error that names the entity and matches ecd.ErrCold, which Hydrate returns
// whatever e answers, and the kind stays as the engine had it. An error stops Hydrate and is returned wrapped with its
// kind, or with "start" for e.Start; the kinds loaded before stay loaded. ctx is checked before the state is read and
// between kinds, never inside a kind's rows: a ctx done then stops Hydrate with an error that matches ctx.Err().
// Hydrate returns the seq. A Hydrate while a View of the store runs, as from its callback, answers an error that
// matches store.ErrNested at once, and one after Close an error that matches store.ErrClosed.
func (s *Store) Hydrate(ctx context.Context, e ecd.Engine, cat *ecd.Catalog) (seq uint64, err error) {
	if cat == nil {
		return 0, errors.New("mem: hydrate: catalog is nil")
	}
	if err := s.enter("hydrate"); err != nil {
		return 0, err
	}
	defer s.leave()
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("mem: hydrate: %w", err)
	}
	st := s.c.state.Load()
	seq = st.seq
	bodies := map[ecd.CID]bool{}
	for _, c := range cat.Components {
		if c.Form == ecd.Body {
			bodies[c.CID] = true
		}
	}
	all := 0
	for _, k := range cat.Kinds {
		if k.Residency != ecd.All {
			continue
		}
		if all > 0 {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("mem: hydrate before kind %v: %w", k.Kind, err)
			}
		}
		if err := hydrate(st, e, k.Kind, bodies); err != nil {
			return 0, fmt.Errorf("mem: hydrate kind %v: %w", k.Kind, err)
		}
		all++
	}
	if all > 0 || seq == 0 {
		return seq, nil
	}
	if err := e.Start(seq); err != nil {
		return 0, fmt.Errorf("mem: hydrate: start: %w", err)
	}
	return seq, nil
}

// hydrate loads the rows of kind k of st into e at st's seq. When the rows end with the refusal of a live entity
// with no component value, hydrate returns that refusal, whatever e answers.
func hydrate(st *state, e ecd.Engine, k ecd.Kind, bodies map[ecd.CID]bool) error {
	r := ecd.KindRange(k)
	src := &kindSource{it: st.ents.seek(eid.ID(r.Lo)), hi: eid.ID(r.Hi), bodies: bodies}
	err := e.Hydrate(k, st.seq, src)
	if src.empty != nil {
		return src.empty
	}
	return err
}

// kindSource yields the rows of one kind for Hydrate, from the entities at the iterator's start and below hi, in
// eid order, then CID order. A value is copied into one buffer that every row reuses, so the Value of a row is valid
// until the next call of Next. A live entity with no component value ends the rows with a refusal that matches
// ecd.ErrCold. After the last row or the refusal, every call answers the same.
type kindSource struct {
	it     *iter[entity]
	hi     eid.ID
	bodies map[ecd.CID]bool // the bodies of the catalog, whose rows have a nil Value
	id     eid.ID
	comps  []comp // the values of id still to yield
	val    []byte
	done   bool
	empty  error // the refusal of a live entity with no component value
}

func (s *kindSource) Next(r *ecd.Row) (bool, error) {
	for len(s.comps) == 0 {
		if s.done {
			return false, s.empty
		}
		n := s.it.next()
		switch {
		case n == nil || bytes.Compare(n.key[:], s.hi[:]) >= 0:
			s.done = true
		case n.val.gone:
		case len(n.val.comps) == 0:
			s.done = true
			s.empty = fmt.Errorf("mem: entity %v is alive with no component value, which no hydrated row can name: %w",
				n.key, ecd.ErrCold)
		default:
			s.id, s.comps = n.key, n.val.comps
		}
	}
	c := s.comps[0]
	s.comps = s.comps[1:]
	*r = ecd.Row{Entity: s.id, CID: c.cid}
	if !s.bodies[c.cid] && len(c.val) > 0 {
		s.val = append(s.val[:0], c.val...)
		r.Value = s.val
	}
	return true, nil
}
