package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// bg is the context of the internal tests' calls that no test cancels.
var bg = context.Background()

// oneCatalog is the catalog of the internal tests' stores: component 1 of 8 bytes, and no kind.
func oneCatalog() *ecd.Catalog {
	return &ecd.Catalog{Components: []ecd.ComponentDef{{CID: 1, Name: "one", Form: ecd.Component, Size: 8}}}
}

// TestL24Conns holds that the store's two connections carry the settings of the contract's connections table. The
// writer waits 2000 ms for a lock, enforces foreign keys, syncs in full and journals in WAL; the reader waits 2000
// ms and is query-only, so a CREATE TABLE through it fails. Each setting is read on the pool's one connection.
func TestL24Conns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.db")
	s, err := Create(bg, path, oneCatalog())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer s.Close()

	ctx := bg
	for _, p := range []struct {
		pool   string
		db     *sql.DB
		want   []string // pairs of a pragma and its answer
		reader bool     // a write must fail
	}{
		{"writer", s.w, []string{
			"busy_timeout", "2000", "foreign_keys", "1", "synchronous", "2", "journal_mode", "wal",
		}, false},
		{"reader", s.r, []string{"query_only", "1", "busy_timeout", "2000"}, true},
	} {
		c, err := p.db.Conn(ctx)
		if err != nil {
			t.Fatalf("%s: Conn: %v", p.pool, err)
		}
		for i := 0; i < len(p.want); i += 2 {
			var got string
			if err := c.QueryRowContext(ctx, "PRAGMA "+p.want[i]).Scan(&got); err != nil || got != p.want[i+1] {
				t.Errorf("%s: PRAGMA %s: %q, %v; want %q", p.pool, p.want[i], got, err, p.want[i+1])
			}
		}
		if p.reader {
			if _, err := c.ExecContext(ctx, "CREATE TABLE probe (a INTEGER)"); err == nil {
				t.Errorf("%s: CREATE TABLE: no error", p.pool)
			}
		}
		if err := c.Close(); err != nil {
			t.Fatalf("%s: closing the connection: %v", p.pool, err)
		}
	}
}

// TestHydrateConn holds that the connection of a Hydrate carries the reader's settings of the contract's connections
// table: it waits 2000 ms for a lock and is query-only, so a CREATE TABLE through it fails. Violating case: its open
// of a missing path fails and makes no file, as mode=rw never creates one.
func TestHydrateConn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.db")
	s, err := Create(bg, path, oneCatalog())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	c, err := openC(abs)
	if err != nil {
		t.Fatalf("openC: %v", err)
	}
	defer c.close()
	for _, p := range []struct {
		pragma string
		want   int64
	}{{"query_only", 1}, {"busy_timeout", 2000}} {
		stmt, err := c.prepare("PRAGMA " + p.pragma)
		if err != nil {
			t.Fatalf("PRAGMA %s: %v", p.pragma, err)
		}
		ok, err := c.step(stmt)
		got := c.int64(stmt, 0)
		c.finalize(stmt)
		if !ok || err != nil || got != p.want {
			t.Errorf("PRAGMA %s: %d, row %v, %v; want %d", p.pragma, got, ok, err, p.want)
		}
	}
	if err := c.exec("CREATE TABLE probe (a INTEGER)"); err == nil {
		t.Errorf("CREATE TABLE: no error")
	}

	missing := filepath.Join(t.TempDir(), "missing.db")
	if c, err := openC(missing); err == nil {
		c.close()
		t.Errorf("openC of a missing path: no error")
	}
	if _, err := os.Lstat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after openC of a missing path: Lstat %v; want no file", err)
	}
}
