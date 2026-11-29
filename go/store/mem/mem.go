package mem

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The Store is a store of package store that commits at a named seq and knows its identity; its durability class is
// D0.
var (
	_ store.Store      = (*Store)(nil)
	_ store.Importer   = (*Store)(nil)
	_ store.Identified = (*Store)(nil)
	_ store.Reader     = (*reader)(nil)
)

// state is one state of the store, never changed once published: its seq, its entities, the eids of its committed
// deeds and its log, the committed deeds in seq order, then ord order. The log's backing array is shared with the
// states before and after, and each state reads only the length it holds.
type state struct {
	seq   uint64
	ents  tree[entity]
	deeds tree[struct{}]
	log   []record
}

// entity is the record of a spawned entity: its component values in CID order, none once it is gone. A destroyed
// entity is a tombstone, kept forever, so its eid is never spawned again. comps is never changed once published: a
// change makes a new slice.
type entity struct {
	gone  bool
	comps []comp
}

// comp is one component value; val is nil for a value of length 0.
type comp struct {
	cid ecd.CID
	val []byte
}

// record is one committed deed in the log: its seq, its commit time in Unix milliseconds, its eid, its Ord, its trace
// id and span id, and its body, the encoding of ecd.AppendOps.
type record struct {
	seq   uint64
	ms    int64
	id    eid.ID
	ord   uint32
	trace ecd.TraceID
	span  ecd.SpanID
	body  []byte
}

// core is what a store and its readers share: the latest state.
type core struct{ state atomic.Pointer[state] }

// handle is one handle on a core: the Store or a reader. busy is held by a view or a Hydrate of the handle, the
// guard of store.ErrNested; closed is set by its Close, the guard of store.ErrClosed.
type handle struct {
	c      *core
	busy   atomic.Bool
	closed atomic.Bool
}

// Store is an owner store held in the process's memory. The *Store that New returns is the store's one owner; it is
// used on the owner goroutine, and its readers from any goroutine. rec and id are set by New and never changed.
type Store struct {
	handle
	mu  sync.Mutex // held by Commit and CommitAt: one writer builds the next state
	rec ecd.CatalogRecord
	id  store.Identity
}

// New returns a new empty store at seq 0, owned by its caller until Close. It records ecd.Record(cat), the
// components of cat sorted by CID, which Catalog answers, and draws its identity, a store id and a lineage of 16
// bytes each, from crypto/rand. A nil cat records no component.
func New(cat *ecd.Catalog) *Store {
	c := &core{}
	c.state.Store(&state{})
	s := &Store{rec: ecd.Record(cat), id: newIdentity()}
	s.c = c
	return s
}

// newIdentity draws a store id and a lineage of 16 bytes each from crypto/rand, whose Read never fails.
func newIdentity() store.Identity {
	var id store.Identity
	rand.Read(id.StoreID[:])
	rand.Read(id.Lineage[:])
	return id
}

// Catalog returns a copy of the record that New made of its catalog: the components sorted by CID. It answers the
// same record after Close. Catalog implements the method of store.Store.
func (s *Store) Catalog() ecd.CatalogRecord {
	return ecd.CatalogRecord{Components: slices.Clone(s.rec.Components)}
}

// Identity returns the identity that New drew, the same on every call and after Close. Identity implements
// store.Identified; the store keeps nothing across Close, so no reopen keeps it.
func (s *Store) Identity() store.Identity { return s.id }

// Reader returns a handle that reads the store's data and never writes: a store.Reader with no Commit and no Hydrate,
// usable from another goroutine than the owner's. Its views read the states the owner publishes. Its Close closes it
// alone, and it goes on reading the last state after the store's Close; a reader returned after the store's Close
// answers store.ErrClosed. A View made while another View of the same reader runs answers store.ErrNested, so a
// goroutine that reads beside another takes a reader of its own.
func (s *Store) Reader() store.Reader {
	r := &reader{}
	r.c = s.c
	if s.closed.Load() {
		r.closed.Store(true)
	}
	return r
}

// View calls f once with an ecd.View of the store's state when View begins, at its seq, and returns f's error
// unchanged, never wrapped. ctx is checked before the state is read; the reads inside the view take no context.
// Rows, Scan, Log and Body answer the values at v.Seq() whatever the owner commits while f runs, and a Commit from f
// succeeds. One read may run inside the callback of another in the same view. A View or a Hydrate of the store made
// while f runs answers an error that matches store.ErrNested at once, and a View after Close an error that matches
// store.ErrClosed. The view is valid only until f returns; a read after that answers ecd.ErrView. View implements
// store.Viewer.
func (s *Store) View(ctx context.Context, f func(v *ecd.View) error) error { return s.view(ctx, f) }

// Close closes the store: every later call of it answers an error that matches store.ErrClosed, and a second Close
// returns nil. The store's readers stay open.
func (s *Store) Close() error {
	s.closed.Store(true)
	return nil
}

// Class answers store.D0: a deed that Commit answered ecd.Committed is held in the process's memory, and lost with
// the process.
func (s *Store) Class() store.Class { return store.D0 }

// reader is the handle that Store.Reader returns.
type reader struct{ handle }

// View is Store.View on the reader.
func (r *reader) View(ctx context.Context, f func(v *ecd.View) error) error { return r.view(ctx, f) }

// Close closes the reader alone. A second Close returns nil; a View after Close answers store.ErrClosed.
func (r *reader) Close() error {
	r.closed.Store(true)
	return nil
}

// view is View on the handle h.
func (h *handle) view(ctx context.Context, f func(v *ecd.View) error) error {
	if err := h.enter("view"); err != nil {
		return err
	}
	defer h.leave()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mem: view: %w", err)
	}
	return ecd.RunView(&snapshot{st: h.c.state.Load()}, f)
}

// enter claims the handle for one view or one Hydrate, which op names. It answers an error that matches
// store.ErrClosed after Close, and one that matches store.ErrNested when another view or Hydrate holds the handle, as
// from a view's callback. leave frees it.
func (h *handle) enter(op string) error {
	if h.closed.Load() {
		return fmt.Errorf("mem: %s: %w", op, store.ErrClosed)
	}
	if !h.busy.CompareAndSwap(false, true) {
		return fmt.Errorf("mem: %s: a view of this handle is running: %w", op, store.ErrNested)
	}
	return nil
}

func (h *handle) leave() { h.busy.Store(false) }

// Commit commits deeds in one transaction and writes one outcome per deed into out, whose length must equal the
// length of deeds. It builds the next state from the latest, deed by deed in slice order, each deed's ops in list
// order. A deed whose eid is committed, before or earlier in the call, is answered ecd.Conflict; a deed with an op
// the state refuses is answered ecd.Refused; both leave nothing. An op is refused as SQLite refuses it: a spawn of an
// eid that an entity holds, alive or destroyed; a set, an unset or a destroy of an entity that is not alive; a code
// that is not an op. A deed whose Ord is the Ord of a deed committed earlier in the call is an error, as SQLite's
// unique index on seq and ord makes it. Commit returns the transaction's seq, the store's seq plus one, and publishes
// the next state, or returns 0 and changes nothing when no deed committed. An error answers every deed ecd.Unknown
// and changes nothing; a ctx done before the state is published is such an error, and matches ctx.Err(). Commit
// keeps no deed and no value of the caller after it returns: it copies each value it holds. A Commit from the
// callback of a view succeeds, and the view goes on answering the values at its seq.
func (s *Store) Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (seq uint64, err error) {
	return s.commitIf(ctx, false, 0, 0, deeds, out)
}

// CommitAt commits as Commit does, only at the seq want and with the commit time ms, in Unix milliseconds, which Log
// yields for every deed of the transaction: an ms of 0 means now, the time Commit stamps, and any other value is kept
// as given. Before any deed is applied, a store whose seq plus one is not want refuses with an error that matches
// store.ErrSeq, commits nothing and answers every deed ecd.Unknown; the error names want and the store's next seq, and
// says which seq is missing, that want is already committed, or that no transaction has seq 0. A want of 0 is always
// refused. With no deed CommitAt returns 0 and nil and claims no seq. CommitAt implements store.Importer.
func (s *Store) CommitAt(ctx context.Context, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (seq uint64, err error) {
	return s.commitIf(ctx, true, want, ms, deeds, out)
}

// commitIf is Commit, and CommitAt when expect is true, in the order of SQLite's checks: the length of out, no deed,
// Close, then the transaction. ms is the commit time, 0 for now. An error seen while ctx is done matches ctx.Err() as
// well.
func (s *Store) commitIf(ctx context.Context, expect bool, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (uint64, error) {
	if len(out) != len(deeds) {
		return 0, fmt.Errorf("mem: commit: %d outcomes for %d deeds", len(out), len(deeds))
	}
	if len(deeds) == 0 {
		return 0, nil
	}
	if s.closed.Load() {
		unknown(out)
		return 0, fmt.Errorf("mem: commit: %w", store.ErrClosed)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seq, err := s.commit(ctx, deeds, out, expect, want, ms)
	if err != nil {
		unknown(out)
		if cerr := ctx.Err(); cerr != nil && !errors.Is(err, cerr) {
			return 0, fmt.Errorf("mem: commit: %w: %w", cerr, err)
		}
		return 0, fmt.Errorf("mem: commit: %w", err)
	}
	return seq, nil
}

// unknown answers every deed ecd.Unknown.
func unknown(out []ecd.Outcome) {
	for i := range out {
		out[i] = ecd.Unknown
	}
}

// seqError is the refusal of CommitAt at the seq want by a store whose next seq is next, a seq other than want: it
// matches store.ErrSeq and names want, the store's next seq and the seq that is missing, already committed or 0.
func seqError(want, next uint64) error {
	switch {
	case want == 0:
		return fmt.Errorf("CommitAt at seq 0: no transaction has seq 0, the store's next seq is %d: %w", next,
			store.ErrSeq)
	case want < next:
		return fmt.Errorf("CommitAt at seq %d: seq %d is already committed, the store's next seq is %d: %w", want,
			want, next, store.ErrSeq)
	}
	return fmt.Errorf("CommitAt at seq %d: seq %d is missing, since the store is at seq %d: %w", want, next, next-1,
		store.ErrSeq)
}

// commit runs the transaction of Commit, and refuses a transaction whose seq is not want when expect is true. Its
// deeds get the commit time ms, or the time now when ms is 0. ctx is checked before the first deed and before the
// state is published; nothing is published on an error.
func (s *Store) commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome, expect bool, want uint64,
	ms int64) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	cur := s.c.state.Load()
	next := cur.seq + 1
	if expect && next != want {
		return 0, seqError(want, next)
	}
	at := ms
	if at == 0 {
		at = time.Now().UnixMilli()
	}
	ents, done := cur.ents, cur.deeds
	var recs []record
	var ords map[uint32]eid.ID // the Ord of each deed committed in the call, when it has more than one deed
	if len(deeds) > 1 {
		ords = make(map[uint32]eid.ID, len(deeds))
	}
	for i := range deeds {
		d := &deeds[i]
		if _, ok := done.get(d.ID); ok {
			out[i] = ecd.Conflict
			continue
		}
		if other, ok := ords[d.Ord]; ok {
			return 0, fmt.Errorf("deed %v: ord %d is the ord of deed %v of the transaction", d.ID, d.Ord, other)
		}
		e, ok := apply(ents, d.Ops)
		if !ok {
			out[i] = ecd.Refused // ents is still the state before the deed
			continue
		}
		ents, done = e, done.put(d.ID, struct{}{})
		if ords != nil {
			ords[d.Ord] = d.ID
		}
		// The dst is not nil, so a deed with no op has a body of length 0, as SQLite stores it.
		recs = append(recs, record{seq: next, ms: at, id: d.ID, ord: d.Ord, trace: d.TraceID, span: d.SpanID,
			body: ecd.AppendOps([]byte{}, d.Ops)})
		out[i] = ecd.Committed
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(recs) == 0 {
		return 0, nil
	}
	slices.SortFunc(recs, func(a, b record) int { return cmp.Compare(a.ord, b.ord) })
	s.c.state.Store(&state{seq: next, ents: ents, deeds: done, log: append(cur.log, recs...)})
	return next, nil
}

// apply applies ops in list order to ents and returns the entities after them and true, or ents and false when the
// state refuses an op. ents is never changed: a refused deed leaves the entities as they were before it.
func apply(ents tree[entity], ops []ecd.Op) (tree[entity], bool) {
	for i := range ops {
		op := &ops[i]
		e, ok := ents.get(op.Entity)
		alive := ok && !e.gone
		switch op.Code {
		case ecd.OpSpawn:
			if ok { // alive or a tombstone: an eid is spawned once
				return ents, false
			}
			ents = ents.put(op.Entity, entity{})
		case ecd.OpSet:
			if !alive {
				return ents, false
			}
			ents = ents.put(op.Entity, e.with(op.CID, value(op.Value)))
		case ecd.OpUnset:
			if !alive {
				return ents, false
			}
			if u, changed := e.without(op.CID); changed {
				ents = ents.put(op.Entity, u)
			}
		case ecd.OpDestroy:
			if !alive {
				return ents, false
			}
			ents = ents.put(op.Entity, entity{gone: true})
		default:
			return ents, false
		}
	}
	return ents, true
}

// value returns a copy of v, and nil for a value of length 0, which SQLite stores as NULL.
func value(v []byte) []byte {
	if len(v) == 0 {
		return nil
	}
	return bytes.Clone(v)
}

// search returns the index of c in comps, or where it would be, and whether it is there.
func search(comps []comp, c ecd.CID) (int, bool) {
	return slices.BinarySearchFunc(comps, c, func(x comp, c ecd.CID) int { return cmp.Compare(x.cid, c) })
}

// get returns the value of component c of e and true, or nil and false when e holds no value of c.
func (e entity) get(c ecd.CID) ([]byte, bool) {
	i, ok := search(e.comps, c)
	if !ok {
		return nil, false
	}
	return e.comps[i].val, true
}

// with returns the live entity e with v as its value of c, in a new slice.
func (e entity) with(c ecd.CID, v []byte) entity {
	i, ok := search(e.comps, c)
	comps := make([]comp, 0, len(e.comps)+1)
	comps = append(comps, e.comps[:i]...)
	comps = append(comps, comp{cid: c, val: v})
	if ok {
		i++
	}
	comps = append(comps, e.comps[i:]...)
	return entity{comps: comps}
}

// without returns the live entity e with no value of c, in a new slice, and true; or e and false when e holds no
// value of c.
func (e entity) without(c ecd.CID) (entity, bool) {
	i, ok := search(e.comps, c)
	if !ok {
		return e, false
	}
	comps := make([]comp, 0, len(e.comps)-1)
	comps = append(comps, e.comps[:i]...)
	comps = append(comps, e.comps[i+1:]...)
	return entity{comps: comps}, true
}
