package storetest

import (
	"errors"
	"math/rand/v2"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// rebuildSteps is the number of Commits of the history of row ST-20 after its first seq.
const rebuildSteps = 40

// rebuild is row ST-20: Rebuild from the store under test into a new store of the same Factory.
func rebuild(t *testing.T, open Factory, _ Options) { Rebuild(t, open, open) }

// Rebuild builds a history on a store of from and rebuilds it into a new store of to, through
// store.Rebuild(ctx, v.Log, dst, nil) inside one view of the source, and fails unless the rebuild keeps every seq,
// eid, Ord, trace id, span id and commit time; row ST-20 runs it with one Factory, and a store's module runs it across
// two, as SQLite into mem and mem into SQLite. The history is seq 1, a traced deed that spawns E with component 1 and
// the body 9, committed by CommitAt with the time knownMs, then 40 Commits of the seeded generator of Differential
// (seed 20): mixed outcomes, several deeds in one seq, deeds with no op, tags, bodies, unsets and destroys. Rebuild
// must return the source's seq, and one view of the rebuilt store must answer the same seq, Log(0) byte for byte with
// the same commit time per deed, knownMs at seq 1, and the same Rows, Scans and Bodies of every entity of the history.
// Violating cases: a rebuild into a store of to that holds a deed is refused with an error that matches
// store.ErrSeq, and a rebuild into one whose catalog does not declare the body 9 is refused with one that matches
// store.ErrCatalog, leaving that store at seq 0. It skips when a store of from or to is not a store.Importer.
func Rebuild(t *testing.T, from, to Factory) {
	t.Helper()
	if from == nil || to == nil {
		t.Fatal("storetest: Rebuild with a nil Factory")
	}
	src := from(t, catalog())
	sim := importer(t, src)
	g := &gen{
		t:    t,
		rng:  rand.New(rand.NewPCG(20, 0x5eed_c0de)),
		live: map[eid.ID]map[ecd.CID]bool{},
		gone: map[eid.ID]bool{},
	}
	e := g.m.mint(t, kindAll.Kind)
	g.ents = append(g.ents, e)
	tr, sp := g.trace()
	d := ecd.Deed{ID: g.m.mint(t, deedKind), TraceID: tr, SpanID: sp}
	d.Ops = ops(spawnOp(e), setOp(e, cidOne, val(20, 1)), setOp(e, cidText, text('r', 700)))
	first := []ecd.Deed{d}
	out := make([]ecd.Outcome, 1)
	if seq, err := sim.CommitAt(bg, 1, knownMs, copyDeeds(first), out); err != nil || seq != 1 ||
		out[0] != ecd.Committed {
		t.Fatalf("CommitAt(1) of the history's first deed: seq %d, %v, %v; want 1, Committed", seq, out, err)
	}
	g.settle(first, out)
	for step := 1; step <= rebuildSteps; step++ {
		deeds := g.commit()
		out := make([]ecd.Outcome, len(deeds))
		if _, err := src.Commit(bg, copyDeeds(deeds), out); err != nil {
			t.Fatalf("step %d: Commit of %d deeds: %v", step, len(deeds), err)
		}
		g.settle(deeds, out)
	}
	source := capture(t, src, g.ents)
	if source.seq < 2 {
		t.Fatalf("the history reached seq %d; want more than one seq", source.seq)
	}

	dst := to(t, catalog())
	importer(t, dst)
	seq, err := rebuildOf(src, dst)
	if err != nil || seq != source.seq {
		t.Fatalf("Rebuild of the history: seq %d, %v; want %d, nil", seq, err, source.seq)
	}
	rebuilt := capture(t, dst, g.ents)
	if why := diff(rebuilt, source); why != "" {
		t.Fatalf("the rebuilt store against the source: %s", why)
	}
	if why := sameTimes(rebuilt.log, source.log); why != "" {
		t.Fatalf("the rebuilt store's times against the source's: %s", why)
	}
	if why := times(rebuilt.log); why != "" {
		t.Fatalf("the rebuilt store's log: %s", why)
	}
	if rebuilt.log[0].ms != knownMs {
		t.Fatalf("the rebuilt store's seq 1 has the commit time %d; want %d", rebuilt.log[0].ms, knownMs)
	}

	held := to(t, catalog())
	x := g.m.mint(t, kindAll.Kind)
	hd := []ecd.Deed{{ID: g.m.mint(t, deedKind), Ops: ops(spawnOp(x))}}
	commitWant(t, held, "a deed in the destination", hd, outcomes(ecd.Committed), 1)
	if _, err := rebuildOf(src, held); !errors.Is(err, store.ErrSeq) {
		t.Fatalf("Rebuild into a store that holds a deed: %v; want an error that matches ErrSeq", err)
	}

	narrow := catalog()
	narrow.Components = narrow.Components[:3] // 1, 2 and the tag 3: no body 9
	bare := to(t, narrow)
	if _, err := rebuildOf(src, bare); !errors.Is(err, store.ErrCatalog) {
		t.Fatalf("Rebuild into a store with no body 9 in its catalog: %v; want an error that matches ErrCatalog", err)
	}
	if got := seqOf(t, bare); got != 0 {
		t.Fatalf("after the refused Rebuild, the destination is at seq %d; want 0", got)
	}
}

// rebuildOf runs store.Rebuild(bg, v.Log, dst, nil) inside one view v of src and returns its seq and its error.
func rebuildOf(src store.Viewer, dst store.Store) (uint64, error) {
	var seq uint64
	err := src.View(bg, func(v *ecd.View) error {
		var err error
		seq, err = store.Rebuild(bg, v.Log, dst, nil)
		return err
	})
	return seq, err
}
