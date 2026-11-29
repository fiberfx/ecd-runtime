package rt_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestPending holds that Pending answers nil while no buffer holds a record and, while one does, an error that matches
// ErrPending and names, in flush order, each system with its number of records; a Flush takes them.
func TestPending(t *testing.T) {
	h := newHarness(t, engineCases[0])
	b := h.register(t, 1, "b")
	a := h.register(t, 0, "a")
	h.register(t, 0, "idle")
	if err := h.run.Pending(); err != nil {
		t.Fatalf("Pending with no record: %v; want nil", err)
	}
	e := b.Spawn(kindAll)
	b.Set(e, cidOne, val(1, 0, 0))
	a.Spawn(kindAll)
	err := h.run.Pending()
	const want = `rt: system "a" records 1, system "b" records 2: rt: records pending`
	if !errors.Is(err, rt.ErrPending) || err.Error() != want {
		t.Fatalf("Pending: %v; want %q", err, want)
	}
	h.flush(t)
	if err := h.run.Pending(); err != nil {
		t.Errorf("Pending after the flush: %v; want nil", err)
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
	a.Span(trace, span)
	p := a.Spawn(kindAll)
	a.Set(p, cidOne, val(0, 0, 0))
	b.Spawn(kindAll)
	a.Discard()
	if a.Len() != 0 || b.Len() != 1 {
		t.Fatalf("after Discard of a: a holds %d records and b %d; want 0 and 1", a.Len(), b.Len())
	}
	if err := h.run.Pending(); err == nil || err.Error() != `rt: system "b" records 1: rt: records pending` {
		t.Errorf("Pending after Discard of a: %v; want b alone", err)
	}
	b.Discard()
	if err := h.run.Pending(); err != nil {
		t.Errorf("Pending after Discard of both: %v; want nil", err)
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
