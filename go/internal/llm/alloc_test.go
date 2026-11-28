package llm_test

import (
	"iter"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
	"github.com/fiberfx/ecd-runtime/go/internal/llm"
)

// This file pins the allocations of the generated reads that lend a buffer of the pool readBufs to the engine, on the
// model and on Jacquard: Has of a component that a resident entity holds, and one step of Iter of a marked handle and
// of a declared query.
//
//	TestReadAllocs   Turn.Has of a resident entity's turn allocates 0 times (testing.AllocsPerRun), and so does a step
//	                 of Turn.Iter and of Billed.Iter: the allocations of a loop over the allocN entities less those of
//	                 a loop that stops after the first, over allocN-1. Skipped with the race detector, which drops
//	                 pooled buffers at random.

// allocN is the number of entities of kind cnv, each with a turn and a usage.
const allocN = 4

// raceEnabled is true in a build with the race detector (alloc_race_test.go).
var raceEnabled bool

// allocWarm returns an engine of llm.Catalog opened with open, closed when t ends, with kind cnv hydrated with allocN
// entities and kind arc hydrated empty, and the eids of the entities in eid order.
func allocWarm(t *testing.T, open func(*ecd.Catalog) (ecd.Engine, error)) (ecd.Engine, []eid.ID) {
	t.Helper()
	en, err := open(llm.Catalog())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { en.Close() })
	ids := make([]eid.ID, allocN)
	var rows []ecd.Row
	for i := range allocN {
		id, err := eid.FromParts(llm.System, llm.CodeCnv, g1Base+uint64(i), 1, 1)
		if err != nil {
			t.Fatalf("eid of entity %d: %v", i, err)
		}
		ids[i] = id
		turn := llm.TurnValue{Seq: uint32(i), Tokens: uint16(i)}
		usage := llm.UsageValue{Input: uint64(i), Cost: float64(i) / 2}
		rows = append(rows,
			ecd.Row{Entity: id, CID: llm.CIDTurn, Value: turn.Append(nil)},
			ecd.Row{Entity: id, CID: llm.CIDUsage, Value: usage.Append(nil)})
	}
	if err := en.Hydrate(llm.KindCnv, 1, &g1Rows{rows: rows}); err != nil {
		t.Fatalf("Hydrate(cnv): %v", err)
	}
	if err := en.Hydrate(llm.KindArc, 1, &g1Rows{}); err != nil {
		t.Fatalf("Hydrate(arc): %v", err)
	}
	return en, ids
}

// allocStep returns the allocations of one step of seq, which yields allocN entities: those of a loop over every
// entity less those of a loop that stops after the first, over allocN-1. The setup of a loop is in both and cancels.
func allocStep[V any](t *testing.T, name string, seq iter.Seq2[eid.ID, V]) float64 {
	t.Helper()
	n := 0
	for range seq {
		n++
	}
	if n != allocN {
		t.Fatalf("%s yields %d entities, want %d", name, n, allocN)
	}
	one := testing.AllocsPerRun(100, func() {
		for range seq {
			break
		}
	})
	all := testing.AllocsPerRun(100, func() {
		for range seq {
		}
	})
	return (all - one) / (allocN - 1)
}

// TestReadAllocs pins Has of a resident component and a step of Iter at 0 allocations on both engines.
func TestReadAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector drops pooled buffers at random")
	}
	engines := []struct {
		name string
		open func(*ecd.Catalog) (ecd.Engine, error)
	}{
		{"model", model.New},
		{"jacquard", jacquard.New},
	}
	for _, ec := range engines {
		t.Run(ec.name, func(t *testing.T) {
			en, ids := allocWarm(t, ec.open)
			id := ids[allocN/2]
			var ok bool
			var err error
			n := testing.AllocsPerRun(100, func() { ok, err = llm.Turn.Has(en, id) })
			if err != nil || !ok {
				t.Fatalf("Turn.Has answers %v and %v, want true and nil", ok, err)
			}
			if n != 0 {
				t.Errorf("Turn.Has of a resident entity allocates %v times, want 0", n)
			}

			turns, err := llm.Turn.Iter(en)
			if err != nil {
				t.Fatalf("Turn.Iter: %v", err)
			}
			if n := allocStep(t, "Turn.Iter", turns); n != 0 {
				t.Errorf("a step of Turn.Iter allocates %v times, want 0", n)
			}
			billed, err := llm.Billed.Iter(en)
			if err != nil {
				t.Fatalf("Billed.Iter: %v", err)
			}
			if n := allocStep(t, "Billed.Iter", billed); n != 0 {
				t.Errorf("a step of Billed.Iter allocates %v times, want 0", n)
			}
		})
	}
}
