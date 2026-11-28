package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
)

// sqliteBusy is SQLITE_BUSY, SQLite's result code of a database file that another connection has locked.
const sqliteBusy = 5

// TestErrorCode holds that an error of SQLite keeps its result code from Hydrate, whose connection uses SQLite's C
// interface, as from Rows, which reads through database/sql: while another connection holds the lock of the store's
// file in exclusive locking mode, each waits its busy_timeout of 2000 ms and answers an error in which errors.As with
// a target of type interface{ Code() int } finds SQLITE_BUSY. An open connection of a WAL database holds a shared lock
// that an exclusive lock waits for, so each case closes the idle connections that would hold one first. For Hydrate the
// reader's own connection takes the lock, which leaves its ping answering and makes the read of the seq on the C
// connection the call that waits; for Rows another connection takes it, which the reader's new connection waits for.
func TestErrorCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.db")
	if err := Create(path); err != nil {
		t.Fatalf("Create: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	// lock takes the exclusive lock of the file on c, which keeps it while c is open: a write transaction in exclusive
	// locking mode.
	lock := func(c *sql.Conn) {
		t.Helper()
		for _, q := range []string{"PRAGMA query_only = 0", "PRAGMA locking_mode = EXCLUSIVE", "BEGIN IMMEDIATE", "COMMIT"} {
			if _, err := c.ExecContext(ctx, q); err != nil {
				t.Fatalf("taking the lock: %s: %v", q, err)
			}
		}
	}
	busy := func(call string, err error) {
		t.Helper()
		var code interface{ Code() int }
		if !errors.As(err, &code) || code.Code() != sqliteBusy {
			t.Errorf("%s: %v; want an error whose Code is SQLITE_BUSY (%d)", call, err, sqliteBusy)
		}
	}
	cat := &ecd.Catalog{}
	en, err := model.New(cat)
	if err != nil {
		t.Fatal(err)
	}

	s.w.SetMaxIdleConns(0)
	rc, err := s.r.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lock(rc)
	rc.Close() // back to the pool, still open and holding the lock
	_, err = s.Hydrate(en, cat)
	busy("Hydrate", err)
	var ce *cError
	if !errors.As(err, &ce) {
		t.Errorf("Hydrate: %v; want the error of the C connection", err)
	}

	s.r.SetMaxIdleConns(0) // closes the reader's connection, which drops its lock
	db, err := sql.Open("sqlite", dsn(s.path, "rw", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	lock(c)
	busy("Rows", s.Rows(ecd.Kind{}, []eid.ID{}, func(uint64, ecd.RowSource) error { return nil }))
}
