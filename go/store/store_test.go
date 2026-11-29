package store_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// TestClass holds the names of the durability classes, from D0 at 0 to D3 at 3, and "class(N)" above them.
func TestClass(t *testing.T) {
	for _, c := range []struct {
		c    store.Class
		n    uint8
		name string
	}{
		{store.D0, 0, "D0"},
		{store.D1, 1, "D1"},
		{store.D2, 2, "D2"},
		{store.D3, 3, "D3"},
		{4, 4, "class(4)"},
	} {
		if uint8(c.c) != c.n {
			t.Errorf("%s = %d; want %d", c.name, uint8(c.c), c.n)
		}
		if got := c.c.String(); got != c.name {
			t.Errorf("Class(%d).String() = %q; want %q", c.n, got, c.name)
		}
	}
}

// TestSentinels holds the seam's sentinels: each text begins "store: ", and no two match each other under errors.Is,
// while each matches itself when wrapped.
func TestSentinels(t *testing.T) {
	all := []struct {
		name string
		err  error
	}{
		{"ErrHeld", store.ErrHeld},
		{"ErrNested", store.ErrNested},
		{"ErrSeq", store.ErrSeq},
		{"ErrExist", store.ErrExist},
		{"ErrClosed", store.ErrClosed},
		{"ErrBusy", store.ErrBusy},
	}
	for i, a := range all {
		if !strings.HasPrefix(a.err.Error(), "store: ") {
			t.Errorf("%s = %q; want the prefix \"store: \"", a.name, a.err.Error())
		}
		wrapped := fmt.Errorf("context: %w", a.err)
		for j, b := range all {
			if got := errors.Is(wrapped, b.err); got != (i == j) {
				t.Errorf("errors.Is(wrapped %s, %s) = %v; want %v", a.name, b.name, got, i == j)
			}
		}
	}
}
