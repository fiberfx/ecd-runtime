package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// sqlRebuilt writes the history's row of a rebuild: the new lineage, its parent (the source's lineage, or NULL), its
// fork (the last seq of the replay), the cause rebuild and the time in Unix milliseconds.
const sqlRebuilt = `INSERT INTO ecd_history (lineage, parent, fork, cause, at) VALUES (?, ?, ?, 'rebuild', ?)`

// Rebuild makes a new store at path for the catalog cat from the deeds of src, the Log of a view of the store it
// replaces, and returns the last seq it replayed. It replays src with store.Rebuild, which keeps every deed's eid,
// seq, Ord, trace id, span id and commit time and skips every Set and Unset of a CID in drops, into a store written
// beside path, at "<path>.rebuild", which takes the path by one rename only once the last seq is committed: a store
// appears at path only whole.
//
// from is the identity of the store that src reads, as Reader.Identity answers it: the new store keeps its store id,
// draws a new lineage from crypto/rand, and names from's lineage as its parent. The zero Identity, that of a store of
// version 2, which keeps none, draws a new store id too and names no parent. A from with one half zero and the other
// not is refused, as are a nil catalog, a nil source and a catalog whose record ecd_component cannot hold, before
// anything is made.
//
// Rebuild takes the lock of path, the lock file Create and Open take, before it looks at path, so that an owner of a
// store at path, in this process or another, refuses it with an error that matches store.ErrHeld; it then refuses
// anything at path, at its -wal file or at its -shm file with an error that matches store.ErrExist. It holds the lock
// to its return, so no Create, Open or other Rebuild of path runs meanwhile. Under the lock it removes what a Rebuild
// that failed or was killed left at "<path>.rebuild" and at its -wal and -shm files, then makes the temporary store
// with the catalog and the identity, without the history's row of a create and with no lock of its own, and replays src
// into it. It writes in one transaction one row of ecd_history: the new lineage, from's lineage as parent or NULL, the
// last seq as fork, cause rebuild and the time in Unix milliseconds. It then closes the temporary store, refuses it
// when its -wal file is not empty after the close, syncs the file, renames it to path, syncs the folder and drops the
// lock. An error of any step, a refusal of store.Rebuild among them (an undeclared CID, a gap in the seqs, a deed the
// store does not commit), and a panic of src remove the temporary file and its -wal and -shm files: nothing is left at
// path, and a second Rebuild of path runs. Only an error of the folder's sync, after the rename, leaves the whole store
// at path. ctx bounds the replay and the history's row.
//
// A host whose store may be of user_version 2, which Open refuses, calls Upgrade (ecr.UpgradeStore), which runs this
// rebuild under the store's own lock and swaps the files, keeping the old one as "<path>.v2.bak"; not Rebuild and a
// swap by hand, which leave a window for a second owner between the read and the open. Rebuild reads such a store
// into a new path through OpenReader and one view's Log, with the zero Identity:
//
//	r, err := sqlite.OpenReader(ctx, oldPath)
//	...
//	err = r.View(ctx, func(v *ecd.View) error {
//		_, err := sqlite.Rebuild(ctx, newPath, cat, v.Log, store.Identity{}, nil)
//		return err
//	})
//
// and the file of version 2 is never written.
func Rebuild(ctx context.Context, path string, cat *ecd.Catalog, src store.DeedSource, from store.Identity,
	drops []ecd.CID) (seq uint64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("sqlite: rebuild: %w", err)
	}
	switch {
	case cat == nil:
		return 0, errors.New("sqlite: rebuild: a nil catalog")
	case src == nil:
		return 0, errors.New("sqlite: rebuild: a nil source")
	case (from.StoreID == [16]byte{}) != (from.Lineage == [16]byte{}):
		return 0, fmt.Errorf("sqlite: rebuild: the source's identity %v has one half zero; want both or neither",
			from)
	}
	if err := valid(ecd.CatalogRecord{Components: cat.Components}); err != nil {
		return 0, fmt.Errorf("sqlite: rebuild: the catalog: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, fmt.Errorf("sqlite: rebuild: %w", err)
	}
	id := store.Identity{StoreID: from.StoreID}
	if from.StoreID == ([16]byte{}) {
		if _, err := rand.Read(id.StoreID[:]); err != nil {
			return 0, fmt.Errorf("sqlite: rebuild: the store id: %w", err)
		}
	}
	if _, err := rand.Read(id.Lineage[:]); err != nil {
		return 0, fmt.Errorf("sqlite: rebuild: the lineage: %w", err)
	}

	l, err := lockFile(lockPath(abs))
	if err != nil {
		return 0, fmt.Errorf("sqlite: rebuild %s: %w", abs, err)
	}
	defer l.Close() // the last of the deferred calls: the temporary file is gone before another owner can look
	if err := absent("rebuild", abs); err != nil {
		return 0, err
	}
	// On every return and on a panic; after the rename nothing is at "<path>.rebuild", where rebuildTo builds.
	defer remove(abs + ".rebuild")
	seq, err = rebuildTo(ctx, "rebuild", abs, cat, src, from, id, drops)
	if err != nil {
		return 0, err
	}
	if err := os.Rename(abs+".rebuild", abs); err != nil {
		return 0, fmt.Errorf("sqlite: rebuild %s: %w", abs, err)
	}
	if err := syncDir(filepath.Dir(abs)); err != nil {
		return 0, fmt.Errorf("sqlite: rebuild %s: the store is at the path, its folder's sync failed: %w", abs, err)
	}
	return seq, nil
}

// rebuildTo is the work of Rebuild and Upgrade under the lock of the absolute path abs, which the caller holds and
// keeps: it removes what a rebuild that failed or was killed left at "<abs>.rebuild" and at its -wal and -shm files,
// makes the temporary store there with the catalog cat and the identity id, without the history's row of a create and
// with no lock of its own, replays src into it with store.Rebuild, skipping every Set and Unset of a CID in drops,
// writes in one transaction the history's row of the rebuild (id's lineage, from's lineage as parent or NULL, the last
// seq as fork, the time in Unix milliseconds), closes the store, refuses it when its -wal file is not empty after the
// close, and syncs the file. It returns the last seq it replayed, with the whole store at "<abs>.rebuild" for the
// caller to rename. An error of any step, and a panic of src, remove the temporary file and its -wal and -shm files
// before rebuildTo returns; nothing at abs is touched. op names the call in the errors; ctx bounds the replay and the
// history's row.
func rebuildTo(ctx context.Context, op, abs string, cat *ecd.Catalog, src store.DeedSource, from, id store.Identity,
	drops []ecd.CID) (seq uint64, err error) {
	tmp := abs + ".rebuild"
	// What a rebuild that failed or was killed left is this one's to clear: the lock is held, so none is running.
	remove(tmp)
	done := false
	defer func() {
		if !done {
			remove(tmp) // on an error and on a panic of src, after the store's Close below
		}
	}()
	if err := absent(op, tmp); err != nil {
		return 0, err
	}
	s, err := build(ctx, tmp, cat, id, false)
	if err != nil {
		return 0, fmt.Errorf("sqlite: %s %s: %w", op, abs, err)
	}
	opened := true
	defer func() {
		if opened {
			s.Close()
		}
	}()

	seq, err = store.Rebuild(ctx, src, s, drops)
	if err != nil {
		return 0, fmt.Errorf("sqlite: %s %s: %w", op, abs, err)
	}
	if err := rebuilt(ctx, s.w, id.Lineage, from, seq, time.Now().UnixMilli()); err != nil {
		return 0, fmt.Errorf("sqlite: %s %s: the history's row: %w", op, abs, medium(err))
	}
	opened = false
	if err := s.Close(); err != nil {
		return 0, fmt.Errorf("sqlite: %s %s: %w", op, abs, err)
	}
	if fi, err := os.Lstat(tmp + "-wal"); err == nil && fi.Size() > 0 {
		return 0, fmt.Errorf("sqlite: %s %s: the rebuilt store kept a write-ahead log of %d bytes after it closed",
			op, abs, fi.Size())
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("sqlite: %s %s: %w", op, abs, err)
	}
	if err := syncFile(tmp); err != nil {
		return 0, fmt.Errorf("sqlite: %s %s: %w", op, abs, err)
	}
	done = true
	return seq, nil
}

// rebuilt writes through db, in one transaction, the history's row of a rebuild: the lineage, the lineage of from
// as its parent, or NULL when from is zero, the seq fork and the time at, in Unix milliseconds. ctx bounds it.
func rebuilt(ctx context.Context, db *sql.DB, lineage [16]byte, from store.Identity, fork uint64, at int64) error {
	var parent any // NULL: the source keeps no identity
	if from.Lineage != ([16]byte{}) {
		parent = from.Lineage[:]
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // after Commit it changes nothing
	if _, err := tx.ExecContext(ctx, sqlRebuilt, lineage[:], parent, int64(fork), at); err != nil {
		return err
	}
	return tx.Commit()
}

// syncFile syncs the file at path to the storage: on darwin os.File.Sync is a full fsync.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
