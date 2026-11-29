package ecr_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestRebuildFacade holds that ecr.Rebuild is SQLite's Rebuild behind the facade (row R30-10): a nil catalog is
// refused before anything is made, an empty source builds an empty store that OpenStore opens, and a path at which a
// store already is answers ErrExist.
func TestRebuildFacade(t *testing.T) {
	t.Run("R30-10", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rebuilt.db")
		var src ecr.DeedSource = func(uint64, func(uint64, int64, ecr.Deed) error) error { return nil }
		if _, err := ecr.Rebuild(bg, path, nil, src, ecr.Identity{}, nil); err == nil {
			t.Fatal("Rebuild with a nil catalog: no error; want a refusal")
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("after a refused Rebuild, the path: %v; want nothing there", err)
		}
		if seq, err := ecr.Rebuild(bg, path, catalog(), src, ecr.Identity{}, nil); err != nil || seq != 0 {
			t.Fatalf("Rebuild of an empty source: seq %d, %v; want 0 and nil", seq, err)
		}
		s, err := ecr.OpenStore(bg, path)
		if err != nil {
			t.Fatalf("OpenStore of the rebuilt store: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := ecr.Rebuild(bg, path, catalog(), src, ecr.Identity{}, nil); !errors.Is(err, ecr.ErrExist) {
			t.Errorf("Rebuild onto a store: %v; want an error that matches ErrExist", err)
		}
	})
}
