package store_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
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
		{"ErrCatalog", store.ErrCatalog},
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

// The components of the catalog tests: score, a component of 8 bytes, and note, a body.
var (
	score = ecd.ComponentDef{CID: 3, Name: "score", Form: ecd.Component, Size: 8}
	note  = ecd.ComponentDef{CID: 7, Name: "note", Form: ecd.Body, Size: 1 << 16}
)

// TestCatalogError holds row R28-04's error: a CatalogError matches ErrCatalog, wrapped or not, and no other
// sentinel; errors.As finds it; its text is ErrCatalog's, then each difference in its order, separated by "; ".
func TestCatalogError(t *testing.T) {
	sized := score
	sized.Size = 16
	e := &store.CatalogError{Diffs: []ecd.Difference{
		{CID: 3, Change: ecd.Resized, Stored: score, Declared: sized},
		{CID: 7, Change: ecd.Dropped, Stored: note},
	}}
	var err error = e
	wrapped := fmt.Errorf("open: %w", err)
	if !errors.Is(err, store.ErrCatalog) || !errors.Is(wrapped, store.ErrCatalog) {
		t.Fatalf("errors.Is(%v, ErrCatalog) = false; want true, wrapped or not", err)
	}
	if errors.Is(err, store.ErrHeld) {
		t.Fatalf("a CatalogError matches ErrHeld")
	}
	var as *store.CatalogError
	if !errors.As(wrapped, &as) || as != e {
		t.Fatalf("errors.As of the wrapped error: %v; want the CatalogError", as)
	}
	want := `store: the catalog differs from the store's record: component 3 "score" resized 8 to 16; ` +
		`component 7 "note" dropped`
	if got := err.Error(); got != want {
		t.Fatalf("Error() = %q; want %q", got, want)
	}
}

// TestCompare holds row R28-04's comparison, on a store of package mem: Compare answers nil for the catalog the
// store was created with, whatever the order of its components and whatever its kinds, and a *CatalogError that
// matches ErrCatalog and names each difference for a catalog that differs.
func TestCompare(t *testing.T) {
	cat := &ecd.Catalog{Components: []ecd.ComponentDef{note, score}}
	s := mem.New(cat)
	defer s.Close()
	if err := store.Compare(s, cat); err != nil {
		t.Fatalf("Compare with the catalog of the create: %v; want nil", err)
	}
	same := &ecd.Catalog{Components: []ecd.ComponentDef{score, note}, Kinds: []ecd.KindDef{{Residency: ecd.All}}}
	if err := store.Compare(s, same); err != nil {
		t.Fatalf("Compare with the catalog in another order and with a kind: %v; want nil", err)
	}
	sized := score
	sized.Size = 16
	err := store.Compare(s, &ecd.Catalog{Components: []ecd.ComponentDef{sized}})
	var ce *store.CatalogError
	if !errors.Is(err, store.ErrCatalog) || !errors.As(err, &ce) || len(ce.Diffs) != 2 {
		t.Fatalf("Compare with score resized and note dropped: %v; want a CatalogError of two differences", err)
	}
	for _, w := range []string{`component 3 "score" resized 8 to 16`, `component 7 "note" dropped`} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("Compare: %q does not name %q", err.Error(), w)
		}
	}
}

// TestIdentity holds row R28-04's identity: String is the store id and the lineage in lower-case hex, 32 characters
// each, separated by a slash.
func TestIdentity(t *testing.T) {
	var id store.Identity
	for i := range id.StoreID {
		id.StoreID[i] = byte(i)
		id.Lineage[i] = byte(0xf0 + i)
	}
	want := "000102030405060708090a0b0c0d0e0f/f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff"
	if got := id.String(); got != want {
		t.Fatalf("String() = %q; want %q", got, want)
	}
	if got := (store.Identity{}).String(); got != strings.Repeat("0", 32)+"/"+strings.Repeat("0", 32) {
		t.Fatalf("the zero identity's String() = %q", got)
	}
}
