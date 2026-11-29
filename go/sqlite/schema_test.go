package sqlite_test

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// update rewrites testdata/schema-v3.golden from the schema of a new store instead of comparing the two.
var update = flag.Bool("update", false, "rewrite testdata/schema-v3.golden from the schema of a new store")

// goldenV3 is the dump of the schema of a store of user_version 3, which row R28-07 compares byte for byte.
var goldenV3 = filepath.Join("testdata", "schema-v3.golden")

// v2Time is the time of the eids of testdata/v2.sql and the commit time of its seq 1, in Unix milliseconds; its seq
// 2 was committed a second later.
const v2Time = 0x01a2_0000_0000

// v2Store makes a store of user_version 2 from testdata/v2.sql, in WAL, in a new temporary folder of the test and
// returns its path. No connection to it stays open.
func v2Store(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "v2.sql"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	p := filepath.Join(t.TempDir(), "v2.db")
	makeFile(t, p, true, string(b))
	return p
}

// v2Logged is one deed of a log with its seq and its commit time.
type v2Logged struct {
	seq  uint64
	ms   int64
	deed ecd.Deed
}

// v2Log is the log of testdata/v2.sql: seq 1 at v2Time, D0 spawning E0 with component 1 set to 1 and D1, with a trace
// id and a span id, spawning E1 with component 1 set to 2; seq 2 a second later, D2 setting the tag 3 of E0 and
// destroying E1. It returns E0 too.
func v2Log(t *testing.T) ([]v2Logged, eid.ID) {
	t.Helper()
	id := func(kind eid.Code, n uint32) eid.ID {
		x, err := eid.FromParts(sysTst, kind, v2Time, 1, n)
		if err != nil {
			t.Fatalf("FromParts: %v", err)
		}
		return x
	}
	e0, e1 := id(kindAll.Kind, 0), id(kindAll.Kind, 1)
	tr, sp := spanIDs(t, "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7")
	one, two := binary.BigEndian.AppendUint64(nil, 1), binary.BigEndian.AppendUint64(nil, 2)
	return []v2Logged{
		{1, v2Time, ecd.Deed{ID: id(deedKind, 0), Ord: 0, Ops: ops(spawnOp(e0), setOp(e0, cidOne, one))}},
		{1, v2Time, ecd.Deed{ID: id(deedKind, 1), Ord: 1, TraceID: tr, SpanID: sp,
			Ops: ops(spawnOp(e1), setOp(e1, cidOne, two))}},
		{2, v2Time + 1000, ecd.Deed{ID: id(deedKind, 2), Ord: 0, Ops: ops(setOp(e0, cidMark, nil), destroyOp(e1))}},
	}, e0
}

// schemaDump is the schema of the file that db reads: a line "name value" for each of user_version, page_size,
// auto_vacuum and journal_mode, then for each row of sqlite_schema in name order a blank line, a line "type name
// tbl_name" and the row's sql, or NULL for an index that SQLite made for a UNIQUE constraint.
func schemaDump(t *testing.T, db *sql.DB) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, p := range []string{"user_version", "page_size", "auto_vacuum", "journal_mode"} {
		var v string
		if err := db.QueryRow("PRAGMA " + p).Scan(&v); err != nil {
			t.Fatalf("PRAGMA %s: %v", p, err)
		}
		fmt.Fprintf(&b, "%s %s\n", p, v)
	}
	rows, err := db.Query("SELECT type, name, tbl_name, sql FROM sqlite_schema ORDER BY name")
	if err != nil {
		t.Fatalf("sqlite_schema: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var typ, name, table string
		var text sql.NullString
		if err := rows.Scan(&typ, &name, &table, &text); err != nil {
			t.Fatalf("sqlite_schema: %v", err)
		}
		fmt.Fprintf(&b, "\n%s %s %s\n", typ, name, table)
		if text.Valid {
			b.WriteString(text.String + "\n")
		} else {
			b.WriteString("NULL\n")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("sqlite_schema: %v", err)
	}
	return b.Bytes()
}

// noFiles fails the test unless nothing is at path, at its -wal and -shm files and at its lock file.
func noFiles(t *testing.T, what, path string) {
	t.Helper()
	for _, p := range []string{path, path + "-wal", path + "-shm", path + ".lock"} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: Lstat(%s): %v; want no file", what, p, err)
		}
	}
}

// refusedOpen fails the test unless Open of the store at path answers an error that matches ErrSchema.
func refusedOpen(t *testing.T, what, path string) {
	t.Helper()
	s, err := sqlite.Open(bg, path)
	if err == nil {
		s.Close()
	}
	if !errors.Is(err, sqlite.ErrSchema) {
		t.Errorf("Open of a store with %s: %v; want an error that matches ErrSchema", what, err)
	}
}

// TestSchemaV3 holds schema version 3, its identity and its record, and the refusal of version 2 by an owner.
func TestSchemaV3(t *testing.T) {
	// Row R28-09: Open of a store of user_version 2 answers an error that matches ErrSchema and names the rebuild, and
	// leaves the file as it was: the same bytes, user_version 2 and none of the tables of version 3. Violating case:
	// Open of a store of version 3 succeeds.
	t.Run("R28-09", func(t *testing.T) {
		p := v2Store(t)
		before := files(t, p)
		s, err := sqlite.Open(bg, p)
		if err == nil {
			s.Close()
		}
		const rebuild = "user_version 2: upgrade with sqlite.Upgrade"
		if !errors.Is(err, sqlite.ErrSchema) || !strings.Contains(err.Error(), rebuild) {
			t.Errorf("Open of a store of user_version 2: %v; want an error that matches ErrSchema and says %q", err, rebuild)
		}
		if after := files(t, p); !bytes.Equal(after, before) {
			t.Errorf("Open of a store of user_version 2 changed the file")
		}
		db := rawDB(t, p)
		var v, n int64
		if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 2 {
			t.Errorf("user_version after the refused Open: %d, %v; want 2", v, err)
		}
		q := "SELECT count(*) FROM sqlite_schema WHERE name IN ('_store', 'ecd_component', 'ecd_history')"
		if err := db.QueryRow(q).Scan(&n); err != nil || n != 0 {
			t.Errorf("tables of version 3 after the refused Open: %d, %v; want 0", n, err)
		}
		path, s3 := newStore(t)
		closeStore(t, s3)
		closeStore(t, openStore(t, path))
	})

	// Row R28-06: OpenReader of a store of user_version 2 reads it: a view at seq 2 whose Log yields the three deeds of
	// testdata/v2.sql with their seqs, commit times, ords, trace and span ids and ops, and whose Body answers E0's
	// component 1.
	t.Run("R28-06", func(t *testing.T) {
		p := v2Store(t)
		r := openReader(t, p)
		want, e0 := v2Log(t)
		var got []v2Logged
		var at uint64
		var body []byte
		var held bool
		err := r.View(bg, func(v *ecd.View) error {
			at = v.Seq()
			if err := v.Log(0, func(seq uint64, ms int64, d ecd.Deed) error {
				got = append(got, v2Logged{seq: seq, ms: ms, deed: copyDeeds([]ecd.Deed{d})[0]})
				return nil
			}); err != nil {
				return err
			}
			var err error
			body, held, err = v.Body(e0, cidOne, nil)
			return err
		})
		if err != nil {
			t.Fatalf("View of a store of user_version 2: %v", err)
		}
		if at != 2 {
			t.Errorf("the view's seq: %d; want 2", at)
		}
		if len(got) != len(want) {
			t.Fatalf("Log(0) yielded %d deeds; want %d", len(got), len(want))
		}
		for i := range got {
			g, w := got[i], want[i]
			if g.seq != w.seq || g.ms != w.ms || !bytes.Equal(encodeDeed(g.deed), encodeDeed(w.deed)) {
				t.Errorf("deed %d: seq %d, ms %d, %x; want seq %d, ms %d, %x", i, g.seq, g.ms, encodeDeed(g.deed), w.seq,
					w.ms, encodeDeed(w.deed))
			}
		}
		if !held || !bytes.Equal(body, binary.BigEndian.AppendUint64(nil, 1)) {
			t.Errorf("Body(E0, 1): %x, %v; want 0000000000000001, true", body, held)
		}
	})

	// Row R28-07: the schema of a new store, with its user_version, page_size, auto_vacuum and journal_mode, equals
	// testdata/schema-v3.golden byte for byte. With -update the test rewrites the golden file instead.
	t.Run("R28-07", func(t *testing.T) {
		path, s := newStore(t)
		closeStore(t, s)
		got := schemaDump(t, rawDB(t, path))
		if *update {
			if err := os.WriteFile(goldenV3, got, 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			return
		}
		want, err := os.ReadFile(goldenV3)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("the schema of a new store differs from %s; a change of the schema bumps user_version, then -update "+
				"rewrites the file. The schema:\n%s", goldenV3, got)
		}
	})

	// Row R28-08: Create draws the identity once: a store id and a lineage of 16 bytes, not zero and not equal, which
	// _store holds, with one row of ecd_history (the lineage, no parent, fork 0, cause create, the time of the
	// Create); Open answers the same identity on every reopen. Violating case: a second Create draws another store id
	// and another lineage.
	t.Run("R28-08", func(t *testing.T) {
		from := time.Now().UnixMilli()
		path, s := newStore(t)
		to := time.Now().UnixMilli()
		id := s.Identity()
		var zero [16]byte
		if id.StoreID == zero || id.Lineage == zero || id.StoreID == id.Lineage {
			t.Errorf("Identity after Create: %x, %x; want two ids of 16 bytes, not zero and not equal", id.StoreID,
				id.Lineage)
		}
		closeStore(t, s)
		db := rawDB(t, path)
		var sid, lineage []byte
		if err := db.QueryRow("SELECT store_id, lineage FROM _store").Scan(&sid, &lineage); err != nil ||
			!bytes.Equal(sid, id.StoreID[:]) || !bytes.Equal(lineage, id.Lineage[:]) {
			t.Errorf("_store: %x, %x, %v; want %x, %x", sid, lineage, err, id.StoreID, id.Lineage)
		}
		var rows, fork, at int64
		var parent []byte
		var cause string
		if err := db.QueryRow("SELECT count(*) FROM ecd_history").Scan(&rows); err != nil || rows != 1 {
			t.Errorf("ecd_history: %d rows, %v; want 1", rows, err)
		}
		if err := db.QueryRow("SELECT lineage, parent, fork, cause, at FROM ecd_history").Scan(&lineage, &parent, &fork,
			&cause, &at); err != nil || !bytes.Equal(lineage, id.Lineage[:]) || parent != nil || fork != 0 ||
			cause != "create" || at < from || at > to {
			t.Errorf("ecd_history: lineage %x, parent %x, fork %d, cause %q, at %d, %v; want %x, NULL, 0, create, "+
				"from %d to %d", lineage, parent, fork, cause, at, err, id.Lineage, from, to)
		}
		for i := range 2 {
			r := openStore(t, path)
			if got := r.Identity(); got != id {
				t.Errorf("Identity after reopen %d: %x, %x; want %x, %x", i+1, got.StoreID, got.Lineage, id.StoreID,
					id.Lineage)
			}
			closeStore(t, r)
		}
		_, other := newStore(t)
		if o := other.Identity(); o.StoreID == id.StoreID || o.Lineage == id.Lineage {
			t.Errorf("a second Create: %x, %x; want another store id and lineage than %x, %x", o.StoreID, o.Lineage,
				id.StoreID, id.Lineage)
		}
		var _ store.Identified = s
	})

	// Row R28-10: the record and the identity are validated. Create of a catalog that ecd_component cannot hold, or
	// of a nil catalog, is refused and leaves no file, not even the lock file; the DDL refuses a second row of _store;
	// Open refuses, with ErrSchema, a _store of two rows or of none, an ecd_component row that its CHECKs refuse, a
	// name held twice and a missing table. Violating case: Open of an untouched store answers the record of its
	// catalog in CID order, as Create did, and equal to ecd.Record.
	t.Run("R28-10", func(t *testing.T) {
		dir := t.TempDir()
		base := storeCatalog().Components
		for i, c := range []struct {
			name string
			cat  *ecd.Catalog
		}{
			{"a nil catalog", nil},
			{"a CID declared twice", &ecd.Catalog{Components: append(slices.Clone(base),
				ecd.ComponentDef{CID: cidOne, Name: "again", Form: ecd.Component, Size: 8})}},
			{"a name declared twice", &ecd.Catalog{Components: append(slices.Clone(base),
				ecd.ComponentDef{CID: 7, Name: "one", Form: ecd.Component, Size: 8})}},
			{"a CID 0", &ecd.Catalog{Components: []ecd.ComponentDef{{CID: 0, Name: "zero", Form: ecd.Tag}}}},
			{"an unknown form", &ecd.Catalog{Components: []ecd.ComponentDef{{CID: 1, Name: "one", Form: 9}}}},
			{"a size below 0", &ecd.Catalog{Components: []ecd.ComponentDef{{CID: 1, Name: "one", Form: ecd.Body,
				Size: -1}}}},
		} {
			p := filepath.Join(dir, fmt.Sprintf("bad%d.db", i))
			s, err := sqlite.Create(bg, p, c.cat)
			if err == nil {
				s.Close()
				t.Errorf("Create of a catalog with %s: no error", c.name)
			}
			noFiles(t, "Create of a catalog with "+c.name, p)
		}

		path, s := newStore(t)
		closeStore(t, s)
		if _, err := rawDB(t, path).Exec("INSERT INTO _store (one, store_id, lineage) VALUES (2, randomblob(16), " +
			"randomblob(16))"); err == nil {
			t.Errorf("a second row of _store: no error; want the CHECK's refusal")
		}

		for _, c := range []struct{ name, stmts string }{
			{"two rows in _store", "PRAGMA ignore_check_constraints = 1; " +
				"INSERT INTO _store (one, store_id, lineage) VALUES (2, randomblob(16), randomblob(16))"},
			{"no row in _store", "DELETE FROM _store"},
			{"a store id of 8 bytes", "PRAGMA ignore_check_constraints = 1; " +
				"UPDATE _store SET store_id = randomblob(8)"},
			{"a form that is not one of the four", "PRAGMA ignore_check_constraints = 1; " +
				"UPDATE ecd_component SET form = 'blob' WHERE cid = 1"},
			{"a CID 0", "PRAGMA ignore_check_constraints = 1; UPDATE ecd_component SET cid = 0 WHERE cid = 1"},
			{"a size below 0", "PRAGMA ignore_check_constraints = 1; UPDATE ecd_component SET size = -1 WHERE cid = 1"},
			{"pointers 2", "PRAGMA ignore_check_constraints = 1; UPDATE ecd_component SET pointers = 2 WHERE cid = 1"},
			{"a name held twice", "ALTER TABLE ecd_component RENAME TO old; " +
				"CREATE TABLE ecd_component (cid INTEGER PRIMARY KEY, name TEXT, form TEXT, size INTEGER, " +
				"pointers INTEGER); " +
				"INSERT INTO ecd_component SELECT * FROM old; DROP TABLE old; " +
				"INSERT INTO ecd_component VALUES (7, 'one', 'tag', 0, 0)"},
			{"no ecd_history", "DROP TABLE ecd_history"},
			{"no _store", "DROP TABLE _store"},
		} {
			path, s := newStore(t)
			closeStore(t, s)
			if _, err := rawDB(t, path).Exec(c.stmts); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			refusedOpen(t, c.name, path)
		}

		cat := &ecd.Catalog{Components: []ecd.ComponentDef{
			{CID: 9, Name: "text", Form: ecd.Body, Size: 1 << 20},
			{CID: 1, Name: "one", Form: ecd.Component, Size: 8},
			{CID: 5, Name: "link", Form: ecd.Edge, Size: 16, Pointers: true},
			{CID: 3, Name: "mark", Form: ecd.Tag},
		}}
		want := []ecd.ComponentDef{cat.Components[1], cat.Components[3], cat.Components[2], cat.Components[0]}
		path, s = newStoreOf(t, cat)
		if got := s.Catalog().Components; !slices.Equal(got, want) {
			t.Errorf("Catalog after Create: %v; want %v", got, want)
		}
		closeStore(t, s)
		s = openStore(t, path)
		if got := s.Catalog().Components; !slices.Equal(got, want) || !slices.Equal(got, ecd.Record(cat).Components) {
			t.Errorf("Catalog after Open: %v; want %v, as ecd.Record answers", got, want)
		}
	})
}
