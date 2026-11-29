package rt_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// The tests of this file are the rows of story 48 (rung 24): a component names an entity that the same buffer spawns.
// Component 4 is eid-typed, 16 bytes; components 1 and 2 hold 8 bytes and 3 is a tag, as in testCatalog.
const cidLink ecd.CID = 4

// linkCatalog is testCatalog with the eid-typed component 4.
func linkCatalog() *ecd.Catalog {
	cat := testCatalog()
	cat.Components = append(cat.Components, ecd.ComponentDef{CID: cidLink, Name: "link", Form: ecd.Component, Size: 16})
	return cat
}

// newLinkHarness is newHarness over linkCatalog.
func newLinkHarness(t *testing.T, ec engineCase) *harness {
	t.Helper()
	cat := linkCatalog()
	en, err := ec.open(cat)
	if err != nil {
		t.Fatalf("%s: New: %v", ec.name, err)
	}
	t.Cleanup(func() { en.Close() })
	if err := en.Hydrate(kindAll, 0, emptyRows{}); err != nil {
		t.Fatalf("%s: Hydrate: %v", ec.name, err)
	}
	h := &harness{eng: &countEngine{Engine: en}, minter: &countMinter{}, store: &fakeStore{}}
	h.run, err = rt.New(rt.Config{Catalog: cat, Engine: h.eng, Minter: h.minter, Committer: h.store, DeedKind: deedKind})
	if err != nil {
		t.Fatalf("rt.New: %v", err)
	}
	return h
}

// TestSetRef holds criterion A1 of story 48: a buffer that spawns a course and three lessons, each lesson's component
// 4 set by SetRef to the course's placeholder, and the course's set to an entity that exists, commits one deed whose
// ops hold the eid minted for the course, which the engine then answers; a SetRef of a spawn to itself commits too.
// TestSetRefBad holds the bad input.
func TestSetRef(t *testing.T) {
	for _, ec := range engineCases {
		t.Run(ec.name, func(t *testing.T) {
			h := newLinkHarness(t, ec)
			a := h.register(t, 0, "a")
			// An entity that exists, committed by a first flush.
			old := a.Spawn(kindAll)
			a.Set(old, cidOne, val(0, 0, 0))
			oldID, err := h.flush(t).Spawned(old)
			if err != nil {
				t.Fatalf("Spawned: %v", err)
			}

			course := a.Spawn(kindAll)
			a.Set(course, cidOne, val(0, 1, 0))
			var lessons []rt.Ref
			for range 3 {
				l := a.Spawn(kindAll)
				a.SetRef(l, cidLink, course)
				lessons = append(lessons, l)
			}
			a.SetRef(course, cidLink, rt.Of(oldID))
			res := h.flush(t)
			courseID, err := res.Spawned(course)
			if err != nil {
				t.Fatalf("Spawned(course): %v", err)
			}
			// The violating half: the placeholder itself is no eid, so a value that held it would differ.
			if courseID == (eid.ID{}) {
				t.Fatal("the course was minted the zero eid")
			}
			deeds := h.store.last(t).deeds
			if len(deeds) != 1 || len(res.Deeds) != 1 {
				t.Fatalf("the flush committed %d deeds; want 1, the course and its lessons", len(deeds))
			}
			var links int
			for _, op := range deeds[0].Ops {
				if op.CID != cidLink {
					continue
				}
				links++
				want := courseID
				if op.Entity == courseID {
					want = oldID
				}
				if !bytes.Equal(op.Value, want[:]) {
					t.Errorf("the set of component 4 of %v holds %x; want the eid %v", op.Entity, op.Value, want)
				}
			}
			if links != 4 {
				t.Errorf("the deed holds %d sets of component 4; want 4", links)
			}
			for i, l := range lessons {
				id, err := res.Spawned(l)
				if err != nil {
					t.Fatalf("Spawned(lesson %d): %v", i, err)
				}
				got, err := h.eng.Get(id, cidLink, nil)
				if err != nil || !bytes.Equal(got, courseID[:]) {
					t.Errorf("lesson %d: the engine answers %x, %v for component 4; want the course %v", i, got, err,
						courseID)
				}
			}

			c := a.Spawn(kindAll)
			a.SetRef(c, cidLink, c)
			res = h.flush(t)
			if id, err := res.Spawned(c); err != nil {
				t.Errorf("a SetRef to its own spawn: Spawned %v, %v; want its eid", id, err)
			} else if got, _ := h.eng.Get(id, cidLink, nil); !bytes.Equal(got, id[:]) {
				t.Errorf("a SetRef to its own spawn holds %x; want %v", got, id)
			}
		})
	}
}

// linkFixture is a harness over linkCatalog whose system a, at stage 0, has committed the entities old and stale in a
// first flush, beside system b at stage 1. The flush runs on the goroutine of the test that builds the fixture, which
// owns the Runtime in a build with the tag ecrdebug.
type linkFixture struct {
	h              *harness
	a, b           *rt.Buffer
	old            rt.Ref // the placeholder of old, issued before the first flush
	oldID, staleID eid.ID
}

func newLinkFixture(t *testing.T) *linkFixture {
	t.Helper()
	f := &linkFixture{h: newLinkHarness(t, engineCases[1])}
	f.a, f.b = f.h.register(t, 0, "a"), f.h.register(t, 1, "b")
	f.old = f.a.Spawn(kindAll)
	f.a.Set(f.old, cidOne, val(0, 0, 0))
	stale := f.a.Spawn(kindAll)
	f.a.Set(stale, cidOne, val(0, 0, 1))
	res := f.h.flush(t)
	var err error
	if f.oldID, err = res.Spawned(f.old); err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	if f.staleID, err = res.Spawned(stale); err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	return f
}

// badLink is one bad input of TestSetRefBad: the records, the prefix of the refusal (the records dropped, by stage)
// and the text it must hold, which names the record and the component.
type badLink struct {
	name   string
	record func(f *linkFixture)
	prefix string
	named  string
}

// refuseLinks records each case on a new fixture, in order, and checks that its flush is refused with ErrRef as the
// case states, every buffer empty and nothing minted, committed or applied; then that a good SetRef commits, since a
// refusal is the flush's.
func refuseLinks(t *testing.T, cases []badLink) {
	f := newLinkFixture(t)
	h := f.h
	for _, tc := range cases {
		mints, calls, applies, at := h.minter.calls, h.store.calls, h.eng.applies, h.eng.At()
		tc.record(f)
		_, err := h.run.Flush(context.Background())
		refused(t, tc.name, err, rt.ErrRef, tc.prefix, f.a, f.b)
		if err != nil && !strings.Contains(err.Error(), tc.named) {
			t.Errorf("%s: Flush answered %q; want it to name %q", tc.name, err, tc.named)
		}
		if h.minter.calls != mints || h.store.calls != calls || h.eng.applies != applies || h.eng.At() != at {
			t.Errorf("%s: %d mints, %d commits, %d applies and At() %d after the refusal; want %d, %d, %d and %d",
				tc.name, h.minter.calls, h.store.calls, h.eng.applies, h.eng.At(), mints, calls, applies, at)
		}
	}
	f.a.SetRef(rt.Of(f.oldID), cidLink, rt.Of(f.staleID))
	h.flush(t)
	if got, err := h.eng.Get(f.oldID, cidLink, nil); err != nil || !bytes.Equal(got, f.staleID[:]) {
		t.Errorf("after the refusals: component 4 of the entity holds %x, %v; want %v", got, err, f.staleID)
	}
}

// TestSetRefBad holds the bad input of story 48: a SetRef whose target is a placeholder of another buffer, of an
// earlier flush or the zero Ref (case foreign), an entity that a Destroy of the same buffer names, by placeholder or by
// eid (case destroyed), or whose component is not eid-typed, a tag or not declared (case type), refuses the flush
// with ErrRef naming the record and the component, drops every collected buffer's records, and mints, commits and
// applies nothing. A refusal is the flush's: the next flush of a good SetRef commits.
func TestSetRefBad(t *testing.T) {
	t.Run("foreign", func(t *testing.T) {
		refuseLinks(t, []badLink{
			{"placeholder of another buffer", func(f *linkFixture) {
				q := f.a.Spawn(kindAll)
				l := f.b.Spawn(kindAll)
				f.b.SetRef(l, cidLink, q)
			}, "rt: flush refused: dropped stage 0 records 1, stage 1 records 2: ", `system "b" record 1: component 4: `},
			{"placeholder of an earlier flush", func(f *linkFixture) {
				l := f.a.Spawn(kindAll)
				f.a.SetRef(l, cidLink, f.old)
			}, "rt: flush refused: dropped stage 0 records 2: ", `system "a" record 1: component 4: `},
			{"zero Ref", func(f *linkFixture) {
				l := f.a.Spawn(kindAll)
				f.a.SetRef(l, cidLink, rt.Ref{})
			}, "rt: flush refused: dropped stage 0 records 2: ", `system "a" record 1: component 4: `},
		})
	})
	t.Run("destroyed", func(t *testing.T) {
		refuseLinks(t, []badLink{
			{"placeholder that the buffer destroys", func(f *linkFixture) {
				c := f.a.Spawn(kindAll)
				l := f.a.Spawn(kindAll)
				f.a.SetRef(l, cidLink, c)
				f.a.Destroy(c)
			}, "rt: flush refused: dropped stage 0 records 4: ", `system "a" record 2: component 4: `},
			{"entity that the buffer destroys", func(f *linkFixture) {
				f.a.SetRef(rt.Of(f.oldID), cidLink, rt.Of(f.staleID))
				f.a.Destroy(rt.Of(f.staleID))
			}, "rt: flush refused: dropped stage 0 records 2: ", `system "a" record 0: component 4: `},
		})
	})
	t.Run("type", func(t *testing.T) {
		refuseLinks(t, []badLink{
			{"component of 8 bytes", func(f *linkFixture) {
				c := f.a.Spawn(kindAll)
				l := f.a.Spawn(kindAll)
				f.a.SetRef(l, cidOne, c)
			}, "rt: flush refused: dropped stage 0 records 3: ", `system "a" record 2: component 1: not eid-typed`},
			{"tag", func(f *linkFixture) {
				c := f.a.Spawn(kindAll)
				f.a.SetRef(c, cidMark, c)
			}, "rt: flush refused: dropped stage 0 records 2: ", `system "a" record 1: component 3: not eid-typed`},
			{"undeclared component", func(f *linkFixture) {
				c := f.a.Spawn(kindAll)
				f.a.SetRef(c, cidNone, c)
			}, "rt: flush refused: dropped stage 0 records 2: ", `system "a" record 1: component 9: not declared`},
		})
	})
}
