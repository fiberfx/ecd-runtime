package sqlite

import (
	"fmt"
	"math"
	"unsafe"

	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// ptrSize is the size of a C pointer, which SQLite writes into the out-parameter of open and of prepare.
const ptrSize = int(unsafe.Sizeof(uintptr(0)))

// transient is SQLITE_TRANSIENT, the destructor that makes SQLite copy a bound value before the bind returns.
const transient = ^uintptr(0)

// cconn is the connection of one Hydrate: a connection of its own on the store file through SQLite's C interface, as
// modernc.org/sqlite compiles it to Go (modernc.org/sqlite/lib), with the reader's settings. database/sql gives each
// column of each row as a value that the driver allocates, a copy of the bytes and the interface that holds them,
// which allocates more than an engine keeps for small components (G6); a row read here allocates nothing. A cconn is
// used on one goroutine.
type cconn struct {
	tls *libc.TLS
	db  uintptr // *sqlite3
}

// openC opens a cconn on the store file at the absolute path abs: mode=rw, which never makes a file, busy_timeout
// 2000 ms and query_only, the reader's settings.
func openC(abs string) (_ *cconn, err error) {
	c := &cconn{tls: libc.NewTLS()}
	defer func() {
		if err != nil {
			c.close()
		}
	}()
	name, err := libc.CString(dsn(abs, "rw", nil))
	if err != nil {
		return nil, err
	}
	defer libc.Xfree(c.tls, name)
	pp := c.tls.Alloc(ptrSize)
	defer c.tls.Free(ptrSize)
	rc := sqlite3.Xsqlite3_open_v2(c.tls, name, pp,
		sqlite3.SQLITE_OPEN_READWRITE|sqlite3.SQLITE_OPEN_FULLMUTEX|sqlite3.SQLITE_OPEN_URI, 0)
	c.db = load(pp)
	if rc != sqlite3.SQLITE_OK {
		return nil, c.fail(rc)
	}
	if rc := sqlite3.Xsqlite3_busy_timeout(c.tls, c.db, 2000); rc != sqlite3.SQLITE_OK {
		return nil, c.fail(rc)
	}
	if err := c.exec("PRAGMA query_only = 1"); err != nil {
		return nil, err
	}
	return c, nil
}

// close closes the connection, which ends its transaction, and frees its thread state. Every statement is finalized
// before.
func (c *cconn) close() {
	if c.db != 0 {
		sqlite3.Xsqlite3_close_v2(c.tls, c.db)
		c.db = 0
	}
	c.tls.Close()
}

// fail is the error of the result code rc, with SQLite's message for the connection.
func (c *cconn) fail(rc int32) error {
	if c.db == 0 {
		return &cError{code: int(rc), msg: libc.GoString(sqlite3.Xsqlite3_errstr(c.tls, rc))}
	}
	return &cError{code: int(rc), msg: libc.GoString(sqlite3.Xsqlite3_errmsg(c.tls, c.db))}
}

// cError is an error of SQLite on a cconn: its result code and SQLite's message. Code answers the code as the Code of
// modernc.org/sqlite's Error does for an error of the reader or the writer, so one errors.As with a target of type
// interface{ Code() int } finds the result code of an error of Hydrate as of Rows, Scan, Log, Body or Commit, a
// busy store's SQLITE_BUSY among them. It wraps no other error.
type cError struct {
	code int
	msg  string
}

func (e *cError) Error() string { return fmt.Sprintf("%s (%d)", e.msg, e.code) }

// Code returns SQLite's result code.
func (e *cError) Code() int { return e.code }

// exec runs the statements of q, which yield no row.
func (c *cconn) exec(q string) error {
	z, err := libc.CString(q)
	if err != nil {
		return err
	}
	defer libc.Xfree(c.tls, z)
	if rc := sqlite3.Xsqlite3_exec(c.tls, c.db, z, 0, 0, 0); rc != sqlite3.SQLITE_OK {
		return c.fail(rc)
	}
	return nil
}

// prepare compiles the one statement of q. The caller finalizes it.
func (c *cconn) prepare(q string) (uintptr, error) {
	z, err := libc.CString(q)
	if err != nil {
		return 0, err
	}
	defer libc.Xfree(c.tls, z)
	pp := c.tls.Alloc(ptrSize)
	defer c.tls.Free(ptrSize)
	if rc := sqlite3.Xsqlite3_prepare_v2(c.tls, c.db, z, -1, pp, 0); rc != sqlite3.SQLITE_OK {
		return 0, c.fail(rc)
	}
	return load(pp), nil
}

// finalize finalizes the statement stmt.
func (c *cconn) finalize(stmt uintptr) { sqlite3.Xsqlite3_finalize(c.tls, stmt) }

// bind binds a copy of b to the parameter ?i of stmt.
func (c *cconn) bind(stmt uintptr, i int32, b []byte) error {
	p := c.tls.Alloc(len(b))
	defer c.tls.Free(len(b))
	copy(libc.GoBytes(p, len(b)), b)
	if rc := sqlite3.Xsqlite3_bind_blob(c.tls, stmt, i, p, int32(len(b)), transient); rc != sqlite3.SQLITE_OK {
		return c.fail(rc)
	}
	return nil
}

// step advances stmt to its next row and reports whether there is one.
func (c *cconn) step(stmt uintptr) (bool, error) {
	switch rc := sqlite3.Xsqlite3_step(c.tls, stmt); rc {
	case sqlite3.SQLITE_ROW:
		return true, nil
	case sqlite3.SQLITE_DONE:
		return false, nil
	default:
		return false, c.fail(rc)
	}
}

// blob returns the bytes of column i of the row of stmt, nil for a NULL or an empty value. The bytes are SQLite's: they
// are valid until the next step of stmt and must not be kept.
func (c *cconn) blob(stmt uintptr, i int32) []byte {
	p := sqlite3.Xsqlite3_column_blob(c.tls, stmt, i)
	n := sqlite3.Xsqlite3_column_bytes(c.tls, stmt, i)
	if p == 0 || n <= 0 {
		return nil
	}
	return libc.GoBytes(p, int(n))
}

// null reports whether column i of the row of stmt is NULL.
func (c *cconn) null(stmt uintptr, i int32) bool {
	return sqlite3.Xsqlite3_column_type(c.tls, stmt, i) == sqlite3.SQLITE_NULL
}

// int64 returns column i of the row of stmt as an integer.
func (c *cconn) int64(stmt uintptr, i int32) int64 {
	return sqlite3.Xsqlite3_column_int64(c.tls, stmt, i)
}

// seq reads the store's seq.
func (c *cconn) seq() (uint64, error) {
	stmt, err := c.prepare(sqlSeq)
	if err != nil {
		return 0, err
	}
	defer c.finalize(stmt)
	ok, err := c.step(stmt)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("the seq query yields no row: %w", ErrSchema)
	}
	return uint64(c.int64(stmt, 0)), nil
}

// load reads the C pointer that SQLite wrote at p.
func load(p uintptr) uintptr { return *(*uintptr)(unsafe.Pointer(&libc.GoBytes(p, ptrSize)[0])) }

// cRows yields the rows of one statement of sqlRows, which reads the stored values of a kind. A value is copied into
// one buffer that every row reuses, so a row allocates nothing; the Value of a row is valid until the next call of
// Next, and an engine copies it (E4). A live entity with no component value, a row with a NULL cid, ends the rows with
// a refusal that names the entity and matches ecd.ErrCold, since no Row can name the entity (decision 21), and the
// kind stays Cold. After the last row or an error, every call answers the same.
type cRows struct {
	c     *cconn
	stmt  uintptr
	val   []byte
	done  bool
	err   error
	empty error // the refusal of a live entity with no component value, also in err
}

func (s *cRows) Next(r *ecd.Row) (bool, error) {
	if s.done {
		return false, s.err
	}
	more, err := s.next(r)
	if !more {
		s.done, s.err = true, err
	}
	return more, err
}

func (s *cRows) next(r *ecd.Row) (bool, error) {
	ok, err := s.c.step(s.stmt)
	if !ok || err != nil {
		return false, err
	}
	e, err := entity(s.c.blob(s.stmt, 0))
	if err != nil {
		return false, err
	}
	if s.c.null(s.stmt, 1) {
		s.empty = fmt.Errorf("sqlite: entity %v is alive with no component value, which no hydrated row can name: %w",
			e, ecd.ErrCold)
		return false, s.empty
	}
	cid := s.c.int64(s.stmt, 1)
	if cid < 0 || cid > math.MaxUint16 {
		return false, fmt.Errorf("sqlite: cid %d: %w", cid, ErrSchema)
	}
	s.val = append(s.val[:0], s.c.blob(s.stmt, 2)...)
	*r = ecd.Row{Entity: e, CID: ecd.CID(cid)}
	if len(s.val) > 0 {
		r.Value = s.val
	}
	return true, nil
}
