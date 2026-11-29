package storetest

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// catalogRecord is row ST-18: a store records the catalog it was created with. The store is made with the suite's
// catalog declared in reverse CID order; Catalog answers its components sorted by CID, equal to ecd.Record of it and
// of the same digest, and store.Compare answers nil for it and for the catalog in CID order. After a Commit, and after
// Reopen when Options has one, Catalog answers the same record. Violating case: the catalog with component 1 resized
// from 8 to 16 bytes is refused with an error that matches store.ErrCatalog, is a *store.CatalogError of that one
// difference and names it; the catalog without the body 9 is refused naming it dropped.
func catalogRecord(t *testing.T, open Factory, o Options) {
	cat := catalog()
	slices.Reverse(cat.Components)
	s := open(t, cat)
	want := catalog().Components
	check := func(when string) {
		t.Helper()
		got := s.Catalog()
		if !slices.Equal(got.Components, want) || !slices.IsSortedFunc(got.Components, byCID) {
			t.Fatalf("Catalog %s: %+v; want %+v, in CID order", when, got.Components, want)
		}
		if r := ecd.Record(cat); !slices.Equal(got.Components, r.Components) || got.Digest() != r.Digest() {
			t.Fatalf("Catalog %s: %+v, digest %x; want ecd.Record of the catalog, %+v, digest %x", when,
				got.Components, got.Digest(), r.Components, r.Digest())
		}
		if err := store.Compare(s, cat); err != nil {
			t.Fatalf("Compare %s with the catalog of the create: %v; want nil", when, err)
		}
		if err := store.Compare(s, catalog()); err != nil {
			t.Fatalf("Compare %s with the catalog in CID order: %v; want nil", when, err)
		}
	}
	check("at create")

	resized := catalog()
	resized.Components[0].Size = 16
	err := store.Compare(s, resized)
	var ce *store.CatalogError
	if !errors.Is(err, store.ErrCatalog) || !errors.As(err, &ce) || len(ce.Diffs) != 1 ||
		ce.Diffs[0].CID != cidOne || ce.Diffs[0].Change != ecd.Resized {
		t.Fatalf("Compare with component 1 resized: %v; want a *store.CatalogError of one difference, component 1 "+
			"resized, that matches store.ErrCatalog", err)
	}
	if w := `component 1 "one" resized 8 to 16`; !strings.Contains(err.Error(), w) {
		t.Fatalf("Compare with component 1 resized: %q; want it to name %q", err.Error(), w)
	}
	dropped := catalog()
	dropped.Components = dropped.Components[:3]
	if err := store.Compare(s, dropped); !errors.Is(err, store.ErrCatalog) ||
		!strings.Contains(err.Error(), `component 9 "text" dropped`) {
		t.Fatalf("Compare with the body 9 dropped: %v; want an error that matches store.ErrCatalog and names it", err)
	}

	m := &minter{}
	e := m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, val(18, 1)))), outcomes(ecd.Committed), 1)
	check("after a Commit")
	if o.Reopen == nil {
		t.Log("the store keeps nothing across Close: the record after a reopen is not checked")
		return
	}
	s = o.Reopen(t, s)
	check("after Reopen")
}

// byCID orders two components by CID.
func byCID(a, b ecd.ComponentDef) int { return cmp.Compare(a.CID, b.CID) }

// identity is row ST-19: the identity of a store that is a store.Identified. It answers the same identity on every
// call, before and after a Commit, of a store id and a lineage that are not all zero bytes; when Options has Reopen,
// the reopened store answers it too. Violating case: a second store made by the Factory differs in its store id and
// in its lineage. Skipped when the store is not a store.Identified.
func identity(t *testing.T, open Factory, o Options) {
	s := open(t, catalog())
	id := identified(t, s).Identity()
	var zero [16]byte
	if id.StoreID == zero || id.Lineage == zero {
		t.Fatalf("Identity: %v; want a store id and a lineage drawn at random", id)
	}
	if again := identified(t, s).Identity(); again != id {
		t.Fatalf("a second Identity: %v; want %v", again, id)
	}
	if other := identified(t, open(t, catalog())).Identity(); other.StoreID == id.StoreID ||
		other.Lineage == id.Lineage {
		t.Fatalf("a second store: %v against %v; want both halves to differ", other, id)
	}
	m := &minter{}
	e := m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn E", m.deeds(t, ops(spawnOp(e))), outcomes(ecd.Committed), 1)
	if got := identified(t, s).Identity(); got != id {
		t.Fatalf("Identity after a Commit: %v; want %v", got, id)
	}
	if o.Reopen == nil {
		t.Log("the store keeps nothing across Close: the identity after a reopen is not checked")
		return
	}
	s = o.Reopen(t, s)
	if got := identified(t, s).Identity(); got != id {
		t.Fatalf("Identity after Reopen: %v; want %v, the identity written at create", got, id)
	}
}
