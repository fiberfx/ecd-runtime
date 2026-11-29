package sqlite

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// Upgraded says what Upgrade did.
type Upgraded struct {
	From   int    // the user version Upgrade found: 3, opened as it was, or 2, rebuilt
	Seq    uint64 // the last seq rebuilt; 0 when nothing was rebuilt
	Backup string // the path the old file now has; "" when nothing was rebuilt
}

// Upgrade opens the store at path owned, as Open does, and moves a store of user version 2, which go/v0.10.x wrote
// and Open refuses, to user version 3 first, under one hold of the store's lock from the read of the old file to the
// return of the owned store: no other owner opens the path, in this process or another, at any step of the move. It
// returns the store and what it did.
//
// It refuses a nil catalog, and a catalog whose record ecd_component cannot hold, before it looks at path. It works on
// the store's real path, path with every symlink resolved (when the file is missing, its folder resolved and the
// symlinks that name it followed), so that a rename moves the file, not a symlink to it; below, "the path" is that
// real path. A missing path is an error that wraps the error of its stat, as Open's does, and makes no file, not even
// the lock file, unless "<path>.v2.bak" is there (the move stopped, see below). Otherwise Upgrade takes the store's
// lock, the lock file Create, Open and Rebuild take; when another owner holds it Upgrade answers an error that names
// the store and matches store.ErrHeld, and nothing is renamed. It holds the lock to its return, and the store it
// returns holds it from then on until Close; on an error it drops it.
//
// Under the lock it reads the file's user version and journal mode through OpenReader, which takes no lock of its own.
// A store of user version 3 is opened as it is, as Open opens it, with Upgraded{From: 3}: nothing is rebuilt or
// renamed, and the store keeps its store id. A file that OpenReader refuses, of user version 1, of another user
// version or journal mode, or a SQLite file that is not a store, answers an error that matches ErrSchema (a file that
// is not SQLite at all answers SQLite's own error), and nothing is renamed. A store of user version 2 is refused, with
// an error that names "<path>.v2.bak" and matches store.ErrExist, when anything is at "<path>.v2.bak" or at its -wal
// or -shm file, before any work. Otherwise Upgrade rebuilds it as Rebuild does, from one view's Log of the reader with
// the zero Identity: the new store draws a new store id and lineage, and its history holds one row of cause rebuild
// with no parent; every deed's eid, seq, ord, trace id, span id and commit time is kept, and every Set and Unset of a
// CID in drops is skipped. The rebuilt store is written at "<path>.rebuild", what a rebuild that failed or was killed
// left there is removed first, and it is synced and the reader closed before any rename. Upgrade then renames the
// file of version 2 to "<path>.v2.bak" and its -wal and -shm files, when present, to the backup's -wal and -shm
// files, renames "<path>.rebuild" to the path, syncs the folder and opens the store, with Upgraded{From: 2, Seq: the
// last seq replayed, Backup: "<path>.v2.bak"}. The file of version 2 is never written: the backup holds it whole.
//
// A failure before the first rename leaves the file of version 2 as it was and nothing at "<path>.rebuild". A failure
// or a crash after it leaves the path missing, "<path>.v2.bak" and the whole rebuilt store at "<path>.rebuild", which
// the next Upgrade, under the lock, finishes: it renames to the backup's names a -wal or -shm file still at the path's,
// renames "<path>.rebuild" to the path, syncs the folder and opens the store, with Upgraded{From: 2, Seq: the seq of
// the store's first view, which is the last seq rebuilt since nothing commits between, Backup: "<path>.v2.bak"}. A
// path missing with "<path>.v2.bak" and nothing at "<path>.rebuild" answers an error that names both and changes
// nothing; the backup is restored by hand. Only an error of the open, after the swap, leaves the store of version 3
// whole at the path and the backup beside it, and the next Upgrade opens it as it is. ctx bounds the rebuild and the
// open.
func Upgrade(ctx context.Context, path string, cat *ecd.Catalog, drops []ecd.CID) (*Store, Upgraded, error) {
	if err := ctx.Err(); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: %w", err)
	}
	if cat == nil {
		return nil, Upgraded{}, errors.New("sqlite: upgrade: a nil catalog")
	}
	if err := valid(ecd.CatalogRecord{Components: cat.Components}); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: the catalog: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: %w", err)
	}
	real := resolve(abs)
	// A missing store makes no file, not even the lock file, unless a move that stopped left its backup.
	if _, err := os.Stat(real); err != nil && (!errors.Is(err, fs.ErrNotExist) || !exists(real+".v2.bak")) {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: %w", err)
	}
	l, err := lockFile(lockPath(real))
	if err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: %w", real, err)
	}
	s, up, err := upgrade(ctx, real, l, cat, drops)
	if err != nil {
		l.Close()
		return nil, Upgraded{}, err
	}
	return s, up, nil
}

// upgrade is Upgrade's work on the store at the real path real under its lock l, which the caller took: it finishes
// a move that stopped after the backup's rename, opens a store of version 3 as it is, or moves one of version 2. The
// store it returns owns l; on an error l is the caller's to close.
func upgrade(ctx context.Context, real string, l *os.File, cat *ecd.Catalog, drops []ecd.CID) (*Store, Upgraded,
	error) {
	bak, tmp := real+".v2.bak", real+".rebuild"
	if _, err := os.Stat(real); errors.Is(err, fs.ErrNotExist) {
		if !exists(tmp) {
			return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the store is missing, its backup %s is there and "+
				"no rebuilt store is at %s to finish the move: restore the backup by hand", real, bak, tmp)
		}
		// The move stopped after the backup's rename, and the rebuilt store, synced before it, is whole.
		if err := finish(real); err != nil {
			return nil, Upgraded{}, err
		}
		s, err := open(ctx, real, l, "upgrade")
		if err != nil {
			return nil, Upgraded{}, err
		}
		var seq uint64
		if err := s.View(ctx, func(v *ecd.View) error { seq = v.Seq(); return nil }); err != nil {
			s.lock = nil // the caller's to close
			s.Close()
			return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: %w", real, err)
		}
		return s, Upgraded{From: 2, Seq: seq, Backup: bak}, nil
	} else if err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: %w", err)
	}

	r, err := OpenReader(ctx, real)
	if err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: %w", real, err)
	}
	defer r.Close() // a second Close returns nil
	// OpenReader admits user versions 2 and 3 only, and knows the identity of a store of version 3.
	if _, known := r.Identity(); known {
		r.Close()
		s, err := open(ctx, real, l, "upgrade")
		if err != nil {
			return nil, Upgraded{}, err
		}
		return s, Upgraded{From: version}, nil
	}
	if err := absent("upgrade", bak); err != nil {
		return nil, Upgraded{}, err
	}

	var id store.Identity // a new store id and lineage: a store of version 2 keeps no identity
	if _, err := rand.Read(id.StoreID[:]); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: the store id: %w", err)
	}
	if _, err := rand.Read(id.Lineage[:]); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade: the lineage: %w", err)
	}
	moved := false
	defer func() {
		if !moved {
			remove(tmp) // before the first rename a failure leaves nothing at tmp
		}
	}()
	var seq uint64
	err = r.View(ctx, func(v *ecd.View) error {
		var err error
		seq, err = rebuildTo(ctx, "upgrade", real, cat, v.Log, store.Identity{}, id, drops)
		return err
	})
	if cerr := r.Close(); err == nil && cerr != nil { // an open file cannot be renamed on Windows
		err = fmt.Errorf("sqlite: upgrade %s: %w", real, cerr)
	}
	if err != nil {
		return nil, Upgraded{}, err
	}

	if err := os.Rename(real, bak); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the backup: %w", real, err)
	}
	moved = true // from here a failure leaves a state that the next Upgrade finishes or names
	if err = finish(real); err != nil {
		return nil, Upgraded{}, err
	}
	remove(tmp) // the path is free: an empty -wal or -shm file of the rebuilt store, if one stayed
	s, err := open(ctx, real, l, "upgrade")
	if err != nil {
		return nil, Upgraded{}, err
	}
	return s, Upgraded{From: 2, Seq: seq, Backup: bak}, nil
}

// finish completes the move of the store at the real path real once its file of version 2 is at "<real>.v2.bak": it
// renames the -wal and -shm files still at real's names to the backup's, so that no log of the old file sits beside
// the new one, renames "<real>.rebuild" to real and syncs the folder. A -wal or -shm file at both names is refused,
// with an error that names both, before the swap.
func finish(real string) error {
	bak := real + ".v2.bak"
	for _, ext := range []string{"-wal", "-shm"} {
		if !exists(real + ext) {
			continue
		}
		if exists(bak + ext) {
			return fmt.Errorf("sqlite: upgrade %s: both %s and %s are there; want one", real, real+ext, bak+ext)
		}
		if err := os.Rename(real+ext, bak+ext); err != nil {
			return fmt.Errorf("sqlite: upgrade %s: the backup's %s file: %w", real, ext, err)
		}
	}
	if err := os.Rename(real+".rebuild", real); err != nil {
		return fmt.Errorf("sqlite: upgrade %s: the swap: %w", real, err)
	}
	if err := syncDir(filepath.Dir(real)); err != nil {
		return fmt.Errorf("sqlite: upgrade %s: the store is at the path, its folder's sync failed: %w", real, err)
	}
	return nil
}

// resolve answers the real path of the store at the absolute path abs: abs with every symlink resolved, as lockPath
// resolves it. When the file is missing, it follows the symlinks that name it, up to 40, then resolves the folder, so
// that a symlink whose store a stopped move renamed still names the store's real path.
func resolve(abs string) string {
	if p, err := filepath.EvalSymlinks(abs); err == nil {
		return p
	}
	for range 40 {
		t, err := os.Readlink(abs)
		if err != nil {
			break
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(abs), t)
		}
		abs = t
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(d, filepath.Base(abs))
	}
	return abs
}

// exists reports whether anything is at path, a dangling symlink included.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
