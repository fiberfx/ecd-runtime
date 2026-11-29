package rt_test

import (
	"reflect"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestResultCommitted holds criterion A5 of story 47 against the fake store: given a flush of three deeds whose second
// the store answers Conflict, Result.Committed holds the first and the third, in ord order, each equal to the deed that
// the store was given, with its ord, its ids and its ops, and no deed answered Conflict; a flush that commits no deed
// has none. Row RF-05 holds the same against the SQLite store's Log, through ecr.
func TestResultCommitted(t *testing.T) {
	h := newHarness(t, engineCases[0])
	h.store.conflict = map[uint32]bool{1: true}
	bufs := []*rt.Buffer{h.register(t, 0, "a"), h.register(t, 0, "b"), h.register(t, 1, "c")}
	trace, span := spanIDs(t, "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7")
	for i, b := range bufs {
		e := b.Spawn(kindAll)
		b.Set(e, cidOne, val(i, 0, 0))
		b.Set(e, cidMark, nil)
	}
	bufs[2].SetSpan(trace, span)
	res := h.flush(t)
	given := h.store.last(t).deeds
	want := []ecd.Deed{given[0], given[2]}
	if !reflect.DeepEqual(res.Committed, want) {
		t.Errorf("Result.Committed is %+v; want the deeds of ords 0 and 2 as the store was given them, %+v",
			res.Committed, want)
	}
	for _, d := range res.Committed {
		if d.Ord == 1 {
			t.Errorf("Result.Committed holds the deed of ord 1, which the store answered %v", res.Outcomes[1])
		}
	}

	// A flush with no committed deed carries none.
	h.store.conflict = map[uint32]bool{0: true}
	bufs[0].Set(rt.Of(given[0].Ops[0].Entity), cidOne, val(0, 1, 0))
	if res := h.flush(t); res.Seq != 0 || res.Committed != nil {
		t.Errorf("a flush whose deed was answered Conflict: Seq %d, Committed %v; want 0 and nil", res.Seq, res.Committed)
	}
}
