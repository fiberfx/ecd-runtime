package ecr_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestClosePending holds criterion A3 of story 44 and row R31-15: while a buffer holds a record that no flush has
// taken, Host.Close answers an error that matches ErrPending and names each system that Pending lists with its number
// of records, and closes neither the engine nor the store; once the records are flushed, or discarded, Close answers
// nil and closes both, and discarded records are not committed.
func TestClosePending(t *testing.T) {
	if ecr.ErrPending != rt.ErrPending {
		t.Fatalf("ecr.ErrPending is %v; want the error of package rt", ecr.ErrPending)
	}
	for _, way := range []string{"flush", "discard"} {
		t.Run(way, func(t *testing.T) {
			o := options(t)
			h := mustOpen(t, o)
			buf, err := h.Register(0, "signup")
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			buf.Set(buf.Spawn(kindAll), cidOne, []byte("ada-lace"))
			if held := h.Pending(); !slices.Equal(held, []ecr.Held{{System: "signup", Records: 2}}) {
				t.Fatalf("Pending with 2 records: %+v; want system signup with 2 records", held)
			}
			err = h.Close()
			const want = `ecr: close: system "signup" records 2: rt: records pending`
			if !errors.Is(err, ecr.ErrPending) || err.Error() != want {
				t.Fatalf("Close with 2 records pending: %v; want %q, which matches ErrPending", err, want)
			}
			if st := h.Engine().State(kindTouch); st != ecr.Warm || !storeOpen(h.Store()) || buf.Len() != 2 {
				t.Fatalf("after the refused Close: State(bbb) %v, store open %v, %d records; want Warm, open and 2", st,
					storeOpen(h.Store()), buf.Len())
			}
			deeds := uint64(1)
			if way == "flush" {
				flushOK(t, h)
			} else {
				buf.Discard()
				deeds = 0
			}
			if err := h.Close(); err != nil {
				t.Fatalf("Close after the %s: %v; want nil", way, err)
			}
			if st := h.Engine().State(kindTouch); st != ecr.Stale || storeOpen(h.Store()) {
				t.Errorf("after Close: State(bbb) %v, store open %v; want Stale and closed", st, storeOpen(h.Store()))
			}
			o.Create = false
			h = mustOpen(t, o)
			if seqs, _ := logged(t, h, 0); uint64(len(seqs)) != deeds {
				t.Errorf("after the %s the store holds %d deeds; want %d", way, len(seqs), deeds)
			}
		})
	}
}
