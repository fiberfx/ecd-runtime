package ecr_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestClosePending holds criterion A3 of story 44: while a buffer holds a record that no flush has taken, Host.Close
// answers an error that matches ErrPending and names the system, and closes neither the engine nor the store; once the
// records are flushed, or discarded, Close answers nil and closes both, and discarded records are not committed.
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
			err = h.Close()
			if !errors.Is(err, ecr.ErrPending) || !strings.Contains(err.Error(), `system "signup" records 2`) {
				t.Fatalf("Close with 2 records pending: %v; want ErrPending naming system signup", err)
			}
			if st := h.Engine().State(kindTouch); st != ecr.Warm || !storeOpen(h.Store()) || buf.Len() != 2 {
				t.Fatalf("after the refused Close: State(bbb) %v, store open %v, %d records; want Warm, open and 2", st,
					storeOpen(h.Store()), buf.Len())
			}
			want := uint64(1)
			if way == "flush" {
				flushOK(t, h)
			} else {
				buf.Discard()
				want = 0
			}
			if err := h.Close(); err != nil {
				t.Fatalf("Close after the %s: %v; want nil", way, err)
			}
			if st := h.Engine().State(kindTouch); st != ecr.Stale || storeOpen(h.Store()) {
				t.Errorf("after Close: State(bbb) %v, store open %v; want Stale and closed", st, storeOpen(h.Store()))
			}
			o.Create = false
			h = mustOpen(t, o)
			if seqs, _ := logged(t, h, 0); uint64(len(seqs)) != want {
				t.Errorf("after the %s the store holds %d deeds; want %d", way, len(seqs), want)
			}
		})
	}
}
