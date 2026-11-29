package sqlite_test

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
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

// errCrash is the error of a rename that FailRename stops, as a crash there would.
var errCrash = errors.New("the test's crash at this rename")

// onlyLock fails the test unless the one lock file in the folder of the store at the real path real is "<real>.lock":
// Upgrade takes no lock of "<real>.rebuild".
func onlyLock(t *testing.T, real string) {
	t.Helper()
	es, err := os.ReadDir(filepath.Dir(real))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var locks []string
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".lock") {
			locks = append(locks, e.Name())
		}
	}
	if len(locks) != 1 || locks[0] != filepath.Base(real)+".lock" {
		t.Errorf("the lock files beside the store: %v; want %s.lock alone", locks, filepath.Base(real))
	}
}

// copyFile copies the file at from to the path to, which must succeed.
func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

// walOnlyStore makes a store of user version 2 whose deed of seq 2 lives only in its -wal file, and returns its path:
// testdata/v2.sql with the deeds of seq 2 taken out and the file checkpointed by the close of its last connection,
// then the deeds put back on a connection with wal_autocheckpoint(0), and the file and its -wal file copied to a new
// path while that connection is open, so that the copy's file holds seq 1 only.
func walOnlyStore(t *testing.T) string {
	t.Helper()
	src := v2Store(t)
	type deedRow struct {
		id, trace, span, body []byte
		seq, ord, at          int64
	}
	var saved []deedRow
	db, err := sql.Open("sqlite", "file:"+src+"?mode=rw")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(1)
	rows, err := db.Query(`SELECT d.id, d.seq, d.ord, d.at, d.trace_id, d.span_id, b.body FROM deed d
LEFT JOIN deed_body b ON b.id = d.id WHERE d.seq = 2`)
	if err != nil {
		t.Fatalf("the deeds of seq 2: %v", err)
	}
	for rows.Next() {
		var r deedRow
		if err := rows.Scan(&r.id, &r.seq, &r.ord, &r.at, &r.trace, &r.span, &r.body); err != nil {
			t.Fatalf("the deeds of seq 2: %v", err)
		}
		saved = append(saved, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(saved) == 0 {
		t.Fatalf("the deeds of seq 2: %d, %v; want at least one", len(saved), err)
	}
	for _, q := range []string{"DELETE FROM deed_body WHERE id IN (SELECT id FROM deed WHERE seq = 2)",
		"DELETE FROM deed WHERE seq = 2"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil { // the last connection: the file takes the log, and the -wal file goes
		t.Fatalf("Close: %v", err)
	}

	w, err := sql.Open("sqlite", "file:"+src+"?mode=rw&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	w.SetMaxOpenConns(1)
	defer w.Close()              // after the copy
	null := func(b []byte) any { // NULL, not an empty blob, for an absent id
		if b == nil {
			return nil
		}
		return b
	}
	for _, r := range saved {
		if _, err := w.Exec("INSERT INTO deed (id, seq, ord, at, trace_id, span_id) VALUES (?, ?, ?, ?, ?, ?)", r.id,
			r.seq, r.ord, r.at, null(r.trace), null(r.span)); err != nil {
			t.Fatalf("INSERT INTO deed: %v", err)
		}
		if r.body != nil {
			if _, err := w.Exec("INSERT INTO deed_body (id, body) VALUES (?, ?)", r.id, r.body); err != nil {
				t.Fatalf("INSERT INTO deed_body: %v", err)
			}
		}
	}
	dst := filepath.Join(t.TempDir(), "walonly.db")
	copyFile(t, src, dst)
	copyFile(t, src+"-wal", dst+"-wal")
	return dst
}

// seqOfFile answers the last seq of the deed table in the file at path alone: a copy of the file, with no -wal file
// beside it, read through a connection of its own.
func seqOfFile(t *testing.T, path string) int64 {
	t.Helper()
	c := filepath.Join(t.TempDir(), "alone.db")
	copyFile(t, path, c)
	var seq int64
	if err := rawDB(t, c).QueryRow("SELECT coalesce(max(seq), 0) FROM deed").Scan(&seq); err != nil {
		t.Fatalf("the seq of %s alone: %v", path, err)
	}
	return seq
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
		onlyLock(t, real)
		sameTimedLog(t, "the backup's log", timedLog(t, openReader(t, real+".v2.bak")), want)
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

		for _, ext := range []string{"-wal", "-shm"} { // each piece of the backup alone
			p := v2Store(t)
			rp := realOf(t, p)
			b := files(t, p)
			piece := []byte("an earlier backup's " + ext + " file")
			if err := os.WriteFile(rp+".v2.bak"+ext, piece, 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			upgradeRefused(t, "the backup's "+ext+" file alone", p, store.ErrExist, rp+".v2.bak"+ext)
			sameFile(t, "the file of version 2 beside the backup's "+ext+" file", p, b)
			sameFile(t, "the backup's "+ext+" file", rp+".v2.bak"+ext, piece)
			noneAt(t, "the backup's "+ext+" file alone", rp+".v2.bak", rp+".rebuild", rp+"-wal", rp+"-shm")
		}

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
			{"not SQLite", sqlite.ErrSchema, func(p string) {
				if err := os.WriteFile(p, bytes.Repeat([]byte("not a SQLite file. "), 20), 0o644); err != nil {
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
		restore := sqlite.FailRename(t, 4, errCrash, false) // the swap: the -shm, the -wal and the file are renamed
		upgradeRefused(t, "the move stopped before the swap", path, errCrash)
		restore()
		noneAt(t, "the move stopped before the swap", real, real+"-wal", real+"-shm")

		s, up := upgradeOf(t, path)
		if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade of a stopped move: %+v; want From 2, Seq 2, Backup %s.v2.bak", up, real)
		}
		sameTimedLog(t, "the log of the finished move", timedLog(t, s), want)
		sameFile(t, "the backup of the finished move", real+".v2.bak", before)
		heldOpen(t, "the store of the finished move", path)
		noneAt(t, "after the finished move", real+".rebuild")
		onlyLock(t, real)

		alone := v2Store(t)
		ra := realOf(t, alone)
		kept := files(t, alone)
		if err := os.Rename(ra, ra+".v2.bak"); err != nil {
			t.Fatalf("Rename: %v", err)
		}
		upgradeRefused(t, "a backup alone", alone, nil, ra, ra+".v2.bak")
		sameFile(t, "the backup alone", ra+".v2.bak", kept)
		noneAt(t, "a backup alone", ra, ra+".rebuild")

		// Another mix: the move stopped before the swap, and a -wal file stands at the path's name.
		mix := v2Store(t)
		rm := realOf(t, mix)
		restore = sqlite.FailRename(t, 4, errCrash, false)
		upgradeRefused(t, "the move stopped before the swap", mix, errCrash)
		restore()
		stray := []byte("a -wal file that is not the rebuilt store's")
		if err := os.WriteFile(rm+"-wal", stray, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		rebuilt := files(t, rm+".rebuild")
		upgradeRefused(t, "a -wal file at the path's name", mix, nil, rm+"-wal", rm+".v2.bak", rm+".rebuild")
		noneAt(t, "a -wal file at the path's name", rm)
		sameFile(t, "the stray -wal file", rm+"-wal", stray)
		sameFile(t, "the rebuilt store", rm+".rebuild", rebuilt)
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

	// Row R35-U10: a crash between each pair of renames, on a store whose deed of seq 2 lives only in its -wal file:
	// FailRename stops the move at the k-th rename, and the next Upgrade either finishes it with every deed, the one in
	// the -wal file among them, or refuses it naming the backup's files that are there; it never opens a file beside a
	// log that is not its own, and makes no -wal file beside the old file. k 1 stops before the -shm file's rename
	// (nothing renamed; the next Upgrade moves the store), k 2 before the -wal file's (the file of version 2 and its
	// -wal file at the path; refused, naming the backup's -shm file), k 3 before the file's (the file at the path
	// without its log; refused, naming the backup's -wal and -shm files), k 4 before the swap (the next Upgrade
	// finishes it).
	t.Run("R35-U10", func(t *testing.T) {
		want, _ := v2Log(t)
		for k := 1; k <= 4; k++ {
			path := walOnlyStore(t)
			real := realOf(t, path)
			before := files(t, path)
			restore := sqlite.FailRename(t, k, errCrash, false)
			upgradeRefused(t, fmt.Sprintf("k %d: the stopped move", k), path, errCrash)
			restore()
			bak := real + ".v2.bak"
			switch k {
			case 1, 4:
				s, up := upgradeOf(t, path)
				if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: bak}) {
					t.Errorf("k %d: the next Upgrade: %+v; want From 2, Seq 2, Backup %s", k, up, bak)
				}
				sameTimedLog(t, fmt.Sprintf("k %d: the upgraded log", k), timedLog(t, s), want)
				sameTimedLog(t, fmt.Sprintf("k %d: the backup's log", k), timedLog(t, openReader(t, bak)), want)
				noneAt(t, fmt.Sprintf("k %d: after the move", k), real+".rebuild")
				onlyLock(t, real)
			case 2:
				upgradeRefused(t, "k 2: the next Upgrade", path, store.ErrExist, bak+"-shm")
				sameFile(t, "k 2: the file of version 2", path, before)
				if _, err := os.Lstat(real + "-wal"); err != nil {
					t.Errorf("k 2: the file of version 2 lost its -wal file: %v", err)
				}
				noneAt(t, "k 2: the next Upgrade", bak, bak+"-wal")
			case 3:
				upgradeRefused(t, "k 3: the next Upgrade", path, store.ErrExist, bak+"-wal", bak+"-shm")
				sameFile(t, "k 3: the file of version 2", path, before)
				noneAt(t, "k 3: the next Upgrade, which opens no connection to the file", real+"-wal", real+"-shm",
					bak)
			}
		}
	})

	// Row R35-U11: a store whose deed of seq 2 lives only in its -wal file (the file alone holds seq 1) upgrades with
	// every deed: the new store answers Seq 2 and the whole log, and the backup, read through OpenReader at
	// "<path>.v2.bak" with its -wal file beside it, answers the whole log too.
	t.Run("R35-U11", func(t *testing.T) {
		path := walOnlyStore(t)
		real := realOf(t, path)
		if seq := seqOfFile(t, path); seq != 1 {
			t.Fatalf("the fixture's file alone holds seq %d; want 1, with seq 2 in its -wal file only", seq)
		}
		want, _ := v2Log(t)
		s, up := upgradeOf(t, path)
		if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade of a store with deeds in its -wal file only: %+v; want From 2, Seq 2", up)
		}
		sameTimedLog(t, "the upgraded log", timedLog(t, s), want)
		sameTimedLog(t, "the backup's log", timedLog(t, openReader(t, real+".v2.bak")), want)
	})

	// Row R35-U12: OpenReader of a file that is not a SQLite database, which SQLite answers SQLITE_NOTADB, answers an
	// error that matches ErrSchema and leaves the file as it was; so does Upgrade (row R35-U4).
	t.Run("R35-U12", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "text.db")
		b := bytes.Repeat([]byte("not a SQLite file. "), 20)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		r, err := sqlite.OpenReader(bg, p)
		if err == nil {
			r.Close()
		}
		if !errors.Is(err, sqlite.ErrSchema) {
			t.Errorf("OpenReader of a file that is not SQLite: %v; want an error that matches ErrSchema", err)
		}
		sameFile(t, "the file that is not SQLite", p, b)
	})

	// Row R35-U13: an empty store of version 2, seq 0, upgrades: From 2, Seq 0, the backup there, an empty log and one
	// row of ecd_history with fork 0.
	t.Run("R35-U13", func(t *testing.T) {
		path := v2Store(t)
		makeFile(t, path, false, "DELETE FROM deed_body", "DELETE FROM deed", "DELETE FROM state",
			"DELETE FROM entity")
		real := realOf(t, path)
		start := time.Now().UnixMilli()
		s, up := upgradeOf(t, path)
		end := time.Now().UnixMilli()
		if up != (sqlite.Upgraded{From: 2, Seq: 0, Backup: real + ".v2.bak"}) {
			t.Errorf("Upgrade of an empty store of version 2: %+v; want From 2, Seq 0, Backup %s.v2.bak", up, real)
		}
		if l := timedLog(t, s); len(l) != 0 {
			t.Errorf("the upgraded empty store's log holds %d deeds; want none", len(l))
		}
		oneRebuildRow(t, path, s.Identity().Lineage, nil, 0, start, end)
	})

	// Row R35-U14: an error of a rename that is no crash reverses the renames done, in reverse order: FailRename fails
	// the k-th rename once, for k 2 (the -wal file), 3 (the file) and 4 (the swap), on a store whose deed of seq 2
	// lives only in its -wal file; the file of version 2 is back at the path with its -wal and -shm files, nothing is
	// at the backup's names or at "<path>.rebuild", and the next Upgrade moves the store with every deed.
	t.Run("R35-U14", func(t *testing.T) {
		want, _ := v2Log(t)
		for k := 2; k <= 4; k++ {
			path := walOnlyStore(t)
			real := realOf(t, path)
			before := files(t, path)
			restore := sqlite.FailRename(t, k, errCrash, true)
			upgradeRefused(t, fmt.Sprintf("k %d: a rename's error", k), path, errCrash)
			restore()
			sameFile(t, fmt.Sprintf("k %d: the file of version 2 after the reversal", k), path, before)
			for _, f := range []string{real + "-wal", real + "-shm"} {
				if _, err := os.Lstat(f); err != nil {
					t.Errorf("k %d: %s is not back after the reversal: %v", k, f, err)
				}
			}
			noneAt(t, fmt.Sprintf("k %d: after the reversal", k), real+".v2.bak", real+".v2.bak-wal",
				real+".v2.bak-shm", real+".rebuild")
			s, up := upgradeOf(t, path)
			if up != (sqlite.Upgraded{From: 2, Seq: 2, Backup: real + ".v2.bak"}) {
				t.Errorf("k %d: the next Upgrade: %+v; want From 2, Seq 2", k, up)
			}
			sameTimedLog(t, fmt.Sprintf("k %d: the upgraded log", k), timedLog(t, s), want)
		}
	})

	// Row R35-U15: a -wal file that appears at the path's name during the move, as an OpenReader of the path, which no
	// lock keeps out, makes it, is refused with an error that names it and says no OpenReader may run, the files left
	// as they are: after the old file's rename (before the swap; the next Upgrade then names it among the files of a
	// stopped move) and after the swap (before the open).
	t.Run("R35-U15", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		stray := func() {
			if err := os.WriteFile(real+"-wal", nil, 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}
		restore := sqlite.AfterRename(t, 3, stray) // the file is at the backup's name
		upgradeRefused(t, "a -wal file before the swap", path, nil, real+"-wal", "OpenReader")
		restore()
		noneAt(t, "a -wal file before the swap", real)
		upgradeRefused(t, "the next Upgrade beside the stray -wal file", path, nil, real+"-wal", real+".v2.bak",
			real+".rebuild")
		noneAt(t, "the next Upgrade beside the stray -wal file", real)

		after := v2Store(t)
		ra := realOf(t, after)
		restore = sqlite.AfterRename(t, 4, func() { // the swap is done
			if err := os.WriteFile(ra+"-wal", nil, 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		})
		upgradeRefused(t, "a -wal file before the open", after, nil, ra+"-wal", "OpenReader")
		restore()
	})

	// Row R35-U16: a stopped move whose rebuilt store has a -wal file that is not empty, which rebuildTo never leaves,
	// is not finished: the next Upgrade answers an error that names "<path>.rebuild-wal", and changes nothing.
	t.Run("R35-U16", func(t *testing.T) {
		path := v2Store(t)
		real := realOf(t, path)
		restore := sqlite.FailRename(t, 4, errCrash, false)
		upgradeRefused(t, "the move stopped before the swap", path, errCrash)
		restore()
		log := []byte("a write-ahead log the rebuilt store's close did not leave")
		if err := os.WriteFile(real+".rebuild-wal", log, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		rebuilt := files(t, real+".rebuild")
		upgradeRefused(t, "a rebuilt store with a -wal file", path, nil, real+".rebuild-wal")
		noneAt(t, "a rebuilt store with a -wal file", real)
		sameFile(t, "the rebuilt store", real+".rebuild", rebuilt)
		sameFile(t, "its -wal file", real+".rebuild-wal", log)
	})
}
