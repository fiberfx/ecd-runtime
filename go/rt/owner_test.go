//go:build !ecrdebug

package rt_test

import (
	"context"
	"testing"
)

// TestOwnerOff holds that a build without the tag ecrdebug runs no owner check: after a Flush on the test's goroutine,
// a Register and a Flush from another goroutine succeed. TestOwner, under the tag, holds the check.
func TestOwnerOff(t *testing.T) {
	h := newHarness(t, engineCases[0])
	a := h.register(t, 0, "a")
	a.Set(a.Spawn(kindAll), cidOne, val(0, 0, 0))
	h.flush(t)
	a.Set(a.Spawn(kindAll), cidOne, val(0, 1, 0))
	var seq uint64
	var ferr, rerr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		res, err := h.run.Flush(context.Background())
		seq, ferr = res.Seq, err
		_, rerr = h.run.Register(0, "b")
	}()
	<-done
	if ferr != nil || seq != 2 || rerr != nil {
		t.Errorf("off the first Flush's goroutine: Flush Seq %d, %v; Register %v; want Seq 2 and no errors", seq, ferr,
			rerr)
	}
}
