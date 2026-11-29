package storetest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The suite names entities of system tst: kinds aaa and ccc, All kinds in its catalog, and bbb, a Touched kind.
// The deeds are of kind ded, which, as in the tests of package sqlite, is registered nowhere.
var (
	sysTst    = eid.MustCode("tst")
	kindAll   = ecd.Kind{System: sysTst, Kind: eid.MustCode("aaa")}
	kindOther = ecd.Kind{System: sysTst, Kind: eid.MustCode("ccc")}
	kindTouch = ecd.Kind{System: sysTst, Kind: eid.MustCode("bbb")}
	deedKind  = eid.MustCode("ded")
)

// The components of the suite: 1 and 2 hold 8 bytes, 3 is a tag and 9 a body of a cap of 1 MiB.
const (
	cidOne  ecd.CID = 1
	cidTwo  ecd.CID = 2
	cidMark ecd.CID = 3
	cidText ecd.CID = 9
)

// cids are the components of the suite, in CID order.
var cids = []ecd.CID{cidOne, cidTwo, cidMark, cidText}

// startMs is the time of the first eid that a minter mints.
const startMs = 1795271400000

// knownMs is a commit time that a row passes to CommitAt, a day before startMs, so no store stamps it as now.
const knownMs = startMs - 86_400_000

// bg is the context of the suite's calls that no row cancels.
var bg = context.Background()

// catalog is the catalog of the suite: kinds aaa (All), bbb (Touched) and ccc (All), components 1 and 2, the tag 3
// and the body 9. It declares no query.
func catalog() *ecd.Catalog {
	return &ecd.Catalog{
		Components: []ecd.ComponentDef{
			{CID: cidOne, Name: "one", Form: ecd.Component, Size: 8},
			{CID: cidTwo, Name: "two", Form: ecd.Component, Size: 8},
			{CID: cidMark, Name: "mark", Form: ecd.Tag},
			{CID: cidText, Name: "text", Form: ecd.Body, Size: 1 << 20},
		},
		Kinds: []ecd.KindDef{
			{Kind: kindAll, Residency: ecd.All},
			{Kind: kindTouch, Residency: ecd.Touched, Budget: 1 << 20},
			{Kind: kindOther, Residency: ecd.All},
		},
	}
}

// newModel returns a new reference model engine over cat, with no kind hydrated, closed at the end of the test.
func newModel(t *testing.T, cat *ecd.Catalog) ecd.Engine {
	t.Helper()
	en, err := model.New(cat)
	if err != nil {
		t.Fatalf("model.New: %v", err)
	}
	t.Cleanup(func() { en.Close() })
	return en
}

// minter mints the eids of a history, as the countMinter of package sqlite's tests does: system tst, writer 1, a
// time that starts at startMs and advances by 1 ms every 1,000 mints, and a count from 0 to 999 within each
// millisecond. Its eids rise in the order it mints them.
type minter struct{ calls int }

// mint returns the next eid of kind, which must be valid.
func (m *minter) mint(t *testing.T, kind eid.Code) eid.ID {
	t.Helper()
	ms := uint64(startMs) + uint64(m.calls/1000)
	n := uint32(m.calls % 1000)
	m.calls++
	id, err := eid.FromParts(sysTst, kind, ms, 1, n)
	if err != nil {
		t.Fatalf("eid.FromParts: %v", err)
	}
	return id
}

// deeds returns one deed per list of ops, each with a new eid and its index as Ord.
func (m *minter) deeds(t *testing.T, lists ...[]ecd.Op) []ecd.Deed {
	t.Helper()
	ds := make([]ecd.Deed, len(lists))
	for i, l := range lists {
		ds[i] = ecd.Deed{ID: m.mint(t, deedKind), Ord: uint32(i), Ops: l}
	}
	return ds
}

func spawnOp(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpSpawn, Entity: e} }

func setOp(e eid.ID, c ecd.CID, v []byte) ecd.Op {
	return ecd.Op{Code: ecd.OpSet, Entity: e, CID: c, Value: v}
}

func unsetOp(e eid.ID, c ecd.CID) ecd.Op { return ecd.Op{Code: ecd.OpUnset, Entity: e, CID: c} }

func destroyOp(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpDestroy, Entity: e} }

// ops returns its arguments: the ops of one deed.
func ops(o ...ecd.Op) []ecd.Op { return o }

// outcomes returns its arguments: the outcomes a Commit is to answer.
func outcomes(o ...ecd.Outcome) []ecd.Outcome { return o }

// val is an 8-byte value of component 1 or 2: a and b as big-endian 16-bit integers, then 5a a5 5a a5.
func val(a, b int) []byte {
	v := make([]byte, 0, 8)
	v = binary.BigEndian.AppendUint16(v, uint16(a))
	v = binary.BigEndian.AppendUint16(v, uint16(b))
	return append(v, 0x5a, 0xa5, 0x5a, 0xa5)
}

// text is a body value of n bytes that runs through the byte values from b.
func text(b byte, n int) []byte {
	v := make([]byte, n)
	for i := range v {
		v[i] = b + byte(i)
	}
	return v
}

// commitCheck commits deeds through s and answers an error unless Commit returns no error, the outcomes want and the
// seq seq. It is commitWant for a view's callback, which returns the error rather than end the test.
func commitCheck(s store.Store, what string, deeds []ecd.Deed, want []ecd.Outcome, seq uint64) error {
	out := make([]ecd.Outcome, len(deeds))
	got, err := s.Commit(bg, deeds, out)
	if err != nil {
		return fmt.Errorf("%s: Commit: %w", what, err)
	}
	if got != seq || !slices.Equal(out, want) {
		return fmt.Errorf("%s: seq %d, outcomes %v; want seq %d, outcomes %v", what, got, out, seq, want)
	}
	return nil
}

// commitWant commits deeds through s and fails the test unless Commit returns no error, the outcomes want and the seq
// seq.
func commitWant(t *testing.T, s store.Store, what string, deeds []ecd.Deed, want []ecd.Outcome, seq uint64) {
	t.Helper()
	if err := commitCheck(s, what, deeds, want, seq); err != nil {
		t.Fatal(err)
	}
}

// copyDeed copies d, its ops and their values. A nil value stays nil and an empty one stays empty.
func copyDeed(d ecd.Deed) ecd.Deed {
	o := make([]ecd.Op, len(d.Ops))
	for i, op := range d.Ops {
		if op.Value != nil {
			op.Value = append([]byte{}, op.Value...)
		}
		o[i] = op
	}
	d.Ops = o
	return d
}

// copyDeeds copies every deed of ds with copyDeed.
func copyDeeds(ds []ecd.Deed) []ecd.Deed {
	cp := make([]ecd.Deed, len(ds))
	for i, d := range ds {
		cp[i] = copyDeed(d)
	}
	return cp
}

// encodeDeed is the canonical encoding of a deed: its eid, its Ord (4 bytes, big-endian), its trace id (16 bytes) and
// span id (8 bytes), zero bytes for the zero values, then its body as ecd.AppendOps writes it. A nil value and an
// empty one encode alike.
func encodeDeed(d ecd.Deed) []byte {
	b := append([]byte(nil), d.ID[:]...)
	b = binary.BigEndian.AppendUint32(b, d.Ord)
	b = append(b, d.TraceID.Bytes()...)
	b = append(b, d.SpanID.Bytes()...)
	return ecd.AppendOps(b, d.Ops)
}

// logged is one deed that Log yielded, with its seq and its commit time.
type logged struct {
	seq  uint64
	ms   int64
	deed ecd.Deed
}

// readLog returns copies of the deeds that a view of v yields from Log(after), in the order it yields them.
func readLog(t *testing.T, v store.Viewer, after uint64) []logged {
	t.Helper()
	var l []logged
	err := v.View(bg, func(w *ecd.View) error {
		return w.Log(after, func(seq uint64, ms int64, d ecd.Deed) error {
			l = append(l, logged{seq: seq, ms: ms, deed: copyDeed(d)})
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Log(%d): %v", after, err)
	}
	return l
}

// sameLog fails the test unless got is in seq order and then Ord order, and holds the deeds of want in the same order,
// each with its seq and its bytes. It compares no commit time.
func sameLog(t *testing.T, what string, got, want []logged) {
	t.Helper()
	for i := 1; i < len(got); i++ {
		a, b := got[i-1], got[i]
		if cmp.Or(cmp.Compare(a.seq, b.seq), cmp.Compare(a.deed.Ord, b.deed.Ord)) >= 0 {
			t.Fatalf("%s: deed %d (seq %d, Ord %d) follows seq %d, Ord %d", what, i, b.seq, b.deed.Ord, a.seq, a.deed.Ord)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%s: %d deeds; want %d", what, len(got), len(want))
	}
	for i := range got {
		g, w := encodeDeed(got[i].deed), encodeDeed(want[i].deed)
		if got[i].seq != want[i].seq || !bytes.Equal(g, w) {
			t.Fatalf("%s: deed %d: seq %d, %x; want seq %d, %x", what, i, got[i].seq, g, want[i].seq, w)
		}
	}
}

// times answers "" when every deed of l has a commit time of 0 or more and every deed of one seq the same time, and
// otherwise the first deed that breaks it.
func times(l []logged) string {
	for i, e := range l {
		if e.ms < 0 {
			return fmt.Sprintf("deed %d of seq %d has the commit time %d, below 0", i, e.seq, e.ms)
		}
		if i > 0 && l[i-1].seq == e.seq && l[i-1].ms != e.ms {
			return fmt.Sprintf("deed %d of seq %d has the commit time %d, and the deed before it of the same seq %d", i,
				e.seq, e.ms, l[i-1].ms)
		}
	}
	return ""
}

// firstMs returns the commit time of the first deed of l, or -1 when l is empty.
func firstMs(l []logged) int64 {
	if len(l) == 0 {
		return -1
	}
	return l[0].ms
}

// sameTimes answers "" when got and want hold as many deeds and each deed of got has the commit time of the deed of
// want at its index, and otherwise the first that differs.
func sameTimes(got, want []logged) string {
	if len(got) != len(want) {
		return fmt.Sprintf("%d deeds against %d", len(got), len(want))
	}
	for i := range got {
		if got[i].ms != want[i].ms {
			return fmt.Sprintf("deed %d of seq %d has the commit time %d against %d", i, got[i].seq, got[i].ms,
				want[i].ms)
		}
	}
	return ""
}

// storedRow is one row that a RowSource yielded: an entity, a component and a copy of its value.
type storedRow struct {
	id    eid.ID
	cid   ecd.CID
	value []byte
}

func (r storedRow) String() string { return fmt.Sprintf("%v/%d/%x", r.id, r.cid, r.value) }

// collect returns copies of the rows src yields, in the order it yields them.
func collect(src ecd.RowSource) ([]storedRow, error) {
	var got []storedRow
	var r ecd.Row
	for {
		ok, err := src.Next(&r)
		if err != nil || !ok {
			return got, err
		}
		got = append(got, storedRow{id: r.Entity, cid: r.CID, value: bytes.Clone(r.Value)})
	}
}

// sameRows reports whether a and b hold the same rows in the same order. A nil value and an empty one are alike.
func sameRows(a, b []storedRow) bool {
	return slices.EqualFunc(a, b, func(x, y storedRow) bool {
		return x.id == y.id && x.cid == y.cid && bytes.Equal(x.value, y.value)
	})
}

// rowsIn reads Rows of ids of kind k through the view w.
func rowsIn(w *ecd.View, k ecd.Kind, ids []eid.ID) ([]storedRow, error) {
	var rows []storedRow
	err := w.Rows(k, ids, func(src ecd.RowSource) error {
		var err error
		rows, err = collect(src)
		return err
	})
	return rows, err
}

// scanIn reads a Scan of component c of kind k from its first eid through the view w.
func scanIn(w *ecd.View, k ecd.Kind, c ecd.CID) ([]storedRow, error) {
	var rows []storedRow
	err := w.Scan(k, c, eid.ID{}, func(src ecd.RowSource) error {
		var err error
		rows, err = collect(src)
		return err
	})
	return rows, err
}

// rowsOf reads Rows of ids of kind k in a view of v, which must succeed.
func rowsOf(t *testing.T, v store.Viewer, k ecd.Kind, ids ...eid.ID) []storedRow {
	t.Helper()
	var rows []storedRow
	err := v.View(bg, func(w *ecd.View) error {
		var err error
		rows, err = rowsIn(w, k, ids)
		return err
	})
	if err != nil {
		t.Fatalf("Rows(%v): %v", k, err)
	}
	return rows
}

// scanOf reads a Scan of component c of kind k in a view of v, which must succeed.
func scanOf(t *testing.T, v store.Viewer, k ecd.Kind, c ecd.CID) []storedRow {
	t.Helper()
	var rows []storedRow
	err := v.View(bg, func(w *ecd.View) error {
		var err error
		rows, err = scanIn(w, k, c)
		return err
	})
	if err != nil {
		t.Fatalf("Scan(%v, %d): %v", k, c, err)
	}
	return rows
}

// bodyOf reads Body of component c of entity id onto dst in a view of v, which must succeed.
func bodyOf(t *testing.T, v store.Viewer, id eid.ID, c ecd.CID, dst []byte) ([]byte, bool) {
	t.Helper()
	var b []byte
	var ok bool
	err := v.View(bg, func(w *ecd.View) error {
		var err error
		b, ok, err = w.Body(id, c, dst)
		return err
	})
	if err != nil {
		t.Fatalf("Body(%v, %d): %v", id, c, err)
	}
	return b, ok
}

// seqOf returns the seq of a view of v, which must succeed.
func seqOf(t *testing.T, v store.Viewer) uint64 {
	t.Helper()
	var seq uint64
	if err := v.View(bg, func(w *ecd.View) error {
		seq = w.Seq()
		return nil
	}); err != nil {
		t.Fatalf("View: %v", err)
	}
	return seq
}

// body is what Body answered of one component of one entity.
type body struct {
	id    eid.ID
	cid   ecd.CID
	ok    bool
	value []byte
}

// picture is what one view of a store answers of a set of entities: its seq, Log(0), Rows of the entities of each
// kind, a Scan of every component of the suite in each kind, and Body of every component of each entity.
type picture struct {
	seq    uint64
	log    []logged
	rows   [][]storedRow
	scans  [][]storedRow
	bodies []body
}

// kindsOf returns the kinds of ids, each once, in the order of their first eid.
func kindsOf(ids []eid.ID) []ecd.Kind {
	var ks []ecd.Kind
	for _, id := range ids {
		if k := ecd.KindOf(id); !slices.Contains(ks, k) {
			ks = append(ks, k)
		}
	}
	return ks
}

// ofKind returns the eids of ids of kind k, in their order.
func ofKind(ids []eid.ID, k ecd.Kind) []eid.ID {
	var of []eid.ID
	for _, id := range ids {
		if ecd.KindOf(id) == k {
			of = append(of, id)
		}
	}
	return of
}

// capture takes the picture of the entities ids in one view of v, which must succeed.
func capture(t *testing.T, v store.Viewer, ids []eid.ID) picture {
	t.Helper()
	var p picture
	err := v.View(bg, func(w *ecd.View) error {
		p.seq = w.Seq()
		if err := w.Log(0, func(seq uint64, ms int64, d ecd.Deed) error {
			p.log = append(p.log, logged{seq: seq, ms: ms, deed: copyDeed(d)})
			return nil
		}); err != nil {
			return fmt.Errorf("Log(0): %w", err)
		}
		for _, k := range kindsOf(ids) {
			rows, err := rowsIn(w, k, ofKind(ids, k))
			if err != nil {
				return fmt.Errorf("Rows(%v): %w", k, err)
			}
			p.rows = append(p.rows, rows)
			for _, c := range cids {
				scan, err := scanIn(w, k, c)
				if err != nil {
					return fmt.Errorf("Scan(%v, %d): %w", k, c, err)
				}
				p.scans = append(p.scans, scan)
			}
		}
		for _, id := range ids {
			for _, c := range cids {
				b, ok, err := w.Body(id, c, nil)
				if err != nil {
					return fmt.Errorf("Body(%v, %d): %w", id, c, err)
				}
				p.bodies = append(p.bodies, body{id: id, cid: c, ok: ok, value: bytes.Clone(b)})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("a view of every entity: %v", err)
	}
	return p
}

// diff answers "" when a and b, pictures of the same entities, are alike, and otherwise their first difference. Commit
// times are not compared.
func diff(a, b picture) string {
	if a.seq != b.seq {
		return fmt.Sprintf("the view's seq: %d against %d", a.seq, b.seq)
	}
	if len(a.log) != len(b.log) {
		return fmt.Sprintf("Log(0) yields %d deeds against %d", len(a.log), len(b.log))
	}
	for i := range a.log {
		x, y := a.log[i], b.log[i]
		if x.seq != y.seq || !bytes.Equal(encodeDeed(x.deed), encodeDeed(y.deed)) {
			return fmt.Sprintf("deed %d of Log(0): seq %d, %x against seq %d, %x", i, x.seq, encodeDeed(x.deed), y.seq,
				encodeDeed(y.deed))
		}
	}
	if len(a.rows) != len(b.rows) || len(a.scans) != len(b.scans) || len(a.bodies) != len(b.bodies) {
		return "the pictures are of different entities"
	}
	for i := range a.rows {
		if !sameRows(a.rows[i], b.rows[i]) {
			return fmt.Sprintf("Rows of kind %d: %v against %v", i, a.rows[i], b.rows[i])
		}
	}
	for i := range a.scans {
		if !sameRows(a.scans[i], b.scans[i]) {
			return fmt.Sprintf("Scan %d (kind %d, component %d): %v against %v", i, i/len(cids), cids[i%len(cids)],
				a.scans[i], b.scans[i])
		}
	}
	for i := range a.bodies {
		x, y := a.bodies[i], b.bodies[i]
		if x.ok != y.ok || !bytes.Equal(x.value, y.value) {
			return fmt.Sprintf("Body(%v, %d): %x, %v against %x, %v", x.id, x.cid, x.value, x.ok, y.value, y.ok)
		}
	}
	return ""
}
