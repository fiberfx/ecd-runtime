// Package storetest is the conformance suite of the store seam: the duties that package store names in its doc,
// turned into rows that any store runs, as the engines of Entity Component Runtime run one admission suite against
// the reference model. Run runs the rows ST-01 to ST-22 over the stores that a Factory makes, each row a subtest named
// by its id; Differential runs seeded histories of commits through two stores and reports the first answer in which
// they differ; Rebuild rebuilds a history of a store of one Factory into a store of another with store.Rebuild and
// reports the first answer in which they differ. A store's module runs them from a test of its own, as package sqlite
// and package mem do.
//
// The suite imports only the standard library, ecd, store, the Ecd ID and the reference model engine, so it names no
// store. Its histories are built with ecd's types directly: entities of system tst, kinds aaa and ccc (All in the
// suite's catalog) and bbb (Touched), components 1 and 2 of 8 bytes, the tag 3 and the body 9, and deeds of kind ded.
//
// A row checks a valid case and the violating case beside it. A row that does not apply to a store, as a reopen of a
// store that keeps nothing across Close, calls t.Skip with its reason: a row that measured nothing is never a pass.
// The rows run one after another, never in parallel.
package storetest

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// Factory makes a new empty store of the catalog cat, owned by the test t, which closes it with t.Cleanup: the store
// records cat at its create, as package store's doc says, so no store is made without its catalog. Run calls it once
// in each row, with the suite's catalog or the one the row names, and a row that needs a second store, as the target
// of a replay, calls it again.
type Factory func(t *testing.T, cat *ecd.Catalog) store.Store

// Options are what a store tells the suite about itself.
type Options struct {
	// Reopen closes s and opens the same store again, owned by t, which closes it with t.Cleanup. It is nil for a
	// store that keeps nothing across Close, as one of class D0, and the rows of a reopen then skip.
	Reopen func(t *testing.T, s store.Store) store.Store
	// Second opens the same store a second time while s holds it and returns the open's error, closing what it
	// opened when the open succeeds. It is nil for a store that has no second open, as one of class D0, and row ST-22
	// then skips.
	Second func(t *testing.T, s store.Store) error
}

// row is one row of the suite: its id, which names its subtest, and its check.
type row struct {
	id  string
	run func(t *testing.T, open Factory, o Options)
}

// rows are the rows of Run, in id order. The doc comment of each row's function says what it proves.
var rows = []row{
	{"ST-01", outcomesAndSeq},
	{"ST-02", mixedOutcomes},
	{"ST-03", duplicates},
	{"ST-04", tombstones},
	{"ST-05", viewOneSeq},
	{"ST-06", logOrder},
	{"ST-07", readFidelity},
	{"ST-08", nested},
	{"ST-09", callbackError},
	{"ST-10", commitAt},
	{"ST-11", cancelled},
	{"ST-12", closed},
	{"ST-13", hydrate},
	{"ST-14", keepsNothing},
	{"ST-15", reopenState},
	{"ST-16", reopenHydrate},
	{"ST-17", class},
	{"ST-18", catalogRecord},
	{"ST-19", identity},
	{"ST-20", rebuild},
	{"ST-21", hydrateEmpty},
	{"ST-22", ownership},
}

// Run runs every row of the suite over the stores that open makes, each as a subtest of t named by its id. o.Reopen
// nil skips the rows of a reopen, ST-15 and ST-16, and the reopen half of ST-18 and ST-19; o.Second nil skips ST-22.
func Run(t *testing.T, open Factory, o Options) {
	if open == nil {
		t.Fatal("storetest: Run with a nil Factory")
	}
	for _, r := range rows {
		t.Run(r.id, func(t *testing.T) { r.run(t, open, o) })
	}
}

// needReopen skips the row when o has no Reopen.
func needReopen(t *testing.T, o Options) {
	t.Helper()
	if o.Reopen == nil {
		t.Skip("not applicable: the store keeps nothing across Close")
	}
}

// importer returns s as a store.Importer, and skips the row when s is not one.
func importer(t *testing.T, s store.Store) store.Importer {
	t.Helper()
	im, ok := s.(store.Importer)
	if !ok {
		t.Skip("not applicable: the store is not a store.Importer")
	}
	return im
}

// identified returns s as a store.Identified, and skips the row when s is not one.
func identified(t *testing.T, s store.Store) store.Identified {
	t.Helper()
	id, ok := s.(store.Identified)
	if !ok {
		t.Skip("not applicable: the store is not a store.Identified")
	}
	return id
}
