package mem_test

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
	"github.com/fiberfx/ecd-runtime/go/store/storetest"
)

// TestConformance runs the store conformance suite, rows ST-01 to ST-22, on the store of package mem, of class D0:
// it keeps nothing across Close and has no second open, so Options has no Reopen and no Second; the rows of a reopen
// skip, ST-15 and ST-16 whole and the reopen half of ST-18 and ST-19, and so does ST-22 (row ST-ME).
func TestConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T, cat *ecd.Catalog) store.Store {
		s := mem.New(cat)
		t.Cleanup(func() { s.Close() })
		return s
	}, storetest.Options{})
}
