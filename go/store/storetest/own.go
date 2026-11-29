package storetest

import (
	"errors"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// ownership is row ST-22: ownership at open, which package store's doc names a store's duty. While s holds the store
// after a Commit at seq 1, Second opens it a second time and answers an error that matches store.ErrHeld, and s then
// commits at seq 2. After s's Close the store opens again: through Reopen when it is set, at seq 2, and a second open
// of the reopened store answers ErrHeld too; without Reopen, Second opens it and answers nil. Violating case: the open
// after Close succeeds. Skipped, not applicable, when o.Second is nil, as for a store of class D0, which has no
// second open.
func ownership(t *testing.T, open Factory, o Options) {
	if o.Second == nil {
		t.Skip("not applicable: no second open")
	}
	s := open(t, catalog())
	m := &minter{}
	e, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e))), outcomes(ecd.Committed), 1)
	if err := o.Second(t, s); !errors.Is(err, store.ErrHeld) {
		t.Fatalf("a second open of a held store: %v; want an error that matches ErrHeld", err)
	}
	commitWant(t, s, "spawn F after the refused open", m.deeds(t, ops(spawnOp(f))), outcomes(ecd.Committed), 2)
	if o.Reopen == nil {
		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if err := o.Second(t, s); err != nil {
			t.Fatalf("an open after Close: %v; want nil", err)
		}
		return
	}
	s = o.Reopen(t, s)
	if seq := seqOf(t, s); seq != 2 {
		t.Fatalf("the reopened store: seq %d; want 2", seq)
	}
	if err := o.Second(t, s); !errors.Is(err, store.ErrHeld) {
		t.Fatalf("a second open of the reopened store: %v; want an error that matches ErrHeld", err)
	}
}
