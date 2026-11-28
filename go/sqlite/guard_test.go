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
	"github.com/fiberfx/ecd-runtime/go/rt"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// within runs fn on a goroutine of its own and returns its error, and fails the test when fn has not returned after
// 3 s: a nested read that waits for the reader connection never returns.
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

// call is one store call that a test runs inside a read, or as the read.
type call struct {
	name string
	run  func(f func() error) error // runs the call; a read calls f from its callback, and returns what f returns
}

// reads are the reads of src that take a callback: Rows, Scan, Log and LogTime, each of which calls f once.
func reads(src interface {
	typedSource
	Log(uint64, func(uint64, ecd.Deed) error) error
	LogTime(uint64, func(uint64, int64, ecd.Deed) error) error
}, e eid.ID) []call {
	once := func(f func() error) func() error {
		done := false
		return func() error {
			if done {
				return nil
			}
			done = true
			return f()
		}
	}
	return []call{
		{"Rows", func(f func() error) error {
			return src.Rows(kindAll, []eid.ID{e}, func(uint64, ecd.RowSource) error { return f() })
		}},
		{"Scan", func(f func() error) error {
			return src.Scan(kindAll, cidOne, eid.ID{}, func(uint64, ecd.RowSource) error { return f() })
		}},
		{"Log", func(f func() error) error {
			g := once(f)
			return src.Log(0, func(uint64, ecd.Deed) error { return g() })
		}},
		{"LogTime", func(f func() error) error {
			g := once(f)
			return src.LogTime(0, func(uint64, int64, ecd.Deed) error { return g() })
		}},
	}
}

// inner is every read of src as a call that ignores f, with Body.
func inner(src interface {
	typedSource
	Log(uint64, func(uint64, ecd.Deed) error) error
	LogTime(uint64, func(uint64, int64, ecd.Deed) error) error
}, e eid.ID) []call {
	nothing := func() error { return nil }
	var cs []call
	for _, c := range reads(src, e) {
		cs = append(cs, call{c.name, func(func() error) error { return c.run(nothing) }})
	}
	return append(cs, call{"Body", func(func() error) error {
		_, _, _, err := src.Body(e, cidOne, nil)
		return err
	}})
}

// TestNested holds criterion A1 of story 47: on the store and on a reader, a call of Rows, Scan, Log, LogTime or Body,
// and of the store's Hydrate, from the callback of Rows, Scan, Log or LogTime of the same store answers, at once, an
// error that matches ErrNested and names the call, and the outer read returns it as f's error; a Commit from each
// callback commits and the outer read returns nil. Violating case: the same calls after the outer read returns
// succeed, so the guard is released, and a read of another store from the callback succeeds.
func TestNested(t *testing.T) {
	path, s := newStore(t)
	m := &countMinter{}
	e := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
		[]rt.Outcome{rt.Committed}, 1)
	en := openEngine(t, engineCases[0], storeCatalog())
	r := openReader(t, path)
	_, other := newStore(t)

	stores := []struct {
		name  string
		outer []call
		inner []call
	}{
		{"store", reads(s, e), append(inner(s, e), call{"Hydrate", func(func() error) error {
			_, err := s.Hydrate(en, &ecd.Catalog{})
			return err
		}})},
		{"reader", reads(r, e), inner(r, e)},
	}
	for _, st := range stores {
		for _, out := range st.outer {
			for _, in := range st.inner {
				what := fmt.Sprintf("%s: %s inside %s", st.name, in.name, out.name)
				err := within(t, what, func() error { return out.run(func() error { return in.run(nil) }) })
				named := strings.Contains(strings.ReplaceAll(fmt.Sprint(err), " ", ""), strings.ToLower(in.name))
				if !errors.Is(err, sqlite.ErrNested) || !named {
					t.Errorf("%s: %v; want an error that names it and matches ErrNested", what, err)
				}
				if err := within(t, what+", after", func() error { return in.run(nil) }); err != nil {
					t.Errorf("%s after the outer read: %v; want it to succeed", in.name, err)
				}
			}
			if err := within(t, st.name+": a read of another store inside "+out.name, func() error {
				return out.run(func() error { return other.Rows(kindAll, nil, func(uint64, ecd.RowSource) error { return nil }) })
			}); err != nil {
				t.Errorf("%s: a read of another store inside %s: %v; want nil", st.name, out.name, err)
			}
		}
	}

	seq := uint64(1)
	for _, out := range reads(s, e) {
		seq++
		f := m.must(t, kindAll.Kind)
		deeds := deedsOf(t, m, ops(spawnOp(f), setOp(f, cidOne, val(int(seq), 0, 1))))
		err := within(t, "Commit inside "+out.name, func() error {
			return out.run(func() error {
				res := make([]rt.Outcome, 1)
				got, err := s.Commit(deeds, res)
				if err == nil && (got != seq || res[0] != rt.Committed) {
					err = fmt.Errorf("seq %d, outcome %v; want %d, Committed", got, res[0], seq)
				}
				return err
			})
		})
		if err != nil {
			t.Errorf("Commit inside the store's %s: %v; want it to commit and the read to return nil", out.name, err)
		}
	}
	if l := readLog(t, s, 1); len(l) != 4 {
		t.Errorf("Log(1) after the Commits inside the reads: %d deeds; want 4", len(l))
	}
}

// TestLogTime holds criterion A3 of story 47: LogTime yields what Log yields, the same seqs and deeds in the same
// order, each with the Unix milliseconds of its commit, which lies between the clock read before and after that
// Commit and which every deed of one transaction shares; LogTime(after) starts after the seq after, and Log is
// unchanged. Violating case: two commits 20 ms apart carry two different times.
func TestLogTime(t *testing.T) {
	_, s := newStore(t)
	m := &countMinter{}
	a, b, c := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
	t0 := time.Now().UnixMilli()
	commitWant(t, s, "spawn A and B", deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 1))),
		ops(spawnOp(b), setOp(b, cidOne, val(1, 0, 2)))), []rt.Outcome{rt.Committed, rt.Committed}, 1)
	t1 := time.Now().UnixMilli()
	time.Sleep(20 * time.Millisecond)
	t2 := time.Now().UnixMilli()
	commitWant(t, s, "spawn C", deedsOf(t, m, ops(spawnOp(c), setOp(c, cidOne, val(2, 0, 1)))),
		[]rt.Outcome{rt.Committed}, 2)
	t3 := time.Now().UnixMilli()

	var timed []logged
	var ms []int64
	err := s.LogTime(0, func(seq uint64, at int64, d ecd.Deed) error {
		timed = append(timed, logged{seq: seq, deed: copyDeeds([]ecd.Deed{d})[0]})
		ms = append(ms, at)
		return nil
	})
	if err != nil {
		t.Fatalf("LogTime(0): %v", err)
	}
	sameLog(t, "LogTime(0) against Log(0)", timed, readLog(t, s, 0))
	if len(ms) != 3 || ms[0] < t0 || ms[0] > t1 || ms[1] != ms[0] || ms[2] < t2 || ms[2] > t3 {
		t.Errorf("LogTime(0) times %v; want two equal times in [%d, %d] and one in [%d, %d]", ms, t0, t1, t2, t3)
	}
	if len(ms) == 3 && ms[2] == ms[0] {
		t.Errorf("LogTime(0): the commits 20 ms apart carry one time, %d", ms[0])
	}
	n := 0
	if err := s.LogTime(1, func(seq uint64, _ int64, _ ecd.Deed) error {
		n++
		if seq != 2 {
			t.Errorf("LogTime(1) yields seq %d; want 2 only", seq)
		}
		return nil
	}); err != nil || n != 1 {
		t.Errorf("LogTime(1): %d deeds, %v; want 1", n, err)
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
// refuses any other seq, lower, higher or 0, with an error that matches ErrSeq and names both seqs: it commits nothing,
// so the seq, the log and the state are unchanged, and answers every deed Unknown. With no deed it returns 0 and nil.
// A replay of a store's Log into a new store, one CommitAt per seq, keeps every eid and seq; a replay that misses a
// seq is refused at the next one, with nothing of it committed. Violating case: the same replay through Commit
// commits the later deeds at shifted seqs, today's silent shift.
func TestCommitAt(t *testing.T) {
	_, s := newStore(t)
	m := &countMinter{}
	a, b := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
	first := deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 1))))
	out := make([]rt.Outcome, 1)
	if seq, err := s.CommitAt(1, first, out); err != nil || seq != 1 || out[0] != rt.Committed {
		t.Fatalf("CommitAt(1) on a new store: seq %d, %v, %v; want 1, Committed", seq, out, err)
	}
	second := deedsOf(t, m, ops(spawnOp(b), setOp(b, cidOne, val(2, 0, 1))))
	for _, want := range []uint64{0, 1, 3, 9} {
		out[0] = rt.Committed
		seq, err := s.CommitAt(want, second, out)
		if !errors.Is(err, sqlite.ErrSeq) || seq != 0 || out[0] != rt.Unknown ||
			!strings.Contains(fmt.Sprint(err), fmt.Sprintf("expected seq is %d and the transaction's seq 2", want)) {
			t.Errorf("CommitAt(%d) on a store at seq 1: seq %d, %v, %v; want 0, Unknown and an error that names "+
				"both seqs and matches ErrSeq", want, seq, out, err)
		}
		if l := readLog(t, s, 1); len(l) != 0 {
			t.Errorf("after CommitAt(%d) was refused, Log(1) yields %d deeds; want none", want, len(l))
		}
		if _, b, ok, err := s.Body(b, cidOne, nil); ok || err != nil {
			t.Errorf("after CommitAt(%d) was refused, Body(B, 1): %v, %v, %v; want no value", want, b, ok, err)
		}
	}
	if seq, err := s.CommitAt(7, nil, nil); seq != 0 || err != nil {
		t.Errorf("CommitAt(7) of no deed: %d, %v; want 0, nil", seq, err)
	}
	if seq, err := s.CommitAt(2, second, out); err != nil || seq != 2 || out[0] != rt.Committed {
		t.Fatalf("CommitAt(2) on a store at seq 1: seq %d, %v, %v; want 2, Committed", seq, out, err)
	}
	c := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn C", deedsOf(t, m, ops(spawnOp(c), setOp(c, cidOne, val(3, 0, 1)))),
		[]rt.Outcome{rt.Committed}, 3)

	log := groups(t, s)
	if len(log) != 3 {
		t.Fatalf("the source log holds %d seqs; want 3", len(log))
	}
	_, replay := newStore(t)
	for _, g := range log {
		res := make([]rt.Outcome, len(g.deeds))
		if seq, err := replay.CommitAt(g.seq, g.deeds, res); err != nil || seq != g.seq {
			t.Fatalf("replay CommitAt(%d): seq %d, %v", g.seq, seq, err)
		}
	}
	sameLog(t, "the replayed log", readLog(t, replay, 0), readLog(t, s, 0))

	// A replay that misses seq 2 stops at seq 3.
	_, gap := newStore(t)
	res := make([]rt.Outcome, 1)
	if seq, err := gap.CommitAt(1, log[0].deeds, res); err != nil || seq != 1 {
		t.Fatalf("gap replay CommitAt(1): seq %d, %v", seq, err)
	}
	if seq, err := gap.CommitAt(3, log[2].deeds, res); !errors.Is(err, sqlite.ErrSeq) || seq != 0 {
		t.Errorf("gap replay CommitAt(3) on a store at seq 1: seq %d, %v; want 0 and ErrSeq", seq, err)
	}
	if l := readLog(t, gap, 0); len(l) != 1 {
		t.Errorf("the gap replay's log holds %d deeds; want the deed of seq 1 alone", len(l))
	}

	// The violating half: through Commit, the deed of seq 3 commits at seq 2.
	_, shift := newStore(t)
	commitWant(t, shift, "Commit of seq 1", log[0].deeds, []rt.Outcome{rt.Committed}, 1)
	commitWant(t, shift, "Commit of seq 3 after a gap", log[2].deeds, []rt.Outcome{rt.Committed}, 2)
	if l := readLog(t, shift, 1); len(l) != 1 || l[0].seq != 2 || !slices.Equal(l[0].deed.ID[:], log[2].deeds[0].ID[:]) {
		t.Errorf("Commit after a gap: Log(1) %v; want the deed of seq 3 at seq 2", l)
	}
}
