package ecd_test

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// TestOutcome holds the outcomes' values, which rt's Outcome had (Committed is 1, so the zero Outcome names none),
// and their names, the lower-case words that inspect writes, with "outcome(N)" for a value that names no outcome.
func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		o    ecd.Outcome
		n    uint8
		name string
	}{
		{ecd.Committed, 1, "committed"},
		{ecd.Conflict, 2, "conflict"},
		{ecd.Refused, 3, "refused"},
		{ecd.Unknown, 4, "unknown"},
		{0, 0, "outcome(0)"},
		{5, 5, "outcome(5)"},
	} {
		if uint8(c.o) != c.n {
			t.Errorf("%s = %d; want %d", c.name, uint8(c.o), c.n)
		}
		if got := c.o.String(); got != c.name {
			t.Errorf("Outcome(%d).String() = %q; want %q", c.n, got, c.name)
		}
	}
}
