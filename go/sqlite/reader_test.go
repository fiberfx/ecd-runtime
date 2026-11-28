package sqlite_test

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// typedSource is the method set that the generated typed reads take (rung 24, car T): *Store and *Reader both have
// it, with the same signatures, which this declaration checks at compile time.
type typedSource interface {
	Rows(k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error
	Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(at uint64, src ecd.RowSource) error) error
	Body(id eid.ID, c ecd.CID, dst []byte) (at uint64, b []byte, ok bool, err error)
}

var _ = []typedSource{(*sqlite.Store)(nil), (*sqlite.Reader)(nil)}

// files returns the bytes of the file at path, nil when it is absent.
func files(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	return b
}

// openReader opens a reader of the store at path, which must succeed. It is closed at the end of the test.
func openReader(t *testing.T, path string) *sqlite.Reader {
	t.Helper()
	r, err := sqlite.OpenReader(path)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// readAll reads src of a source with Rows or Scan, and returns the seq and the rows.
func readAll(t *testing.T, what string, read func(f func(at uint64, src ecd.RowSource) error) error) (uint64, []storedRow) {
	t.Helper()
	var at uint64
	var rows []storedRow
	err := read(func(seq uint64, src ecd.RowSource) error {
		at = seq
		var err error
		rows, err = collect(src)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return at, rows
}

// TestReaderBeside holds criterion A1 of story 45: while an owner holds the store, OpenReader opens it and answers no
// error, and its Rows, Scan, Log, LogTime and Body read what the owner committed, at the owner's seq; the owner's next
// Commit commits, and the reader's next reads are at the new seq. With no owner, after the owner's Close, the reader
// still reads and a new owner opens beside it. Violating case: the second Open of the same store, unlike the reader,
// answers ErrHeld.
func TestReaderBeside(t *testing.T) {
	committed := []rt.Outcome{rt.Committed}
	path, s := newStore(t)
	m := &countMinter{}
	e := m.must(t, kindAll.Kind)
	ve := val(1, 0, 1)
	deeds := deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, ve)))
	commitWant(t, s, "spawn E", deeds, committed, 1)
	if s2, err := sqlite.Open(path); !errors.Is(err, sqlite.ErrHeld) {
		if err == nil {
			s2.Close()
		}
		t.Fatalf("a second Open beside the owner: %v; want ErrHeld", err)
	}

	r := openReader(t, path)
	wantE := []storedRow{{id: e, cid: cidOne, value: ve}}
	at, rows := readAll(t, "Rows", func(f func(uint64, ecd.RowSource) error) error { return r.Rows(kindAll, []eid.ID{e}, f) })
	if at != 1 || !sameRows(rows, wantE) {
		t.Errorf("reader Rows(E): seq %d, %v; want 1, E's value", at, rows)
	}
	at, rows = readAll(t, "Scan", func(f func(uint64, ecd.RowSource) error) error { return r.Scan(kindAll, cidOne, eid.ID{}, f) })
	if at != 1 || !sameRows(rows, wantE) {
		t.Errorf("reader Scan(aaa, 1): seq %d, %v; want 1, E's value", at, rows)
	}
	var log []logged
	if err := r.Log(0, func(seq uint64, d ecd.Deed) error {
		log = append(log, logged{seq: seq, deed: copyDeeds([]ecd.Deed{d})[0]})
		return nil
	}); err != nil {
		t.Fatalf("reader Log(0): %v", err)
	}
	sameLog(t, "reader Log(0)", log, []logged{{seq: 1, deed: deeds[0]}})
	if at, b, ok, err := r.Body(e, cidOne, nil); err != nil || !ok || at != 1 || !bytes.Equal(b, ve) {
		t.Errorf("reader Body(E, 1): seq %d, %v, %v, %v; want 1, E's value, true", at, b, ok, err)
	}

	f := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn F beside the reader", deedsOf(t, m, ops(spawnOp(f), setOp(f, cidOne, val(2, 0, 1)))),
		committed, 2)
	at, rows = readAll(t, "Scan", func(fn func(uint64, ecd.RowSource) error) error { return r.Scan(kindAll, cidOne, eid.ID{}, fn) })
	if at != 2 || len(rows) != 2 {
		t.Errorf("reader Scan after the owner's commit: seq %d, %d rows; want 2, 2", at, len(rows))
	}
	n := 0
	if err := r.LogTime(1, func(seq uint64, ms int64, d ecd.Deed) error {
		n++
		if seq != 2 || ms < startMs {
			t.Errorf("reader LogTime(1): seq %d, ms %d; want 2 and a commit time", seq, ms)
		}
		return nil
	}); err != nil || n != 1 {
		t.Errorf("reader LogTime(1): %d deeds, %v; want 1", n, err)
	}

	closeStore(t, s)
	if at, _, ok, err := r.Body(f, cidOne, nil); err != nil || !ok || at != 2 {
		t.Errorf("reader Body(F, 1) with no owner: seq %d, %v, %v; want 2, true", at, ok, err)
	}
	s = openStore(t, path)
	commitWant(t, s, "a new owner beside the reader", deedsOf(t, m, ops(unsetOp(f, cidOne))), committed, 3)
	closeStore(t, s)
	if err := r.Close(); err != nil {
		t.Errorf("reader Close: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Errorf("a second reader Close: %v; want nil", err)
	}
}

// TestReaderOneSeq holds criterion A2 of story 45: while the owner commits from inside a read of the reader, each
// Rows, Scan and Log reads inside one read transaction, so every row and deed it yields is that of the seq it began
// at: rows read after the commit hold the values before it, an entity spawned by it is not yielded, and Log yields no
// deed of its seq. Violating case: the reader's next read, after the commit, yields its values at its seq.
func TestReaderOneSeq(t *testing.T) {
	path, s := newStore(t)
	m := &countMinter{}
	a, b, c := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn A, B and C", deedsOf(t, m,
		ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 1))),
		ops(spawnOp(b), setOp(b, cidOne, val(1, 0, 2))),
		ops(spawnOp(c), setOp(c, cidOne, val(1, 0, 3)))), []rt.Outcome{rt.Committed, rt.Committed, rt.Committed}, 1)
	r := openReader(t, path)
	seq := 1
	var spawned []storedRow // the entities that change spawned, each with its value
	// change commits, from inside a read, new values of A, B and C and the spawn of another entity.
	change := func() {
		seq++
		d := m.must(t, kindAll.Kind)
		commitWant(t, s, "a commit inside the read", deedsOf(t, m,
			ops(setOp(a, cidOne, val(seq, 0, 1)), setOp(b, cidOne, val(seq, 0, 2)), setOp(c, cidOne, val(seq, 0, 3))),
			ops(spawnOp(d), setOp(d, cidOne, val(seq, 0, 4)))), []rt.Outcome{rt.Committed, rt.Committed}, uint64(seq))
		spawned = append(spawned, storedRow{d, cidOne, val(seq, 0, 4)})
	}
	// at is what a read of the ids, or a scan of every entity when all is true, yields at seq k, with n entities
	// spawned by change.
	at := func(k, n int, all bool) []storedRow {
		w := []storedRow{{a, cidOne, val(k, 0, 1)}, {b, cidOne, val(k, 0, 2)}, {c, cidOne, val(k, 0, 3)}}
		if all {
			w = append(w, spawned[:n]...)
		}
		return w
	}
	for _, c := range []struct {
		name string
		all  bool
		read func(f func(uint64, ecd.RowSource) error) error
	}{
		{"Rows", false, func(f func(uint64, ecd.RowSource) error) error { return r.Rows(kindAll, []eid.ID{a, b, c}, f) }},
		{"Scan", true, func(f func(uint64, ecd.RowSource) error) error { return r.Scan(kindAll, cidOne, eid.ID{}, f) }},
	} {
		begun, n := seq, len(spawned)
		var got []storedRow
		var from uint64
		err := c.read(func(k uint64, src ecd.RowSource) error {
			from = k
			var first ecd.Row
			if ok, err := src.Next(&first); !ok || err != nil {
				return err
			}
			got = append(got, storedRow{first.Entity, first.CID, bytes.Clone(first.Value)})
			change() // the owner commits while the read runs
			rest, err := collect(src)
			got = append(got, rest...)
			return err
		})
		if err != nil {
			t.Fatalf("reader %s: %v", c.name, err)
		}
		if want := at(begun, n, c.all); from != uint64(begun) || !sameRows(got, want) {
			t.Errorf("reader %s across a commit: seq %d, %v; want seq %d and the rows before it, %v", c.name, from,
				got, begun, want)
		}
		// The violating half: the next read yields the commit.
		k, after := readAll(t, c.name, c.read)
		if want := at(seq, len(spawned), c.all); k != uint64(seq) || !sameRows(after, want) {
			t.Errorf("reader %s after the commit: seq %d, %v; want seq %d and its rows, %v", c.name, k, after, seq, want)
		}
	}

	begun, n := seq, 0
	err := r.Log(0, func(k uint64, d ecd.Deed) error {
		if n == 0 {
			change()
		}
		n++
		if k > uint64(begun) {
			t.Errorf("reader Log(0) across a commit yields a deed of seq %d, after its seq %d", k, begun)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reader Log(0): %v", err)
	}
	if want := 3 + 2*(begun-1); n != want {
		t.Errorf("reader Log(0) across a commit: %d deeds; want %d, those up to seq %d", n, want, begun)
	}
	// The violating half: the next Log yields the deeds of the commit.
	n = 0
	if err := r.Log(0, func(uint64, ecd.Deed) error { n++; return nil }); err != nil || n != 3+2*(seq-1) {
		t.Errorf("reader Log(0) after the commit: %d deeds, %v; want %d", n, err, 3+2*(seq-1))
	}
}

// TestReaderBad holds the bad input of story 45: OpenReader of a missing path answers an error and makes no file,
// not even a lock file; OpenReader of a SQLite file of user version 0, of a store of user version 1 and of a file of
// user version 2 with a rollback journal answers an error that matches ErrSchema, and leaves the file as it was: the
// same bytes, and the store of user version 1 not migrated. Violating case: OpenReader of an owner store opens it.
func TestReaderBad(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	if r, err := sqlite.OpenReader(missing); err == nil {
		r.Close()
		t.Errorf("OpenReader of a missing path: no error")
	}
	for _, p := range []string{missing, missing + "-wal", missing + "-shm", missing + ".lock"} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after OpenReader of a missing path, Lstat(%s): %v; want no file", p, err)
		}
	}
	for i, c := range []struct {
		name  string
		wal   bool
		stmts []string
	}{
		{"user_version 0", true, []string{"CREATE TABLE t (a INTEGER)"}},
		{"user_version 1", true, []string{schemaV1, "PRAGMA user_version = 1"}},
		{"journal_mode delete", false, []string{"CREATE TABLE t (a INTEGER)", "PRAGMA user_version = 2"}},
	} {
		p := filepath.Join(dir, "other"+string(rune('0'+i))+".db")
		makeFile(t, p, c.wal, c.stmts...)
		before := files(t, p)
		r, err := sqlite.OpenReader(p)
		if err == nil {
			r.Close()
		}
		if !errors.Is(err, sqlite.ErrSchema) {
			t.Errorf("OpenReader of a file with %s: %v; want an error that matches ErrSchema", c.name, err)
		}
		if after := files(t, p); !bytes.Equal(after, before) {
			t.Errorf("OpenReader of a file with %s changed the file", c.name)
		}
		if c.name == "user_version 1" {
			db, err := sql.Open("sqlite", "file:"+p+"?mode=ro")
			if err != nil {
				t.Fatalf("sql.Open: %v", err)
			}
			var v int64
			if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
				t.Errorf("the store of user version 1 after OpenReader: user_version %d, %v; want 1, not migrated", v, err)
			}
			db.Close()
		}
	}
	path, s := newStore(t)
	closeStore(t, s)
	r := openReader(t, path)
	if err := r.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}
