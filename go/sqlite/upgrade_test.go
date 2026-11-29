package sqlite_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// upgradeOf upgrades the store at path with sqlite.Upgrade for storeCatalog and no drop, which must succeed, and
// returns the store, which is closed at the end of the test, and what Upgrade did.
func upgradeOf(t *testing.T, path string) (*sqlite.Store, sqlite.Upgraded) {
	t.Helper()
	s, up, err := sqlite.Upgrade(bg, path, storeCatalog(), nil)
	if err != nil {
		t.Fatalf("Upgrade(%s): %v", path, err)
	}
	t.Cleanup(func() { s.Close() })
	return s, up
}

// upgradeRefused calls sqlite.Upgrade on the store at path for storeCatalog, and fails the test unless it answers an
// error that matches target and holds each of names, and no store.
func upgradeRefused(t *testing.T, what, path string, target error, names ...string) {
	t.Helper()
	s, up, err := sqlite.Upgrade(bg, path, storeCatalog(), nil)
	if err == nil {
		s.Close()
		t.Fatalf("%s: Upgrade: %+v, no error; want an error that matches %v", what, up, target)
	}
	if target != nil && !errors.Is(err, target) {
		t.Errorf("%s: Upgrade: %v; want an error that matches %v", what, err, target)
	}
	for _, n := range names {
		if !strings.Contains(err.Error(), n) {
			t.Errorf("%s: Upgrade: %v; want an error that names %s", what, err, n)
		}
	}
	if s != nil || up != (sqlite.Upgraded{}) {
		t.Errorf("%s: Upgrade answered a store or %+v beside its error; want neither", what, up)
	}
}

// realOf answers the real path of the file at path, every symlink resolved.
func realOf(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", path, err)
	}
	return p
}

// noneAt fails the test unless nothing is at each of paths.
func noneAt(t *testing.T, what string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: Lstat(%s): %v; want no file", what, p, err)
		}
	}
}

// sameFile fails the test unless the file at path holds want.
func sameFile(t *testing.T, what, path string, want []byte) {
	t.Helper()
	if got := files(t, path); got == nil || !bytes.Equal(got, want) {
		t.Errorf("%s: %s holds %d bytes, not the %d bytes it held", what, path, len(got), len(want))
	}
}

// heldOpen fails the test unless sqlite.Open of the store at path answers an error that matches store.ErrHeld.
func heldOpen(t *testing.T, what, path string) {
	t.Helper()
	s, err := sqlite.Open(bg, path)
	if err == nil {
		s.Close()
	}
	if !errors.Is(err, store.ErrHeld) {
		t.Errorf("%s: a second Open: %v; want an error that matches ErrHeld", what, err)
	}
}

// TestUpgrade holds sqlite.Upgrade: a store of version 2 moved to version 3 under one hold of its lock, the old file
// kept whole as the backup; a store of version 3 opened as it is; a second owner refused before anything moves; every
// refusal leaving the file as it was; a move stopped after the backup's rename finished by the next Upgrade; a second
// Upgrade that rebuilds nothing; and a move through a symlink that moves the real file.
func TestUpgrade(t *testing.T) {
	// Row R35-U1: testdata/v2.sql upgrades: the store comes back owned (a second Open answers ErrHeld), with From 2,
	// Seq 2 and the backup at "<real path>.v2.bak", which holds the bytes of the file of version 2; its Log equals the
	// source's with the commit times, its store id is a new one, its one row of ecd_history names its lineage, no
	// parent (NULL), fork 2 and cause rebuild, and nothing is left at "<path>.rebuild". Violating case: an Upgrade
	// while the lock is held moves nothing (row R35-U3).
	t.Run("R35-U1", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		before := files(t, path)
		want, _ := v2Log(t)

		start := time.Now().UnixMilli()
		s, up := upgradeOf(t, path)
		end := time.Now().UnixMilli()
		if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade of the store of version 2: %+v; want From 2, Seq 2, Backup %s.v2.bak", up, real)
		}
		heldOpen(t, "the upgraded store", path)
		sameFile(t, "the backup", real+".v2.bak", before)
		sameTimedLog(t, "the upgraded log", timedLog(t, s), want)
		id := s.Identity()
		if id.StoreID == ([16]byte{}) || id.Lineage == ([16]byte{}) {
			t.Errorf("the upgraded store's identity %v has a zero half; want a new store id and lineage", id)
		}
		oneRebuildRow(t, path, id.Lineage, nil, 2, start, end)
		noneAt(t, "after the upgrade", real+".rebuild", real+".rebuild-wal", real+".rebuild-shm")
	})

	// Row R35-U2: a store of version 3 opens as it is: From 3, Seq 0, Backup "", the same store id and lineage as
	// before, owned, and nothing at "<path>.v2.bak" or "<path>.rebuild".
	t.Run("R35-U2", func(t *testing.T) {
		path, s0 := newStore(t)
		id0 := s0.Identity()
		closeStore(t, s0)
		real := realOf(t, path)

		s, up := upgradeOf(t, path)
		if up != (sqlite.Upgraded{From: 3}) {
			t.Errorf("Upgrade of a store of version 3: %+v; want From 3, Seq 0, Backup \"\"", up)
		}
		if id := s.Identity(); id != id0 {
			t.Errorf("Upgrade of a store of version 3: identity %v; want %v, as it was", id, id0)
		}
		heldOpen(t, "the opened store", path)
		noneAt(t, "after Upgrade of a store of version 3", real+".v2.bak", real+".rebuild")
	})

	// Row R35-U3: a second owner during the move: while the store's lock is held, by the lock file Open takes on a
	// store of version 2 and by an Open of a store of version 3, Upgrade answers an error that names the store and
	// matches ErrHeld, and nothing is renamed or made. Violating case: once the hold is dropped, Upgrade moves the
	// store of version 2.
	t.Run("R35-U3", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		before := files(t, path)
		l, err := sqlite.HoldLock(path)
		if err != nil {
			t.Fatalf("HoldLock: %v", err)
		}
		t.Cleanup(func() { l.Close() })
		upgradeRefused(t, "a held store of version 2", path, store.ErrHeld, real)
		sameFile(t, "the held file of version 2", path, before)
		noneAt(t, "a held store of version 2", real+".v2.bak", real+".rebuild")
		l.Close()
		if _, up := upgradeOf(t, path); up.From != 2 {
			t.Errorf("Upgrade after the hold is dropped: %+v; want From 2", up)
		}

		p3, s3 := newStore(t) // Create's store holds the lock until Close
		upgradeRefused(t, "a store of version 3 that an owner holds", p3, store.ErrHeld, realOf(t, p3))
		noneAt(t, "a held store of version 3", realOf(t, p3)+".v2.bak")
		closeStore(t, s3)
	})

	// Row R35-U4: refusals that rename nothing: a store of version 2 with a file at "<path>.v2.bak" (ErrExist, naming
	// it; the file of version 2 and the backup as they were, nothing at "<path>.rebuild"); a file of user version 1 and
	// a SQLite file that is not a store (ErrSchema); a file that is not SQLite (an error); a missing path (an error that
	// matches fs.ErrNotExist, and no file made, not even the lock file).
	t.Run("R35-U4", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		before := files(t, path)
		old := []byte("an earlier backup")
		if err := os.WriteFile(real+".v2.bak", old, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		upgradeRefused(t, "a backup already there", path, store.ErrExist, real+".v2.bak")
		sameFile(t, "the file of version 2 beside a backup", path, before)
		sameFile(t, "the earlier backup", real+".v2.bak", old)
		noneAt(t, "a backup already there", real+".rebuild", real+".rebuild-wal", real+".rebuild-shm")

		dir := t.TempDir()
		for _, c := range []struct {
			name   string
			target error
			make   func(p string)
		}{
			{"user_version 1", sqlite.ErrSchema, func(p string) {
				makeFile(t, p, true, schemaV1, "PRAGMA user_version = 1")
			}},
			{"user_version 0", sqlite.ErrSchema, func(p string) {
				makeFile(t, p, true, "CREATE TABLE t (x INTEGER)")
			}},
			{"not SQLite", nil, func(p string) {
				if err := os.WriteFile(p, []byte("not a SQLite file, and not a store\n"), 0o644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}},
		} {
			p := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "_")+".db")
			c.make(p)
			b := files(t, p)
			upgradeRefused(t, c.name, p, c.target)
			sameFile(t, c.name, p, b)
			noneAt(t, c.name, realOf(t, p)+".v2.bak", realOf(t, p)+".rebuild")
		}

		missing := filepath.Join(t.TempDir(), "absent.db")
		upgradeRefused(t, "a missing path", missing, fs.ErrNotExist)
		if es, err := os.ReadDir(filepath.Dir(missing)); err != nil || len(es) != 0 {
			t.Errorf("a missing path: the folder holds %d entries (%v); want none, not even the lock file", len(es), err)
		}
	})

	// Row R35-U5: recovery: the path missing, "<path>.v2.bak" and a whole "<path>.rebuild", as a crash right after the
	// backup's rename leaves them (the -wal and -shm files of the old file still at the path's names): Upgrade
	// finishes the swap and opens the store, with From 2, Seq 2 and the backup, the log equal to the source's, the
	// backup the bytes of the file of version 2, and the old -wal file moved to the backup's. Violating case: the path
	// missing and "<path>.v2.bak" alone answer an error that names both, and nothing is renamed or made.
	t.Run("R35-U5", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		before := files(t, path)
		want, _ := v2Log(t)
		r := openReader(t, path)
		rebuildOf(t, real+".rebuild", storeCatalog(), r, store.Identity{})
		r.Close()
		_, werr := os.Lstat(real + "-wal") // the reader made it, as OpenReader does on a store no owner holds
		wal := werr == nil
		if err := os.Rename(real, real+".v2.bak"); err != nil { // the crash: the backup's rename, then nothing
			t.Fatalf("Rename: %v", err)
		}

		s, up := upgradeOf(t, path)
		if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade of a stopped move: %+v; want From 2, Seq 2, Backup %s.v2.bak", up, real)
		}
		sameTimedLog(t, "the log of the finished move", timedLog(t, s), want)
		sameFile(t, "the backup of the finished move", real+".v2.bak", before)
		heldOpen(t, "the store of the finished move", path)
		noneAt(t, "after the finished move", real+".rebuild")
		if _, err := os.Lstat(real + ".v2.bak-wal"); wal && err != nil {
			t.Errorf("the old -wal file was not moved to the backup's: %v", err)
		}

		alone := v2Store(t)
		ra := realOf(t, alone)
		kept := files(t, alone)
		if err := os.Rename(ra, ra+".v2.bak"); err != nil {
			t.Fatalf("Rename: %v", err)
		}
		upgradeRefused(t, "a backup alone", alone, nil, ra, ra+".v2.bak")
		sameFile(t, "the backup alone", ra+".v2.bak", kept)
		noneAt(t, "a backup alone", ra, ra+".rebuild")
	})

	// Row R35-U6: a second Upgrade after a successful one rebuilds nothing: From 3, Seq 0, Backup "", the store id and
	// lineage of the first, and the backup as the first left it.
	t.Run("R35-U6", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		s1, up1 := upgradeOf(t, path)
		if up1.From != 2 {
			t.Fatalf("the first Upgrade: %+v; want From 2", up1)
		}
		id1 := s1.Identity()
		closeStore(t, s1)
		bak := files(t, real+".v2.bak")

		s2, up2 := upgradeOf(t, path)
		if up2 != (sqlite.Upgraded{From: 3}) {
			t.Errorf("the second Upgrade: %+v; want From 3, Seq 0, Backup \"\"", up2)
		}
		if id := s2.Identity(); id != id1 {
			t.Errorf("the second Upgrade: identity %v; want the first's, %v", id, id1)
		}
		sameFile(t, "the backup after the second Upgrade", real+".v2.bak", bak)
		noneAt(t, "after the second Upgrade", real+".rebuild")
	})

	// Row R35-U7: an Upgrade through a symlink to the store moves the real file: the backup is "<real path>.v2.bak",
	// nothing is at "<link>.v2.bak", and the symlink still names the real path, where an Open finds the store of
	// version 3 with the upgraded store id. Unix only.
	t.Run("R35-U7", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("not applicable: symlink")
		}
		path := v2Store(t)
		real := realOf(t, path)
		link := filepath.Join(t.TempDir(), "link.db")
		if err := os.Symlink(path, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}
		s, up := upgradeOf(t, link)
		if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade through a symlink: %+v; want From 2, Seq 2, Backup %s.v2.bak", up, real)
		}
		id := s.Identity()
		heldOpen(t, "the store upgraded through a symlink", path)
		closeStore(t, s)
		noneAt(t, "Upgrade through a symlink", link+".v2.bak", link+".rebuild")
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Fatalf("Lstat(%s): %v, %v; want the symlink still there", link, fi, err)
		}
		if to, err := os.Readlink(link); err != nil || to != path {
			t.Errorf("Readlink(%s): %q, %v; want %q", link, to, err, path)
		}
		s2 := openStore(t, link)
		if got := s2.Identity(); got != id {
			t.Errorf("Open through the symlink: identity %v; want the upgraded store's, %v", got, id)
		}
	})
}
