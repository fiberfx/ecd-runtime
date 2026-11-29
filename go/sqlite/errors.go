package sqlite

import (
	"errors"
	"fmt"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// busyCode reports whether the SQLite result code rc is a busy result: its primary code, the low byte, is
// SQLITE_BUSY (5), which an extended code such as SQLITE_BUSY_SNAPSHOT keeps.
func busyCode(rc int) bool { return rc&0xff == sqlite3.SQLITE_BUSY }

// notSQLite answers err, an error of OpenReader's check of a file, so that it matches ErrSchema too when SQLite
// answered SQLITE_NOTADB (26): the file is not a SQLite database, so it is not a store. Any other error comes back as
// it is.
func notSQLite(err error) error {
	var c interface{ Code() int }
	if errors.As(err, &c) && c.Code()&0xff == sqlite3.SQLITE_NOTADB {
		return fmt.Errorf("%w: %w", err, ErrSchema)
	}
	return err
}

// Is reports whether target is store.ErrBusy and the error's result code is a busy result, so that an error of
// Hydrate's C connection matches store.ErrBusy as an error of the reader or the writer does.
func (e *cError) Is(target error) bool { return target == store.ErrBusy && busyCode(e.code) }

// dbError is an error of the store's medium that a call of database/sql answered: an error of modernc.org/sqlite's
// driver, or of database/sql itself. Its text is the error's own and it unwraps to it; it matches store.ErrBusy when
// the driver's error carries a busy result. It wraps only errors of the store, never an error of a caller's callback.
type dbError struct{ err error }

func (e *dbError) Error() string { return e.err.Error() }

func (e *dbError) Unwrap() error { return e.err }

// Is reports whether target is store.ErrBusy and the wrapped error carries SQLite's busy result.
func (e *dbError) Is(target error) bool {
	if target != store.ErrBusy {
		return false
	}
	var c interface{ Code() int }
	return errors.As(e.err, &c) && busyCode(c.Code())
}

// medium returns err, an error of a call of database/sql on the store, as a *dbError, and nil for nil. It is the one
// wrapper at the boundary between the driver's errors and the store's: every error of the reader and the writer
// passes through it before it leaves the package, and no error of a callback does.
func medium(err error) error {
	if err == nil {
		return nil
	}
	return &dbError{err: err}
}
