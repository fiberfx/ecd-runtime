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
	"github.com/fiberfx/ecd-runtime/go/store"
)

// takeLock takes the exclusive lock of the store file on c, which keeps it while c is open: a write transaction in
// exclusive locking mode.
func takeLock(t *testing.T, ctx context.Context, c *sql.Conn) {
	t.Helper()
	for _, q := range []string{"PRAGMA query_only = 0", "PRAGMA locking_mode = EXCLUSIVE", "BEGIN IMMEDIATE", "COMMIT"} {
		if _, err := c.ExecContext(ctx, q); err != nil {
			t.Fatalf("taking the lock: %s: %v", q, err)
		}
	}
}

// TestErrorCode (row WA-08) holds that an error of SQLite's busy result matches store.ErrBusy from Hydrate, whose
// connection uses SQLite's C interface, as from a View, which reads through database/sql: while another connection
// holds the lock of the store's file in exclusive locking mode, each waits its busy_timeout of 2000 ms and answers an
// error that matches store.ErrBusy. An open connection of a WAL database holds a shared lock that an exclusive lock
// waits for, so each case closes the idle connections that would hold one first. For Hydrate the reader's own
// connection takes the lock, which leaves its ping answering and makes the read of the seq on the C connection the
// call that waits; for the View another connection takes it, which the reader's new connection waits for.
func TestErrorCode(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner.db")
	s, err := Create(ctx, path, &ecd.Catalog{})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer s.Close()
	busy := func(call string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrBusy) {
			t.Errorf("%s: %v; want an error that matches store.ErrBusy", call, err)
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
	takeLock(t, ctx, rc)
	rc.Close() // back to the pool, still open and holding the lock
	_, err = s.Hydrate(ctx, en, cat)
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
	takeLock(t, ctx, c)
	busy("View", s.View(ctx, func(v *ecd.View) error {
		return v.Rows(ecd.Kind{}, []eid.ID{}, func(ecd.RowSource) error { return nil })
	}))
}

// TestBusy holds that the busy result of SQLite is a store error that matches store.ErrBusy, never a callback's.
func TestBusy(t *testing.T) {
	t.Run("V26-07", func(t *testing.T) {
		// While another connection holds the store file's lock in exclusive locking mode, View, Commit and Hydrate each
		// wait their busy_timeout and answer an error that matches store.ErrBusy, and Commit answers its deed Unknown.
		// Violating cases: an error of a view's callback whose text names SQLite's busy result comes back unchanged
		// and does not match store.ErrBusy; after the lock is dropped the same three calls succeed.
		ctx := context.Background()
		path := filepath.Join(t.TempDir(), "owner.db")
		s, err := Create(ctx, path, &ecd.Catalog{})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		defer s.Close()
		cat := &ecd.Catalog{}
		en, err := model.New(cat)
		if err != nil {
			t.Fatal(err)
		}
		e, err := eid.FromParts(eid.MustCode("tst"), eid.MustCode("aaa"), 1795271400000, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		d, err := eid.FromParts(eid.MustCode("tst"), eid.MustCode("ded"), 1795271400000, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		deeds := []ecd.Deed{{ID: d, Ops: []ecd.Op{{Code: ecd.OpSpawn, Entity: e}}}}

		s.w.SetMaxIdleConns(0) // closes the idle connections, which drops their shared locks
		s.r.SetMaxIdleConns(0)
		db, err := sql.Open("sqlite", dsn(s.path, "rw", nil))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		takeLock(t, ctx, c)
		if err := s.View(ctx, func(*ecd.View) error { return nil }); !errors.Is(err, store.ErrBusy) {
			t.Errorf("View under the lock: %v; want an error that matches store.ErrBusy", err)
		}
		out := []ecd.Outcome{ecd.Committed}
		if seq, err := s.Commit(ctx, deeds, out); !errors.Is(err, store.ErrBusy) || seq != 0 || out[0] != ecd.Unknown {
			t.Errorf("Commit under the lock: seq %d, %v, %v; want 0, unknown, an error that matches store.ErrBusy",
				seq, out[0], err)
		}
		if _, err := s.Hydrate(ctx, en, cat); !errors.Is(err, store.ErrBusy) {
			t.Errorf("Hydrate under the lock: %v; want an error that matches store.ErrBusy", err)
		}
		db.SetMaxIdleConns(0)             // so c closes when returned, which ends its exclusive lock
		if err := c.Close(); err != nil { // drops the lock
			t.Fatal(err)
		}

		own := errors.New("database is locked (5) (SQLITE_BUSY)")
		if err := s.View(ctx, func(*ecd.View) error { return own }); err != own || errors.Is(err, store.ErrBusy) {
			t.Errorf("View whose callback returns its own error: %v; want that error, unchanged", err)
		}
		if seq, err := s.Commit(ctx, deeds, out); err != nil || seq != 1 || out[0] != ecd.Committed {
			t.Errorf("Commit after the lock: seq %d, %v, %v; want 1, committed", seq, out[0], err)
		}
		if seq, err := s.Hydrate(ctx, en, cat); err != nil || seq != 1 {
			t.Errorf("Hydrate after the lock: seq %d, %v; want 1", seq, err)
		}
	})
}
