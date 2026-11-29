package store_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
	"github.com/fiberfx/ecd-runtime/go/store/storetest"
)

// The rebuild tests name entities of system tst and kind aaa, an All kind, and deeds of kind ded.
var (
	rbSys  = eid.MustCode("tst")
	rbKind = ecd.Kind{System: rbSys, Kind: eid.MustCode("aaa")}
	rbDeed = eid.MustCode("ded")
)

// The components of the rebuild tests: 1 and 2 hold 8 bytes and 3 is a tag, in every catalog; 7 holds 8 bytes and is
// declared only by the catalog of a source, so a rebuild into a store of the narrow catalog drops it or is refused.
const (
	rbOne  ecd.CID = 1
	rbTwo  ecd.CID = 2
	rbMark ecd.CID = 3
	rbOld  ecd.CID = 7
)

// rbBase is the time of the first eid that an rbMinter mints, and the base of the known commit times.
const rbBase = 1795000000000

// bg is the context of the rebuild tests.
var bg = context.Background()

// rbCatalog returns the catalog of the rebuild tests: components 1 and 2 and the tag 3, and component 7 as well when
// wide is true, with aaa an All kind.
func rbCatalog(wide bool) *ecd.Catalog {
	cat := &ecd.Catalog{
		Components: []ecd.ComponentDef{
			{CID: rbOne, Name: "one", Form: ecd.Component, Size: 8},
			{CID: rbTwo, Name: "two", Form: ecd.Component, Size: 8},
			{CID: rbMark, Name: "mark", Form: ecd.Tag},
		},
		Kinds: []ecd.KindDef{{Kind: rbKind, Residency: ecd.All}},
	}
	if wide {
		cat.Components = append(cat.Components, ecd.ComponentDef{CID: rbOld, Name: "old", Form: ecd.Component, Size: 8})
	}
	return cat
}

// rbMinter mints rising eids of system tst, writer 1: a time from rbBase that advances by 1 ms every 1,000 mints.
type rbMinter struct{ calls int }

// mint returns the next eid of kind.
func (m *rbMinter) mint(t *testing.T, kind eid.Code) eid.ID {
	t.Helper()
	ms := uint64(rbBase) + uint64(m.calls/1000)
	n := uint32(m.calls % 1000)
	m.calls++
	id, err := eid.FromParts(rbSys, kind, ms, 1, n)
	if err != nil {
		t.Fatalf("eid.FromParts: %v", err)
	}
	return id
}

// deed returns a deed with a new eid, the Ord ord and the ops ops.
func (m *rbMinter) deed(t *testing.T, ord uint32, ops ...ecd.Op) ecd.Deed {
	t.Helper()
	return ecd.Deed{ID: m.mint(t, rbDeed), Ord: ord, Ops: ops}
}

func rbSpawn(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpSpawn, Entity: e} }

func rbSet(e eid.ID, c ecd.CID, v []byte) ecd.Op {
	return ecd.Op{Code: ecd.OpSet, Entity: e, CID: c, Value: v}
}

func rbUnset(e eid.ID, c ecd.CID) ecd.Op { return ecd.Op{Code: ecd.OpUnset, Entity: e, CID: c} }

func rbDestroy(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpDestroy, Entity: e} }

// rbVal is an 8-byte value: n big-endian.
func rbVal(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

// rbTrace returns a trace id and a span id made of the byte b, neither zero.
func rbTrace(t *testing.T, b byte) (ecd.TraceID, ecd.SpanID) {
	t.Helper()
	tr, err := ecd.TraceIDFromBytes(bytes.Repeat([]byte{b}, 16))
	if err != nil {
		t.Fatalf("TraceIDFromBytes: %v", err)
	}
	sp, err := ecd.SpanIDFromBytes(bytes.Repeat([]byte{b}, 8))
	if err != nil {
		t.Fatalf("SpanIDFromBytes: %v", err)
	}
	return tr, sp
}

// rbEntry is one deed of a log: its seq, its commit time and the deed.
type rbEntry struct {
	seq uint64
	ms  int64
	d   ecd.Deed
}

// rbCopy copies d, its ops and their values.
func rbCopy(d ecd.Deed) ecd.Deed {
	o := make([]ecd.Op, len(d.Ops))
	for i, op := range d.Ops {
		op.Value = bytes.Clone(op.Value)
		o[i] = op
	}
	d.Ops = o
	return d
}

// rbSource returns a source that yields the entries of es above after, in their order.
func rbSource(es []rbEntry) store.DeedSource {
	return func(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
		for _, e := range es {
			if e.seq <= after {
				continue
			}
			if err := f(e.seq, e.ms, rbCopy(e.d)); err != nil {
				return err
			}
		}
		return nil
	}
}

// rbReusing returns a source that yields the deeds of src through one ops slice and one value buffer that it reuses
// for every deed, and overwrites both after f returns, as a source may: a rebuild that keeps a source's slices
// commits the overwrite.
func rbReusing(src store.DeedSource) store.DeedSource {
	return func(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
		ops := make([]ecd.Op, 0, 64)
		vals := make([]byte, 0, 1<<12)
		return src(after, func(seq uint64, ms int64, d ecd.Deed) error {
			ops, vals = ops[:0], vals[:0]
			for _, op := range d.Ops {
				if op.Value != nil {
					at := len(vals)
					vals = append(vals, op.Value...)
					op.Value = vals[at:len(vals):len(vals)]
				}
				ops = append(ops, op)
			}
			d.Ops = ops
			err := f(seq, ms, d)
			for i := range vals {
				vals[i] = 0xee
			}
			for i := range ops {
				ops[i] = ecd.Op{Code: ecd.OpDestroy, Entity: ops[i].Entity}
			}
			return err
		})
	}
}

// rbLog returns copies of the deeds of Log(0) of one view of v.
func rbLog(t *testing.T, v store.Viewer) []rbEntry {
	t.Helper()
	var l []rbEntry
	err := v.View(bg, func(w *ecd.View) error {
		return w.Log(0, func(seq uint64, ms int64, d ecd.Deed) error {
			l = append(l, rbEntry{seq: seq, ms: ms, d: rbCopy(d)})
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Log(0): %v", err)
	}
	return l
}

// rbSeq returns the seq of one view of v.
func rbSeq(t *testing.T, v store.Viewer) uint64 {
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

// rbSame fails the test unless got and want hold the same deeds in the same order, each with its seq, its commit time,
// its eid, its Ord, its trace id, its span id and its ops.
func rbSame(t *testing.T, what string, got, want []rbEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d deeds; want %d", what, len(got), len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		gb, wb := ecd.AppendOps(nil, g.d.Ops), ecd.AppendOps(nil, w.d.Ops)
		if g.seq != w.seq || g.ms != w.ms || g.d.ID != w.d.ID || g.d.Ord != w.d.Ord || g.d.TraceID != w.d.TraceID ||
			g.d.SpanID != w.d.SpanID || !bytes.Equal(gb, wb) {
			t.Fatalf("%s: deed %d: seq %d at %d, %v, Ord %d, trace %v/%v, ops %x; want seq %d at %d, %v, Ord %d, "+
				"trace %v/%v, ops %x", what, i, g.seq, g.ms, g.d.ID, g.d.Ord, g.d.TraceID, g.d.SpanID, gb, w.seq, w.ms,
				w.d.ID, w.d.Ord, w.d.TraceID, w.d.SpanID, wb)
		}
	}
}

// rbCommitAt commits deeds through s at seq with the commit time ms, which must commit every deed.
func rbCommitAt(t *testing.T, s *mem.Store, seq uint64, ms int64, deeds ...ecd.Deed) {
	t.Helper()
	out := make([]ecd.Outcome, len(deeds))
	got, err := s.CommitAt(bg, seq, ms, deeds, out)
	if err != nil || got != seq {
		t.Fatalf("CommitAt(%d): seq %d, %v; want %d, nil", seq, got, err, seq)
	}
	for i, o := range out {
		if o != ecd.Committed {
			t.Fatalf("CommitAt(%d): deed %d answered %v; want Committed", seq, i, o)
		}
	}
}

// rbRebuild runs store.Rebuild(bg, wrap(v.Log), dst, drops) inside one view v of src; a nil wrap passes v.Log as it
// is.
func rbRebuild(src store.Viewer, wrap func(store.DeedSource) store.DeedSource, dst store.Store,
	drops []ecd.CID) (uint64, error) {
	var seq uint64
	err := src.View(bg, func(v *ecd.View) error {
		var s store.DeedSource = v.Log
		if wrap != nil {
			s = wrap(s)
		}
		var err error
		seq, err = store.Rebuild(bg, s, dst, drops)
		return err
	})
	return seq, err
}

// rbPlain is a store that hides the CommitAt of the store it holds: a Store and no Importer.
type rbPlain struct{ store.Store }

// TestRebuild holds rows R30-01 to R30-04, R30-09 and F31-01 on the store of package mem: store.Rebuild keeps the log
// of a replay and its known times, stamps an unknown time, drops the named components and refuses what it cannot
// keep, with an error that says why.
func TestRebuild(t *testing.T) {
	// R30-01: a history of three seqs at known times, several deeds in a seq with Ords out of their slice order, traced
	// deeds, a deed with no op, a tag, an unset and a destroy, rebuilt from a view's Log.
	t.Run("R30-01", func(t *testing.T) {
		m := &rbMinter{}
		a, b := m.mint(t, rbKind.Kind), m.mint(t, rbKind.Kind)
		src := mem.New(rbCatalog(false))
		defer src.Close()
		d1 := m.deed(t, 9, rbSpawn(a), rbSet(a, rbOne, rbVal(1)))
		d1.TraceID, d1.SpanID = rbTrace(t, 0x11)
		d2 := m.deed(t, 4, rbSpawn(b), rbSet(b, rbTwo, rbVal(2)), rbSet(b, rbMark, nil))
		rbCommitAt(t, src, 1, rbBase+1000, d1, d2)
		d3 := m.deed(t, 2, rbSet(a, rbOne, rbVal(3)))
		d3.TraceID, d3.SpanID = rbTrace(t, 0x22)
		rbCommitAt(t, src, 2, rbBase+2000, d3, m.deed(t, 0), m.deed(t, 7, rbUnset(b, rbTwo)))
		rbCommitAt(t, src, 3, rbBase+3000, m.deed(t, 0, rbDestroy(b)))
		want := rbLog(t, src)
		if len(want) != 6 || want[0].ms != rbBase+1000 {
			t.Fatalf("the source's log: %d deeds, the first at %d; want 6, the first at %d", len(want), want[0].ms,
				rbBase+1000)
		}
		for _, c := range []struct {
			name string
			wrap func(store.DeedSource) store.DeedSource
		}{{"the view's Log", nil}, {"a source that reuses its slices", rbReusing}} {
			dst := mem.New(rbCatalog(false))
			seq, err := rbRebuild(src, c.wrap, dst, nil)
			if err != nil || seq != 3 {
				t.Fatalf("Rebuild from %s: seq %d, %v; want 3, nil", c.name, seq, err)
			}
			rbSame(t, "the rebuilt log from "+c.name, rbLog(t, dst), want)
			dst.Close()
		}
	})

	// R30-02: a source that does not know its times, ms 0 at every deed: each seq is stamped within the replay.
	t.Run("R30-02", func(t *testing.T) {
		m := &rbMinter{}
		a := m.mint(t, rbKind.Kind)
		es := []rbEntry{
			{seq: 1, d: m.deed(t, 0, rbSpawn(a))},
			{seq: 1, d: m.deed(t, 1, rbSet(a, rbOne, rbVal(1)))},
			{seq: 2, d: m.deed(t, 0, rbSet(a, rbOne, rbVal(2)))},
		}
		dst := mem.New(rbCatalog(false))
		defer dst.Close()
		before := time.Now().UnixMilli()
		seq, err := store.Rebuild(bg, rbSource(es), dst, nil)
		after := time.Now().UnixMilli()
		if err != nil || seq != 2 {
			t.Fatalf("Rebuild of a source with no times: seq %d, %v; want 2, nil", seq, err)
		}
		l := rbLog(t, dst)
		if len(l) != 3 {
			t.Fatalf("the rebuilt log holds %d deeds; want 3", len(l))
		}
		for i, e := range l {
			if e.ms < before || e.ms > after || e.seq != es[i].seq || e.d.ID != es[i].d.ID {
				t.Fatalf("deed %d of the rebuilt log: seq %d at %d, %v; want seq %d, %v, stamped from %d to %d", i,
					e.seq, e.ms, e.d.ID, es[i].seq, es[i].d.ID, before, after)
			}
		}
	})

	// R30-03: component 7 dropped. A of 1 and 7 keeps 1; C of 7 alone is left alive with no value; a deed that set 7
	// alone is kept with no op beside another deed of its seq, and so is the only deed of seq 3, an unset of 7.
	t.Run("R30-03", func(t *testing.T) {
		m := &rbMinter{}
		a, c := m.mint(t, rbKind.Kind), m.mint(t, rbKind.Kind)
		src := mem.New(rbCatalog(true))
		defer src.Close()
		rbCommitAt(t, src, 1, rbBase+1000, m.deed(t, 0, rbSpawn(a), rbSet(a, rbOne, rbVal(1)), rbSet(a, rbOld, rbVal(7))),
			m.deed(t, 1, rbSpawn(c), rbSet(c, rbOld, rbVal(8))))
		rbCommitAt(t, src, 2, rbBase+2000, m.deed(t, 0, rbSet(a, rbOld, rbVal(9))), m.deed(t, 1, rbSet(a, rbTwo, rbVal(2))))
		rbCommitAt(t, src, 3, rbBase+3000, m.deed(t, 0, rbUnset(a, rbOld)))
		if _, err := src.Hydrate(bg, rbModel(t, rbCatalog(true)), rbCatalog(true)); err != nil {
			t.Fatalf("Hydrate of the source: %v; want nil", err)
		}
		want := rbLog(t, src)
		for i := range want {
			var kept []ecd.Op
			for _, op := range want[i].d.Ops {
				if op.CID != rbOld {
					kept = append(kept, op)
				}
			}
			want[i].d.Ops = kept
		}
		dst := mem.New(rbCatalog(false))
		defer dst.Close()
		seq, err := rbRebuild(src, nil, dst, []ecd.CID{rbOld})
		if err != nil || seq != 3 {
			t.Fatalf("Rebuild dropping component 7: seq %d, %v; want 3, nil", seq, err)
		}
		got := rbLog(t, dst)
		rbSame(t, "the rebuilt log", got, want)
		if len(got[2].d.Ops) != 0 || got[2].seq != 2 || got[2].d.Ord != 0 || len(got[4].d.Ops) != 0 || got[4].seq != 3 {
			t.Fatalf("the deeds left with no op: seq %d, Ord %d, %d ops and seq %d, %d ops; want seq 2, Ord 0, none "+
				"and seq 3, none", got[2].seq, got[2].d.Ord, len(got[2].d.Ops), got[4].seq, len(got[4].d.Ops))
		}
		var one, old bool
		if err := dst.View(bg, func(v *ecd.View) error {
			var err error
			if _, one, err = v.Body(a, rbOne, nil); err != nil {
				return err
			}
			_, old, err = v.Body(a, rbOld, nil)
			return err
		}); err != nil || !one || old {
			t.Fatalf("A in the rebuilt store: component 1 %v, component 7 %v, %v; want true, false, nil", one, old, err)
		}
		e := rbModel(t, rbCatalog(false))
		if _, err = dst.Hydrate(bg, e, rbCatalog(false)); err != nil {
			t.Fatalf("Hydrate of the rebuilt store: %v; want nil, C hydrated as present (S4)", err)
		}
		if _, err := e.Get(c, rbOne, nil); !errors.Is(err, ecd.ErrAbsent) {
			t.Fatalf("Get of C's component 1 after Hydrate: %v; want an error that matches ErrAbsent", err)
		}
	})

	// R30-04: what Rebuild refuses. Each refusal leaves the destination at seq 0 unless it says otherwise.
	t.Run("R30-04", func(t *testing.T) {
		m := &rbMinter{}
		a, b := m.mint(t, rbKind.Kind), m.mint(t, rbKind.Kind)
		ok := []rbEntry{{seq: 1, ms: rbBase, d: m.deed(t, 0, rbSpawn(a), rbSet(a, rbOne, rbVal(1)))}}
		empty := func(t *testing.T, s *mem.Store) {
			t.Helper()
			if seq, l := rbSeq(t, s), rbLog(t, s); seq != 0 || len(l) != 0 {
				t.Fatalf("the destination after the refusal: seq %d, %d deeds; want 0, none", seq, len(l))
			}
		}
		t.Run("an undeclared component", func(t *testing.T) {
			src := mem.New(rbCatalog(true))
			defer src.Close()
			d := m.deed(t, 0, rbSpawn(b), rbSet(b, rbOld, rbVal(7)))
			rbCommitAt(t, src, 1, rbBase, d)
			dst := mem.New(rbCatalog(false))
			defer dst.Close()
			seq, err := rbRebuild(src, nil, dst, nil)
			if !errors.Is(err, store.ErrCatalog) || seq != 0 {
				t.Fatalf("Rebuild of a set of component 7: seq %d, %v; want 0 and an error that matches ErrCatalog",
					seq, err)
			}
			for _, w := range []string{"seq 1", fmt.Sprint(d.ID), "component 7"} {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("Rebuild of a set of component 7: %q does not name %q", err.Error(), w)
				}
			}
			empty(t, dst)
		})
		t.Run("two times in one seq", func(t *testing.T) {
			es := []rbEntry{ok[0], {seq: 1, ms: rbBase + 1, d: m.deed(t, 1, rbSpawn(b))}}
			dst := mem.New(rbCatalog(false))
			defer dst.Close()
			if seq, err := store.Rebuild(bg, rbSource(es), dst, nil); err == nil || seq != 0 ||
				!strings.Contains(err.Error(), "commit time") {
				t.Fatalf("Rebuild of one seq at two times: seq %d, %v; want 0 and an error that names the commit time",
					seq, err)
			}
			empty(t, dst)
		})
		t.Run("a deed the destination refuses", func(t *testing.T) {
			never := m.mint(t, rbKind.Kind)
			for _, es := range [][]rbEntry{
				{{seq: 1, ms: rbBase, d: m.deed(t, 0, rbSet(never, rbOne, rbVal(1)))}},
				{ok[0], {seq: 1, ms: rbBase, d: m.deed(t, 1, rbSet(never, rbOne, rbVal(1)))}},
			} {
				dst := mem.New(rbCatalog(false))
				seq, err := store.Rebuild(bg, rbSource(es), dst, nil)
				want := uint64(len(es) - 1) // the deed of ok commits its seq beside the refused one
				if err == nil || seq != want || !strings.Contains(err.Error(), "not Committed") {
					t.Fatalf("Rebuild of %d deeds, the last refused: seq %d, %v; want %d and an error that says not "+
						"Committed", len(es), seq, err, want)
				}
				dst.Close()
			}
		})
		t.Run("a drop of a declared component or of 0", func(t *testing.T) {
			for _, drops := range [][]ecd.CID{{rbOne}, {0}, {rbOld, rbMark}} {
				dst := mem.New(rbCatalog(false))
				if seq, err := store.Rebuild(bg, rbSource(ok), dst, drops); err == nil || seq != 0 {
					t.Fatalf("Rebuild dropping %v: seq %d, %v; want 0 and an error", drops, seq, err)
				}
				empty(t, dst)
				dst.Close()
			}
		})
		t.Run("a destination that is not an Importer", func(t *testing.T) {
			s := mem.New(rbCatalog(false))
			defer s.Close()
			if seq, err := store.Rebuild(bg, rbSource(ok), rbPlain{s}, nil); err == nil || seq != 0 ||
				!strings.Contains(err.Error(), "Importer") {
				t.Fatalf("Rebuild into a Store that is no Importer: seq %d, %v; want 0 and an error that names "+
					"store.Importer", seq, err)
			}
			empty(t, s)
		})
		t.Run("a gap and a destination that is not empty", func(t *testing.T) {
			gap := []rbEntry{ok[0], {seq: 3, ms: rbBase, d: m.deed(t, 0, rbSet(a, rbOne, rbVal(3)))}}
			dst := mem.New(rbCatalog(false))
			defer dst.Close()
			if seq, err := store.Rebuild(bg, rbSource(gap), dst, nil); !errors.Is(err, store.ErrSeq) || seq != 1 {
				t.Fatalf("Rebuild of seqs 1 and 3: seq %d, %v; want 1 and an error that matches ErrSeq", seq, err)
			}
			if seq, err := store.Rebuild(bg, rbSource(ok), dst, nil); !errors.Is(err, store.ErrSeq) || seq != 0 {
				t.Fatalf("Rebuild into a store at seq 1: seq %d, %v; want 0 and an error that matches ErrSeq", seq, err)
			}
		})
		t.Run("an error of the source", func(t *testing.T) {
			boom := errors.New("the source failed")
			src := func(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
				if err := f(ok[0].seq, ok[0].ms, rbCopy(ok[0].d)); err != nil {
					return err
				}
				return boom
			}
			dst := mem.New(rbCatalog(false))
			defer dst.Close()
			if seq, err := store.Rebuild(bg, src, dst, nil); !errors.Is(err, boom) || seq != 0 {
				t.Fatalf("Rebuild of a source that fails after seq 1: seq %d, %v; want 0 and its error", seq, err)
			}
			empty(t, dst)
		})
	})

	// F31-01: what a refusal of the replay says. A gap at seq 2 answers ErrSeq and says seq 2 is missing, a destination
	// at seq 1 says seq 1 is already committed, and a deed that the destination refuses answers ErrReplay, not ErrSeq.
	t.Run("F31-01", func(t *testing.T) {
		m := &rbMinter{}
		a, never := m.mint(t, rbKind.Kind), m.mint(t, rbKind.Kind)
		ok := []rbEntry{{seq: 1, ms: rbBase, d: m.deed(t, 0, rbSpawn(a), rbSet(a, rbOne, rbVal(1)))}}
		gap := []rbEntry{ok[0], {seq: 3, ms: rbBase, d: m.deed(t, 0, rbSet(a, rbOne, rbVal(3)))}}
		dst := mem.New(rbCatalog(false))
		defer dst.Close()
		seq, err := store.Rebuild(bg, rbSource(gap), dst, nil)
		if !errors.Is(err, store.ErrSeq) || seq != 1 || !strings.Contains(err.Error(), "seq 2 is missing") {
			t.Fatalf("Rebuild of seqs 1 and 3: seq %d, %v; want 1 and an error that matches ErrSeq and says seq 2 is "+
				"missing", seq, err)
		}
		seq, err = store.Rebuild(bg, rbSource(ok), dst, nil)
		if !errors.Is(err, store.ErrSeq) || seq != 0 || !strings.Contains(err.Error(), "seq 1 is already committed") {
			t.Fatalf("Rebuild into a store at seq 1: seq %d, %v; want 0 and an error that matches ErrSeq and says seq "+
				"1 is already committed", seq, err)
		}
		refused := []rbEntry{ok[0], {seq: 2, ms: rbBase, d: m.deed(t, 0, rbSet(never, rbOne, rbVal(2)))}}
		into := mem.New(rbCatalog(false))
		defer into.Close()
		seq, err = store.Rebuild(bg, rbSource(refused), into, nil)
		if !errors.Is(err, store.ErrReplay) || errors.Is(err, store.ErrSeq) || seq != 1 {
			t.Fatalf("Rebuild of a seq 2 whose deed the destination refuses: seq %d, %v; want 1 and an error that "+
				"matches ErrReplay and not ErrSeq", seq, err)
		}
	})

	// R30-09: mem to mem, compared through the suite's own capture of every read (SQLite's pairs run in go/sqlite).
	t.Run("R30-09", func(t *testing.T) {
		storetest.Rebuild(t, rbFactory, rbFactory)
	})
}

// rbModel returns a new reference model engine over cat, closed at the end of the test.
func rbModel(t *testing.T, cat *ecd.Catalog) ecd.Engine {
	t.Helper()
	en, err := model.New(cat)
	if err != nil {
		t.Fatalf("model.New: %v", err)
	}
	t.Cleanup(func() { en.Close() })
	return en
}

// rbFactory returns a new store of package mem for the catalog cat, closed at the end of the test.
func rbFactory(t *testing.T, cat *ecd.Catalog) store.Store {
	s := mem.New(cat)
	t.Cleanup(func() { s.Close() })
	return s
}
