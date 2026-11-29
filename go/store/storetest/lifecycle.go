package storetest

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// closed is row ST-12: a call after Close answers ErrClosed. After a Commit at seq 1, Close returns nil. Then a Commit
// of one deed answers it Unknown and returns 0 and an error that matches store.ErrClosed, and so does CommitAt of an
// Importer; a View answers such an error without calling its callback; a Hydrate answers one and leaves the model
// engine at seq 0 with aaa Cold. Violating case: before Close the same View succeeds at seq 1.
func closed(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, val(12, 1)))), outcomes(ecd.Committed), 1)
	if seq := seqOf(t, s); seq != 1 {
		t.Fatalf("a View before Close: seq %d; want 1", seq)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	deeds := m.deeds(t, ops(spawnOp(f)))
	out := outcomes(ecd.Committed)
	if seq, err := s.Commit(bg, deeds, out); !errors.Is(err, store.ErrClosed) || seq != 0 || out[0] != ecd.Unknown {
		t.Fatalf("Commit after Close: seq %d, %v, %v; want 0, Unknown and an error that matches ErrClosed", seq, out,
			err)
	}
	if im, ok := s.(store.Importer); ok {
		out[0] = ecd.Committed
		if seq, err := im.CommitAt(bg, 2, 0, deeds, out); !errors.Is(err, store.ErrClosed) || seq != 0 ||
			out[0] != ecd.Unknown {
			t.Fatalf("CommitAt after Close: seq %d, %v, %v; want 0, Unknown and an error that matches ErrClosed", seq,
				out, err)
		}
	}
	called := false
	if err := s.View(bg, func(*ecd.View) error {
		called = true
		return nil
	}); !errors.Is(err, store.ErrClosed) || called {
		t.Fatalf("View after Close: %v, callback called %v; want an error that matches ErrClosed and no call", err,
			called)
	}
	en := newModel(t, catalog())
	if _, err := s.Hydrate(bg, en, catalog()); !errors.Is(err, store.ErrClosed) || en.At() != 0 ||
		en.State(kindAll) != ecd.Cold {
		t.Fatalf("Hydrate after Close: %v, At() %d, aaa %v; want an error that matches ErrClosed, 0 and Cold", err,
			en.At(), en.State(kindAll))
	}
}

// hydrate is row ST-13: Hydrate of every All kind of a catalog into the reference model engine, from one read at the
// store's seq. At seq 3 the store holds, of kind aaa, P with component 1, T with only the tag 3, B with only the body
// 9 and D destroyed; of kind ccc, Q with component 2; of the Touched kind bbb, U with component 1. Hydrate returns 3,
// the view's seq; the model is at seq 3 with aaa and ccc Warm and 3 entities of aaa and 1 of ccc; P and Q answer
// their values, T its tag and B its body, each held with no byte, D answers ErrAbsent and U ErrMiss, as Hydrate loads
// no Touched kind. A catalog with no All kind brings a new model to seq 3 with no kind loaded. Violating case: a
// catalog that leaves component 2 undeclared makes the kind ccc fail: Hydrate answers an error that matches
// ecd.ErrOp, and ccc stays Cold, as it was.
func hydrate(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	p, tg, b, d := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	q, u := m.mint(t, kindOther.Kind), m.mint(t, kindTouch.Kind)
	vp, vq := val(13, 1), val(13, 2)
	commitWant(t, s, "spawn P, T, B, D and Q", m.deeds(t,
		ops(spawnOp(p), setOp(p, cidOne, vp), spawnOp(tg), setOp(tg, cidMark, nil)),
		ops(spawnOp(b), setOp(b, cidText, text('h', 1000)), spawnOp(d), setOp(d, cidOne, val(13, 3))),
		ops(spawnOp(q), setOp(q, cidTwo, vq))),
		outcomes(ecd.Committed, ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "spawn U", m.deeds(t, ops(spawnOp(u), setOp(u, cidOne, val(13, 4)))), outcomes(ecd.Committed), 2)
	commitWant(t, s, "destroy D", m.deeds(t, ops(destroyOp(d))), outcomes(ecd.Committed), 3)

	cat := catalog()
	en := newModel(t, cat)
	seq, err := s.Hydrate(bg, en, cat)
	if err != nil || seq != 3 || seq != seqOf(t, s) || en.At() != 3 {
		t.Fatalf("Hydrate: seq %d, At() %d, %v; want 3, the view's seq, and 3", seq, en.At(), err)
	}
	if en.State(kindAll) != ecd.Warm || en.State(kindOther) != ecd.Warm {
		t.Fatalf("after Hydrate: aaa %v, ccc %v; want both Warm", en.State(kindAll), en.State(kindOther))
	}
	if na, nc := entities(en, kindAll), entities(en, kindOther); na != 3 || nc != 1 {
		t.Fatalf("after Hydrate: %d entities of aaa and %d of ccc; want 3 and 1", na, nc)
	}
	for _, g := range []struct {
		what string
		id   eid.ID
		cid  ecd.CID
		want []byte
	}{{"P's component 1", p, cidOne, vp}, {"Q's component 2", q, cidTwo, vq}, {"T's tag", tg, cidMark, nil},
		{"B's body", b, cidText, nil}} {
		if v, err := en.Get(g.id, g.cid, nil); err != nil || !bytes.Equal(v, g.want) {
			t.Fatalf("Get of %s: %x, %v; want %x and nil", g.what, v, err, g.want)
		}
	}
	if v, err := en.Get(d, cidOne, nil); !errors.Is(err, ecd.ErrAbsent) {
		t.Fatalf("Get of the destroyed D: %x, %v; want an error that matches ErrAbsent", v, err)
	}
	if v, err := en.Get(u, cidOne, nil); !errors.Is(err, ecd.ErrMiss) {
		t.Fatalf("Get of U of the Touched kind: %x, %v; want an error that matches ErrMiss", v, err)
	}

	touched := &ecd.Catalog{Components: cat.Components, Kinds: []ecd.KindDef{cat.Kinds[1]}}
	start := newModel(t, touched)
	if seq, err := s.Hydrate(bg, start, touched); err != nil || seq != 3 || start.At() != 3 {
		t.Fatalf("Hydrate of a catalog with no All kind: seq %d, At() %d, %v; want 3, 3 and nil", seq, start.At(), err)
	}

	missing := catalog()
	missing.Components = slices.DeleteFunc(missing.Components, func(c ecd.ComponentDef) bool { return c.CID == cidTwo })
	bad := newModel(t, missing)
	if _, err := s.Hydrate(bg, bad, missing); !errors.Is(err, ecd.ErrOp) || bad.State(kindOther) != ecd.Cold {
		t.Fatalf("Hydrate with component 2 undeclared: %v, ccc %v; want an error that matches ErrOp and ccc Cold", err,
			bad.State(kindOther))
	}
}

// entities returns the Entities of kind k in the Stats of en, and -1 when the Stats name no Warm kind k.
func entities(en ecd.Engine, k ecd.Kind) int64 {
	for _, ks := range en.Stats().Kinds {
		if ks.Kind == k && ks.State == ecd.Warm {
			return ks.Entities
		}
	}
	return -1
}

// reopenState is row ST-15: what a store keeps through a reopen: its state, its seq and its log, as TestFlushReopen
// holds it for SQLite. At seqs 1 to 3 the store commits a group of mixed outcomes, with a body, a tag, a componentless
// entity and an entity destroyed at seq 3. After Reopen, the store answers the same seq, the same Log(0) byte for
// byte, the same Rows of every entity, Scans of every component and Bodies. Violating case: the destroyed eid's spawn
// is still Refused, a committed deed's eid still answers Conflict, and the next committing Commit returns seq 4.
// Skipped when Options.Reopen is nil.
func reopenState(t *testing.T, open Factory, o Options) {
	needReopen(t, o)
	s := open(t, catalog())
	m := &minter{}
	a, b, c, d, e := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindOther.Kind),
		m.mint(t, kindAll.Kind)
	ids := []eid.ID{a, b, c, d, e}
	first := m.deeds(t,
		ops(spawnOp(a), setOp(a, cidOne, val(15, 1)), setOp(a, cidMark, nil)),
		ops(setOp(e, cidOne, val(15, 2))),
		ops(spawnOp(b), setOp(b, cidText, text('r', 5000))),
		ops(spawnOp(c)))
	commitWant(t, s, "a mixed group", first, outcomes(ecd.Committed, ecd.Refused, ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "spawn D and E", m.deeds(t, ops(spawnOp(d), setOp(d, cidTwo, val(15, 3))),
		ops(spawnOp(e), setOp(e, cidOne, val(15, 4)))), outcomes(ecd.Committed, ecd.Committed), 2)
	commitWant(t, s, "destroy E", m.deeds(t, ops(destroyOp(e))), outcomes(ecd.Committed), 3)
	before := capture(t, s, ids)

	s = o.Reopen(t, s)
	if why := diff(capture(t, s, ids), before); why != "" {
		t.Fatalf("the reopened store against the store before Close: %s", why)
	}
	commitWant(t, s, "a spawn of the destroyed E", m.deeds(t, ops(spawnOp(e))), outcomes(ecd.Refused), 0)
	commitWant(t, s, "deed A again", copyDeeds(first[:1]), outcomes(ecd.Conflict), 0)
	commitWant(t, s, "a set on C", m.deeds(t, ops(setOp(c, cidTwo, val(15, 5)))), outcomes(ecd.Committed), 4)
}

// reopenHydrate is row ST-16: Hydrate after a reopen, at the reopened store's seq, as TestRefusedAtomic holds it for
// SQLite. X is spawned and destroyed at seqs 1 and 2; deed A spawns P and sets it, and deed B spawns Q, sets it and
// sets the destroyed X, so A is Committed and B Refused at seq 3. After Reopen, Hydrate into a new model engine
// returns 3; P answers its value and Q ErrAbsent. Violating case: a later spawn of Q commits at seq 4. Skipped when
// Options.Reopen is nil.
func reopenHydrate(t *testing.T, open Factory, o Options) {
	needReopen(t, o)
	s := open(t, catalog())
	m := &minter{}
	x, p, q := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn X", m.deeds(t, ops(spawnOp(x), setOp(x, cidOne, val(16, 1)))), outcomes(ecd.Committed), 1)
	commitWant(t, s, "destroy X", m.deeds(t, ops(destroyOp(x))), outcomes(ecd.Committed), 2)
	vp, vq := val(16, 2), val(16, 3)
	commitWant(t, s, "deeds A and B", m.deeds(t, ops(spawnOp(p), setOp(p, cidOne, vp)),
		ops(spawnOp(q), setOp(q, cidOne, vq), setOp(x, cidOne, val(16, 4)))), outcomes(ecd.Committed, ecd.Refused), 3)

	s = o.Reopen(t, s)
	cat := catalog()
	en := newModel(t, cat)
	if seq, err := s.Hydrate(bg, en, cat); err != nil || seq != 3 || en.At() != 3 {
		t.Fatalf("Hydrate after Reopen: seq %d, At() %d, %v; want 3, 3 and nil", seq, en.At(), err)
	}
	if v, err := en.Get(p, cidOne, nil); err != nil || !bytes.Equal(v, vp) {
		t.Fatalf("Get(P, 1) after Reopen: %x, %v; want %x", v, err, vp)
	}
	if v, err := en.Get(q, cidOne, nil); !errors.Is(err, ecd.ErrAbsent) {
		t.Fatalf("Get(Q, 1) after Reopen: %x, %v; want an error that matches ErrAbsent", v, err)
	}
	commitWant(t, s, "spawn Q", m.deeds(t, ops(spawnOp(q), setOp(q, cidOne, vq))), outcomes(ecd.Committed), 4)
}

// class is row ST-17: Class names one of the classes D0 to D3, and the same one on every call, before and after a
// Commit. Violating case: a value above D3 prints as "class(N)", which the row refuses.
func class(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	c := s.Class()
	if c > store.D3 {
		t.Fatalf("Class: %v; want one of D0 to D3", c)
	}
	e := m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e))), outcomes(ecd.Committed), 1)
	if got := s.Class(); got != c {
		t.Fatalf("Class after a Commit: %v; want %v, as before it", got, c)
	}
}
