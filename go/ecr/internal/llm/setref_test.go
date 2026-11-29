package llm

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/ecr/ecrtest"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
)

// TestSetRefHost is R31-11's host half (audit S5): the generated SetRef of the eid-typed component parent records a set
// of parent to the eid of the entity that target names: a placeholder of the same buffer, whose eid the flush writes
// once it has minted it, and an entity that exists, by its eid. The model and Jacquard both run it.
func TestSetRefHost(t *testing.T) {
	for _, ec := range []struct {
		name string
		open func(*ecr.Catalog) (ecr.Engine, error)
	}{
		{"model", ecrtest.NewModel},
		{"jacquard", jacquard.New},
	} {
		t.Run(ec.name, func(t *testing.T) {
			h := newHarness(t, ec.open)
			label, err := NewText16("eu")
			if err != nil {
				t.Fatalf("NewText16: %v", err)
			}
			v := CnvEntity{Turn: TurnValue{Seq: 1}, Usage: UsageValue{Label: label}}
			first := SpawnCnv(h.buf, v)
			second := SpawnCnv(h.buf, v)
			Parent.SetRef(h.buf, second, first) // a placeholder of this buffer, minted by the same flush
			res, err := h.run.Flush(bg)
			if err != nil {
				t.Fatalf("Flush: %v", err)
			}
			id1, err := res.Spawned(first)
			if err != nil {
				t.Fatalf("Spawned(first): %v", err)
			}
			id2, err := res.Spawned(second)
			if err != nil {
				t.Fatalf("Spawned(second): %v", err)
			}
			if p, ok, err := Parent.Get(h.eng, id2); err != nil || !ok || p != ParentValue(id1) {
				t.Errorf("Parent.Get of the second = %v, %v, %v, want %v, true, nil", p, ok, err, id1)
			}
			if p, ok, err := Parent.Get(h.eng, id1); err != nil || ok {
				t.Errorf("Parent.Get of the first = %v, %v, %v, want no parent", p, ok, err)
			}

			Parent.SetRef(h.buf, ecr.Of(id1), ecr.Of(id2)) // an entity that exists
			h.flush(t)
			if p, ok, err := Parent.Get(h.eng, id1); err != nil || !ok || p != ParentValue(id2) {
				t.Errorf("Parent.Get of the first after SetRef = %v, %v, %v, want %v, true, nil", p, ok, err, id2)
			}
		})
	}
}
