package rt_test

import (
	"context"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestPending holds row R31-14: Pending answers nil while no buffer holds a record and, while one does, each buffer
// that holds records, in flush order, with its system's name and its number of records; a buffer with no record is not
// listed (violating case), and a Flush takes them.
func TestPending(t *testing.T) {
	h := newHarness(t, engineCases[0])
	b := h.register(t, 1, "b")
	a := h.register(t, 0, "a")
	h.register(t, 0, "idle")
	if got := h.run.Pending(); got != nil {
		t.Fatalf("Pending with no record: %+v; want nil", got)
	}
	e := b.Spawn(kindAll)
	b.Set(e, cidOne, val(1, 0, 0))
	a.Spawn(kindAll)
	want := []rt.Held{{System: "a", Records: 1}, {System: "b", Records: 2}}
	if got := h.run.Pending(); !slices.Equal(got, want) {
		t.Fatalf("Pending: %+v; want %+v, with no entry for the idle buffer", got, want)
	}
	h.flush(t)
	if got := h.run.Pending(); got != nil {
		t.Errorf("Pending after the flush: %+v; want nil", got)
	}
}

// TestDiscard holds that Discard drops a buffer's records as a flush that empties it does, and commits nothing: Len
// and Pending answer none, its placeholders are refused afterwards with ErrRef, its next deed carries no trace id or
// span id, and the other buffers keep their records.
func TestDiscard(t *testing.T) {
	h := newHarness(t, engineCases[0])
	a := h.register(t, 0, "a")
	b := h.register(t, 0, "b")
	trace, span := spanIDs(t, "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7")
	a.SetSpan(trace, span)
	p := a.Spawn(kindAll)
	a.Set(p, cidOne, val(0, 0, 0))
	b.Spawn(kindAll)
	a.Discard()
	if a.Len() != 0 || b.Len() != 1 {
		t.Fatalf("after Discard of a: a holds %d records and b %d; want 0 and 1", a.Len(), b.Len())
	}
	if got := h.run.Pending(); !slices.Equal(got, []rt.Held{{System: "b", Records: 1}}) {
		t.Errorf("Pending after Discard of a: %+v; want b alone, with 1 record", got)
	}
	b.Discard()
	if got := h.run.Pending(); got != nil {
		t.Errorf("Pending after Discard of both: %+v; want nil", got)
	}
	res, err := h.run.Flush(context.Background())
	if err != nil || res.Seq != 0 || h.store.calls != 0 || h.minter.calls != 0 {
		t.Fatalf("a flush after the discards: Seq %d, %v, %d commits, %d mints; want nothing", res.Seq, err,
			h.store.calls, h.minter.calls)
	}

	// The placeholder issued before the Discard is refused.
	a.Set(p, cidOne, val(0, 1, 0))
	_, err = h.run.Flush(context.Background())
	refused(t, "placeholder before the Discard", err, rt.ErrRef, "rt: flush refused: dropped stage 0 records 1: ", a)

	// The ids set before the Discard are gone: the next deed carries none.
	a.Set(a.Spawn(kindAll), cidOne, val(0, 2, 0))
	h.flush(t)
	wantSpan(t, "the deed after the Discard", h.store.last(t).deeds[0], ecd.TraceID{}, ecd.SpanID{})
}
