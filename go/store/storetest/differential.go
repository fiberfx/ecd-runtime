package storetest

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// diffSteps is the number of Commits of one seeded history.
const diffSteps = 60

// Differential runs, for each seed, one deterministic random history of Commits through a fresh store of a and a
// fresh store of b, each made with the suite's catalog, and fails at the first difference between them, naming the
// seed and the step. Each seed is a subtest named "seed-N". A history is 60 Commits of 0 to 5 deeds, drawn from a PCG source seeded by the seed: spawns
// with sets, sets of the 8-byte components 1 and 2, of the tag 3 and of the body 9 of 0 to 4,096 bytes, unsets,
// destroys, a deed with the eid of a committed deed or of an earlier deed of the same Commit, deeds with a trace id
// and a span id, deeds with no op, and ops that the state refuses: a set on a never-spawned eid, any op on a destroyed
// one, a spawn of a live one, and a destroy and a set of one eid in one deed. The generator keeps the state that the
// outcomes of a's Commits built, so a history reaches every shape of entity. After each Commit, the seqs and the
// outcomes of a and b must be equal; after the last, one view of each must answer the same seq, the same Log(0) byte
// for byte, the same Rows of every entity of the history, the same Scan of every component in each kind and the same
// Body of every component of every entity, and each log one commit time per seq; the same views are compared after
// the 30th Commit too, so a difference that a later Commit overwrites is still found. b is the store under test and a
// the reference, as SQLite is.
func Differential(t *testing.T, a, b Factory, seeds []int64) {
	if a == nil || b == nil {
		t.Fatal("storetest: Differential with a nil Factory")
	}
	if len(seeds) == 0 {
		t.Fatal("storetest: Differential with no seed")
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			differential(t, a(t, catalog()), b(t, catalog()), seed)
		})
	}
}

// differential runs the history of seed through sa and sb.
func differential(t *testing.T, sa, sb store.Store, seed int64) {
	g := &gen{
		t:    t,
		rng:  rand.New(rand.NewPCG(uint64(seed), 0x5eed_c0de)),
		live: map[eid.ID]map[ecd.CID]bool{},
		gone: map[eid.ID]bool{},
	}
	for step := 1; step <= diffSteps; step++ {
		deeds := g.commit()
		outA, outB := make([]ecd.Outcome, len(deeds)), make([]ecd.Outcome, len(deeds))
		seqA, errA := sa.Commit(bg, copyDeeds(deeds), outA)
		seqB, errB := sb.Commit(bg, copyDeeds(deeds), outB)
		if errA != nil || errB != nil {
			t.Fatalf("seed %d, step %d: Commit of %d deeds: %v against %v", seed, step, len(deeds), errA, errB)
		}
		if seqA != seqB || !slices.Equal(outA, outB) {
			t.Fatalf("seed %d, step %d: Commit of %d deeds: seq %d, outcomes %v against seq %d, outcomes %v", seed, step,
				len(deeds), seqA, outA, seqB, outB)
		}
		g.settle(deeds, outA)
		if step == diffSteps/2 {
			if why := diff(capture(t, sa, g.ents), capture(t, sb, g.ents)); why != "" {
				t.Fatalf("seed %d, after step %d: %s", seed, step, why)
			}
		}
	}
	pa, pb := capture(t, sa, g.ents), capture(t, sb, g.ents)
	if why := diff(pa, pb); why != "" {
		t.Fatalf("seed %d, after step %d: %s", seed, diffSteps, why)
	}
	for _, p := range []struct {
		what string
		log  []logged
	}{{"a", pa.log}, {"b", pb.log}} {
		if why := times(p.log); why != "" {
			t.Fatalf("seed %d, after step %d: the log of %s: %s", seed, diffSteps, p.what, why)
		}
	}
	if len(pa.log) == 0 {
		t.Fatalf("seed %d: the history committed no deed", seed)
	}
}

// gen draws the Commits of one history. ents holds every entity eid it minted, in mint order, spawned or not; alive
// holds the live ones in the order they were spawned, live their components and gone the destroyed ones, as the
// committed deeds built them; deeds holds the eids of the committed deeds.
type gen struct {
	t     *testing.T
	rng   *rand.Rand
	m     minter
	ents  []eid.ID
	alive []eid.ID
	live  map[eid.ID]map[ecd.CID]bool
	gone  map[eid.ID]bool
	deeds []eid.ID
}

// kinds are the kinds of the entities of a history; bbb is Touched, which a store does not know.
var kinds = []ecd.Kind{kindAll, kindTouch, kindOther}

// entity mints a new entity eid of a random kind.
func (g *gen) entity() eid.ID {
	id := g.m.mint(g.t, kinds[g.rng.IntN(len(kinds))].Kind)
	g.ents = append(g.ents, id)
	return id
}

// value returns a value of component c: 8 random bytes for 1 and 2, nil for the tag 3, and for the body 9 a random
// body of 0 to 4,096 bytes, of length 0 one time in eight.
func (g *gen) value(c ecd.CID) []byte {
	n := 8
	switch c {
	case cidMark:
		return nil
	case cidText:
		n = g.rng.IntN(4097)
		if g.rng.IntN(8) == 0 {
			n = 0
		}
	}
	v := make([]byte, n)
	for i := range v {
		v[i] = byte(g.rng.Uint32())
	}
	return v
}

// cid returns a random component of the suite.
func (g *gen) cid() ecd.CID { return cids[g.rng.IntN(len(cids))] }

// pick returns a random eid of ids, which must not be empty.
func (g *gen) pick(ids []eid.ID) eid.ID { return ids[g.rng.IntN(len(ids))] }

// action returns the ops of one action of a deed. An action that needs a live or a destroyed entity, and finds none,
// spawns a new one.
func (g *gen) action() []ecd.Op {
	r := g.rng.IntN(16)
	gone := g.goneList()
	switch {
	case r < 5 || (r < 12 && len(g.alive) == 0) || (r >= 13 && r < 15 && len(gone) == 0):
		e := g.entity()
		o := ops(spawnOp(e))
		for range g.rng.IntN(4) {
			c := g.cid()
			o = append(o, setOp(e, c, g.value(c)))
		}
		return o
	case r < 9:
		e, c := g.pick(g.alive), g.cid()
		return ops(setOp(e, c, g.value(c)))
	case r < 10:
		return ops(unsetOp(g.pick(g.alive), g.cid()))
	case r < 11:
		return ops(destroyOp(g.pick(g.alive)))
	case r < 12:
		e, c := g.pick(g.alive), g.cid()
		switch g.rng.IntN(3) {
		case 0:
			return ops(spawnOp(e))
		case 1:
			return ops(destroyOp(e), setOp(e, c, g.value(c)))
		}
		return ops(destroyOp(e), spawnOp(e))
	case r < 13:
		c := g.cid()
		return ops(setOp(g.entity(), c, g.value(c)))
	case r < 15:
		e, c := g.pick(gone), g.cid()
		switch g.rng.IntN(4) {
		case 0:
			return ops(spawnOp(e))
		case 1:
			return ops(setOp(e, c, g.value(c)))
		case 2:
			return ops(unsetOp(e, c))
		}
		return ops(destroyOp(e))
	}
	return nil
}

// goneList returns the destroyed entities in mint order.
func (g *gen) goneList() []eid.ID {
	var l []eid.ID
	for _, id := range g.ents {
		if g.gone[id] {
			l = append(l, id)
		}
	}
	return l
}

// commit draws the deeds of one Commit: 0 to 5, each with a new eid and its index as Ord, one in sixteen with the eid
// of a committed deed and one in sixteen with the eid of an earlier deed of the Commit, one in eight with a trace id
// and a span id, and 0 to 3 actions.
func (g *gen) commit() []ecd.Deed {
	n := g.rng.IntN(6)
	ds := make([]ecd.Deed, n)
	for i := range ds {
		d := ecd.Deed{ID: g.m.mint(g.t, deedKind), Ord: uint32(i)}
		switch r := g.rng.IntN(16); {
		case r == 0 && len(g.deeds) > 0:
			d.ID = g.pick(g.deeds)
		case r == 1 && i > 0:
			d.ID = ds[g.rng.IntN(i)].ID
		}
		if g.rng.IntN(8) == 0 {
			d.TraceID, d.SpanID = g.trace()
		}
		for range g.rng.IntN(4) {
			d.Ops = append(d.Ops, g.action()...)
		}
		ds[i] = d
	}
	return ds
}

// trace returns a random trace id and span id, neither zero.
func (g *gen) trace() (ecd.TraceID, ecd.SpanID) {
	var tb [16]byte
	var sb [8]byte
	for i := range tb {
		tb[i] = byte(g.rng.Uint32())
	}
	for i := range sb {
		sb[i] = byte(g.rng.Uint32())
	}
	tb[0], sb[0] = tb[0]|1, sb[0]|1
	tr, err := ecd.TraceIDFromBytes(tb[:])
	if err != nil {
		g.t.Fatalf("TraceIDFromBytes: %v", err)
	}
	sp, err := ecd.SpanIDFromBytes(sb[:])
	if err != nil {
		g.t.Fatalf("SpanIDFromBytes: %v", err)
	}
	return tr, sp
}

// settle applies the deeds that out answers Committed to the generator's state, in slice order and each deed's ops
// in list order, as a store applies them.
func (g *gen) settle(ds []ecd.Deed, out []ecd.Outcome) {
	for i, d := range ds {
		if out[i] != ecd.Committed {
			continue
		}
		g.deeds = append(g.deeds, d.ID)
		for _, op := range d.Ops {
			e := op.Entity
			switch op.Code {
			case ecd.OpSpawn:
				if !g.gone[e] && g.live[e] == nil {
					g.live[e] = map[ecd.CID]bool{}
					g.alive = append(g.alive, e)
				}
			case ecd.OpSet:
				if c := g.live[e]; c != nil {
					c[op.CID] = true
				}
			case ecd.OpUnset:
				delete(g.live[e], op.CID)
			case ecd.OpDestroy:
				if g.live[e] != nil {
					delete(g.live, e)
					g.gone[e] = true
					g.alive = slices.DeleteFunc(g.alive, func(id eid.ID) bool { return id == e })
				}
			}
		}
	}
}
