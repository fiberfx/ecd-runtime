package mem_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
)

// The tests name entities of system tst: kind aaa is an All kind and kind bbb a Touched kind. Component 1 holds 8
// bytes, component 3 is a tag and component 4 a body. The deeds are of kind ded, as in package sqlite's tests.
var (
	bg        = context.Background()
	sysTst    = eid.MustCode("tst")
	kindAll   = ecd.Kind{System: sysTst, Kind: eid.MustCode("aaa")}
	kindTouch = ecd.Kind{System: sysTst, Kind: eid.MustCode("bbb")}
	deedKind  = eid.MustCode("ded")
)

const (
	cidOne  ecd.CID = 1
	cidMark ecd.CID = 3
	cidText ecd.CID = 4

	startMs = 1795271400000 // the time of the first eid a minter mints
)

// catalog is the catalog of the tests: kinds aaa (All) and bbb (Touched), component 1, the tag 3 and the body 4.
func catalog() *ecd.Catalog {
	return &ecd.Catalog{
		Components: []ecd.ComponentDef{
			{CID: cidOne, Name: "one", Form: ecd.Component, Size: 8},
			{CID: cidMark, Name: "mark", Form: ecd.Tag},
			{CID: cidText, Name: "text", Form: ecd.Body, Size: 1 << 16},
		},
		Kinds: []ecd.KindDef{
			{Kind: kindAll, Residency: ecd.All},
			{Kind: kindTouch, Residency: ecd.Touched, Budget: 1 << 20},
		},
	}
}

// minter mints eids of system tst, writer 1, a time that starts at startMs and advances by 1 ms every 1,000 mints,
// and a count from 0 to 999 within each millisecond.
type minter struct{ n uint32 }

func (m *minter) id(t testing.TB, kind eid.Code) eid.ID {
	t.Helper()
	id, err := eid.FromParts(sysTst, kind, startMs+uint64(m.n/1000), 1, m.n%1000)
	if err != nil {
		t.Fatalf("FromParts: %v", err)
	}
	m.n++
	return id
}

// deed returns a deed with a new eid of m, the Ord ord and the ops.
func deed(t testing.TB, m *minter, ord uint32, ops ...ecd.Op) ecd.Deed {
	t.Helper()
	return ecd.Deed{ID: m.id(t, deedKind), Ord: ord, Ops: ops}
}

func spawn(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpSpawn, Entity: e} }

func set(e eid.ID, c ecd.CID, v []byte) ecd.Op {
	return ecd.Op{Code: ecd.OpSet, Entity: e, CID: c, Value: v}
}

func unset(e eid.ID, c ecd.CID) ecd.Op { return ecd.Op{Code: ecd.OpUnset, Entity: e, CID: c} }

func destroy(e eid.ID) ecd.Op { return ecd.Op{Code: ecd.OpDestroy, Entity: e} }

// val is the 8-byte value n, big-endian.
func val(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

// outcomes returns its arguments.
func outcomes(o ...ecd.Outcome) []ecd.Outcome { return o }

// commitWant commits deeds through s and fails the test unless Commit returns no error, the outcomes want and seq.
func commitWant(t testing.TB, s *mem.Store, what string, deeds []ecd.Deed, want []ecd.Outcome, seq uint64) {
	t.Helper()
	out := make([]ecd.Outcome, len(deeds))
	got, err := s.Commit(bg, deeds, out)
	if err != nil {
		t.Fatalf("%s: Commit: %v", what, err)
	}
	if got != seq || !slices.Equal(out, want) {
		t.Fatalf("%s: seq %d, outcomes %v; want seq %d, outcomes %v", what, got, out, seq, want)
	}
}

// collect returns copies of the rows of src.
func collect(src ecd.RowSource) ([]ecd.Row, error) {
	var rows []ecd.Row
	for {
		var r ecd.Row
		ok, err := src.Next(&r)
		if err != nil || !ok {
			return rows, err
		}
		r.Value = bytes.Clone(r.Value)
		rows = append(rows, r)
	}
}

// reads is what one view answers of one entity: the view's seq, the entity's value of component 1 by Body, its Rows,
// its Scan of component 1 over its kind and the number of deeds of the Log from 0.
type reads struct {
	seq   uint64
	body  []byte
	held  bool
	rows  []ecd.Row
	scan  []ecd.Row
	deeds int
}

// readOf reads id through one view of v.
func readOf(t testing.TB, v store.Viewer, id eid.ID) reads {
	t.Helper()
	var r reads
	err := v.View(bg, func(w *ecd.View) error { return readView(w, id, &r) })
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	return r
}

// readView fills r with what w answers of id.
func readView(w *ecd.View, id eid.ID, r *reads) (err error) {
	r.seq = w.Seq()
	if r.body, r.held, err = w.Body(id, cidOne, nil); err != nil {
		return err
	}
	if err := w.Rows(ecd.KindOf(id), []eid.ID{id}, func(src ecd.RowSource) (err error) {
		r.rows, err = collect(src)
		return err
	}); err != nil {
		return err
	}
	if err := w.Scan(ecd.KindOf(id), cidOne, eid.ID{}, func(src ecd.RowSource) (err error) {
		r.scan, err = collect(src)
		return err
	}); err != nil {
		return err
	}
	return w.Log(0, func(uint64, int64, ecd.Deed) error {
		r.deeds++
		return nil
	})
}

// valueRows returns the one row of component 1 of id with the value v.
func valueRows(id eid.ID, v []byte) []ecd.Row { return []ecd.Row{{Entity: id, CID: cidOne, Value: v}} }

// sameReads fails the test unless got and want hold the same reads.
func sameReads(t testing.TB, what string, got, want reads) {
	t.Helper()
	same := func(a, b []ecd.Row) bool {
		return slices.EqualFunc(a, b, func(x, y ecd.Row) bool {
			return x.Entity == y.Entity && x.CID == y.CID && bytes.Equal(x.Value, y.Value)
		})
	}
	if got.seq != want.seq || !bytes.Equal(got.body, want.body) || got.held != want.held ||
		!same(got.rows, want.rows) || !same(got.scan, want.scan) || got.deeds != want.deeds {
		t.Fatalf("%s: %+v; want %+v", what, got, want)
	}
}

// TestViewKeepsSeq holds row M27-01: a view keeps its seq while a commit lands. A Commit from the callback of a view
// succeeds at the next seq, and the view goes on answering the values at its own seq through Body, Rows, Scan and
// Log; a view begun after answers the new values.
func TestViewKeepsSeq(t *testing.T) {
	t.Run("M27-01", func(t *testing.T) {
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		p := m.id(t, kindAll.Kind)
		commitWant(t, s, "spawn P", []ecd.Deed{deed(t, m, 0, spawn(p), set(p, cidOne, val(1)))},
			outcomes(ecd.Committed), 1)
		at1 := reads{seq: 1, body: val(1), held: true, rows: valueRows(p, val(1)), scan: valueRows(p, val(1)), deeds: 1}
		err := s.View(bg, func(v *ecd.View) error {
			commitWant(t, s, "set P from the view", []ecd.Deed{deed(t, m, 0, set(p, cidOne, val(2)))},
				outcomes(ecd.Committed), 2)
			var r reads
			if err := readView(v, p, &r); err != nil {
				return err
			}
			sameReads(t, "the view at seq 1 after the commit of seq 2", r, at1)
			return nil
		})
		if err != nil {
			t.Fatalf("View: %v", err)
		}
		sameReads(t, "a view after the commit", readOf(t, s, p),
			reads{seq: 2, body: val(2), held: true, rows: valueRows(p, val(2)), scan: valueRows(p, val(2)), deeds: 2})
	})
}

// TestCommitOutcomes holds row M27-02: Commit answers Conflict for a deed whose eid is committed, before or earlier in
// the call, and Refused for a deed with an op the state refuses, and a deed so answered leaves nothing. When no deed
// commits, Commit returns 0, the seq does not advance and the log does not grow, so the next commit takes the next
// seq. An Ord taken twice in one call is an error that answers every deed Unknown and commits nothing.
func TestCommitOutcomes(t *testing.T) {
	type row struct {
		name   string
		before func(m *minter, p eid.ID) []ecd.Deed // committed at seq 1 first, when not nil
		deeds  func(m *minter, p eid.ID, before []ecd.Deed) []ecd.Deed
		want   []ecd.Outcome
		seq    uint64
	}
	rows := []row{
		{
			name:   "M27-02 a deed committed before is a conflict",
			before: func(m *minter, p eid.ID) []ecd.Deed { return []ecd.Deed{deed(t, m, 0, spawn(p))} },
			deeds:  func(_ *minter, _ eid.ID, before []ecd.Deed) []ecd.Deed { return before },
			want:   outcomes(ecd.Conflict),
		},
		{
			name: "M27-02 an eid twice in one call is a conflict the second time",
			deeds: func(m *minter, p eid.ID, _ []ecd.Deed) []ecd.Deed {
				d := deed(t, m, 0, spawn(p))
				again := ecd.Deed{ID: d.ID, Ord: 1, Ops: []ecd.Op{spawn(m.id(t, kindAll.Kind))}}
				return []ecd.Deed{d, again}
			},
			want: outcomes(ecd.Committed, ecd.Conflict),
			seq:  1,
		},
		{
			name: "M27-02 a set of an entity never spawned is refused",
			deeds: func(m *minter, p eid.ID, _ []ecd.Deed) []ecd.Deed {
				return []ecd.Deed{deed(t, m, 0, set(p, cidOne, val(1)))}
			},
			want: outcomes(ecd.Refused),
		},
		{
			name:   "M27-02 a spawn of a live entity is refused",
			before: func(m *minter, p eid.ID) []ecd.Deed { return []ecd.Deed{deed(t, m, 0, spawn(p))} },
			deeds: func(m *minter, p eid.ID, _ []ecd.Deed) []ecd.Deed {
				return []ecd.Deed{deed(t, m, 0, spawn(p))}
			},
			want: outcomes(ecd.Refused),
		},
		{
			name: "M27-02 a code that is not an op is refused",
			deeds: func(m *minter, p eid.ID, _ []ecd.Deed) []ecd.Deed {
				return []ecd.Deed{deed(t, m, 0, ecd.Op{Code: 9, Entity: p})}
			},
			want: outcomes(ecd.Refused),
		},
		{
			name: "M27-02 a refused deed leaves nothing, so its spawn and its ord commit after it",
			deeds: func(m *minter, p eid.ID, _ []ecd.Deed) []ecd.Deed {
				return []ecd.Deed{
					deed(t, m, 0, spawn(p), set(p, cidOne, val(1)), set(m.id(t, kindAll.Kind), cidOne, val(2))),
					deed(t, m, 0, spawn(p)),
				}
			},
			want: outcomes(ecd.Refused, ecd.Committed),
			seq:  1,
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			s := mem.New(catalog())
			defer s.Close()
			m := &minter{}
			p := m.id(t, kindAll.Kind)
			var before []ecd.Deed
			base := uint64(0)
			if r.before != nil {
				before = r.before(m, p)
				commitWant(t, s, "before", before, outcomes(ecd.Committed), 1)
				base = 1
			}
			deeds := r.deeds(m, p, before)
			seq, want := base, r.seq
			if want != 0 {
				seq = want
			}
			commitWant(t, s, "the call", deeds, r.want, want)
			committed := 0
			for _, o := range r.want {
				if o == ecd.Committed {
					committed++
				}
			}
			got := readOf(t, s, m.id(t, kindAll.Kind))
			if got.seq != seq || got.deeds != int(base)+committed {
				t.Fatalf("after the call: seq %d, %d deeds in the log; want %d, %d", got.seq, got.deeds, seq,
					int(base)+committed)
			}
			commitWant(t, s, "the next commit", []ecd.Deed{deed(t, m, 0, spawn(m.id(t, kindAll.Kind)))},
				outcomes(ecd.Committed), seq+1)
		})
	}
	t.Run("M27-02 an ord twice in one call is an error and commits nothing", func(t *testing.T) {
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		p, q := m.id(t, kindAll.Kind), m.id(t, kindAll.Kind)
		deeds := []ecd.Deed{deed(t, m, 7, spawn(p), set(p, cidOne, val(1))), deed(t, m, 7, spawn(q))}
		out := make([]ecd.Outcome, len(deeds))
		seq, err := s.Commit(bg, deeds, out)
		if err == nil || seq != 0 || !slices.Equal(out, outcomes(ecd.Unknown, ecd.Unknown)) ||
			!strings.HasPrefix(err.Error(), "mem: commit: ") {
			t.Fatalf("Commit: seq %d, outcomes %v, %v; want 0, every deed unknown and an error of the store", seq, out,
				err)
		}
		sameReads(t, "after the error", readOf(t, s, p), reads{})
	})
}

// TestTombstone holds row M27-03: a destroyed entity is a tombstone. A spawn of its eid is refused, alone or with a
// set, and so are a set, an unset and a destroy of it; it holds no value, so Body, Rows and Scan answer nothing of it,
// and the seq stays where the destroy left it.
func TestTombstone(t *testing.T) {
	s := mem.New(catalog())
	defer s.Close()
	m := &minter{}
	x := m.id(t, kindAll.Kind)
	commitWant(t, s, "spawn X", []ecd.Deed{deed(t, m, 0, spawn(x), set(x, cidOne, val(1)), set(x, cidMark, nil))},
		outcomes(ecd.Committed), 1)
	commitWant(t, s, "destroy X", []ecd.Deed{deed(t, m, 0, destroy(x))}, outcomes(ecd.Committed), 2)
	for _, r := range []struct {
		name string
		ops  []ecd.Op
	}{
		{"M27-03 a respawn is refused", []ecd.Op{spawn(x)}},
		{"M27-03 a respawn with a set is refused", []ecd.Op{spawn(x), set(x, cidOne, val(2))}},
		{"M27-03 a set is refused", []ecd.Op{set(x, cidOne, val(3))}},
		{"M27-03 an unset is refused", []ecd.Op{unset(x, cidOne)}},
		{"M27-03 a destroy is refused", []ecd.Op{destroy(x)}},
	} {
		t.Run(r.name, func(t *testing.T) {
			commitWant(t, s, r.name, []ecd.Deed{deed(t, m, 0, r.ops...)}, outcomes(ecd.Refused), 0)
			sameReads(t, "the tombstone", readOf(t, s, x), reads{seq: 2, deeds: 2})
			err := s.View(bg, func(v *ecd.View) error {
				if _, held, err := v.Body(x, cidMark, nil); held || err != nil {
					return fmt.Errorf("Body(X, mark): %v, %v; want no value", held, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestCommitAtSeq holds row M27-04: CommitAt commits only at the seq it names. At any other seq, 0 included, it
// answers an error that matches store.ErrSeq and says which seq is missing, that the seq is already committed, or that
// no transaction has seq 0, answers every deed Unknown and commits nothing; with no deed it returns 0 and nil at any
// want.
func TestCommitAtSeq(t *testing.T) {
	s := mem.New(catalog())
	defer s.Close()
	m := &minter{}
	for _, r := range []struct {
		name string
		want uint64
		err  bool
		seq  uint64 // the store's seq after the call
		says string // what the refusal says
	}{
		{"M27-04 want 0 is refused", 0, true, 0, "no transaction has seq 0"},
		{"M27-04 want 2 on an empty store is refused", 2, true, 0, "seq 1 is missing"},
		{"M27-04 want 1 on an empty store commits at 1", 1, false, 1, ""},
		{"M27-04 want 1 again is refused", 1, true, 1, "seq 1 is already committed"},
		{"M27-04 want 3 at seq 1 is refused", 3, true, 1, "seq 2 is missing"},
		{"M27-04 want 2 at seq 1 commits at 2", 2, false, 2, ""},
	} {
		t.Run(r.name, func(t *testing.T) {
			deeds := []ecd.Deed{deed(t, m, 0, spawn(m.id(t, kindAll.Kind)))}
			out := make([]ecd.Outcome, 1)
			seq, err := s.CommitAt(bg, r.want, 0, deeds, out)
			switch {
			case r.err && (!errors.Is(err, store.ErrSeq) || seq != 0 || out[0] != ecd.Unknown ||
				!strings.Contains(err.Error(), r.says)):
				t.Fatalf("CommitAt(%d): seq %d, outcome %v, %v; want 0, unknown and ErrSeq saying %q", r.want, seq,
					out[0], err, r.says)
			case !r.err && (err != nil || seq != r.want || out[0] != ecd.Committed):
				t.Fatalf("CommitAt(%d): seq %d, outcome %v, %v; want %d, committed", r.want, seq, out[0], err, r.want)
			}
			if got := readOf(t, s, eid.ID{}); got.seq != r.seq || got.deeds != int(r.seq) {
				t.Fatalf("after CommitAt(%d): seq %d, %d deeds; want %d and %d", r.want, got.seq, got.deeds, r.seq, r.seq)
			}
		})
	}
	t.Run("M27-04 no deed at any want answers 0 and nil", func(t *testing.T) {
		for _, want := range []uint64{0, 3, 99} {
			if seq, err := s.CommitAt(bg, want, 0, nil, nil); seq != 0 || err != nil {
				t.Fatalf("CommitAt(%d) of no deed: %d, %v; want 0 and nil", want, seq, err)
			}
		}
	})
}

// TestNested holds row M27-05: a View or a Hydrate of a handle inside the callback of a View of the same handle
// answers store.ErrNested at once, and the handle is free again after the callback returns. Reads inside one view
// nest, a reader's View inside the store's view is another handle's and succeeds, and the callback's error comes back
// unchanged.
func TestNested(t *testing.T) {
	s := mem.New(catalog())
	defer s.Close()
	m := &minter{}
	p := m.id(t, kindAll.Kind)
	commitWant(t, s, "spawn P", []ecd.Deed{deed(t, m, 0, spawn(p), set(p, cidOne, val(1)))},
		outcomes(ecd.Committed), 1)
	r := s.Reader()
	defer r.Close()
	none := func(*ecd.View) error { return nil }
	for _, c := range []struct {
		name string
		on   store.Viewer
		in   func(v *ecd.View) error
		want error // matched by errors.Is; nil for success
	}{
		{"M27-05 a View inside a view", s, func(*ecd.View) error { return s.View(bg, none) }, store.ErrNested},
		{"M27-05 a Hydrate inside a view", s, func(*ecd.View) error {
			en, err := model.New(catalog())
			if err != nil {
				return err
			}
			_, err = s.Hydrate(bg, en, catalog())
			return err
		}, store.ErrNested},
		{"M27-05 a reader's View inside its own view", r, func(*ecd.View) error { return r.View(bg, none) },
			store.ErrNested},
		{"M27-05 a reader's View inside the store's view", s, func(*ecd.View) error { return r.View(bg, none) }, nil},
		{"M27-05 a Body inside a Scan's callback", s, func(v *ecd.View) error {
			return v.Scan(kindAll, cidOne, eid.ID{}, func(src ecd.RowSource) error {
				var row ecd.Row
				if ok, err := src.Next(&row); !ok || err != nil {
					return fmt.Errorf("Scan: %v, %v; want P", ok, err)
				}
				if b, ok, err := v.Body(row.Entity, cidOne, nil); !ok || err != nil || !bytes.Equal(b, val(1)) {
					return fmt.Errorf("Body inside Scan: %x, %v, %v; want %x", b, ok, err, val(1))
				}
				return nil
			})
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var inner error
			err := c.on.View(bg, func(v *ecd.View) error {
				inner = c.in(v)
				return nil
			})
			if err != nil {
				t.Fatalf("the outer View: %v", err)
			}
			if c.want == nil && inner != nil || c.want != nil && !errors.Is(inner, c.want) {
				t.Fatalf("inside the view: %v; want %v", inner, c.want)
			}
			if err := c.on.View(bg, none); err != nil {
				t.Fatalf("a View after the view: %v; want nil", err)
			}
		})
	}
	t.Run("M27-05 the callback's error comes back unchanged", func(t *testing.T) {
		sentinel := errors.New("the callback's own")
		if err := s.View(bg, func(*ecd.View) error { return sentinel }); err != sentinel {
			t.Fatalf("View: %v; want the callback's error itself", err)
		}
	})
}

// TestClose holds row M27-06: after Close every call of the store answers an error that matches store.ErrClosed, a
// Commit with every deed Unknown, and a second Close returns nil. A reader taken before goes on reading the last
// state; a reader taken after answers ErrClosed; a reader's Close closes the reader alone.
func TestClose(t *testing.T) {
	s := mem.New(catalog())
	m := &minter{}
	p := m.id(t, kindAll.Kind)
	commitWant(t, s, "spawn P", []ecd.Deed{deed(t, m, 0, spawn(p), set(p, cidOne, val(1)))},
		outcomes(ecd.Committed), 1)
	before := s.Reader()
	defer before.Close()
	gone := s.Reader()
	if err := gone.Close(); err != nil {
		t.Fatalf("a reader's Close: %v", err)
	}
	t.Run("M27-06 a reader's Close closes the reader alone", func(t *testing.T) {
		if err := gone.View(bg, func(*ecd.View) error { return nil }); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("View of the closed reader: %v; want ErrClosed", err)
		}
		if err := gone.Close(); err != nil {
			t.Fatalf("a second Close of the reader: %v; want nil", err)
		}
		if got := readOf(t, s, p); got.seq != 1 {
			t.Fatalf("a View of the store after the reader's Close: seq %d; want 1", got.seq)
		}
	})
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	t.Run("M27-06 every call after Close answers ErrClosed", func(t *testing.T) {
		if err := s.Close(); err != nil {
			t.Fatalf("a second Close: %v; want nil", err)
		}
		if err := s.View(bg, func(*ecd.View) error { return nil }); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("View: %v; want ErrClosed", err)
		}
		deeds := []ecd.Deed{deed(t, m, 0, spawn(m.id(t, kindAll.Kind)))}
		out := []ecd.Outcome{0}
		seq, err := s.Commit(bg, deeds, out)
		if seq != 0 || !errors.Is(err, store.ErrClosed) || out[0] != ecd.Unknown {
			t.Fatalf("Commit: %d, %v, outcome %v; want 0, ErrClosed, unknown", seq, err, out[0])
		}
		out[0] = 0
		seq, err = s.CommitAt(bg, 2, 0, deeds, out)
		if seq != 0 || !errors.Is(err, store.ErrClosed) || out[0] != ecd.Unknown {
			t.Fatalf("CommitAt: %d, %v, outcome %v; want 0, ErrClosed, unknown", seq, err, out[0])
		}
		en, err := model.New(catalog())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Hydrate(bg, en, catalog()); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("Hydrate: %v; want ErrClosed", err)
		}
		if err := s.Reader().View(bg, func(*ecd.View) error { return nil }); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("View of a reader taken after Close: %v; want ErrClosed", err)
		}
	})
	t.Run("M27-06 a reader taken before Close reads the last state", func(t *testing.T) {
		sameReads(t, "the reader", readOf(t, before, p),
			reads{seq: 1, body: val(1), held: true, rows: valueRows(p, val(1)), scan: valueRows(p, val(1)), deeds: 1})
	})
}

// TestReaderConcurrent holds row M27-07: a reader on another goroutine reads while the owner commits. Each of its
// views answers one seq that never goes back, the value that seq committed and a log of exactly that many deeds; a
// last view after the commits answers the last seq. Run it with -race.
func TestReaderConcurrent(t *testing.T) {
	t.Run("M27-07", func(t *testing.T) {
		const n = 300
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		p := m.id(t, kindAll.Kind)
		commitWant(t, s, "spawn P", []ecd.Deed{deed(t, m, 0, spawn(p), set(p, cidOne, val(1)))},
			outcomes(ecd.Committed), 1)
		r := s.Reader()
		defer r.Close()
		check := func(v *ecd.View, last *uint64) error {
			seq := v.Seq()
			if seq < *last {
				return fmt.Errorf("seq %d after seq %d", seq, *last)
			}
			*last = seq
			if b, ok, err := v.Body(p, cidOne, nil); err != nil || !ok || !bytes.Equal(b, val(seq)) {
				return fmt.Errorf("at seq %d: Body(P, 1) %x, %v, %v; want %x", seq, b, ok, err, val(seq))
			}
			deeds := uint64(0)
			if err := v.Log(0, func(uint64, int64, ecd.Deed) error {
				deeds++
				return nil
			}); err != nil {
				return err
			}
			if deeds != seq {
				return fmt.Errorf("at seq %d: %d deeds in the log; want %d", seq, deeds, seq)
			}
			return nil
		}
		stop := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			var last uint64
			views := 0
			for {
				if err := r.View(bg, func(v *ecd.View) error { return check(v, &last) }); err != nil {
					result <- fmt.Errorf("after %d views: %w", views, err)
					return
				}
				views++
				select {
				case <-stop:
					result <- nil
					return
				default:
				}
			}
		}()
		for i := uint64(2); i <= n; i++ {
			commitWant(t, s, "set P", []ecd.Deed{deed(t, m, 0, set(p, cidOne, val(i)))}, outcomes(ecd.Committed), i)
		}
		close(stop)
		if err := <-result; err != nil {
			t.Fatalf("the reader: %v", err)
		}
		last := uint64(0)
		if err := r.View(bg, func(v *ecd.View) error { return check(v, &last) }); err != nil || last != n {
			t.Fatalf("the last view: seq %d, %v; want %d", last, err, n)
		}
	})
}

// TestHydrateModel holds rows M27-08 and R31-06: Hydrate loads an All kind into the reference model at the store's
// seq, with the values of the live entities, the presence of a tag and of a body, and no destroyed entity, after which
// the next commit applies; a live entity with no component value is named by its presence row (S4), so the kind is
// Warm with it, a Get of any component of it answers ErrAbsent and a query with no All lists it, and so is a Touched
// entity with no component value in a view's Rows, which makes it resident; a destroyed entity and an eid the store
// never held yield no row; a catalog with no All kind starts the engine at the seq.
func TestHydrateModel(t *testing.T) {
	t.Run("M27-08 an All kind loads at the store's seq", func(t *testing.T) {
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		p, q, z, w := m.id(t, kindAll.Kind), m.id(t, kindAll.Kind), m.id(t, kindAll.Kind), m.id(t, kindTouch.Kind)
		text := bytes.Repeat([]byte("body"), 1000)
		commitWant(t, s, "spawn P, Q, Z and W", []ecd.Deed{
			deed(t, m, 0, spawn(p), set(p, cidOne, val(1)), set(p, cidMark, nil), set(p, cidText, text)),
			deed(t, m, 1, spawn(q), set(q, cidOne, val(2)), spawn(z), set(z, cidOne, val(3))),
			deed(t, m, 2, spawn(w), set(w, cidOne, val(4))),
		}, outcomes(ecd.Committed, ecd.Committed, ecd.Committed), 1)
		commitWant(t, s, "destroy Z", []ecd.Deed{deed(t, m, 0, destroy(z))}, outcomes(ecd.Committed), 2)
		en, err := model.New(catalog())
		if err != nil {
			t.Fatal(err)
		}
		if seq, err := s.Hydrate(bg, en, catalog()); err != nil || seq != 2 || en.At() != 2 ||
			en.State(kindAll) != ecd.Warm {
			t.Fatalf("Hydrate: seq %d, %v, At() %d, State(aaa) %v; want 2, nil, 2, Warm", seq, err, en.At(),
				en.State(kindAll))
		}
		for _, g := range []struct {
			id   eid.ID
			c    ecd.CID
			want []byte
			err  error
		}{
			{p, cidOne, val(1), nil},
			{p, cidMark, nil, nil},
			{p, cidText, nil, nil},
			{q, cidOne, val(2), nil},
			{z, cidOne, nil, ecd.ErrAbsent},
		} {
			got, err := en.Get(g.id, g.c, nil)
			if !bytes.Equal(got, g.want) || g.err == nil && err != nil || g.err != nil && !errors.Is(err, g.err) {
				t.Fatalf("Get(%v, %d): %x, %v; want %x, %v", g.id, g.c, got, err, g.want, g.err)
			}
		}
		deeds := []ecd.Deed{deed(t, m, 0, set(q, cidOne, val(5)))}
		commitWant(t, s, "set Q", deeds, outcomes(ecd.Committed), 3)
		if err := en.Apply(3, deeds); err != nil {
			t.Fatalf("Apply(3) after Hydrate: %v", err)
		}
		if got, err := en.Get(q, cidOne, nil); err != nil || !bytes.Equal(got, val(5)) {
			t.Fatalf("Get(Q, 1) after Apply: %x, %v; want %x", got, err, val(5))
		}
	})
	t.Run("R31-06 a live entity with no component value loads by its presence row", func(t *testing.T) {
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		p, z, x := m.id(t, kindAll.Kind), m.id(t, kindAll.Kind), m.id(t, kindAll.Kind)
		w, u := m.id(t, kindTouch.Kind), m.id(t, kindTouch.Kind)
		commitWant(t, s, "spawn P, Z, X with no set, and W with no set", []ecd.Deed{deed(t, m, 0, spawn(p),
			set(p, cidOne, val(1)), spawn(z), set(z, cidOne, val(2)), spawn(x), spawn(w))}, outcomes(ecd.Committed), 1)
		commitWant(t, s, "destroy Z", []ecd.Deed{deed(t, m, 0, destroy(z))}, outcomes(ecd.Committed), 2)
		cat := catalog()
		cat.Queries = []ecd.QueryDef{{QID: 0, Name: "aaa not mark", Kinds: []ecd.Kind{kindAll},
			None: []ecd.CID{cidMark}}}
		en, err := model.New(cat)
		if err != nil {
			t.Fatal(err)
		}
		if seq, err := s.Hydrate(bg, en, cat); err != nil || seq != 2 || en.At() != 2 || en.State(kindAll) != ecd.Warm {
			t.Fatalf("Hydrate: seq %d, %v, At() %d, State(aaa) %v; want 2, nil, 2, Warm", seq, err, en.At(),
				en.State(kindAll))
		}
		for _, c := range []ecd.CID{cidOne, cidMark, cidText} {
			if v, err := en.Get(x, c, nil); !errors.Is(err, ecd.ErrAbsent) {
				t.Fatalf("Get(X, %d): %x, %v; want an error that matches ErrAbsent", c, v, err)
			}
		}
		var a ecd.Answer
		err = en.Query(0, nil, &a)
		slices.SortFunc(a.IDs, eid.ID.Compare)
		if err != nil || !slices.Equal(a.IDs, []eid.ID{p, x}) {
			t.Fatalf("the query of aaa with no All and None [3]: %v, %v; want P %v and X %v, not the destroyed Z", a.IDs,
				err, p, x)
		}
		err = s.View(bg, func(v *ecd.View) error {
			return v.Rows(kindTouch, []eid.ID{w, u}, func(src ecd.RowSource) error {
				return en.Hydrate(kindTouch, v.Seq(), src)
			})
		})
		if err != nil {
			t.Fatalf("Hydrate of W and U from a view's Rows: %v", err)
		}
		if v, err := en.Get(w, cidOne, nil); !errors.Is(err, ecd.ErrAbsent) {
			t.Fatalf("Get(W, 1) after its presence row: %x, %v; want an error that matches ErrAbsent", v, err)
		}
		if v, err := en.Get(u, cidOne, nil); !errors.Is(err, ecd.ErrMiss) {
			t.Fatalf("Get(U, 1), an eid the store never held: %x, %v; want an error that matches ErrMiss", v, err)
		}
	})
	t.Run("M27-08 a catalog with no All kind starts the engine at the seq", func(t *testing.T) {
		s := mem.New(catalog())
		defer s.Close()
		m := &minter{}
		w := m.id(t, kindTouch.Kind)
		commitWant(t, s, "spawn W", []ecd.Deed{deed(t, m, 0, spawn(w), set(w, cidOne, val(1)))},
			outcomes(ecd.Committed), 1)
		cat := catalog()
		cat.Kinds = cat.Kinds[1:]
		en, err := model.New(cat)
		if err != nil {
			t.Fatal(err)
		}
		if seq, err := s.Hydrate(bg, en, cat); err != nil || seq != 1 || en.At() != 1 {
			t.Fatalf("Hydrate: seq %d, %v, At() %d; want 1, nil, 1", seq, err, en.At())
		}
	})
}

// TestCatalogIdentity holds row R28-05: New records its catalog's components sorted by CID, whatever their declared
// order, and Catalog answers a copy of the record, before and after Close; New(nil) records no component. Each store
// draws its own identity, which Identity answers on every call and after Close; two stores differ in both halves.
func TestCatalogIdentity(t *testing.T) {
	t.Run("R28-05 the record", func(t *testing.T) {
		cat := catalog()
		slices.Reverse(cat.Components)
		s := mem.New(cat)
		want := catalog().Components
		got := s.Catalog()
		if !slices.Equal(got.Components, want) {
			t.Fatalf("Catalog: %+v; want %+v, in CID order", got.Components, want)
		}
		got.Components[0].Size = 99
		if again := s.Catalog(); !slices.Equal(again.Components, want) {
			t.Fatalf("Catalog after a change of an earlier answer: %+v; want %+v", again.Components, want)
		}
		if err := store.Compare(s, catalog()); err != nil {
			t.Fatalf("Compare with the catalog of New: %v", err)
		}
		s.Close()
		if after := s.Catalog(); !slices.Equal(after.Components, want) {
			t.Fatalf("Catalog after Close: %+v; want %+v", after.Components, want)
		}
		if n := len(mem.New(nil).Catalog().Components); n != 0 {
			t.Fatalf("New(nil) records %d components; want none", n)
		}
	})
	t.Run("R28-05 the identity", func(t *testing.T) {
		a, b := mem.New(catalog()), mem.New(catalog())
		defer b.Close()
		id := a.Identity()
		var zero [16]byte
		if id.StoreID == zero || id.Lineage == zero {
			t.Fatalf("Identity: %v; want a store id and a lineage drawn at random", id)
		}
		if again := a.Identity(); again != id {
			t.Fatalf("a second Identity: %v; want %v", again, id)
		}
		if o := b.Identity(); o.StoreID == id.StoreID || o.Lineage == id.Lineage {
			t.Fatalf("two stores: %v and %v; want both halves to differ", id, o)
		}
		a.Close()
		if after := a.Identity(); after != id {
			t.Fatalf("Identity after Close: %v; want %v", after, id)
		}
	})
}
