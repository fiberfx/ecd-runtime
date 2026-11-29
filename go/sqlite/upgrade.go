package sqlite

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// Upgraded says what Upgrade did.
type Upgraded struct {
	From   int    // the user version Upgrade found: 3, opened as it was, or 2, rebuilt
	Seq    uint64 // the last seq rebuilt; 0 when nothing was rebuilt
	Backup string // the path the old file now has; "" when nothing was rebuilt
}

// upgradeRename is the rename of each step of Upgrade's move: os.Rename, which a test replaces to stop the move at a
// step as a crash there would.
var upgradeRename = os.Rename

// Upgrade opens the store at path owned, as Open does, and moves a store of user version 2, which go/v0.10.x wrote
// and Open refuses, to user version 3 first, under one hold of the store's lock from the read of the old file to the
// return of the owned store: no other owner opens the path, in this process or another, at any step of the move. It
// returns the store and what it did.
//
// It refuses a nil catalog, and a catalog whose record ecd_component cannot hold, before it looks at path. It works on
// the store's real path, path with every symlink resolved (when the file is missing, its folder resolved and the
// symlinks that name it followed), so that a rename moves the file, not a symlink to it; below, "the path" is that
// real path and "the backup" is "<path>.v2.bak". A missing path is an error that wraps the error of its stat, as
// Open's does, and makes no file, not even the lock file, unless the backup is there (a move that stopped, see
// below). Otherwise Upgrade takes the store's lock, the lock file "<path>.lock" that Create, Open and Rebuild take, and
// no other; when another owner holds it Upgrade answers an error that names the store and matches store.ErrHeld, and
// nothing is renamed. It holds the lock to its return, and the store it returns holds it from then on until Close; on
// an error it drops it.
//
// Under the lock, when anything is at the backup or at its -wal or -shm file, Upgrade reads the user version from the
// file's header, bytes 60 to 63, without opening a connection, so that no -wal or -shm file is made beside a file
// whose own log may have moved: a store of user version 3 there (one that an earlier Upgrade made, whose header its
// close wrote) is opened as it is, and any other file is refused with an error that names each of the three files
// present and matches store.ErrExist, nothing changed. When none of the three is there, Upgrade reads the file's
// user version and journal mode through OpenReader, which takes no lock of its own. A store of user version 3 is
// opened as it is, as Open opens it, with Upgraded{From: 3}: nothing is rebuilt or renamed, and the store keeps its
// store id. A file that OpenReader refuses, of user version 1, of another user version or journal mode, a SQLite file
// that is not a store or a file that is not SQLite at all, answers an error that matches ErrSchema, and nothing is
// renamed. A store of user version 2 is rebuilt as Rebuild does, from one view's Log of the reader with the zero
// Identity, its -wal file's deeds included: the new store draws a new store id and lineage, and its history holds one
// row of cause rebuild with no parent; every deed's eid, seq, ord, trace id, span id and commit time is kept, and
// every Set and Unset of a CID in drops is skipped. The rebuilt store is written at "<path>.rebuild", with no lock of
// its own, what a rebuild that failed or was killed left there is removed first, and it is synced and the reader
// closed before any rename. Upgrade then renames, in this order, the old file's -shm file and its -wal file, when
// present, to the backup's -shm and -wal files, the old file to the backup (the file last, so that it never stands
// beside a log that is not its own), and "<path>.rebuild" to the path; it syncs the folder and opens the store, with
// Upgraded{From: 2, Seq: the last seq replayed, Backup: the backup}. The file of version 2 is never written: the
// backup and its -wal file, which a reader opens together, hold every deed it held.
//
// A failure before the first rename leaves the file of version 2 as it was and nothing at "<path>.rebuild". An error of
// a rename reverses the renames done before it, in reverse order, best effort: when each succeeds, the files are as the
// move found them and "<path>.rebuild" is removed; when one fails, the error says so and the files are left as they
// are. A crash at a rename leaves the files as that rename found them. Before the old file's rename, the file of
// version 2 stays at the path, and the next Upgrade refuses it, naming the backup's -shm or -wal file that is there and
// saying how to undo it by hand. After it, the path, its -wal and its -shm file are missing and the backup and
// "<path>.rebuild" are there, with no -wal file of the rebuilt store but an empty one: only in this state does the next
// Upgrade, under the lock, finish the move: it renames "<path>.rebuild" to the path, syncs the folder, removes the
// rebuilt store's leftover -wal and -shm files and opens the store, with Upgraded{From: 2, Seq: the seq of the store's
// first view, which is the last seq rebuilt since nothing commits between, Backup: the backup}. Any other mix of files
// with the path missing and the backup there answers an error that names each file present of the path's -wal and -shm,
// the backup and its -wal and -shm, and "<path>.rebuild" and its -wal and -shm, and changes nothing; it is resolved by
// hand. A store is never opened beside a -wal file that is not its own. The lock keeps out every owner, not an
// OpenReader: no OpenReader of the path may run during Upgrade, and a -wal or -shm file that appears at the path's
// names during the move, before the swap or before the open, is refused with an error that names it, the files left as
// they are. Only an error of the folder's sync or of the open, after the swap, leaves the store of version 3 whole at
// the path and the backup beside it, and the next Upgrade opens it as it is. ctx bounds the rebuild and the open.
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
	handed := false
	defer func() {
		if !handed {
			l.Close() // on an error and on a panic, until the store holds the lock
		}
	}()
	s, up, err := upgrade(ctx, real, l, cat, drops)
	if err != nil {
		return nil, Upgraded{}, err
	}
	handed = true
	return s, up, nil
}

// upgrade is Upgrade's work on the store at the real path real under its lock l, which the caller took: it finishes
// a move that stopped after the old file's rename, opens a store of version 3 as it is, or moves one of version 2.
// The store it returns owns l; on an error l is the caller's to close.
func upgrade(ctx context.Context, real string, l *os.File, cat *ecd.Catalog, drops []ecd.CID) (*Store, Upgraded,
	error) {
	bak, tmp := real+".v2.bak", real+".rebuild"
	if _, err := os.Stat(real); errors.Is(err, fs.ErrNotExist) {
		files := present(real+"-wal", real+"-shm", bak, bak+"-wal", bak+"-shm", tmp, tmp+"-wal", tmp+"-shm")
		if !exists(bak) || !exists(tmp) || exists(real+"-wal") || exists(real+"-shm") || !emptyLog(tmp+"-wal") {
			return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the store is missing beside %s; want the backup "+
				"and the rebuilt store, with no -wal file but an empty one, and no -wal or -shm file at the path's "+
				"names, to finish the move: resolve by hand", real, strings.Join(files, ", "))
		}
		// The move stopped after the old file's rename: the rebuilt store, synced before it, is whole.
		if err := upgradeRename(tmp, real); err != nil {
			return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the swap: %w", real, err)
		}
		if err := syncDir(filepath.Dir(real)); err != nil {
			return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the store is at the path, its folder's sync "+
				"failed: %w", real, err)
		}
		remove(tmp) // the path is free: the rebuilt store's empty -wal or -shm file, if one stayed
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

	if held := present(bak, bak+"-wal", bak+"-shm"); len(held) > 0 {
		// No connection to a file whose log may have moved: its header says whether an earlier Upgrade made it.
		if v, err := userVersion(real); err == nil && v == version {
			s, err := open(ctx, real, l, "upgrade")
			if err != nil {
				return nil, Upgraded{}, err
			}
			return s, Upgraded{From: version}, nil
		}
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: %s: %w; a move that stopped before the file's rename "+
			"is undone by hand: rename %s-wal and %s-shm back to %s-wal and %s-shm, then Upgrade again; an earlier "+
			"backup is moved away by hand", real, strings.Join(held, ", "), store.ErrExist, bak, bak, real, real)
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

	steps := [...]struct {
		from, to string
		log      bool // the -shm or -wal file, which may be absent
	}{
		{real + "-shm", bak + "-shm", true},
		{real + "-wal", bak + "-wal", true},
		{real, bak, false},
		{tmp, real, false},
	}
	// The old file's log before the file itself: a crash between two renames leaves the file of version 2 at the path
	// with what is left of its log, or no file at the path at all, never a file beside a log that is not its own.
	order := [...]int{0, 1, 2, 3}
	var done [][2]string
	for _, i := range order {
		st := steps[i]
		if st.log && !exists(st.from) {
			continue
		}
		if st.from == tmp {
			if err := noLog(real); err != nil {
				return nil, Upgraded{}, err
			}
		}
		if err := upgradeRename(st.from, st.to); err != nil {
			err = fmt.Errorf("sqlite: upgrade %s: rename %s to %s: %w", real, st.from, st.to, err)
			for j := len(done) - 1; j >= 0; j-- { // best effort: the files back as the move found them
				if rerr := upgradeRename(done[j][1], done[j][0]); rerr != nil {
					return nil, Upgraded{}, fmt.Errorf("%w; reversing the renames done failed, the files are left as "+
						"they are: %v", err, rerr)
				}
			}
			moved = false // the files are as the move found them: the deferred remove clears tmp
			return nil, Upgraded{}, err
		}
		done = append(done, [2]string{st.from, st.to})
		moved = true // from here a crash leaves the files as they are, which the next Upgrade finishes or names
	}
	if err := syncDir(filepath.Dir(real)); err != nil {
		return nil, Upgraded{}, fmt.Errorf("sqlite: upgrade %s: the store is at the path, its folder's sync failed: %w",
			real, err)
	}
	remove(tmp) // the path is free: an empty -wal or -shm file of the rebuilt store, if one stayed
	if err := noLog(real); err != nil {
		return nil, Upgraded{}, err
	}
	s, err := open(ctx, real, l, "upgrade")
	if err != nil {
		return nil, Upgraded{}, err
	}
	return s, Upgraded{From: 2, Seq: seq, Backup: bak}, nil
}

// noLog answers nil when nothing is at the -wal and -shm files of the path real, and otherwise an error that names
// them: during the move they are the backup's, and one there now was made by a connection that no lock keeps out, an
// OpenReader of the path, beside a file that it does not belong to.
func noLog(real string) error {
	if stray := present(real+"-wal", real+"-shm"); len(stray) > 0 {
		return fmt.Errorf("sqlite: upgrade %s: %s appeared during the move, made by an OpenReader of the path, "+
			"which no lock keeps out; no OpenReader of the path may run during Upgrade: remove them, then Upgrade "+
			"again", real, strings.Join(stray, ", "))
	}
	return nil
}

// emptyLog reports whether nothing, or an empty file, is at path: the -wal file of a rebuilt store that its close
// left as rebuildTo requires.
func emptyLog(path string) bool {
	fi, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist) || (err == nil && fi.Size() == 0)
}

// userVersion reads the user version from the header of the SQLite file at path, its bytes 60 to 63, with no
// connection, so that no -wal or -shm file is made beside it. A file shorter than the header of 100 bytes, or one that
// does not begin with "SQLite format 3" and a zero byte, answers an error.
func userVersion(path string) (uint32, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var h [100]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return 0, err
	}
	if string(h[:16]) != "SQLite format 3\x00" {
		return 0, fmt.Errorf("%s is not a SQLite file", path)
	}
	return binary.BigEndian.Uint32(h[60:64]), nil
}

// present answers those of paths at which anything is, a dangling symlink included, in their order.
func present(paths ...string) []string {
	var at []string
	for _, p := range paths {
		if exists(p) {
			at = append(at, p)
		}
	}
	return at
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
