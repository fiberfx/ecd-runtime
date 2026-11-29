package ecr_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// rebuildDeeds returns n deeds of kind ded, each the spawn of a new entity of kind aaa and a set of its component 1:
// the deeds of seqs 1 to n of a source.
func rebuildDeeds(t *testing.T, n int) []ecr.Deed {
	t.Helper()
	m := &countMinter{}
	ds := make([]ecr.Deed, n)
	for i := range ds {
		e, err := m.Mint(kindAll.Kind)
		if err != nil {
			t.Fatal(err)
		}
		id, err := m.Mint(deedKind)
		if err != nil {
			t.Fatal(err)
		}
		ds[i] = ecr.Deed{ID: id, Ops: []ecr.Op{{Code: ecr.OpSpawn, Entity: e},
			{Code: ecr.OpSet, Entity: e, CID: cidOne, Value: []byte{0, 0, 0, 0, 0, 0, 0, byte(i + 1)}}}}
	}
	return ds
}

// listSource returns a source that yields ds[i] at seq i+1 and the time startMs, above after, and skips the seq hole
// (none when hole is 0), as a log with that seq missing.
func listSource(ds []ecr.Deed, hole uint64) ecr.DeedSource {
	return func(after uint64, f func(uint64, int64, ecr.Deed) error) error {
		for i, d := range ds {
			seq := uint64(i + 1)
			if seq <= after || seq == hole {
				continue
			}
			if err := f(seq, startMs, d); err != nil {
				return err
			}
		}
		return nil
	}
}

// TestRebuildFacade holds that ecr.Rebuild is SQLite's Rebuild behind the facade (row R30-10): a nil catalog is
// refused before anything is made, an empty source builds an empty store that OpenStore opens, and a path at which a
// store already is answers ErrExist. Rows F31-02 and F31-03 hold its refusals as mx-team's learning system checks
// them: a source with a hole at seq k answers ErrSeq and says seq k is missing, and a source whose last seq repeats
// the deed of seq 1 answers ErrReplay; neither leaves anything at the path.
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
	t.Run("F31-02", func(t *testing.T) {
		const k = 3 // the seq that the source misses
		path := filepath.Join(t.TempDir(), "rebuilt.db")
		says := fmt.Sprintf("seq %d is missing", k)
		seq, err := ecr.Rebuild(bg, path, catalog(), listSource(rebuildDeeds(t, 4), k), ecr.Identity{}, nil)
		if !errors.Is(err, ecr.ErrSeq) || seq != 0 || !strings.Contains(fmt.Sprint(err), says) {
			t.Fatalf("Rebuild of seqs 1 to 4 without seq %d: seq %d, %v; want 0 and an error that matches ErrSeq and "+
				"says %q", k, seq, err, says)
		}
		absent(t, path)
		absent(t, path+".rebuild")
	})
	t.Run("F31-03", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rebuilt.db")
		ds := rebuildDeeds(t, 2)
		ds = append(ds, ds[0]) // seq 3 repeats the deed of seq 1: its eid, and the spawn of its entity
		seq, err := ecr.Rebuild(bg, path, catalog(), listSource(ds, 0), ecr.Identity{}, nil)
		if !errors.Is(err, ecr.ErrReplay) || errors.Is(err, ecr.ErrSeq) || seq != 0 {
			t.Fatalf("Rebuild of a seq 3 that repeats the deed of seq 1: seq %d, %v; want 0 and an error that matches "+
				"ErrReplay and not ErrSeq", seq, err)
		}
		absent(t, path)
		absent(t, path+".rebuild")
	})
}
