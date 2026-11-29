//go:build ecrdebug

package rt_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// on runs f on a new goroutine and waits for it.
func on(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	<-done
}

// TestOwner holds criterion A6 of story 47 in a build with the tag ecrdebug: the goroutine of the first Flush owns the
// Runtime; a Flush or a Register from another goroutine answers an error that matches ecd.ErrOwner, and the refused
// Flush leaves every buffer as it was, mints and commits nothing; before the first Flush any goroutine registers; the
// owner's next Flush commits the records. TestOwnerOff holds that a build without the tag runs no check.
func TestOwner(t *testing.T) {
	h := newHarness(t, engineCases[0])
	var a *rt.Buffer
	on(func() { a = h.register(t, 0, "a") }) // before the first Flush, from another goroutine
	a.Set(a.Spawn(kindAll), cidOne, val(0, 0, 0))
	h.flush(t) // the test's goroutine becomes the owner

	e := a.Spawn(kindAll)
	a.Set(e, cidOne, val(0, 1, 0))
	mints, calls := h.minter.calls, h.store.calls
	var ferr, rerr error
	var b *rt.Buffer
	on(func() {
		_, ferr = h.run.Flush(context.Background())
		b, rerr = h.run.Register(0, "b")
	})
	if !errors.Is(ferr, ecd.ErrOwner) {
		t.Errorf("Flush off the owner goroutine: %v; want an error that matches ErrOwner", ferr)
	}
	if !errors.Is(rerr, ecd.ErrOwner) || b != nil {
		t.Errorf("Register off the owner goroutine: %v, %v; want no buffer and an error that matches ErrOwner", b, rerr)
	}
	if a.Len() != 2 || h.minter.calls != mints || h.store.calls != calls {
		t.Errorf("after the refused Flush: %d records, %d mints, %d commits; want 2, %d and %d", a.Len(),
			h.minter.calls, h.store.calls, mints, calls)
	}
	// The owner's Flush takes the records the refused call left, and the owner registers.
	if res := h.flush(t); res.Seq != 2 {
		t.Errorf("the owner's Flush: Seq %d; want 2", res.Seq)
	}
	h.register(t, 0, "b")
}
