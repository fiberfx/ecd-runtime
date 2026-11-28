package sqlite

import (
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
)

// The sentinels of the package.
var (
	ErrExist = errors.New("sqlite: store exists") // Create: a file, a -wal or a -shm file is at the path
	// ErrSchema is matched by Open, OpenReader and Migrate of a file with the wrong schema, user version or journal
	// mode, and by Log of a deed with a malformed body, trace id or span id.
	ErrSchema = errors.New("sqlite: not an owner store")
	// ErrHeld is matched by Open and Create of a store whose lock another owner holds, in this process or another.
	ErrHeld = errors.New("sqlite: store held by another owner")
	// ErrNested is matched by a read of a store or a reader, Hydrate, Rows, Scan, Log, LogTime or Body, made while
	// another read of it runs, as from the callback of Rows, Scan, Log or LogTime: its one reader connection is held
	// by the running read, so the call would wait for it forever.
	ErrNested = errors.New("sqlite: read nested in a running read of the same store")
	// ErrSeq is matched by CommitAt when the seq the caller expects is not the seq of the transaction.
	ErrSeq = errors.New("sqlite: commit at a seq other than the expected one")
)

// Store is an owner store in one SQLite file. It holds the store's lock from Open to Close. It is used on the owner
// goroutine only.
type Store struct {
	w    *sql.DB     // the writer: one connection, _txlock=immediate; nil in a Reader
	r    *sql.DB     // the reader: one connection, query_only(1)
	path string      // the absolute path of the file, on which each Hydrate opens its own connection
	lock *os.File    // the lock file, flocked from Open to Close; nil in a Reader
	busy atomic.Bool // a read holds r: the guard of ErrNested
}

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

// Create makes a new store at path. It refuses, with an error that matches ErrExist and no change, when anything
// is at path or at its -wal or -shm file. Otherwise it takes the store's lock, which another owner's hold refuses
// with an error that matches ErrHeld, looks again under the lock, sets the page size and incremental auto-vacuum
// before the first table, switches the file to WAL, writes the schema and the user version in one transaction,
// closes the file and drops the lock. On a failure after the file is made it removes the file and its -wal and -shm
// files; the lock file stays.
func Create(path string) error {
	if err := absent(path); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("sqlite: create: %w", err)
	}
	l, err := lockFile(lockPath(abs))
	if err != nil {
		return fmt.Errorf("sqlite: create %s: %w", path, err)
	}
	defer l.Close() // drops the lock after the file is made, or removed on a failure
	// Look again under the lock: another Create may have made the file between the first look and the lock.
	if err := absent(path); err != nil {
		return err
	}
	db, err := pool(dsn(abs, "rwc", []string{"busy_timeout(2000)"}))
	if err != nil {
		return fmt.Errorf("sqlite: create: %w", err)
	}
	err = initialize(db)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		for _, f := range []string{abs, abs + "-wal", abs + "-shm"} {
			os.Remove(f)
		}
		return fmt.Errorf("sqlite: create: %w", err)
	}
	return nil
}

// absent answers nil when nothing is at path, at its -wal file or at its -shm file, an error that matches ErrExist
// naming the first found, and the error of a Lstat that fails otherwise. A stale -wal or -shm file is never removed.
func absent(path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("sqlite: create %s: %w", p, ErrExist)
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

// initialize writes a new store through db's one connection.
func initialize(db *sql.DB) error {
	if _, err := db.Exec("PRAGMA page_size = 4096"); err != nil {
		return err
	}
	if _, err := db.Exec("PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
		return err
	}
	var mode string
	if err := db.QueryRow(sqlWAL).Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("journal_mode is %q, not wal", mode)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // after Commit it changes nothing
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	if _, err := tx.Exec("PRAGMA user_version = 2"); err != nil {
		return err
	}
	return tx.Commit()
}

// Open opens the store at path: it takes the store's lock, then opens a writer and a reader of one connection each.
// It never creates the store file: a missing path is an error that makes no file, not even the lock file. The lock is
// an exclusive flock on the file "<path>.lock" beside the store's real path, which Open makes, for an existing store,
// when it is absent. When another owner holds it,
// through an Open or a Create in this process or another, Open answers an error that names the store and matches
// ErrHeld, before any connection is opened; a lock file that cannot be opened for writing answers an error that
// names it and its cause, and opens no connection either. A file whose user version or journal mode is not the
// store's (2 and wal) is refused with an error that matches ErrSchema, and Open never migrates: a store of user
// version 1, whose deed table has no trace id and span id, is refused too, and Migrate brings it to 2. Both
// connections are open when Open returns. The lock is held until Close, and the kernel drops it when the process
// exits or is killed, so the next Open succeeds with no file removed.
func Open(path string) (*Store, error) {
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
	w, err := pool(dsn(abs, "rw", writerPragmas()) + "&_txlock=immediate")
	if err != nil {
		l.Close()
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	r, err := pool(dsn(abs, "rw", readerPragmas()))
	if err != nil {
		w.Close()
		l.Close()
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	s := &Store{w: w, r: r, path: abs, lock: l}
	if err := check(w, "open"); err != nil {
		s.Close()
		return nil, err
	}
	if err := r.Ping(); err != nil {
		s.Close()
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	return s, nil
}

// check reads the user version and the journal mode through db, and refuses any but the store's, 2 and wal, with
// an error that matches ErrSchema. op names the call in the error.
func check(db *sql.DB, op string) error {
	var v int64
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, err)
	}
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		return fmt.Errorf("sqlite: %s: %w", op, err)
	}
	if v != 2 || mode != "wal" {
		return fmt.Errorf("sqlite: %s: user_version %d, journal_mode %q: %w", op, v, mode, ErrSchema)
	}
	return nil
}

// Close closes both pools, then drops the lock, so that no other owner opens the file before the last connection
// has closed. A second Close returns nil, as a second Close of a sql.DB does.
func (s *Store) Close() error {
	err := errors.Join(s.w.Close(), s.r.Close())
	if s.lock != nil {
		err = errors.Join(err, s.lock.Close())
		s.lock = nil
	}
	return err
}

// enter claims the reader for one read, which op names, or answers an error that matches ErrNested when another read
// holds it. leave frees it.
func (s *Store) enter(op string) error {
	if !s.busy.CompareAndSwap(false, true) {
		return fmt.Errorf("sqlite: %s: a read of this store is running and holds its one reader connection: %w", op,
			ErrNested)
	}
	return nil
}

func (s *Store) leave() { s.busy.Store(false) }
