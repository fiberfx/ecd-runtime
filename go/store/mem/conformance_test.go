package mem_test

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
	"github.com/fiberfx/ecd-runtime/go/store/storetest"
)

// TestConformance runs the store conformance suite, rows ST-01 to ST-17, on the store of package mem, of class D0:
// it keeps nothing across Close, so Options has no Reopen and the rows of a reopen skip (row ST-ME).
func TestConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store {
		s := mem.New()
		t.Cleanup(func() { s.Close() })
		return s
	}, storetest.Options{})
}
