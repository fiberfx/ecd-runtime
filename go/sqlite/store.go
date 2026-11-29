package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// ErrSchema is matched by Open and OpenReader of a file with the wrong schema, user version or journal mode, and by a
// view's Log of a deed with a malformed eid, ord, trace id, span id or body. The other sentinels are package store's:
// store.ErrExist, store.ErrHeld, store.ErrNested, store.ErrSeq, store.ErrClosed and store.ErrBusy.
var ErrSchema = errors.New("sqlite: not an owner store")

// Store is an owner store in one SQLite file. It holds the store's lock from Create or Open to Close. It is used on
// the owner goroutine only.
type Store struct {
	w      *sql.DB     // the writer: one connection, _txlock=immediate; nil in a Reader
	r      *sql.DB     // the reader: one connection, query_only(1)
	path   string      // the absolute path of the file, on which each Hydrate opens its own connection
	lock   *os.File    // the lock file, flocked from Open to Close; nil in a Reader
	busy   atomic.Bool // a view or a Hydrate holds r: the guard of store.ErrNested
	closed atomic.Bool // Close has run: the guard of store.ErrClosed
}

// The Store is a store of package store that commits at a named seq; its durability class is D2.
var (
	_ store.Store    = (*Store)(nil)
	_ store.Importer = (*Store)(nil)
)

// writerPragmas is the writer's pragma list, in order. On darwin it adds a full fsync of every commit and
// checkpoint.
func writerPragmas() []string {
	p := []string{"busy_timeout(2000)", "foreign_keys(1)", "synchronous(FULL)"}
	if runtime.GOOS == "darwin" {
		p = append(p, "fullfsync(1)", "checkpoint_fullfsync(1)")
	}
	return p
}

// readerPragmas is the reader's pragma list, in order.
func readerPragmas() []string { return []string{"busy_timeout(2000)", "query_only(1)"} }

const sqlWAL = `PRAGMA journal_mode = WAL`

// schema is the store's tables, executed by Create in one transaction.
const schema = `CREATE TABLE entity (
  id   BLOB    NOT NULL PRIMARY KEY CHECK (length(id) = 16),
  seq  INTEGER NOT NULL,
  gone INTEGER
) STRICT, WITHOUT ROWID;
CREATE TABLE state (
  id    BLOB    NOT NULL REFERENCES entity (id) CHECK (length(id) = 16),
  cid   INTEGER NOT NULL,
  value BLOB,
  seq   INTEGER NOT NULL,
  PRIMARY KEY (id, cid)
) STRICT, WITHOUT ROWID;
CREATE TABLE deed (
  id       BLOB    NOT NULL PRIMARY KEY CHECK (length(id) = 16),
  seq      INTEGER NOT NULL,
  ord      INTEGER NOT NULL,
  at       INTEGER NOT NULL,
  trace_id BLOB    CHECK (trace_id IS NULL OR length(trace_id) = 16),
  span_id  BLOB    CHECK (span_id IS NULL OR length(span_id) = 8)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX deed_order ON deed (seq, ord);
CREATE TABLE deed_body (
  id   BLOB NOT NULL UNIQUE CHECK (length(id) = 16),
  body BLOB NOT NULL
) STRICT;`

// dsn is the URI of the file at the absolute path abs for one pool: "file:", the path escaped as a URL path,
// the open mode, then one _pragma parameter per entry of pragmas, in order. The driver passes the query of a
// "file:" URI on to SQLite, and mode=rw is what stops SQLite from creating a missing file.
func dsn(abs, mode string, pragmas []string) string {
	u := url.URL{Path: "/" + strings.TrimPrefix(filepath.ToSlash(abs), "/")}
	var b strings.Builder
	b.WriteString("file:")
	b.WriteString(u.EscapedPath())
	b.WriteString("?mode=")
	b.WriteString(mode)
	for _, p := range pragmas {
		b.WriteString("&_pragma=")
		b.WriteString(p)
	}
	return b.String()
}

// pool opens a pool of one connection. database/sql opens the connection at its first use.
func pool(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Create makes a new store at path and returns it opened and owned, as Open returns it, with no window between the
// two in which another owner could open it. It refuses, with an error that matches store.ErrExist and no change,
// when anything is at path or at its -wal or -shm file. Otherwise it takes the store's lock, which another owner's
// hold refuses with an error that matches store.ErrHeld, looks again under the lock, sets the page size and
// incremental auto-vacuum before the first table, switches the file to WAL, writes the schema and the user version in
// one transaction and closes that connection, then opens the writer and the reader under the lock it still holds. On
// a failure after the file is made it removes the file and its -wal and -shm files and drops the lock; the lock file
// stays. ctx bounds Create's work: a ctx done before the store is returned fails it as any other error does.
func Create(ctx context.Context, path string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: create: %w", err)
	}
	if err := absent(path); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: create: %w", err)
	}
	l, err := lockFile(lockPath(abs))
	if err != nil {
		return nil, fmt.Errorf("sqlite: create %s: %w", path, err)
	}
	// Look again under the lock: another Create may have made the file between the first look and the lock.
	if err := absent(path); err != nil {
		l.Close()
		return nil, err
	}
	db, err := pool(dsn(abs, "rwc", []string{"busy_timeout(2000)"}))
	if err != nil {
		l.Close()
		return nil, fmt.Errorf("sqlite: create: %w", medium(err))
	}
	err = initialize(ctx, db)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		remove(abs)
		l.Close()
		return nil, fmt.Errorf("sqlite: create: %w", medium(err))
	}
	s, err := open(ctx, abs, l, "create")
	if err != nil {
		remove(abs) // under the lock still, so no other Create sees a half-made store
		l.Close()
		return nil, err
	}
	return s, nil
}

// remove removes the store file at the absolute path abs and its -wal and -shm files, as a failed Create does.
func remove(abs string) {
	for _, f := range []string{abs, abs + "-wal", abs + "-shm"} {
		os.Remove(f)
	}
}

// absent answers nil when nothing is at path, at its -wal file or at its -shm file, an error that matches ErrExist
// naming the first found, and the error of a Lstat that fails otherwise. A stale -wal or -shm file is never removed.
func absent(path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("sqlite: create %s: %w", p, store.ErrExist)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("sqlite: create: %w", err)
		}
	}
	return nil
}

// lockPath is the lock file of the store at the absolute path abs: the store's real path, with every symlink
// resolved, and ".lock", so that two paths of one file name one lock. A path that does not exist yet, as in Create,
// has its folder resolved.
func lockPath(abs string) string {
	if p, err := filepath.EvalSymlinks(abs); err == nil {
		return p + ".lock"
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(d, filepath.Base(abs)) + ".lock"
	}
	return abs + ".lock"
}

// initialize writes a new store through db's one connection. ctx bounds each statement.
func initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "PRAGMA page_size = 4096"); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
		return err
	}
	var mode string
	if err := db.QueryRowContext(ctx, sqlWAL).Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("journal_mode is %q, not wal", mode)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // after Commit it changes nothing
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		return err
	}
	return tx.Commit()
}

// Open opens the store at path: it takes the store's lock, then opens a writer and a reader of one connection each.
// It never creates the store file: a missing path is an error that makes no file, not even the lock file. The lock is
// an exclusive flock on the file "<path>.lock" beside the store's real path, which Open makes, for an existing store,
// when it is absent. When another owner holds it, through an Open or a Create in this process or another, Open
// answers an error that names the store and matches store.ErrHeld, before any connection is opened; a lock file that
// cannot be opened for writing answers an error that names it and its cause, and opens no connection either. A file
// whose user version or journal mode is not the store's (2 and wal) is refused with an error that matches ErrSchema:
// Open never migrates, so a store of user version 1, whose deed table has no trace id and span id, is refused too.
// Both connections are open when Open returns. The lock is held until Close, and the kernel drops it when the process
// exits or is killed, so the next Open succeeds with no file removed. ctx bounds Open's work: a ctx done before the
// store is returned fails it, and a busy file answers an error that matches store.ErrBusy.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	l, err := lockFile(lockPath(abs))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", abs, err)
	}
	s, err := open(ctx, abs, l, "open")
	if err != nil {
		l.Close()
		return nil, err
	}
	return s, nil
}

// open opens the writer and the reader of the store file at the absolute path abs, whose lock l the caller holds,
// checks the file's user version and journal mode, and returns the store, which owns l from then on. On an error it
// closes what it opened, but not l, and the error names the call op.
func open(ctx context.Context, abs string, l *os.File, op string) (*Store, error) {
	w, err := pool(dsn(abs, "rw", writerPragmas()) + "&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	r, err := pool(dsn(abs, "rw", readerPragmas()))
	if err != nil {
		w.Close()
		return nil, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	if err := check(ctx, w, op); err != nil {
		w.Close()
		r.Close()
		return nil, err
	}
	if err := r.PingContext(ctx); err != nil {
		w.Close()
		r.Close()
		return nil, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	return &Store{w: w, r: r, path: abs, lock: l}, nil
}

// check reads the user version and the journal mode through db, and refuses any but the store's, 2 and wal, with
// an error that matches ErrSchema. op names the call in the error; ctx bounds both reads.
func check(ctx context.Context, db *sql.DB, op string) error {
	var v int64
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	if v != 2 || mode != "wal" {
		return fmt.Errorf("sqlite: %s: user_version %d, journal_mode %q: %w", op, v, mode, ErrSchema)
	}
	return nil
}

// Close closes both pools, then drops the lock, so that no other owner opens the file before the last connection
// has closed. A second Close returns nil, as a second Close of a sql.DB does; every other call after Close answers an
// error that matches store.ErrClosed.
func (s *Store) Close() error {
	s.closed.Store(true)
	err := errors.Join(s.w.Close(), s.r.Close())
	if s.lock != nil {
		err = errors.Join(err, s.lock.Close())
		s.lock = nil
	}
	return err
}

// Class answers store.D2: a deed that Commit answered ecd.Committed is synced to the host's storage, by synchronous
// FULL on the writer and, on darwin, fullfsync, so it survives a power loss and is lost with that storage.
func (s *Store) Class() store.Class { return store.D2 }

// enter claims the reader for one view or one Hydrate, which op names. It answers an error that matches
// store.ErrClosed after Close, and one that matches store.ErrNested when another view or Hydrate holds the reader, as
// from a view's callback: the call would wait for the one reader connection forever. leave frees it.
func (s *Store) enter(op string) error {
	if s.closed.Load() {
		return fmt.Errorf("sqlite: %s: %w", op, store.ErrClosed)
	}
	if !s.busy.CompareAndSwap(false, true) {
		return fmt.Errorf("sqlite: %s: a view of this store is running and holds its one reader connection: %w", op,
			store.ErrNested)
	}
	return nil
}

func (s *Store) leave() { s.busy.Store(false) }
