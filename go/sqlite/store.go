package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// ErrSchema is matched by Open and OpenReader of a file with the wrong schema, user version or journal mode, by Open of
// a store whose _store or ecd_component holds a row that their CHECKs refuse, and by a view's Log of a deed with a
// malformed eid, ord, trace id, span id or body. The other sentinels are package store's:
// store.ErrExist, store.ErrHeld, store.ErrNested, store.ErrSeq, store.ErrClosed and store.ErrBusy.
var ErrSchema = errors.New("sqlite: not an owner store")

// Store is an owner store in one SQLite file. It holds the store's lock from Create or Open to Close. It is used on
// the owner goroutine only. Close closes it for every call; a COMMIT that fails poisons it for Commit and CommitAt,
// which answer an error that matches store.ErrUnconfirmed until Close, and a new Open of the file is not poisoned. On
// ErrUnconfirmed the host closes the store and opens it again (a new Open, or ecr.OpenStore and a new ecr.Open), whose
// view settles each deed by its eid; an owner loop over the poisoned store restarts to settle.
type Store struct {
	w        *sql.DB           // the writer: one connection, _txlock=immediate; nil in a Reader
	r        *sql.DB           // the reader: one connection, query_only(1)
	path     string            // the absolute path of the file, on which each Hydrate opens its own connection
	lock     *os.File          // the lock file, flocked from Open to Close; nil in a Reader and a rebuild's temp store
	busy     atomic.Bool       // a view or a Hydrate holds r: the guard of store.ErrNested
	closed   atomic.Bool       // Close has run: the guard of store.ErrClosed
	poisoned atomic.Bool       // a COMMIT failed: the guard of store.ErrUnconfirmed until a new Open
	rec      ecd.CatalogRecord // the catalog's record, read from ecd_component at open; empty in a Reader
	id       store.Identity    // the store's identity, read from _store at open; zero in a Reader
}

// The Store is a store of package store that commits at a named seq and answers its identity; its durability class
// is D2.
var (
	_ store.Store      = (*Store)(nil)
	_ store.Importer   = (*Store)(nil)
	_ store.Identified = (*Store)(nil)
)

// version is the store's user_version: schema version 3.
const version = 3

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

// The statements of Create that write the identity, the record and the history, and those of open that read them.
const (
	sqlIdentity  = `INSERT INTO _store (one, store_id, lineage) VALUES (1, ?, ?)`
	sqlComponent = `INSERT INTO ecd_component (cid, name, form, size, pointers) VALUES (?, ?, ?, ?, ?)`
	sqlCreated   = `INSERT INTO ecd_history (lineage, parent, fork, cause, at) VALUES (?, NULL, 0, 'create', ?)`
	sqlTables    = `SELECT count(*) FROM sqlite_schema WHERE name IN ('_store', 'ecd_component', 'ecd_history')`
	sqlStoreRow  = `SELECT store_id, lineage FROM _store`
	sqlRecord    = `SELECT cid, name, form, size, pointers FROM ecd_component ORDER BY cid`
)

// schema is the store's tables of user_version 3, executed by Create in one transaction: the four tables of
// user_version 2 as they were, then _store, ecd_component and ecd_history.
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
) STRICT;
CREATE TABLE _store (
  one      INTEGER NOT NULL PRIMARY KEY CHECK (one = 1),
  store_id BLOB    NOT NULL CHECK (length(store_id) = 16),
  lineage  BLOB    NOT NULL CHECK (length(lineage) = 16)
) STRICT;
CREATE TABLE ecd_component (
  cid      INTEGER NOT NULL PRIMARY KEY CHECK (cid BETWEEN 1 AND 65535),
  name     TEXT    NOT NULL UNIQUE,
  form     TEXT    NOT NULL CHECK (form IN ('component', 'tag', 'edge', 'body')),
  size     INTEGER NOT NULL CHECK (size >= 0),
  pointers INTEGER NOT NULL CHECK (pointers IN (0, 1))
) STRICT;
CREATE TABLE ecd_history (
  lineage BLOB    NOT NULL PRIMARY KEY CHECK (length(lineage) = 16),
  parent  BLOB    CHECK (parent IS NULL OR length(parent) = 16),
  fork    INTEGER NOT NULL,
  cause   TEXT    NOT NULL CHECK (cause IN ('create', 'restore', 'takeover', 'rebuild')),
  at      INTEGER NOT NULL
) STRICT, WITHOUT ROWID;`

// known reports whether f is one of the four forms of ecd, Component, Tag, Edge and Body, whose String is its text
// in ecd_component.form.
func known(f ecd.Form) bool { return f >= ecd.Component && f <= ecd.Body }

// formOf answers the form whose text in ecd_component.form is text, and false for a text that names no form.
func formOf(text string) (ecd.Form, bool) {
	for f := ecd.Component; known(f); f++ {
		if f.String() == text {
			return f, true
		}
	}
	return 0, false
}

// valid answers nil when rec is a record that ecd_component can hold, and otherwise an error that names the first
// fault: a CID 0, a CID or a name declared twice, a form that is not one of the four, or a size below 0. The
// components are taken in any order.
func valid(rec ecd.CatalogRecord) error {
	cids := make(map[ecd.CID]bool, len(rec.Components))
	names := make(map[string]bool, len(rec.Components))
	for _, c := range rec.Components {
		switch {
		case c.CID == 0:
			return fmt.Errorf("component %q has CID 0", c.Name)
		case cids[c.CID]:
			return fmt.Errorf("CID %d is declared twice", c.CID)
		case names[c.Name]:
			return fmt.Errorf("the name %q is declared twice", c.Name)
		case !known(c.Form):
			return fmt.Errorf("component %d has %v, not a form of ecd", c.CID, c.Form)
		case c.Size < 0:
			return fmt.Errorf("component %d has size %d, below 0", c.CID, c.Size)
		}
		cids[c.CID], names[c.Name] = true, true
	}
	return nil
}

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

// Create makes a new store at path for the catalog cat and returns it opened and owned, as Open returns it, with no
// window between the two in which another owner could open it. It refuses a nil catalog, and a catalog whose record
// ecd_component cannot hold (a CID 0, a CID or a name declared twice, an unknown form, a size below 0), with an error
// that names the fault, before anything is made: no store file and no lock file. It refuses, with an error that
// matches store.ErrExist and no change, when anything is at path or at its -wal or -shm file. Otherwise it draws the
// store's identity, a store id and a lineage of 16 bytes each from crypto/rand, takes the store's lock, which another
// owner's hold refuses with an error that matches store.ErrHeld, looks again under the lock, sets the page size and
// incremental auto-vacuum before the first table, switches the file to WAL, and writes in one transaction the schema,
// the identity in _store, each component of ecd.Record(cat) in ecd_component, one row of ecd_history (the lineage,
// no parent, fork 0, cause create, the time in Unix milliseconds) and user_version 3; it closes that connection, then
// opens the writer and the reader under the lock it still holds. On a failure after the file is made it removes the
// file and its -wal and -shm files and drops the lock; the lock file stays. ctx bounds Create's work: a ctx done
// before the store is returned fails it as any other error does.
func Create(ctx context.Context, path string, cat *ecd.Catalog) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: create: %w", err)
	}
	if cat == nil {
		return nil, errors.New("sqlite: create: a nil catalog")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: create: %w", err)
	}
	var id store.Identity
	if _, err := rand.Read(id.StoreID[:]); err != nil {
		return nil, fmt.Errorf("sqlite: create: the store id: %w", err)
	}
	if _, err := rand.Read(id.Lineage[:]); err != nil {
		return nil, fmt.Errorf("sqlite: create: the lineage: %w", err)
	}
	return create(ctx, abs, cat, id)
}

// create is Create's work at the absolute path abs with the identity id, which Create drew: the lock step, which
// looks for anything at the path, takes the store's lock and looks again under it, then the build step, whose store
// takes the lock it holds from then on. cat is not nil.
func create(ctx context.Context, abs string, cat *ecd.Catalog, id store.Identity) (*Store, error) {
	if err := valid(ecd.CatalogRecord{Components: cat.Components}); err != nil {
		return nil, fmt.Errorf("sqlite: create: the catalog: %w", err)
	}
	if err := absent("create", abs); err != nil {
		return nil, err
	}
	l, err := lockFile(lockPath(abs))
	if err != nil {
		return nil, fmt.Errorf("sqlite: create %s: %w", abs, err)
	}
	// Look again under the lock: another Create may have made the file between the first look and the lock.
	if err := absent("create", abs); err != nil {
		l.Close()
		return nil, err
	}
	s, err := build(ctx, abs, cat, id, true)
	if err != nil {
		l.Close()
		return nil, err
	}
	s.lock = l
	return s, nil
}

// build makes the store file at the absolute path abs, where the caller found nothing under a lock it holds, for the
// catalog cat, whose record valid admits, with the identity id, and returns it opened and holding no lock of its
// own, so that its Close cannot drop the caller's: Create's lock, which the store takes over, or the lock of the path
// a rebuild renames the file to. It sets the page size and incremental auto-vacuum before the first table, switches
// the file to WAL, and writes in one transaction the schema, the identity in _store, each component of
// ecd.Record(cat) in ecd_component, when created is true the history's row of a create (the lineage, no parent, fork
// 0, cause create, the time in Unix milliseconds), and user_version 3; it closes that connection, then opens the
// writer and the reader. Create passes created true; Rebuild passes false and writes its own row once the replay is
// done. On a failure after the file is made it removes the file and its -wal and -shm files.
func build(ctx context.Context, abs string, cat *ecd.Catalog, id store.Identity, created bool) (*Store, error) {
	db, err := pool(dsn(abs, "rwc", []string{"busy_timeout(2000)"}))
	if err != nil {
		return nil, fmt.Errorf("sqlite: create: %w", medium(err))
	}
	err = initialize(ctx, db, ecd.Record(cat), id, created, time.Now().UnixMilli())
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		remove(abs)
		return nil, fmt.Errorf("sqlite: create: %w", medium(err))
	}
	s, err := open(ctx, abs, nil, "create")
	if err != nil {
		remove(abs) // under the caller's lock still, so no other Create sees a half-made store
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
// naming the first found, and the error of a Lstat that fails otherwise; op names the call in the error. A stale -wal
// or -shm file is never removed.
func absent(op, path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("sqlite: %s %s: %w", op, p, store.ErrExist)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("sqlite: %s: %w", op, err)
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

// initialize writes a new store through db's one connection: the settings, then in one transaction the schema, the
// identity id, the components of rec, when created is true the history's row of a create at the time at, in Unix
// milliseconds, and user_version 3. ctx bounds each statement.
func initialize(ctx context.Context, db *sql.DB, rec ecd.CatalogRecord, id store.Identity, created bool,
	at int64) error {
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
	if _, err := tx.ExecContext(ctx, sqlIdentity, id.StoreID[:], id.Lineage[:]); err != nil {
		return err
	}
	for _, c := range rec.Components {
		pointers := 0
		if c.Pointers {
			pointers = 1
		}
		if _, err := tx.ExecContext(ctx, sqlComponent, int64(c.CID), c.Name, c.Form.String(), int64(c.Size),
			pointers); err != nil {
			return err
		}
	}
	if created {
		if _, err := tx.ExecContext(ctx, sqlCreated, id.Lineage[:], at); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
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
// whose user version or journal mode is not the store's (3 and wal) is refused with an error that matches ErrSchema:
// Open never migrates, so a store of user version 2, whose file has no _store, ecd_component or ecd_history, is
// refused with the text "user_version 2: upgrade with sqlite.Upgrade" and left as it is, and a store of user version
// 1, whose deed table has no trace id and span id, is refused too. Open then reads the store's identity from _store
// and the catalog's record from ecd_component, once, and keeps them: a missing table, a _store that does not hold
// exactly one row, and a row that the tables' CHECKs refuse or a name held twice in ecd_component are each refused
// with an error that matches ErrSchema. Both connections are open when Open returns. The lock is held until Close,
// and the kernel drops it when the process exits or is killed, so the next Open succeeds with no file removed. ctx
// bounds Open's work: a ctx done before the store is returned fails it, and a busy file answers an error that matches
// store.ErrBusy.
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
// checks the file's user version and journal mode, reads its identity and its record, and returns the store, which
// owns l from then on; l is nil for build's store, whose caller holds the lock. On an error it closes what it opened,
// but not l, and the error names the call op.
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
	if _, err := check(ctx, w, op, false); err != nil {
		w.Close()
		r.Close()
		return nil, err
	}
	id, rec, err := identityAndRecord(ctx, w, op)
	if err != nil {
		w.Close()
		r.Close()
		return nil, err
	}
	if err := r.PingContext(ctx); err != nil {
		w.Close()
		r.Close()
		return nil, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	return &Store{w: w, r: r, path: abs, lock: l, rec: rec, id: id}, nil
}

// check reads the user version and the journal mode through db, refuses any but the store's, 3 and wal, with an
// error that matches ErrSchema, and answers the user version it admitted; a reader, an OpenReader's, admits user
// version 2 as well, whose four tables are those of version 3. The refusal of version 2 by an owner names the way
// forward, sqlite.Rebuild. op names the call in the error; ctx bounds both reads.
func check(ctx context.Context, db *sql.DB, op string, reader bool) (int64, error) {
	var v int64
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return 0, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	switch {
	case mode != "wal": // refused below, whatever the version
	case v == version:
		return v, nil
	case v == 2 && reader:
		return v, nil
	case v == 2:
		return 0, fmt.Errorf("sqlite: %s: user_version 2: upgrade with sqlite.Upgrade: %w", op, ErrSchema)
	}
	return 0, fmt.Errorf("sqlite: %s: user_version %d, journal_mode %q: %w", op, v, mode, ErrSchema)
}

// refusal answers an error of the call op that matches ErrSchema and says what format, formatted with a, names.
func refusal(op, format string, a ...any) error {
	return fmt.Errorf("sqlite: %s: %s: %w", op, fmt.Sprintf(format, a...), ErrSchema)
}

// identity reads the identity of the store from _store through db. A missing table of the three that describe the
// store, _store, ecd_component and ecd_history, a _store that does not hold exactly one row, and a store id or a
// lineage that is not 16 bytes, as one written with ignore_check_constraints, answer an error that matches ErrSchema.
// op names the call in the error; ctx bounds the reads.
func identity(ctx context.Context, db *sql.DB, op string) (store.Identity, error) {
	var id store.Identity
	var tables int64
	if err := db.QueryRowContext(ctx, sqlTables).Scan(&tables); err != nil {
		return id, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	if tables != 3 {
		return id, refusal(op, "%d of the tables _store, ecd_component and ecd_history; want 3", tables)
	}
	rows, err := db.QueryContext(ctx, sqlStoreRow)
	if err != nil {
		return id, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	count := 0
	for rows.Next() {
		var sid, lineage []byte
		if err := rows.Scan(&sid, &lineage); err != nil {
			rows.Close()
			return id, fmt.Errorf("sqlite: %s: %w", op, medium(err))
		}
		if len(sid) != 16 || len(lineage) != 16 {
			rows.Close()
			return id, refusal(op, "_store holds a store id of %d bytes and a lineage of %d; want 16 each",
				len(sid), len(lineage))
		}
		copy(id.StoreID[:], sid)
		copy(id.Lineage[:], lineage)
		count++
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return id, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	if count != 1 {
		return id, refusal(op, "_store holds %d rows; want 1", count)
	}
	return id, nil
}

// identityAndRecord reads the identity of the store from _store, as identity does, and the catalog's record from
// ecd_component through db, the record in CID order. What identity refuses, and a row that ecd_component's CHECKs
// refuse, as one written with ignore_check_constraints, or a name held twice in ecd_component, answer an error that
// matches ErrSchema. op names the call in the error; ctx bounds the reads.
func identityAndRecord(ctx context.Context, db *sql.DB, op string) (store.Identity, ecd.CatalogRecord, error) {
	var rec ecd.CatalogRecord
	refuse := func(format string, a ...any) error { return refusal(op, format, a...) }
	id, err := identity(ctx, db, op)
	if err != nil {
		return id, rec, err
	}

	rows, err := db.QueryContext(ctx, sqlRecord)
	if err != nil {
		return id, rec, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	defer rows.Close()
	for rows.Next() {
		var cid, size, pointers int64
		var name, form string
		if err := rows.Scan(&cid, &name, &form, &size, &pointers); err != nil {
			return id, rec, fmt.Errorf("sqlite: %s: %w", op, medium(err))
		}
		f, ok := formOf(form)
		switch {
		case cid < 1 || cid > 65535:
			return id, rec, refuse("ecd_component holds CID %d", cid)
		case !ok:
			return id, rec, refuse("ecd_component holds component %d of form %q", cid, form)
		case size < 0 || int64(int(size)) != size:
			return id, rec, refuse("ecd_component holds component %d of size %d", cid, size)
		case pointers != 0 && pointers != 1:
			return id, rec, refuse("ecd_component holds component %d with pointers %d", cid, pointers)
		}
		rec.Components = append(rec.Components, ecd.ComponentDef{CID: ecd.CID(cid), Name: name, Form: f,
			Size: int(size), Pointers: pointers == 1})
	}
	if err := rows.Err(); err != nil {
		return id, rec, fmt.Errorf("sqlite: %s: %w", op, medium(err))
	}
	if err := valid(rec); err != nil {
		return id, rec, refuse("ecd_component: %v", err)
	}
	return id, rec, nil
}

// Catalog answers the catalog's record that Create wrote in ecd_component and Open read and validated, its components
// in CID order. The slice is the caller's: a change to it changes nothing the store answers.
func (s *Store) Catalog() ecd.CatalogRecord {
	return ecd.CatalogRecord{Components: slices.Clone(s.rec.Components)}
}

// Identity answers the store's identity, its store id and its lineage, that Create drew and wrote in _store and Open
// read; it stays the same across every Open of the store.
func (s *Store) Identity() store.Identity { return s.id }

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
// FULL on the writer and, on darwin, fullfsync, so it survives a power loss and is lost with that storage. Commit
// answers Committed only after the COMMIT succeeded on the writer's one connection; a COMMIT that failed answers
// ecd.Unknown and poisons the store.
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
