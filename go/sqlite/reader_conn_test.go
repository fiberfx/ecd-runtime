package sqlite

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestReaderNoWrite holds criterion A3 of story 45: a Reader has exactly the methods Body, Close, Log, LogTime, Rows
// and Scan, so a program that calls its Commit or its Hydrate does not compile; its one connection reads back
// query_only 1, busy_timeout 2000 and journal mode wal; an INSERT, a CREATE TABLE and a change of the user version
// through that connection are each refused by the database, and the owner's store is unchanged: its seq, its tables
// and its user version. Violating case: the same INSERT through the owner's writer succeeds.
func TestReaderNoWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.db")
	if err := Create(path); err != nil {
		t.Fatalf("Create: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	sys := eid.MustCode("tst")
	e, _ := eid.FromParts(sys, eid.MustCode("aaa"), 1795271400000, 1, 0)
	d, _ := eid.FromParts(sys, eid.MustCode("ded"), 1795271400000, 1, 1)
	out := make([]rt.Outcome, 1)
	if seq, err := s.Commit([]ecd.Deed{{ID: d, Ops: []ecd.Op{{Code: ecd.OpSpawn, Entity: e}}}}, out); err != nil ||
		seq != 1 {
		t.Fatalf("Commit: seq %d, %v; want 1", seq, err)
	}
	r, err := OpenReader(path)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer r.Close()

	var methods []string
	ty := reflect.TypeFor[*Reader]()
	for i := range ty.NumMethod() {
		methods = append(methods, ty.Method(i).Name)
	}
	if want := []string{"Body", "Close", "Log", "LogTime", "Rows", "Scan"}; !slices.Equal(methods, want) {
		t.Errorf("the methods of *Reader: %v; want %v, with no Commit and no Hydrate", methods, want)
	}

	ctx := context.Background()
	c, err := r.s.r.Conn(ctx)
	if err != nil {
		t.Fatalf("Conn: %v", err)
	}
	for _, p := range [][2]string{{"query_only", "1"}, {"busy_timeout", "2000"}, {"journal_mode", "wal"}} {
		var got string
		if err := c.QueryRowContext(ctx, "PRAGMA "+p[0]).Scan(&got); err != nil || got != p[1] {
			t.Errorf("the reader's PRAGMA %s: %q, %v; want %q", p[0], got, err, p[1])
		}
	}
	insert := "INSERT INTO entity (id, seq) VALUES (x'00000000000000000000000000000001', 9)"
	for _, q := range []string{insert, "CREATE TABLE probe (a INTEGER)", "PRAGMA user_version = 3"} {
		if _, err := c.ExecContext(ctx, q); err == nil {
			t.Errorf("%s through the reader: no error; want the database's refusal", q)
		}
	}
	c.Close()

	var seq, n, v int64
	if err := s.w.QueryRow("SELECT coalesce(max(seq), 0), (SELECT count(*) FROM entity) FROM deed").Scan(&seq, &n); err != nil ||
		seq != 1 || n != 1 {
		t.Errorf("the owner's store after the refused writes: seq %d, %d entities, %v; want 1, 1", seq, n, err)
	}
	if err := s.w.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name = 'probe'").Scan(&n); err != nil || n != 0 {
		t.Errorf("the owner's store after the refused writes: %d tables named probe, %v; want 0", n, err)
	}
	if err := s.w.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 2 {
		t.Errorf("the owner's user_version after the refused writes: %d, %v; want 2", v, err)
	}
	// The violating half: the owner's writer takes the same INSERT.
	if _, err := s.w.Exec(insert); err != nil {
		t.Errorf("the INSERT through the owner's writer: %v; want it to succeed", err)
	}
}
