package storetest

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// viewOneSeq is row ST-05: a view at one seq across a commit, which never blocks the writer. E, with component 1 and
// the body 9, and G, with component 1, are spawned at seq 1. Inside a view at seq 1, a Commit sets a new value of E's
// component 1 and of its body, spawns F and destroys G, and returns seq 2; the view then still answers seq 1: Rows of
// E, F and G and a Scan of 1 yield the old values of E and G, a Scan of 9 and Body yield E's old body, and Log(0)
// yields the deed of seq 1 alone. Violating case: a view begun after the Commit answers seq 2 with the new values,
// F's among them, and no row of G.
func viewOneSeq(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e, g, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	oldE, oldG, oldT := val(5, 1), val(5, 2), text('o', 200)
	newE, newF, newT := val(5, 3), val(5, 4), text('n', 300)
	commitWant(t, s, "spawn E and G", m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, oldE), setOp(e, cidText, oldT)),
		ops(spawnOp(g), setOp(g, cidOne, oldG))), outcomes(ecd.Committed, ecd.Committed), 1)
	late := m.deeds(t, ops(setOp(e, cidOne, newE), setOp(e, cidText, newT)), ops(spawnOp(f), setOp(f, cidOne, newF)),
		ops(destroyOp(g)))
	oldRows := []storedRow{{id: e, cid: cidOne, value: oldE}, {id: e, cid: cidText, value: oldT}, {id: g, cid: cidOne,
		value: oldG}}
	oldScan := []storedRow{{id: e, cid: cidOne, value: oldE}, {id: g, cid: cidOne, value: oldG}}
	err := s.View(bg, func(v *ecd.View) error {
		if at := v.Seq(); at != 1 {
			return fmt.Errorf("the view's seq before the Commit: %d; want 1", at)
		}
		if err := commitCheck(s, "the Commit inside the view", late,
			outcomes(ecd.Committed, ecd.Committed, ecd.Committed), 2); err != nil {
			return err
		}
		if got := v.Seq(); got != 1 {
			return fmt.Errorf("the view's seq after the Commit: %d; want 1", got)
		}
		rows, err := rowsIn(v, kindAll, []eid.ID{e, f, g})
		if err != nil {
			return fmt.Errorf("Rows: %w", err)
		}
		if !sameRows(rows, oldRows) {
			return fmt.Errorf("Rows of E, F and G after the Commit: %v; want %v", rows, oldRows)
		}
		scan, err := scanIn(v, kindAll, cidOne)
		if err != nil {
			return fmt.Errorf("Scan of 1: %w", err)
		}
		if !sameRows(scan, oldScan) {
			return fmt.Errorf("Scan of 1 after the Commit: %v; want %v", scan, oldScan)
		}
		scan, err = scanIn(v, kindAll, cidText)
		if err != nil {
			return fmt.Errorf("Scan of 9: %w", err)
		}
		if want := []storedRow{{id: e, cid: cidText, value: oldT}}; !sameRows(scan, want) {
			return fmt.Errorf("Scan of 9 after the Commit: %v; want E's old body", scan)
		}
		var seqs []uint64
		if err := v.Log(0, func(seq uint64, _ int64, _ ecd.Deed) error {
			seqs = append(seqs, seq)
			return nil
		}); err != nil {
			return fmt.Errorf("Log: %w", err)
		}
		if !slices.Equal(seqs, []uint64{1, 1}) {
			return fmt.Errorf("Log(0) after the Commit yields the seqs %v; want [1 1]", seqs)
		}
		b, ok, err := v.Body(e, cidText, nil)
		if err != nil || !ok || !bytes.Equal(b, oldT) {
			return fmt.Errorf("Body(E, 9) after the Commit: %d bytes, %v, %v; want the %d bytes of the old body", len(b),
				ok, err, len(oldT))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if seq := seqOf(t, s); seq != 2 {
		t.Fatalf("a view after the Commit: seq %d; want 2", seq)
	}
	newRows := []storedRow{{id: e, cid: cidOne, value: newE}, {id: e, cid: cidText, value: newT}, {id: f, cid: cidOne,
		value: newF}}
	if got := rowsOf(t, s, kindAll, e, f, g); !sameRows(got, newRows) {
		t.Fatalf("Rows of E, F and G in a view after the Commit: %v; want %v", got, newRows)
	}
	if b, ok := bodyOf(t, s, e, cidText, nil); !ok || !bytes.Equal(b, newT) {
		t.Fatalf("Body(E, 9) in a view after the Commit: %d bytes, %v; want the %d bytes of the new body", len(b), ok,
			len(newT))
	}
}

// logOrder is row ST-06: Log in seq order, then Ord order, with one commit time per seq, as TestReplayLog and TestLog
// hold it for SQLite. Three Commits hold three deeds of Ords 5, 1 and 3 in that slice order; one deed with a trace id
// and a span id; two deeds of Ords 0 and 1. Log(0) yields six deeds: the three of seq 1 in the Ord order 1, 3, 5,
// then the deed of seq 2 with its trace id and span id, then the two of seq 3, each byte for byte, with a commit time
// of 0 or more that every deed of one seq shares. Violating case: Log(1) yields only the three deeds above seq 1,
// Log(3) and Log(9) none.
func logOrder(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	a, b, c, d, e := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindOther.Kind),
		m.mint(t, kindAll.Kind)
	one := m.deeds(t, ops(spawnOp(a), setOp(a, cidOne, val(6, 1))), ops(spawnOp(b)),
		ops(spawnOp(c), setOp(c, cidMark, nil)))
	one[0].Ord, one[1].Ord, one[2].Ord = 5, 1, 3
	commitWant(t, s, "three deeds of Ords 5, 1 and 3", one, outcomes(ecd.Committed, ecd.Committed, ecd.Committed), 1)
	trace, err := ecd.ParseTraceID("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("ParseTraceID: %v", err)
	}
	span, err := ecd.ParseSpanID("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("ParseSpanID: %v", err)
	}
	two := m.deeds(t, ops(spawnOp(d), setOp(d, cidTwo, val(6, 2))))
	two[0].TraceID, two[0].SpanID = trace, span
	commitWant(t, s, "a deed with a trace id and a span id", two, outcomes(ecd.Committed), 2)
	three := m.deeds(t, ops(spawnOp(e)), ops(setOp(a, cidOne, val(6, 3)), unsetOp(c, cidMark)))
	commitWant(t, s, "two deeds", three, outcomes(ecd.Committed, ecd.Committed), 3)

	want := []logged{{seq: 1, deed: one[1]}, {seq: 1, deed: one[2]}, {seq: 1, deed: one[0]}, {seq: 2, deed: two[0]},
		{seq: 3, deed: three[0]}, {seq: 3, deed: three[1]}}
	got := readLog(t, s, 0)
	sameLog(t, "Log(0)", got, want)
	if len(got) > 3 && (got[3].deed.TraceID != trace || got[3].deed.SpanID != span) {
		t.Fatalf("the deed of seq 2: trace id %v, span id %v; want %v, %v", got[3].deed.TraceID, got[3].deed.SpanID,
			trace, span)
	}
	if why := times(got); why != "" {
		t.Fatalf("Log(0): %s", why)
	}
	sameLog(t, "Log(1)", readLog(t, s, 1), want[3:])
	for _, after := range []uint64{3, 9} {
		if l := readLog(t, s, after); len(l) != 0 {
			t.Fatalf("Log(%d) of a store at seq 3: %d deeds; want none", after, len(l))
		}
	}
}

// readFidelity is row ST-07: what the reads answer of each shape of entity, read through Rows, Scan and Body. Of kind
// aaa, A is never spawned; B holds only the body 9, of 70,000 bytes; C is alive with no component value; D held
// component 1 and is destroyed; E holds the body 9 of length 0; G holds component 1 and the tag 3. Rows of all six
// yield B's body whole, C's presence row (S4), CID 0 and no value, E's empty body and G's two rows, in eid order and
// then CID order, and none of A and D.
// Scans of 9, 3 and 1 yield B and E, G's tag with no byte, and G alone. Body answers B's body appended to the dst it
// is given; an empty value with true for E's body and G's tag, which append nothing to dst; no value for G's
// component 2, and for component 1 of A, C and D. Violating case: the store tells the componentless C from the
// absent A and the destroyed D by its state: a set on C commits, a set on A or D is Refused; and G, once both its
// values are unset, is alive with its presence row alone, so a set on it commits.
func readFidelity(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	a, b, c, d, e, g := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind),
		m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	tb, vg := text('b', 70_000), val(7, 1)
	commitWant(t, s, "spawn B, C, D, E and G", m.deeds(t,
		ops(spawnOp(b), setOp(b, cidText, tb)),
		ops(spawnOp(c)),
		ops(spawnOp(d), setOp(d, cidOne, val(7, 2))),
		ops(spawnOp(e), setOp(e, cidText, []byte{})),
		ops(spawnOp(g), setOp(g, cidOne, vg), setOp(g, cidMark, nil))),
		outcomes(ecd.Committed, ecd.Committed, ecd.Committed, ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "destroy D", m.deeds(t, ops(destroyOp(d))), outcomes(ecd.Committed), 2)

	want := []storedRow{{id: b, cid: cidText, value: tb}, {id: c}, {id: e, cid: cidText},
		{id: g, cid: cidOne, value: vg}, {id: g, cid: cidMark}}
	if got := rowsOf(t, s, kindAll, g, e, d, c, b, a); !sameRows(got, want) {
		t.Fatalf("Rows of A, B, C, D, E and G: %v; want %v", got, want)
	}
	for _, sc := range []struct {
		cid  ecd.CID
		want []storedRow
	}{
		{cidText, []storedRow{{id: b, cid: cidText, value: tb}, {id: e, cid: cidText}}},
		{cidMark, []storedRow{{id: g, cid: cidMark}}},
		{cidOne, []storedRow{{id: g, cid: cidOne, value: vg}}},
		{cidTwo, nil},
	} {
		if got := scanOf(t, s, kindAll, sc.cid); !sameRows(got, sc.want) {
			t.Fatalf("Scan of %d: %v; want %v", sc.cid, got, sc.want)
		}
	}
	dst := []byte("dst:")
	if got, ok := bodyOf(t, s, b, cidText, dst); !ok || !bytes.Equal(got, append([]byte("dst:"), tb...)) {
		t.Fatalf("Body(B, 9) onto %q: %d bytes, %v; want %q and B's %d bytes", dst, len(got), ok, dst, len(tb))
	}
	for _, empty := range []struct {
		id  eid.ID
		cid ecd.CID
	}{{e, cidText}, {g, cidMark}} {
		if got, ok := bodyOf(t, s, empty.id, empty.cid, dst); !ok || !bytes.Equal(got, []byte("dst:")) {
			t.Fatalf("Body(%v, %d) of a value of length 0: %q, %v; want %q and true", empty.id, empty.cid, got, ok, dst)
		}
	}
	for _, none := range []struct {
		what string
		id   eid.ID
		cid  ecd.CID
	}{{"G's component 2", g, cidTwo}, {"the absent A", a, cidOne}, {"the componentless C", c, cidOne},
		{"the destroyed D", d, cidOne}, {"B's component 1", b, cidOne}} {
		if got, ok := bodyOf(t, s, none.id, none.cid, dst); ok || !bytes.Equal(got, []byte("dst:")) {
			t.Fatalf("Body of %s: %q, %v; want %q and false", none.what, got, ok, dst)
		}
	}

	commitWant(t, s, "a set on the absent A", m.deeds(t, ops(setOp(a, cidOne, val(7, 3)))), outcomes(ecd.Refused), 0)
	commitWant(t, s, "a set on the destroyed D", m.deeds(t, ops(setOp(d, cidOne, val(7, 4)))), outcomes(ecd.Refused), 0)
	commitWant(t, s, "a set on the componentless C", m.deeds(t, ops(setOp(c, cidOne, val(7, 5)))),
		outcomes(ecd.Committed), 3)
	commitWant(t, s, "unset G's values", m.deeds(t, ops(unsetOp(g, cidOne), unsetOp(g, cidMark))),
		outcomes(ecd.Committed), 4)
	if got := rowsOf(t, s, kindAll, g); !sameRows(got, []storedRow{{id: g}}) {
		t.Fatalf("Rows of G with both its values unset: %v; want its presence row alone", got)
	}
	commitWant(t, s, "a set on G with no value", m.deeds(t, ops(setOp(g, cidTwo, val(7, 6)))), outcomes(ecd.Committed), 5)
}

// nested is row ST-08: a View or a Hydrate inside a view's callback answers ErrNested at once, as TestNested and row
// V26-10 hold it for SQLite. Inside a view of a store at seq 1, a View answers an error that matches store.ErrNested
// without calling its callback, and a Hydrate into a new model engine answers one with the engine unchanged, at seq 0
// with aaa Cold; inside the callback of a Scan of that view, a View answers it too. Violating case: once the view
// returned, a View and a Hydrate succeed, so the guard is released.
func nested(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e := m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, val(8, 1)))), outcomes(ecd.Committed), 1)
	en := newModel(t, catalog())
	inner := func() error {
		called := false
		err := s.View(bg, func(*ecd.View) error {
			called = true
			return nil
		})
		if !errors.Is(err, store.ErrNested) || called {
			return fmt.Errorf("a View inside a view: %v, callback called %v; want an error that matches ErrNested and "+
				"no call", err, called)
		}
		return nil
	}
	err := s.View(bg, func(v *ecd.View) error {
		if err := inner(); err != nil {
			return err
		}
		_, err := s.Hydrate(bg, en, catalog())
		if !errors.Is(err, store.ErrNested) {
			return fmt.Errorf("a Hydrate inside a view: %v; want an error that matches ErrNested", err)
		}
		if en.At() != 0 || en.State(kindAll) != ecd.Cold {
			return fmt.Errorf("the engine after a Hydrate inside a view: At() %d, aaa %v; want 0 and Cold", en.At(),
				en.State(kindAll))
		}
		return v.Scan(kindAll, cidOne, eid.ID{}, func(ecd.RowSource) error {
			if err := inner(); err != nil {
				return fmt.Errorf("inside a Scan's callback: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if seq := seqOf(t, s); seq != 1 {
		t.Fatalf("a View after the view returned: seq %d; want 1", seq)
	}
	if seq, err := s.Hydrate(bg, en, catalog()); err != nil || seq != 1 || en.At() != 1 {
		t.Fatalf("a Hydrate after the view returned: seq %d, At() %d, %v; want 1, 1 and nil", seq, en.At(), err)
	}
}

// callbackError is row ST-09: a callback's error comes back == itself, never wrapped, as row V26-13 holds it for
// SQLite. A sentinel returned from the callback of View, and from the callbacks of Rows, Scan and Log inside a view, is
// the very error that View returns. Violating case: a Log whose callback fails stops after its first call, of the
// three deeds it would yield.
func callbackError(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E and F", m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, val(9, 1))), ops(spawnOp(f),
		setOp(f, cidOne, val(9, 2)))), outcomes(ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "set E", m.deeds(t, ops(setOp(e, cidTwo, val(9, 3)))), outcomes(ecd.Committed), 2)
	errStop := errors.New("storetest: stop")
	calls := 0
	for _, c := range []struct {
		what string
		f    func(v *ecd.View) error
	}{
		{"View", func(*ecd.View) error { return errStop }},
		{"Rows", func(v *ecd.View) error {
			return v.Rows(kindAll, []eid.ID{e, f}, func(ecd.RowSource) error { return errStop })
		}},
		{"Scan", func(v *ecd.View) error {
			return v.Scan(kindAll, cidOne, eid.ID{}, func(ecd.RowSource) error { return errStop })
		}},
		{"Log", func(v *ecd.View) error {
			return v.Log(0, func(uint64, int64, ecd.Deed) error {
				calls++
				return errStop
			})
		}},
	} {
		if err := s.View(bg, c.f); err != errStop {
			t.Fatalf("an error of the callback of %s: View returned %v; want %v itself", c.what, err, errStop)
		}
	}
	if calls != 1 {
		t.Fatalf("a Log whose callback fails: %d calls; want 1", calls)
	}
}
