package ecd_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// The kinds of the view's tests: two kinds of one system.
var (
	viewKind  = ecd.Kind{System: eid.MustCode("emq"), Kind: eid.MustCode("job")}
	otherKind = ecd.Kind{System: eid.MustCode("emq"), Kind: eid.MustCode("joc")}
)

// logEntry is one deed of a sliceSnapshot's log.
type logEntry struct {
	seq uint64
	ms  int64
	d   ecd.Deed
}

// sliceSnapshot is a Snapshot over slices, for the View's tests. It answers from rows, in eid order, then CID order,
// and from log, in seq order, and records what the View hands it: the number of reads that reached it, the ids of
// the last Rows and the after of the last Scan.
type sliceSnapshot struct {
	seq   uint64
	rows  []ecd.Row
	log   []logEntry
	calls int
	ids   []eid.ID
	after eid.ID
}

func (s *sliceSnapshot) Seq() uint64 { return s.seq }

func (s *sliceSnapshot) Rows(k ecd.Kind, ids []eid.ID, f func(src ecd.RowSource) error) error {
	s.calls++
	s.ids = ids
	var out []ecd.Row
	for _, id := range ids {
		for _, r := range s.rows {
			if r.Entity == id {
				out = append(out, r)
			}
		}
	}
	return f(&sliceSource{rows: out})
}

func (s *sliceSnapshot) Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(src ecd.RowSource) error) error {
	s.calls++
	s.after = after
	var out []ecd.Row
	for _, r := range s.rows {
		if ecd.KindOf(r.Entity) == k && r.CID == c && bytes.Compare(r.Entity[:], after[:]) > 0 {
			out = append(out, r)
		}
	}
	return f(&sliceSource{rows: out})
}

func (s *sliceSnapshot) Log(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	s.calls++
	for _, e := range s.log {
		if e.seq > after && e.seq <= s.seq {
			if err := f(e.seq, e.ms, e.d); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *sliceSnapshot) Body(id eid.ID, c ecd.CID, dst []byte) ([]byte, bool, error) {
	s.calls++
	for _, r := range s.rows {
		if r.Entity == id && r.CID == c {
			return append(dst, r.Value...), true, nil
		}
	}
	return dst, false, nil
}

// sliceSource yields its rows in order.
type sliceSource struct {
	rows []ecd.Row
	i    int
}

func (s *sliceSource) Next(r *ecd.Row) (bool, error) {
	if s.i >= len(s.rows) {
		return false, nil
	}
	*r = s.rows[s.i]
	s.i++
	return true, nil
}

// drain reads every row of src.
func drain(t *testing.T, src ecd.RowSource) []ecd.Row {
	t.Helper()
	var out []ecd.Row
	for {
		var r ecd.Row
		ok, err := src.Next(&r)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			return out
		}
		out = append(out, r)
	}
}

// viewFixture returns three eids of viewKind in eid order, one of otherKind, and a snapshot at seq 3 that holds a
// value of CID 1 for each of the three, a value of CID 2 for the second, and a log of seqs 1 to 4.
func viewFixture(t *testing.T) (a, b, c, x eid.ID, s *sliceSnapshot) {
	t.Helper()
	a = mustID(t, viewKind, 1_700_000_000_000, 7, 1)
	b = mustID(t, viewKind, 1_700_000_000_000, 7, 2)
	c = mustID(t, viewKind, 1_700_000_000_000, 7, 3)
	x = mustID(t, otherKind, 1_700_000_000_000, 7, 1)
	s = &sliceSnapshot{
		seq: 3,
		rows: []ecd.Row{
			{Entity: a, CID: 1, Value: []byte("aa")},
			{Entity: b, CID: 1, Value: []byte("bb")},
			{Entity: b, CID: 2, Value: []byte("b2")},
			{Entity: c, CID: 1, Value: []byte("cc")},
		},
		log: []logEntry{
			{seq: 1, ms: 100, d: ecd.Deed{ID: a}},
			{seq: 2, ms: 0, d: ecd.Deed{ID: b}},
			{seq: 3, ms: 300, d: ecd.Deed{ID: c}},
			{seq: 4, ms: 400, d: ecd.Deed{ID: x}}, // above the snapshot's seq
		},
	}
	return a, b, c, x, s
}

// TestView holds the View's lifetime and its errors: a view answers its reads inside its callback, answers ErrView
// once the callback returned, and hands back every callback's error unchanged.
func TestView(t *testing.T) {
	t.Run("reads inside the callback", func(t *testing.T) {
		a, b, _, _, s := viewFixture(t)
		err := ecd.RunView(s, func(v *ecd.View) error {
			if v.Seq() != 3 {
				t.Errorf("Seq = %d; want 3", v.Seq())
			}
			got, ok, err := v.Body(b, 2, []byte("x"))
			if err != nil || !ok || string(got) != "xb2" {
				t.Errorf("Body(b, 2) = %q, %v, %v; want \"xb2\", true, nil", got, ok, err)
			}
			if got, ok, err := v.Body(a, 2, nil); err != nil || ok || got != nil {
				t.Errorf("Body(a, 2) = %q, %v, %v; want nil, false, nil", got, ok, err)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("RunView: %v", err)
		}
	})

	// V26-09: a view kept past its callback answers ErrView from every read and reaches no snapshot; its seq stays.
	t.Run("V26-09", func(t *testing.T) {
		a, _, _, _, s := viewFixture(t)
		var kept *ecd.View
		if err := ecd.RunView(s, func(v *ecd.View) error { kept = v; return nil }); err != nil {
			t.Fatalf("RunView: %v", err)
		}
		checkDone(t, "after a callback that returned nil", kept, s, a)

		_, _, _, _, s = viewFixture(t)
		func() {
			defer func() { _ = recover() }()
			_ = ecd.RunView(s, func(v *ecd.View) error { kept = v; panic("callback panics") })
		}()
		checkDone(t, "after a callback that panicked", kept, s, a)
	})

	// V26-13: a sentinel returned by the callback of RunView, Rows, Scan and Log comes back == itself, not wrapped.
	t.Run("V26-13", func(t *testing.T) {
		a, _, _, _, s := viewFixture(t)
		stop := errors.New("stop")
		ret := func(ecd.RowSource) error { return stop }
		err := ecd.RunView(s, func(v *ecd.View) error {
			if err := v.Rows(viewKind, []eid.ID{a}, ret); err != stop {
				t.Errorf("Rows = %v; want the callback's sentinel, unwrapped", err)
			}
			if err := v.Scan(viewKind, 1, eid.ID{}, ret); err != stop {
				t.Errorf("Scan = %v; want the callback's sentinel, unwrapped", err)
			}
			if err := v.Log(0, func(uint64, int64, ecd.Deed) error { return stop }); err != stop {
				t.Errorf("Log = %v; want the callback's sentinel, unwrapped", err)
			}
			return v.Rows(viewKind, []eid.ID{a}, ret)
		})
		if err != stop {
			t.Errorf("RunView = %v; want the sentinel of the inner Rows' callback, unwrapped", err)
		}
		if err := ecd.RunView(s, func(*ecd.View) error { return stop }); err != stop {
			t.Errorf("RunView = %v; want its callback's sentinel, unwrapped", err)
		}
		if err := ecd.RunView(s, func(*ecd.View) error { return nil }); err != nil {
			t.Errorf("RunView = %v; want nil from a callback that returned nil", err)
		}
	})
}

// checkDone asserts that v, a view whose callback returned, answers ErrView from Rows, Scan, Log and Body, that no
// read reached s, that Body hands back dst, and that Seq still answers the snapshot's seq.
func checkDone(t *testing.T, when string, v *ecd.View, s *sliceSnapshot, id eid.ID) {
	t.Helper()
	called := false
	src := func(ecd.RowSource) error { called = true; return nil }
	if err := v.Rows(viewKind, []eid.ID{id}, src); !errors.Is(err, ecd.ErrView) {
		t.Errorf("%s: Rows = %v; want ErrView", when, err)
	}
	if err := v.Scan(viewKind, 1, eid.ID{}, src); !errors.Is(err, ecd.ErrView) {
		t.Errorf("%s: Scan = %v; want ErrView", when, err)
	}
	if err := v.Log(0, func(uint64, int64, ecd.Deed) error { called = true; return nil }); !errors.Is(err, ecd.ErrView) {
		t.Errorf("%s: Log = %v; want ErrView", when, err)
	}
	dst := []byte("dst")
	if got, ok, err := v.Body(id, 1, dst); !errors.Is(err, ecd.ErrView) || ok || string(got) != "dst" {
		t.Errorf("%s: Body = %q, %v, %v; want \"dst\", false, ErrView", when, got, ok, err)
	}
	if called || s.calls != 0 {
		t.Errorf("%s: %d reads reached the snapshot, a callback called %v; want none", when, s.calls, called)
	}
	if v.Seq() != s.seq {
		t.Errorf("%s: Seq = %d; want %d", when, v.Seq(), s.seq)
	}
}

// TestViewRows holds Rows' checks of its ids: an eid of another kind is refused before the callback or the snapshot
// is reached, and the snapshot receives the ids sorted and unique in a slice of the View's own, the caller's unchanged.
func TestViewRows(t *testing.T) {
	t.Run("another kind refused", func(t *testing.T) {
		a, _, _, x, s := viewFixture(t)
		called := false
		err := ecd.RunView(s, func(v *ecd.View) error {
			return v.Rows(viewKind, []eid.ID{a, x}, func(ecd.RowSource) error { called = true; return nil })
		})
		if err == nil || errors.Is(err, ecd.ErrView) {
			t.Errorf("Rows with an eid of another kind = %v; want a refusal", err)
		}
		if called || s.calls != 0 {
			t.Errorf("Rows with an eid of another kind reached the snapshot %d times, the callback %v; want neither",
				s.calls, called)
		}
	})
	t.Run("sorted, unique, cloned", func(t *testing.T) {
		a, b, c, _, s := viewFixture(t)
		in := []eid.ID{c, a, b, a, c}
		keep := slices.Clone(in)
		var rows []ecd.Row
		err := ecd.RunView(s, func(v *ecd.View) error {
			return v.Rows(viewKind, in, func(src ecd.RowSource) error { rows = drain(t, src); return nil })
		})
		if err != nil {
			t.Fatalf("Rows: %v", err)
		}
		if want := []eid.ID{a, b, c}; !slices.Equal(s.ids, want) {
			t.Errorf("the snapshot received ids %v; want %v", s.ids, want)
		}
		if !slices.Equal(in, keep) {
			t.Errorf("Rows changed the caller's ids to %v; want %v", in, keep)
		}
		var got []string
		for _, r := range rows {
			got = append(got, string(r.Value))
		}
		if want := []string{"aa", "bb", "b2", "cc"}; !slices.Equal(got, want) {
			t.Errorf("Rows yielded %q; want %q", got, want)
		}
	})
	t.Run("empty ids", func(t *testing.T) {
		_, _, _, _, s := viewFixture(t)
		var rows []ecd.Row
		err := ecd.RunView(s, func(v *ecd.View) error {
			return v.Rows(viewKind, nil, func(src ecd.RowSource) error { rows = drain(t, src); return nil })
		})
		if err != nil || len(rows) != 0 {
			t.Errorf("Rows with no id = %d rows, %v; want none and nil", len(rows), err)
		}
	})
}

// TestViewScan holds Scan's check of after: the zero after and an after of kind k reach the snapshot; an after of
// another kind is refused before the callback or the snapshot is reached.
func TestViewScan(t *testing.T) {
	a, _, _, x, s := viewFixture(t)
	var got []string
	err := ecd.RunView(s, func(v *ecd.View) error {
		for _, after := range []eid.ID{{}, a} {
			if err := v.Scan(viewKind, 1, after, func(src ecd.RowSource) error {
				for _, r := range drain(t, src) {
					got = append(got, string(r.Value))
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if want := []string{"aa", "bb", "cc", "bb", "cc"}; !slices.Equal(got, want) {
		t.Errorf("Scan from the zero after, then from a, yielded %q; want %q", got, want)
	}

	s.calls = 0
	called := false
	err = ecd.RunView(s, func(v *ecd.View) error {
		return v.Scan(viewKind, 1, x, func(ecd.RowSource) error { called = true; return nil })
	})
	if err == nil || errors.Is(err, ecd.ErrView) {
		t.Errorf("Scan after an eid of another kind = %v; want a refusal", err)
	}
	if called || s.calls != 0 {
		t.Errorf("Scan after an eid of another kind reached the snapshot %d times, the callback %v; want neither",
			s.calls, called)
	}
}

// TestViewLog holds that Log hands the snapshot's deeds of seqs above after and at most the view's seq to f, with
// their commit times, 0 for unknown.
func TestViewLog(t *testing.T) {
	_, b, c, _, s := viewFixture(t)
	type got struct {
		seq uint64
		ms  int64
		id  eid.ID
	}
	var all []got
	err := ecd.RunView(s, func(v *ecd.View) error {
		return v.Log(1, func(seq uint64, ms int64, d ecd.Deed) error {
			all = append(all, got{seq, ms, d.ID})
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if want := []got{{2, 0, b}, {3, 300, c}}; !slices.Equal(all, want) {
		t.Errorf("Log(1) = %v; want %v", all, want)
	}
}
