package sqlite_test

import (
	"path/filepath"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
	"github.com/fiberfx/ecd-runtime/go/store/storetest"
)

// differentialSeeds are the seeds of the histories of TestDifferential.
var differentialSeeds = []int64{1, 2, 3, 4, 5, 6, 7, 8}

// sqliteSuite returns the Factory and the Options of the conformance suite for SQLite: the Factory creates a store
// of the row's catalog with sqlite.Create in a new temporary folder of the test, Options.Reopen closes a store it
// made and opens the same file again with sqlite.Open, and Options.Second opens the file of a store it made with
// sqlite.Open while that store holds it, and closes what it opened. Each store is closed at the end of the test that
// opened it. The paths are kept in a map of the pair's own, since the rows run one after another.
func sqliteSuite() (storetest.Factory, storetest.Options) {
	paths := map[store.Store]string{}
	keep := func(t *testing.T, s *sqlite.Store, path string) store.Store {
		t.Cleanup(func() {
			s.Close()
			delete(paths, s)
		})
		paths[s] = path
		return s
	}
	open := func(t *testing.T, cat *ecd.Catalog) store.Store {
		t.Helper()
		path := filepath.Join(t.TempDir(), "conformance.db")
		s, err := sqlite.Create(bg, path, cat)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return keep(t, s, path)
	}
	reopen := func(t *testing.T, s store.Store) store.Store {
		t.Helper()
		path, ok := paths[s]
		if !ok {
			t.Fatal("a reopen of a store that the suite's Factory did not make")
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close before the reopen: %v", err)
		}
		r, err := sqlite.Open(bg, path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		return keep(t, r, path)
	}
	second := func(t *testing.T, s store.Store) error {
		t.Helper()
		path, ok := paths[s]
		if !ok {
			t.Fatal("a second open of a store that the suite's Factory did not make")
		}
		r, err := sqlite.Open(bg, path)
		if err != nil {
			return err
		}
		return r.Close()
	}
	return open, storetest.Options{Reopen: reopen, Second: second}
}

// memFactory returns a new store of package mem for the catalog cat, closed at the end of the test.
func memFactory(t *testing.T, cat *ecd.Catalog) store.Store {
	s := mem.New(cat)
	t.Cleanup(func() { s.Close() })
	return s
}

// TestConformance runs the store conformance suite, rows ST-01 to ST-22, on SQLite, the rows of a reopen and of a
// second open among them (row ST-SQ).
func TestConformance(t *testing.T) {
	open, o := sqliteSuite()
	storetest.Run(t, open, o)
}

// TestDifferential runs the seeded histories of storetest.Differential through SQLite, the reference, and the store of
// package mem, and fails at the first answer in which they differ (row ST-DF).
func TestDifferential(t *testing.T) {
	open, _ := sqliteSuite()
	storetest.Differential(t, open, memFactory, differentialSeeds)
}
