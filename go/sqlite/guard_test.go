package sqlite_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// within runs fn on a goroutine of its own and returns its error, and fails the test when fn has not returned after
// 3 s: a nested view that waits for the reader connection never returns.
func within(t *testing.T, what string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatalf("%s: still waiting after 3 s", what)
		return nil
	}
}

// reads are the reads of a view that take a callback, Rows, Scan and Log, each a call inside one view of src that
// calls f from the read's callback, once, and returns what f returns.
func reads(src store.Viewer, e eid.ID) []struct {
	name string
	run  func(f func() error) error
} {
	view := func(read func(v *ecd.View, f func() error) error) func(f func() error) error {
		return func(f func() error) error {
			return src.View(bg, func(v *ecd.View) error { return read(v, f) })
		}
	}
	return []struct {
		name string
		run  func(f func() error) error
	}{
		{"Rows", view(func(v *ecd.View, f func() error) error {
			return v.Rows(kindAll, []eid.ID{e}, func(ecd.RowSource) error { return f() })
		})},
		{"Scan", view(func(v *ecd.View, f func() error) error {
			return v.Scan(kindAll, cidOne, eid.ID{}, func(ecd.RowSource) error { return f() })
		})},
		{"Log", view(func(v *ecd.View, f func() error) error {
			done := false
			return v.Log(0, func(uint64, int64, ecd.Deed) error {
				if done {
					return nil
				}
				done = true
				return f()
			})
		})},
	}
}

// TestNested holds criterion A1 of story 47 as the view keeps it: from the callback of Rows, Scan and Log inside a
// view of the store, a Commit commits and the view returns nil, and a view of another store succeeds; the store's own
// View and Hydrate from those callbacks answer ErrNested (TestView, row V26-10). Violating case: the log after the
// views holds every deed the callbacks committed.
func TestNested(t *testing.T) {
	_, s := newStore(t)
	m := &countMinter{}
	e := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
		[]ecd.Outcome{ecd.Committed}, 1)
	_, other := newStore(t)

	seq := uint64(1)
	for _, out := range reads(s, e) {
		seq++
		f := m.must(t, kindAll.Kind)
		deeds := deedsOf(t, m, ops(spawnOp(f), setOp(f, cidOne, val(int(seq), 0, 1))))
		err := within(t, "Commit inside "+out.name, func() error {
			return out.run(func() error {
				res := make([]ecd.Outcome, 1)
				got, err := s.Commit(bg, deeds, res)
				if err == nil && (got != seq || res[0] != ecd.Committed) {
					err = fmt.Errorf("seq %d, outcome %v; want %d, Committed", got, res[0], seq)
				}
				return err
			})
		})
		if err != nil {
			t.Errorf("Commit inside the store's %s: %v; want it to commit and the view to return nil", out.name, err)
		}
		if err := within(t, "a view of another store inside "+out.name, func() error {
			return out.run(func() error { return other.View(bg, func(*ecd.View) error { return nil }) })
		}); err != nil {
			t.Errorf("a view of another store inside %s: %v; want nil", out.name, err)
		}
	}
	if l := readLog(t, s, 1); len(l) != 3 {
		t.Errorf("Log(1) after the Commits inside the reads: %d deeds; want 3", len(l))
	}
}

// group is the deeds of one seq of a log, in ord order.
type group struct {
	seq   uint64
	deeds []ecd.Deed
}

// groups reads the log of s from seq 0 and returns its deeds by seq.
func groups(t *testing.T, s *sqlite.Store) []group {
	t.Helper()
	var gs []group
	for _, l := range readLog(t, s, 0) {
		if len(gs) == 0 || gs[len(gs)-1].seq != l.seq {
			gs = append(gs, group{seq: l.seq})
		}
		gs[len(gs)-1].deeds = append(gs[len(gs)-1].deeds, l.deed)
	}
	return gs
}

// TestCommitAt holds criterion A7 of story 47: CommitAt commits at the seq it expects, the store's seq plus one, and
// refuses any other seq, lower, higher or 0, with an error that matches ErrSeq and says which seq is missing, that the
// seq is already committed, or that no transaction has seq 0: it commits nothing, so the seq, the log and the state
// are unchanged, and answers every deed Unknown. With no deed it returns 0 and nil.
// A replay of a store's Log into a new store, one CommitAt per seq, keeps every eid and seq; a replay that misses a
// seq is refused at the next one, with nothing of it committed. Violating case: the same replay through Commit
// commits the later deeds at shifted seqs, today's silent shift.
func TestCommitAt(t *testing.T) {
	_, s := newStore(t)
	m := &countMinter{}
	a, b := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
	first := deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 1))))
	out := make([]ecd.Outcome, 1)
	if seq, err := s.CommitAt(bg, 1, 0, first, out); err != nil || seq != 1 || out[0] != ecd.Committed {
		t.Fatalf("CommitAt(1) on a new store: seq %d, %v, %v; want 1, Committed", seq, out, err)
	}
	second := deedsOf(t, m, ops(spawnOp(b), setOp(b, cidOne, val(2, 0, 1))))
	says := map[uint64]string{0: "no transaction has seq 0", 1: "seq 1 is already committed", 3: "seq 2 is missing",
		9: "seq 2 is missing"} // what the refusal of each want says on the store at seq 1
	for _, want := range []uint64{0, 1, 3, 9} {
		out[0] = ecd.Committed
		seq, err := s.CommitAt(bg, want, 0, second, out)
		if !errors.Is(err, store.ErrSeq) || seq != 0 || out[0] != ecd.Unknown ||
			!strings.Contains(fmt.Sprint(err), says[want]) {
			t.Errorf("CommitAt(%d) on a store at seq 1: seq %d, %v, %v; want 0, Unknown and an error that matches "+
				"ErrSeq and says %q", want, seq, out, err, says[want])
		}
		if l := readLog(t, s, 1); len(l) != 0 {
			t.Errorf("after CommitAt(%d) was refused, Log(1) yields %d deeds; want none", want, len(l))
		}
		if _, b, ok, err := bodyAt(s, b, cidOne, nil); ok || err != nil {
			t.Errorf("after CommitAt(%d) was refused, Body(B, 1): %v, %v, %v; want no value", want, b, ok, err)
		}
	}
	if seq, err := s.CommitAt(bg, 7, 0, nil, nil); seq != 0 || err != nil {
		t.Errorf("CommitAt(7) of no deed: %d, %v; want 0, nil", seq, err)
	}
	if seq, err := s.CommitAt(bg, 2, 0, second, out); err != nil || seq != 2 || out[0] != ecd.Committed {
		t.Fatalf("CommitAt(2) on a store at seq 1: seq %d, %v, %v; want 2, Committed", seq, out, err)
	}
	c := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn C", deedsOf(t, m, ops(spawnOp(c), setOp(c, cidOne, val(3, 0, 1)))),
		[]ecd.Outcome{ecd.Committed}, 3)

	log := groups(t, s)
	if len(log) != 3 {
		t.Fatalf("the source log holds %d seqs; want 3", len(log))
	}
	_, replay := newStore(t)
	for _, g := range log {
		res := make([]ecd.Outcome, len(g.deeds))
		if seq, err := replay.CommitAt(bg, g.seq, 0, g.deeds, res); err != nil || seq != g.seq {
			t.Fatalf("replay CommitAt(%d): seq %d, %v", g.seq, seq, err)
		}
	}
	sameLog(t, "the replayed log", readLog(t, replay, 0), readLog(t, s, 0))

	// A replay that misses seq 2 stops at seq 3.
	_, gap := newStore(t)
	res := make([]ecd.Outcome, 1)
	if seq, err := gap.CommitAt(bg, 1, 0, log[0].deeds, res); err != nil || seq != 1 {
		t.Fatalf("gap replay CommitAt(1): seq %d, %v", seq, err)
	}
	if seq, err := gap.CommitAt(bg, 3, 0, log[2].deeds, res); !errors.Is(err, store.ErrSeq) || seq != 0 {
		t.Errorf("gap replay CommitAt(3) on a store at seq 1: seq %d, %v; want 0 and ErrSeq", seq, err)
	}
	if l := readLog(t, gap, 0); len(l) != 1 {
		t.Errorf("the gap replay's log holds %d deeds; want the deed of seq 1 alone", len(l))
	}

	// The violating half: through Commit, the deed of seq 3 commits at seq 2.
	_, shift := newStore(t)
	commitWant(t, shift, "Commit of seq 1", log[0].deeds, []ecd.Outcome{ecd.Committed}, 1)
	commitWant(t, shift, "Commit of seq 3 after a gap", log[2].deeds, []ecd.Outcome{ecd.Committed}, 2)
	if l := readLog(t, shift, 1); len(l) != 1 || l[0].seq != 2 || !slices.Equal(l[0].deed.ID[:], log[2].deeds[0].ID[:]) {
		t.Errorf("Commit after a gap: Log(1) %v; want the deed of seq 3 at seq 2", l)
	}
}
