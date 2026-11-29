package ecr_test

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The tests of this file are the rows of story 42 (rung 22): Open serves the All kinds on Jacquard. They run on the
// catalog of hostCatalog, TestPeakHost on G6's: the All kinds aaa and ccc, the Touched kind bbb, components 1 and 2 of 8
// bytes and the tag 3, and the declared queries of the store's tests in go/sqlite, whose SQL twins twinSQL writes.
// Every entity that fill commits holds at least one component value; an entity with none hydrates through a presence
// row, CID 0 and no value (decision 21 amended, S4), as TestEmptyHost holds.
var kindOther = ecr.Kind{System: sysTst, Kind: ecr.MustCode("ccc")}

const (
	cidTwo  ecr.CID = 2
	cidMark ecr.CID = 3
)

// hostCatalog is the catalog of this file's tests.
func hostCatalog() *ecr.Catalog {
	return &ecr.Catalog{
		Components: []ecr.ComponentDef{
			{CID: cidOne, Name: "one", Form: ecr.Component, Size: 8},
			{CID: cidTwo, Name: "two", Form: ecr.Component, Size: 8},
			{CID: cidMark, Name: "mark", Form: ecr.Tag},
		},
		Kinds: []ecr.KindDef{
			{Kind: kindAll, Residency: ecr.All},
			{Kind: kindTouch, Residency: ecr.Touched, Budget: 1 << 20},
			{Kind: kindOther, Residency: ecr.All},
		},
		Queries: []ecr.QueryDef{
			{QID: 0, Name: "one", All: []ecr.CID{cidOne}},
			{QID: 1, Name: "two", All: []ecr.CID{cidTwo}},
			{QID: 2, Name: "mark", All: []ecr.CID{cidMark}},
			{QID: 3, Name: "one not two", All: []ecr.CID{cidOne}, None: []ecr.CID{cidTwo}},
			{QID: 4, Name: "two or mark", Any: []ecr.CID{cidTwo, cidMark}},
			{QID: 5, Name: "only one", All: []ecr.CID{cidOne}, Exact: true},
			{QID: 6, Name: "aaa one and mark", Kinds: []ecr.Kind{kindAll}, All: []ecr.CID{cidOne, cidMark}},
			{QID: 7, Name: "ccc one or two", Kinds: []ecr.Kind{kindOther}, Any: []ecr.CID{cidOne, cidTwo}},
		},
	}
}

// budgetCatalog is hostCatalog with the Budget of the All kind k set to budget.
func budgetCatalog(k ecr.Kind, budget int64) *ecr.Catalog {
	cat := hostCatalog()
	for i := range cat.Kinds {
		if cat.Kinds[i].Kind == k {
			cat.Kinds[i].Budget = budget
		}
	}
	return cat
}

// value is the 8 bytes of component c for the number n.
func value(c ecr.CID, n int) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(c)<<56|uint64(n))
}

// hostOptions returns the opts of a new store file in a temporary directory, with Create set, cat and the default
// engine. The Minter is shared by every Open of the returned opts.
func hostOptions(t *testing.T, cat *ecr.Catalog) opts {
	t.Helper()
	return opts{Options: ecr.Options{Catalog: cat, Minter: &countMinter{}, DeedKind: deedKind},
		Path: filepath.Join(t.TempDir(), "host.db"), Create: true}
}

// release closes the store of the Options that an Open refused, which left it open, so that a new Open can take the
// file.
func release(t *testing.T, o ecr.Options) {
	t.Helper()
	if err := o.Store.Close(); err != nil {
		t.Fatalf("Close of the store that the refused Open left open: %v", err)
	}
}

// mustOpen opens the store of o and then o, and closes the Host when the test ends; a second Close of a Host answers
// nil.
func mustOpen(t *testing.T, o opts) *ecr.Host {
	t.Helper()
	h, err := ecr.Open(bg, withStore(t, o))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

// reopen closes h and opens o without Create, so that the engine is hydrated from the store.
func reopen(t *testing.T, h *ecr.Host, o opts) *ecr.Host {
	t.Helper()
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	o.Create = false
	return mustOpen(t, o)
}

// flushOK flushes h and fails the test unless every deed committed.
func flushOK(t *testing.T, h *ecr.Host) ecr.Result {
	t.Helper()
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	for i, o := range res.Outcomes {
		if o != ecr.Committed {
			t.Fatalf("Flush: deed %d answered %v", i, o)
		}
	}
	return res
}

// fill commits through b of h, in flushes of at most per spawns, n entities of kind k, and returns their eids in eid
// order. Entity j holds the components of the pattern j%7 + 1: bit 0 component 1, bit 1 component 2 and bit 2 the
// tag 3, with the values value(c, j).
func fill(t *testing.T, h *ecr.Host, b *ecr.Buffer, k ecr.Kind, n, per int) []ecr.ID {
	t.Helper()
	ids := make([]ecr.ID, 0, n)
	refs := make([]ecr.Ref, 0, per)
	for len(ids) < n {
		refs = refs[:0]
		for len(refs) < per && len(ids)+len(refs) < n {
			j := len(ids) + len(refs)
			r := b.Spawn(k)
			p := j%7 + 1
			if p&1 != 0 {
				b.Set(r, cidOne, value(cidOne, j))
			}
			if p&2 != 0 {
				b.Set(r, cidTwo, value(cidTwo, j))
			}
			if p&4 != 0 {
				b.Set(r, cidMark, nil)
			}
			refs = append(refs, r)
		}
		res := flushOK(t, h)
		for _, r := range refs {
			id, err := res.Spawned(r)
			if err != nil {
				t.Fatalf("Spawned: %v", err)
			}
			ids = append(ids, id)
		}
	}
	return ids
}

// stored reads the stored values of the entities ids of kind k with Rows in one view of the store, and returns them by
// eid and CID with the view's seq.
func stored(t *testing.T, s store.Viewer, k ecr.Kind, ids []ecr.ID) (map[ecr.ID]map[ecr.CID][]byte, uint64) {
	t.Helper()
	held := map[ecr.ID]map[ecr.CID][]byte{}
	var at uint64
	err := s.View(bg, func(v *ecr.View) error {
		at = v.Seq()
		return v.Rows(k, ids, func(src ecr.RowSource) error {
			var r ecr.Row
			for {
				more, err := src.Next(&r)
				if err != nil || !more {
					return err
				}
				if held[r.Entity] == nil {
					held[r.Entity] = map[ecr.CID][]byte{}
				}
				held[r.Entity][r.CID] = slices.Clone(r.Value)
			}
		})
	})
	if err != nil {
		t.Fatalf("Rows(%v): %v", k, err)
	}
	return held, at
}

// sameAsStore fails the test unless the engine of h is at the store's seq and answers each component of the catalog
// for every eid of ids, of kind k, as the store holds it: the stored value, or ErrAbsent when the store holds none,
// which includes a destroyed entity. It returns the number of reads.
func sameAsStore(t *testing.T, h *ecr.Host, k ecr.Kind, ids []ecr.ID) int {
	t.Helper()
	held, at := stored(t, h.Store(), k, ids)
	if at != h.Engine().At() {
		t.Fatalf("the store's seq %d; the engine's At %d", at, h.Engine().At())
	}
	n := 0
	var dst []byte
	for _, id := range ids {
		for _, c := range []ecr.CID{cidOne, cidTwo, cidMark} {
			got, err := h.Engine().Get(id, c, dst[:0])
			want, ok := held[id][c]
			switch {
			case ok && (err != nil || !bytes.Equal(got, want)):
				t.Fatalf("Get(%v, %d): %x, %v; the store holds %x", id, c, got, err, want)
			case !ok && !errors.Is(err, ecr.ErrAbsent):
				t.Fatalf("Get(%v, %d): %x, %v; the store holds no value: want ErrAbsent", id, c, got, err)
			}
			dst = got
			n++
		}
	}
	return n
}

// entities returns the number of entities that the engine of h reports for kind k.
func entities(h *ecr.Host, k ecr.Kind) int64 {
	for _, s := range h.Engine().Stats().Kinds {
		if s.Kind == k {
			return s.Entities
		}
	}
	return -1
}

// cidList returns the CIDs of l as the items of a SQL list, such as "1, 3".
func cidList(l []ecr.CID) string {
	s := make([]string, len(l))
	for i, c := range l {
		s[i] = strconv.FormatUint(uint64(c), 10)
	}
	return strings.Join(s, ", ")
}

// twinSQL returns the SQL twin of q over the store's tables and its arguments, as the store's tests in go/sqlite
// write it: the eids of the live entities in the eid ranges of kinds that hold every CID of All, none of None, one of
// Any when Any is not empty and, for an Exact query, no CID beyond All, in eid order.
func twinSQL(q ecr.QueryDef, kinds []ecr.Kind) (string, []any) {
	var b strings.Builder
	var args []any
	b.WriteString("SELECT e.id FROM entity e WHERE e.gone IS NULL AND (")
	for i, k := range kinds {
		r := ecr.KindRange(k)
		args = append(args, r.Lo[:], r.Hi[:])
		if i > 0 {
			b.WriteString(" OR ")
		}
		fmt.Fprintf(&b, "(e.id >= ?%d AND e.id < ?%d)", len(args)-1, len(args))
	}
	b.WriteString(")")
	all := slices.Compact(slices.Sorted(slices.Values(q.All)))
	if len(all) > 0 {
		fmt.Fprintf(&b, " AND (SELECT count(*) FROM state s WHERE s.id = e.id AND s.cid IN (%s)) = %d", cidList(all),
			len(all))
	}
	if len(q.None) > 0 {
		fmt.Fprintf(&b, " AND NOT EXISTS (SELECT 1 FROM state s WHERE s.id = e.id AND s.cid IN (%s))",
			cidList(q.None))
	}
	if len(q.Any) > 0 {
		fmt.Fprintf(&b, " AND EXISTS (SELECT 1 FROM state s WHERE s.id = e.id AND s.cid IN (%s))", cidList(q.Any))
	}
	if q.Exact {
		fmt.Fprintf(&b, " AND (SELECT count(*) FROM state s WHERE s.id = e.id) = %d", len(all))
	}
	b.WriteString(" ORDER BY e.id")
	return b.String(), args
}

// storeDB opens a query-only connection of its own on the store file at path, through the driver "sqlite" that the
// package sqlite registers.
func storeDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=query_only(1)")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// twins returns, from one read transaction on its own connection to the store file at path, the store's seq and the
// answer of the SQL twin of each query of cat, at the query's index in cat.Queries, which is its QID in the catalogs
// of this file. A query with no kinds runs on every All kind of cat.
func twins(t *testing.T, path string, cat *ecr.Catalog) (uint64, [][]ecr.ID) {
	t.Helper()
	tx, err := storeDB(t, path).Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRow("SELECT coalesce(max(seq), 0) FROM deed").Scan(&seq); err != nil {
		t.Fatalf("the store's seq: %v", err)
	}
	var all []ecr.Kind
	for _, k := range cat.Kinds {
		if k.Residency == ecr.All {
			all = append(all, k.Kind)
		}
	}
	out := make([][]ecr.ID, len(cat.Queries))
	for i, q := range cat.Queries {
		kinds := q.Kinds
		if len(kinds) == 0 {
			kinds = all
		}
		text, args := twinSQL(q, kinds)
		rows, err := tx.Query(text, args...)
		if err != nil {
			t.Fatalf("query %d: the twin: %v", q.QID, err)
		}
		var ids []ecr.ID
		for rows.Next() {
			var b []byte
			if err := rows.Scan(&b); err != nil {
				t.Fatalf("query %d: a row of the twin: %v", q.QID, err)
			}
			id, err := ecr.FromBytes(b)
			if err != nil {
				t.Fatalf("query %d: a row of the twin: %v", q.QID, err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("query %d: the twin: %v", q.QID, err)
		}
		rows.Close()
		out[i] = ids
	}
	return uint64(seq), out
}

// liveCount returns the number of live entities of kind k in the store file at path, those with no component value
// included.
func liveCount(t *testing.T, path string, k ecr.Kind) int64 {
	t.Helper()
	r := ecr.KindRange(k)
	var n int64
	err := storeDB(t, path).QueryRow("SELECT count(*) FROM entity WHERE gone IS NULL AND id >= ?1 AND id < ?2",
		r.Lo[:], r.Hi[:]).Scan(&n)
	if err != nil {
		t.Fatalf("the live entities of %v: %v", k, err)
	}
	return n
}

// queriesEqualTwins fails the test unless the engine of h is at the store's seq and each query of cat that wants
// names answers, from the engine, the eids of its SQL twin in eid order with Count their number. A query whose twin
// answers no eid fails the test, so every comparison tells an answer from an empty one.
func queriesEqualTwins(t *testing.T, h *ecr.Host, path string, cat *ecr.Catalog) {
	t.Helper()
	seq, tw := twins(t, path, cat)
	if at := h.Engine().At(); at != seq {
		t.Fatalf("the engine's At %d; the store's seq %d", at, seq)
	}
	for i, q := range cat.Queries {
		want := tw[i]
		if len(want) == 0 {
			t.Fatalf("query %d: the twin answers no eid", q.QID)
		}
		var a ecr.Answer
		if err := h.Engine().Query(q.QID, nil, &a); err != nil {
			t.Fatalf("query %d: %v; want the twin's %d eids", q.QID, err, len(want))
		}
		if !slices.Equal(a.IDs, want) || a.Count != int64(len(a.IDs)) {
			t.Fatalf("query %d: %d eids, Count %d, equal to the twin %v; the twin %d eids", q.QID, len(a.IDs), a.Count,
				slices.Equal(a.IDs, want), len(want))
		}
	}
}

// probe is an engine that counts, by kind, the Hydrate calls it passes on to the engine it holds and the rows that
// each call's source yields. With panicAt above 0, the source panics at that row of a call, inside the held engine's
// Hydrate, which recovers the panic. At its first Close it calls onClose with the held engine, still open, and then
// closes it.
type probe struct {
	ecr.Engine
	calls   map[ecr.Kind]int
	rows    map[ecr.Kind]int
	panicAt int
	closes  int
	onClose func(ecr.Engine)
}

func (p *probe) Hydrate(k ecr.Kind, at uint64, src ecr.RowSource) error {
	p.calls[k]++
	return p.Engine.Hydrate(k, at, &probeRows{p: p, k: k, src: src})
}

func (p *probe) Close() error {
	p.closes++
	if p.closes == 1 && p.onClose != nil {
		p.onClose(p.Engine)
	}
	return p.Engine.Close()
}

// probeRows is the source a probe passes on: the rows of src, counted.
type probeRows struct {
	p   *probe
	k   ecr.Kind
	src ecr.RowSource
	n   int
}

func (r *probeRows) Next(row *ecr.Row) (bool, error) {
	more, err := r.src.Next(row)
	if more {
		r.n++
		r.p.rows[r.k]++
		if r.n == r.p.panicAt {
			panic("ecr test: a panic injected in the hydration")
		}
	}
	return more, err
}

// probeEngine returns an Engine func that builds Jacquard inside a probe whose panicAt is panicAt, and keeps the probe
// in *got.
func probeEngine(panicAt int, got **probe) func(*ecr.Catalog) (ecr.Engine, error) {
	return func(c *ecr.Catalog) (ecr.Engine, error) {
		e, err := jacquard.New(c)
		if err != nil {
			return nil, err
		}
		*got = &probe{Engine: e, calls: map[ecr.Kind]int{}, rows: map[ecr.Kind]int{}, panicAt: panicAt}
		return *got, nil
	}
}

// allStale fails the test unless e answers Stale for every kind of cat and ErrStale to a Get of each eid of ids and to
// every query of cat.
func allStale(t *testing.T, e ecr.Engine, cat *ecr.Catalog, ids ...ecr.ID) {
	t.Helper()
	for _, k := range cat.Kinds {
		if st := e.State(k.Kind); st != ecr.Stale {
			t.Errorf("State(%v): %v; want Stale (%v)", k.Kind, st, ecr.Stale)
		}
	}
	for _, id := range ids {
		if v, err := e.Get(id, cidOne, nil); !errors.Is(err, ecr.ErrStale) {
			t.Errorf("Get(%v, 1): %x, %v; want ErrStale", id, v, err)
		}
	}
	for _, q := range cat.Queries {
		a := ecr.Answer{}
		if err := e.Query(q.QID, nil, &a); !errors.Is(err, ecr.ErrStale) || len(a.IDs) != 0 || a.Count != 0 {
			t.Errorf("query %d: %d eids, Count %d, %v; want ErrStale and no eid", q.QID, len(a.IDs), a.Count, err)
		}
	}
}

// TestOpenAll holds criterion A1 of story 42 (row AD-01). On a new store, Open returns with the All kinds aaa and ccc
// Warm and empty at seq 0. On a store that holds entities of both and of the Touched kind bbb, Open returns with
// every All kind Warm, the engine at the store's seq and Cold nil: each All kind is hydrated by one Hydrate call,
// whose source Store.Hydrate reads from one read transaction and which yields every stored row of the kind, and the
// engine counts every entity of each All kind. The violating half: the Touched kind bbb is not hydrated, holds no
// entity, and a read of its entity answers ErrMiss.
func TestOpenAll(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	var p *probe
	o.Engine = probeEngine(0, &p)
	h := mustOpen(t, o)
	for _, k := range []ecr.Kind{kindAll, kindOther} {
		if st, n := h.Engine().State(k), p.calls[k]; st != ecr.Warm || n != 1 {
			t.Errorf("a new store: State(%v) %v after %d Hydrate calls; want Warm after 1", k, st, n)
		}
	}
	if at := h.Engine().At(); at != 0 || h.Cold() != nil {
		t.Errorf("a new store: At %d, Cold %v; want 0 and nil", at, h.Cold())
	}
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ids := map[ecr.Kind][]ecr.ID{
		kindAll:   fill(t, h, b, kindAll, 2_000, 500),
		kindOther: fill(t, h, b, kindOther, 300, 300),
	}
	touched := b.Spawn(kindTouch)
	b.Set(touched, cidOne, value(cidOne, 1))
	tid, err := flushOK(t, h).Spawned(touched)
	if err != nil {
		t.Fatalf("Spawned: %v", err)
	}

	h = reopen(t, h, o)
	seq, _ := twins(t, o.Path, cat)
	if at := h.Engine().At(); at != seq || h.Cold() != nil {
		t.Errorf("after Open: At %d, Cold %v; want the store's seq %d and nil", at, h.Cold(), seq)
	}
	for _, k := range []ecr.Kind{kindAll, kindOther} {
		held, _ := stored(t, h.Store(), k, ids[k])
		rows := 0
		for _, v := range held {
			rows += len(v)
		}
		st, n, got := h.Engine().State(k), entities(h, k), int64(len(ids[k]))
		if st != ecr.Warm || n != got || p.calls[k] != 1 || p.rows[k] != rows {
			t.Errorf("after Open: State(%v) %v, %d entities, %d Hydrate calls, %d rows; want Warm, %d, 1 and the "+
				"store's %d rows", k, st, n, p.calls[k], p.rows[k], got, rows)
		}
	}
	if n, c := entities(h, kindTouch), p.calls[kindTouch]; n != 0 || c != 0 || h.Engine().State(kindTouch) != ecr.Warm {
		t.Errorf("after Open: the Touched kind holds %d entities after %d Hydrate calls; want Warm and none after none",
			n, c)
	}
	if v, err := h.Engine().Get(tid, cidOne, nil); !errors.Is(err, ecr.ErrMiss) {
		t.Errorf("Get of the Touched entity after Open: %x, %v; want ErrMiss", v, err)
	}
}

// TestQueryHost holds criterion A3 of story 42 (row AD-03): on a store of 100,000 entities of kind aaa and 1,000 of
// kind ccc, committed through a Host, every declared query of the Host that Open reopens answers from the engine
// what its SQL twin answers at the store's seq, as row MQ-01 holds for a live engine. After a flush that destroys,
// unsets component 1 of, or sets component 1 on every 7th entity of aaa, applied to the hydrated engine, every query
// equals its twin again. The violating half: before any flush of the reopened Host a query of a kind that the catalog
// does not declare answers ErrQuery and no eid.
func TestQueryHost(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ids := fill(t, h, b, kindAll, 100_000, 10_000)
	fill(t, h, b, kindOther, 1_000, 1_000)

	h = reopen(t, h, o)
	queriesEqualTwins(t, h, o.Path, cat)
	if a := (ecr.Answer{}); h.Engine().Query(cat.Queries[len(cat.Queries)-1].QID+1, nil, &a) == nil || len(a.IDs) != 0 {
		t.Errorf("an undeclared query: %d eids and no error; want ErrQuery", len(a.IDs))
	}
	b, err = h.Register(0, "change")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	for j := 0; j < len(ids); j += 7 {
		switch {
		case j/7%3 == 0:
			b.Destroy(ecr.Of(ids[j]))
		case j%2 == 1:
			b.Unset(ecr.Of(ids[j]), cidOne)
		default:
			b.Set(ecr.Of(ids[j]), cidOne, value(cidOne, j+1))
		}
	}
	flushOK(t, h)
	queriesEqualTwins(t, h, o.Path, cat)
}

// TestBudgetHost holds the first bad input of story 42 (row AD-04): when the rows of the All kind aaa exceed its
// Budget, Open returns the Host, Cold holds aaa alone with an error that matches ErrBudget, aaa stays Cold and answers
// ErrCold to a Get and to every query that runs on it, with no eid, while the All kind ccc after it in the catalog is
// Warm and answers its query as its twin; the store still reads aaa's entities with Store.Rows, and a flush commits a
// Set of an aaa and of a ccc entity, which the engine serves for ccc only. With both All kinds over their Budget, Open
// brings the engine to the store's seq and the next flush applies. The violating half: the same store opened with
// aaa's Budget 0, no limit, leaves Cold nil and serves aaa, the flushed value included, as the store holds it.
func TestBudgetHost(t *testing.T) {
	o := hostOptions(t, hostCatalog())
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	all := fill(t, h, b, kindAll, 200, 200)
	other := fill(t, h, b, kindOther, 100, 100)

	o.Catalog = budgetCatalog(kindAll, 64)
	h = reopen(t, h, o)
	if len(h.Cold()) != 1 || !errors.Is(h.Cold()[kindAll], ecr.ErrBudget) {
		t.Fatalf("Cold after Open: %v; want aaa alone, with an error that matches ErrBudget", h.Cold())
	}
	if sa, so := h.Engine().State(kindAll), h.Engine().State(kindOther); sa != ecr.Cold || so != ecr.Warm {
		t.Errorf("after Open: State(aaa) %v, State(ccc) %v; want Cold and Warm", sa, so)
	}
	if v, err := h.Engine().Get(all[0], cidOne, nil); !errors.Is(err, ecr.ErrCold) {
		t.Errorf("Get of an aaa entity: %x, %v; want ErrCold", v, err)
	}
	for _, i := range []int{0, 6} { // query 0 runs on every All kind; query 6 names aaa
		a, q := ecr.Answer{}, o.Catalog.Queries[i].QID
		if err := h.Engine().Query(q, nil, &a); !errors.Is(err, ecr.ErrCold) || len(a.IDs) != 0 {
			t.Errorf("query %d over the cold aaa: %d eids, %v; want ErrCold and no eid", q, len(a.IDs), err)
		}
	}
	_, tw := twins(t, o.Path, o.Catalog)
	if a := (ecr.Answer{}); h.Engine().Query(7, nil, &a) != nil || !slices.Equal(a.IDs, tw[7]) || len(tw[7]) == 0 {
		t.Errorf("query 7 over ccc: %d eids; want its twin's %d", len(a.IDs), len(tw[7]))
	}
	if held, _ := stored(t, h.Store(), kindAll, all[:1]); !bytes.Equal(held[all[0]][cidOne], value(cidOne, 0)) {
		t.Errorf("Store.Rows of an aaa entity: %x; want %x", held[all[0]][cidOne], value(cidOne, 0))
	}
	b, err = h.Register(0, "set")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	b.Set(ecr.Of(all[0]), cidOne, value(cidOne, 9_000))
	b.Set(ecr.Of(other[0]), cidOne, value(cidOne, 9_001))
	flushOK(t, h)
	if v, err := h.Engine().Get(other[0], cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, 9_001)) {
		t.Errorf("Get of the ccc entity after the flush: %x, %v; want %x", v, err, value(cidOne, 9_001))
	}
	if v, err := h.Engine().Get(all[0], cidOne, nil); !errors.Is(err, ecr.ErrCold) {
		t.Errorf("Get of the aaa entity after the flush: %x, %v; want ErrCold", v, err)
	}

	// With both All kinds over their Budget, no kind is hydrated, and Open brings the engine to the store's seq
	// through Start, so the next flush applies.
	o.Catalog = budgetCatalog(kindAll, 64)
	o.Catalog.Kinds[2].Budget = 64
	h = reopen(t, h, o)
	seq, _ := twins(t, o.Path, o.Catalog)
	if len(h.Cold()) != 2 || h.Engine().At() != seq || h.Engine().State(kindOther) != ecr.Cold {
		t.Fatalf("both kinds over their Budget: Cold %v, At %d, State(ccc) %v; want both, the store's seq %d and Cold",
			h.Cold(), h.Engine().At(), h.Engine().State(kindOther), seq)
	}
	b, err = h.Register(0, "set")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	b.Set(ecr.Of(other[0]), cidOne, value(cidOne, 9_002))
	if res := flushOK(t, h); h.Engine().At() != res.Seq || res.Seq != seq+1 {
		t.Errorf("a flush over both cold kinds: seq %d, At %d; want %d and the engine at it", res.Seq, h.Engine().At(),
			seq+1)
	}

	o.Catalog = budgetCatalog(kindAll, 0)
	h = reopen(t, h, o)
	if h.Cold() != nil || h.Engine().State(kindAll) != ecr.Warm {
		t.Fatalf("Open with no limit: Cold %v, State(aaa) %v; want nil and Warm", h.Cold(), h.Engine().State(kindAll))
	}
	sameAsStore(t, h, kindAll, all)
	if v, err := h.Engine().Get(all[0], cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, 9_000)) {
		t.Errorf("Get of the aaa entity flushed while it was Cold: %x, %v; want %x", v, err, value(cidOne, 9_000))
	}
}

// TestStaleHost holds the second bad input of story 42 (row AD-05): a panic in a hydration of Open, injected in the
// source of Jacquard's Hydrate of aaa, makes the engine Stale, and every read answers ErrStale: when Open closes the
// engine, every kind is Stale and every Get and query answers ErrStale. Open returns no Host and an error that matches
// ErrStale and begins with "ecr: open: ", after it closed the engine once. The violating half: a new Open of the same
// store builds a new engine, hydrates it, and serves both All kinds as the store holds them.
func TestStaleHost(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	all := fill(t, h, b, kindAll, 300, 300)
	other := fill(t, h, b, kindOther, 50, 50)
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	var p *probe
	o.Create = false
	checked := false
	o.Engine = func(c *ecr.Catalog) (ecr.Engine, error) {
		e, err := probeEngine(2, &p)(c)
		p.onClose = func(e ecr.Engine) {
			checked = true
			allStale(t, e, cat, all[0], all[1], other[0])
		}
		return e, err
	}
	so := withStore(t, o)
	h, err = ecr.Open(bg, so)
	if h != nil || !errors.Is(err, ecr.ErrStale) || !strings.HasPrefix(fmt.Sprint(err), "ecr: open: ") {
		if h != nil {
			h.Close()
		}
		t.Fatalf("Open with a panic in the hydration of aaa: a Host %v, %v; want no Host and an error that matches "+
			"ErrStale and begins with \"ecr: open: \"", h != nil, err)
	}
	if !checked || p.closes != 1 || p.calls[kindAll] != 1 {
		t.Errorf("the engine of the failed Open: checked at Close %v, %d closes, %d Hydrate calls of aaa; want true, "+
			"1 and 1", checked, p.closes, p.calls[kindAll])
	}

	release(t, so)
	o.Engine = nil
	h = mustOpen(t, o)
	if h.Cold() != nil {
		t.Errorf("a new Open after the failed one: Cold %v; want nil", h.Cold())
	}
	sameAsStore(t, h, kindAll, all)
	sameAsStore(t, h, kindOther, other)
}

// TestL13Host holds row L13 on Jacquard through Open (row L13-jacquard). Good case: Open hydrates 100,000 entities of
// the All kind aaa, read from one read transaction, and the engine equals the store at the hydration seq: every
// component of every entity reads as the store holds it, and the kind counts 100,000 entities. Violating case: a panic
// injected in the hydration, at the 50,000th row of aaa, makes the engine Stale, and every read answers ErrStale; the
// rebuilt engine, of a new Open, equals the store.
func TestL13Host(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ids := fill(t, h, b, kindAll, 100_000, 10_000)

	h = reopen(t, h, o)
	if n := sameAsStore(t, h, kindAll, ids); n != 300_000 || entities(h, kindAll) != 100_000 {
		t.Fatalf("after Open: %d reads, %d entities of aaa; want 300000 and 100000", n, entities(h, kindAll))
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	var p *probe
	stale := false
	o.Create = false
	o.Engine = func(c *ecr.Catalog) (ecr.Engine, error) {
		e, err := probeEngine(50_000, &p)(c)
		p.onClose = func(e ecr.Engine) {
			stale = e.State(kindAll) == ecr.Stale
			allStale(t, e, cat, ids[0], ids[len(ids)-1])
		}
		return e, err
	}
	so := withStore(t, o)
	if _, err := ecr.Open(bg, so); !errors.Is(err, ecr.ErrStale) || !stale {
		t.Fatalf("Open with a panic at row 50,000 of aaa: %v, the engine Stale %v; want ErrStale and Stale", err, stale)
	}
	release(t, so)
	o.Engine = nil
	h = mustOpen(t, o)
	if n := sameAsStore(t, h, kindAll, ids); n != 300_000 {
		t.Fatalf("the rebuilt engine: %d reads; want 300000", n)
	}
}

// TestL14Host holds row L14 on Jacquard through Open (row L14-jacquard). Good case: while ccc is Cold, its Budget
// below its rows, each query that runs on ccc answers ErrCold, never an empty answer, and a Get of a ccc entity
// answers ErrCold; the caller then reads the store: the SQL twin of the query, and Store.Rows of the entity. Once ccc
// is Warm, after an Open with no limit, the engine answers the same: each query its twin read while ccc was Cold, and
// the entity its stored value. A stale engine, after a panic in the hydration, answers ErrStale to every read, and the
// rebuilt engine answers the twins again.
func TestL14Host(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	fill(t, h, b, kindAll, 500, 500)
	other := fill(t, h, b, kindOther, 100, 100)

	o.Catalog = budgetCatalog(kindOther, 64)
	h = reopen(t, h, o)
	if h.Engine().State(kindOther) != ecr.Cold || !errors.Is(h.Cold()[kindOther], ecr.ErrBudget) {
		t.Fatalf("after Open: State(ccc) %v, Cold %v; want Cold, with ErrBudget", h.Engine().State(kindOther), h.Cold())
	}
	_, cold := twins(t, o.Path, o.Catalog)
	for _, i := range []int{0, 1, 2, 3, 4, 5, 7} { // every query that runs on ccc
		a, q := ecr.Answer{}, o.Catalog.Queries[i].QID
		if err := h.Engine().Query(q, nil, &a); !errors.Is(err, ecr.ErrCold) || len(a.IDs) != 0 || a.Count != 0 {
			t.Errorf("query %d over the cold ccc: %d eids, Count %d, %v; want ErrCold and no eid", q, len(a.IDs),
				a.Count, err)
		}
		if len(cold[i]) == 0 {
			t.Errorf("query %d: the store's twin answers no eid", q)
		}
	}
	if v, err := h.Engine().Get(other[0], cidOne, nil); !errors.Is(err, ecr.ErrCold) {
		t.Errorf("Get of a ccc entity while ccc is Cold: %x, %v; want ErrCold", v, err)
	}
	held, _ := stored(t, h.Store(), kindOther, other[0:1])

	o.Catalog = budgetCatalog(kindOther, 0)
	h = reopen(t, h, o)
	queriesEqualTwins(t, h, o.Path, o.Catalog)
	for _, i := range []int{0, 1, 2, 3, 4, 5, 7} {
		a, q := ecr.Answer{}, o.Catalog.Queries[i].QID
		if err := h.Engine().Query(q, nil, &a); err != nil || !slices.Equal(a.IDs, cold[i]) {
			t.Errorf("query %d once ccc is Warm: %d eids, %v; want the %d eids the store answered while it was Cold",
				q, len(a.IDs), err, len(cold[i]))
		}
	}
	if v, err := h.Engine().Get(other[0], cidOne, nil); err != nil || !bytes.Equal(v, held[other[0]][cidOne]) {
		t.Errorf("Get of the ccc entity once ccc is Warm: %x, %v; want the stored %x", v, err, held[other[0]][cidOne])
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	var p *probe
	o.Create = false
	o.Engine = func(c *ecr.Catalog) (ecr.Engine, error) {
		e, err := probeEngine(2, &p)(c)
		p.onClose = func(e ecr.Engine) { allStale(t, e, o.Catalog, other[0]) }
		return e, err
	}
	so := withStore(t, o)
	if _, err := ecr.Open(bg, so); !errors.Is(err, ecr.ErrStale) {
		t.Fatalf("Open with a panic in the hydration: %v; want ErrStale", err)
	}
	release(t, so)
	o.Engine = nil
	h = mustOpen(t, o)
	queriesEqualTwins(t, h, o.Path, o.Catalog)
}

// l11Model is the test's record of the entities that TestL11Host committed: the components each live entity holds,
// and the eids of every entity it spawned, live or destroyed, by kind.
type l11Model struct {
	live map[ecr.ID]map[ecr.CID]bool
	ids  map[ecr.Kind][]ecr.ID
}

// TestL11Host holds row L11 on Jacquard through Open (row L11-jacquard). Good case: 10,000 random ops on the All
// kinds aaa and ccc, flushed through a Host in transactions of up to 50 ops, among them spawns with no set, tag-only
// spawns, unsets of an entity's last component, and the destroy of a table's last and only row. After each flush,
// every entity the flush touched reads as the store holds it; at the end every entity does, each kind counts the
// store's live entities, those with no component value included, and each query equals its twin, so the kind-scoped
// queries 6 and 7 answer the eids of their own kind only. An entity whose last component was unset is alive: a Get of
// that component answers ErrAbsent and a later Set commits and reads back. Violating case: a spawn of an eid whose
// kind the catalog does not declare is refused with ErrKind by the flush and by the engine's Apply, and the engine
// and the store do not move.
func TestL11Host(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "l11")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	m := l11Model{live: map[ecr.ID]map[ecr.CID]bool{}, ids: map[ecr.Kind][]ecr.ID{}}
	n := 0 // the number of the next value

	// The scripted cases: x keeps component 1 only, then loses it; y is the only tag-only entity of ccc, alone in its
	// table, and is destroyed; z is spawned with no set.
	x, y, z := b.Spawn(kindAll), b.Spawn(kindOther), b.Spawn(kindAll)
	b.Set(x, cidOne, value(cidOne, 1))
	b.Set(y, cidMark, nil)
	res := flushOK(t, h)
	var xid, yid, zid ecr.ID
	for _, c := range []struct {
		r  ecr.Ref
		id *ecr.ID
		k  ecr.Kind
		cs []ecr.CID
	}{{x, &xid, kindAll, []ecr.CID{cidOne}}, {y, &yid, kindOther, []ecr.CID{cidMark}}, {z, &zid, kindAll, nil}} {
		if *c.id, err = res.Spawned(c.r); err != nil {
			t.Fatalf("Spawned: %v", err)
		}
		m.live[*c.id] = map[ecr.CID]bool{}
		for _, cid := range c.cs {
			m.live[*c.id][cid] = true
		}
		m.ids[c.k] = append(m.ids[c.k], *c.id)
	}
	b.Unset(ecr.Of(xid), cidOne)
	b.Destroy(ecr.Of(yid))
	flushOK(t, h)
	delete(m.live[xid], cidOne)
	delete(m.live, yid)
	if v, err := h.Engine().Get(xid, cidOne, nil); !errors.Is(err, ecr.ErrAbsent) || entities(h, kindAll) != 2 {
		t.Fatalf("x after the unset of its last component: Get %x, %v, %d entities of aaa; want ErrAbsent and 2", v,
			err, entities(h, kindAll))
	}
	if v, err := h.Engine().Get(yid, cidMark, nil); !errors.Is(err, ecr.ErrAbsent) || entities(h, kindOther) != 0 {
		t.Fatalf("y after its destroy: Get %x, %v, %d entities of ccc; want ErrAbsent and 0", v, err,
			entities(h, kindOther))
	}
	b.Set(ecr.Of(xid), cidOne, value(cidOne, 2))
	b.Set(ecr.Of(zid), cidTwo, value(cidTwo, 3))
	flushOK(t, h)
	m.live[xid][cidOne], m.live[zid][cidTwo] = true, true
	if v, err := h.Engine().Get(xid, cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, 2)) {
		t.Fatalf("x after a later Set: %x, %v; want %x", v, err, value(cidOne, 2))
	}
	sameAsStore(t, h, kindAll, m.ids[kindAll])
	sameAsStore(t, h, kindOther, m.ids[kindOther])

	rng := rand.New(rand.NewPCG(11, 42))
	kinds := []ecr.Kind{kindAll, kindOther}
	cids := []ecr.CID{cidOne, cidTwo, cidMark}
	set := func(r ecr.Ref, c ecr.CID) {
		n++
		if c == cidMark {
			b.Set(r, c, nil)
		} else {
			b.Set(r, c, value(c, n))
		}
	}
	for ops := 0; ops < 10_000; {
		touched := map[ecr.ID]bool{}
		type spawned struct {
			r  ecr.Ref
			k  ecr.Kind
			cs []ecr.CID
		}
		var spawns []spawned
		var live []ecr.ID
		for id := range m.live {
			live = append(live, id)
		}
		slices.SortFunc(live, ecr.ID.Compare)
		for flushOps := 0; flushOps < 50 && ops < 10_000; {
			if len(live) == 0 || rng.IntN(4) == 0 {
				s := spawned{k: kinds[rng.IntN(2)]}
				s.r = b.Spawn(s.k)
				switch rng.IntN(4) {
				case 0: // no set
				case 1: // the tag alone
					s.cs = []ecr.CID{cidMark}
				default:
					for _, c := range cids {
						if rng.IntN(2) == 0 {
							s.cs = append(s.cs, c)
						}
					}
				}
				for _, c := range s.cs {
					set(s.r, c)
				}
				spawns = append(spawns, s)
				flushOps += 1 + len(s.cs)
				ops += 1 + len(s.cs)
				continue
			}
			i := rng.IntN(len(live))
			id := live[i]
			live = slices.Delete(live, i, i+1) // one op per entity and flush
			touched[id] = true
			held := m.live[id]
			switch r := rng.IntN(10); {
			case r == 0:
				b.Destroy(ecr.Of(id))
				delete(m.live, id)
			case r < 4 && len(held) > 0: // unset a component it holds, its last one included
				var hs []ecr.CID
				for _, c := range cids {
					if held[c] {
						hs = append(hs, c)
					}
				}
				c := hs[rng.IntN(len(hs))]
				b.Unset(ecr.Of(id), c)
				delete(held, c)
			default:
				c := cids[rng.IntN(3)]
				set(ecr.Of(id), c)
				held[c] = true
			}
			flushOps++
			ops++
		}
		res := flushOK(t, h)
		for _, s := range spawns {
			id, err := res.Spawned(s.r)
			if err != nil {
				t.Fatalf("Spawned: %v", err)
			}
			m.live[id] = map[ecr.CID]bool{}
			for _, c := range s.cs {
				m.live[id][c] = true
			}
			m.ids[s.k] = append(m.ids[s.k], id)
			touched[id] = true
		}
		for _, k := range kinds {
			var ids []ecr.ID
			for id := range touched {
				if ecr.KindOf(id) == k {
					ids = append(ids, id)
				}
			}
			sameAsStore(t, h, k, ids)
		}
	}
	for _, k := range kinds {
		sameAsStore(t, h, k, m.ids[k])
		var want int64
		for id := range m.live {
			if ecr.KindOf(id) == k {
				want++
			}
		}
		if got, st := entities(h, k), liveCount(t, o.Path, k); got != want || st != want {
			t.Errorf("%v: the engine counts %d entities, the store %d live; the test committed %d", k, got, st, want)
		}
	}
	queriesEqualTwins(t, h, o.Path, cat)
	for i, k := range map[int]ecr.Kind{6: kindAll, 7: kindOther} {
		a, q := ecr.Answer{}, cat.Queries[i].QID
		if err := h.Engine().Query(q, nil, &a); err != nil {
			t.Fatalf("query %d: %v", q, err)
		}
		for _, id := range a.IDs {
			if ecr.KindOf(id) != k {
				t.Fatalf("query %d, scoped to %v, answers %v of kind %v", q, k, id, ecr.KindOf(id))
			}
		}
	}

	// The violating case.
	undeclared := ecr.Kind{System: sysTst, Kind: ecr.MustCode("ddd")}
	at := h.Engine().At()
	r := b.Spawn(undeclared)
	b.Set(r, cidOne, value(cidOne, 0))
	if res, err := h.Flush(bg); !errors.Is(err, ecr.ErrKind) || res.Seq != 0 {
		t.Errorf("Flush of a spawn of kind ddd: seq %d, %v; want seq 0 and ErrKind", res.Seq, err)
	}
	ddd, err := ecr.FromParts(sysTst, undeclared.Kind, startMs, 9, 1)
	if err != nil {
		t.Fatalf("FromParts: %v", err)
	}
	spawn := []ecr.Deed{{ID: ddd, Ops: []ecr.Op{{Code: ecr.OpSpawn, Entity: ddd}}}}
	if err := ecr.EngineOf(h).Apply(at+1, spawn); !errors.Is(err, ecr.ErrKind) || errors.Is(err, ecr.ErrStale) {
		t.Errorf("Apply of a spawn of kind ddd: %v; want ErrKind, not ErrStale", err)
	}
	if seq, _ := twins(t, o.Path, cat); h.Engine().At() != at || seq != at || h.Engine().State(kindAll) != ecr.Warm {
		t.Errorf("after the refusals: At %d, the store's seq %d, State(aaa) %v; want %d, %d and Warm",
			h.Engine().At(), seq, h.Engine().State(kindAll), at, at)
	}
}

// The fixture of TestPeakHost, gate G6's (story 19's BenchmarkG6HydratePeak, Jacquard's TestG6Peak): peakN entities of
// one All kind, each with peakComps components of 8 bytes, CIDs 1 to peakComps, committed in flushes of peakPer spawns.
const (
	peakN     = 100_000
	peakComps = 8
	peakPer   = 10_000
)

// TestPeakHost holds the peak heap of criterion A1 of story 42 (row AD-06): Open of a store of peakN entities of one
// All kind, each with peakComps pointer-free components of 8 bytes, grows the heap objects of runtime/metrics, with
// the collector off, by at most 2 times their growth after a collection, as gate G6 bounds the hydration of an engine
// (TestG6Peak). The growth counts the engine, the store and the hydration of the kind, which Open reads from one read
// transaction: every byte that Open allocates, since no collection frees one, against the bytes that the Host keeps.
// The kind is Warm with peakN entities. It logs the ratio as "AD-06". A gate row: it runs only when ECDRT_GATES is 1.
func TestPeakHost(t *testing.T) {
	if os.Getenv("ECDRT_GATES") != "1" {
		t.Skip("a gate row: set ECDRT_GATES=1 to measure the peak of Open")
	}
	comps := make([]ecr.ComponentDef, peakComps)
	for c := range peakComps {
		comps[c] = ecr.ComponentDef{CID: ecr.CID(c + 1), Name: "c" + strconv.Itoa(c+1), Form: ecr.Component, Size: 8}
	}
	cat := &ecr.Catalog{Components: comps, Kinds: []ecr.KindDef{{Kind: kindAll, Residency: ecr.All}}}
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	for n := 0; n < peakN; {
		for range peakPer {
			r := b.Spawn(kindAll)
			for c := range peakComps {
				b.Set(r, ecr.CID(c+1), binary.LittleEndian.AppendUint64(nil, uint64(n)<<8|uint64(c)))
			}
			n++
		}
		flushOK(t, h)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	o.Create = false
	so := withStore(t, o) // opened before the heap is measured: the measure is that of Open's hydration

	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	heap := func() int64 {
		metrics.Read(sample)
		if sample[0].Value.Kind() != metrics.KindUint64 {
			t.Fatalf("runtime/metrics reports no %s", sample[0].Name)
		}
		return int64(sample[0].Value.Uint64())
	}
	runtime.GC()
	before := heap()
	gc := debug.SetGCPercent(-1)
	h, err = ecr.Open(bg, so)
	top := heap()
	debug.SetGCPercent(gc)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	runtime.GC()
	after := heap()
	runtime.KeepAlive(h)
	if h.Engine().State(kindAll) != ecr.Warm || entities(h, kindAll) != peakN || h.Cold() != nil {
		t.Fatalf("after Open: State %v, %d entities, Cold %v; want Warm, %d and nil", h.Engine().State(kindAll),
			entities(h, kindAll), h.Cold(), peakN)
	}
	peak, final := top-before, after-before
	if final <= 0 {
		t.Fatalf("the heap objects grow by %d bytes after a collection, want above 0", final)
	}
	t.Logf("AD-06: the heap objects grow by %d bytes at the end of Open and by %d after a collection", peak, final)
	t.Logf("AD-06 %.6f", float64(peak)/float64(final))
	if peak > 2*final {
		t.Errorf("AD-06: Open of %d entities grows the heap objects by %d bytes, want at most 2 times the %d bytes "+
			"that remain after a collection", peakN, peak, final)
	}
}

// TestEmptyHost holds row R31-07 on the host (S4, decision 21 amended): an All kind holding an entity alive with no
// component value hydrates Warm, the entity resident with none. A store holds entities of aaa and ccc and x of aaa,
// spawned with no set. After Open, Cold is nil and both kinds are Warm, the engine counts x among the entities of
// aaa, a Get of x answers ErrAbsent for every component, and both kinds answer from the engine as the store holds
// them. A Set on x then applies to the engine, which stays Warm, and a Get of x answers the value. The violating
// case: with aaa over its Budget, Open still leaves aaa Cold, in Cold with an error that matches ErrBudget.
func TestEmptyHost(t *testing.T) {
	cat := hostCatalog()
	o := hostOptions(t, cat)
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	all := fill(t, h, b, kindAll, 70, 70)
	other := fill(t, h, b, kindOther, 70, 70)
	r := b.Spawn(kindAll)
	res := flushOK(t, h)
	x, err := res.Spawned(r)
	if err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	withX := append(slices.Clone(all), x)

	h = reopen(t, h, o)
	if h.Cold() != nil {
		t.Errorf("Cold after Open: %v; want nil, every All kind Warm", h.Cold())
	}
	if sa, so := h.Engine().State(kindAll), h.Engine().State(kindOther); sa != ecr.Warm || so != ecr.Warm {
		t.Errorf("after Open: State(aaa) %v, State(ccc) %v; want Warm and Warm", sa, so)
	}
	if n := entities(h, kindAll); n != int64(len(withX)) {
		t.Errorf("after Open: the engine counts %d entities of aaa; want %d, x included", n, len(withX))
	}
	sameAsStore(t, h, kindAll, withX)
	sameAsStore(t, h, kindOther, other)

	b, err = h.Register(0, "set")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	b.Set(ecr.Of(x), cidOne, value(cidOne, 1_000))
	flushOK(t, h)
	if st := h.Engine().State(kindAll); st != ecr.Warm {
		t.Fatalf("after a Set on x: State(aaa) %v; want Warm, not Stale", st)
	}
	if v, err := h.Engine().Get(x, cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, 1_000)) {
		t.Errorf("Get of x after the Set: %x, %v; want %x", v, err, value(cidOne, 1_000))
	}
	sameAsStore(t, h, kindAll, withX)

	// The violating case: over its Budget, aaa stays Cold, with an error that matches ErrBudget.
	o.Catalog = budgetCatalog(kindAll, 64)
	h = reopen(t, h, o)
	if len(h.Cold()) != 1 || !errors.Is(h.Cold()[kindAll], ecr.ErrBudget) || h.Engine().State(kindAll) != ecr.Cold {
		t.Errorf("Open with aaa over its Budget: Cold %v, State(aaa) %v; want aaa alone, with ErrBudget, and Cold",
			h.Cold(), h.Engine().State(kindAll))
	}
}
