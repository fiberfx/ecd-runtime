package lake

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

// extDir is the extension directory every test reads: LAKE_TEST_EXTENSIONS when set, else a folder TestMain
// installs into once.
var extDir string

func TestMain(m *testing.M) {
	extDir = os.Getenv("LAKE_TEST_EXTENSIONS")
	if extDir == "" {
		dir, err := os.MkdirTemp("", "lake-ext-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer os.RemoveAll(dir)
		extDir = dir
	}
	if err := InstallExtensions(extDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

const (
	storeHex   = "00112233445566778899aabbccddeeff"
	lineageHex = "ffeeddccbbaa99887766554433221100"
)

// ecrSchema is ECR's schema of user_version 3, verbatim from go/sqlite/store.go at ecd-runtime 853ab01: entity,
// state, deed and ecd_history are STRICT, WITHOUT ROWID, which the sqlite extension cannot count(*) over.
const ecrSchema = `CREATE TABLE entity (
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

// makeStore writes a small SQLite file in ECR's schema v3, its DDL run by SQLite itself through the sqlite
// extension's sqlite_query and its rows inserted through DuckDB: 3 components, 4 entities (one gone), 5 deeds at
// seqs 1 to 4 over two UTC hours.
func makeStore(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	v := url.Values{}
	v.Set("autoinstall_known_extensions", "false")
	v.Set("extension_directory", extDir)
	c, err := duckdb.NewConnector("?"+v.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	defer db.Close()
	db.SetMaxOpenConns(1)
	qs := []string{"LOAD sqlite", "ATTACH " + quote(path) + " AS f (TYPE sqlite)"}
	for _, ddl := range strings.Split(ecrSchema, ";\n") {
		qs = append(qs, "SELECT * FROM sqlite_query('f', "+quote(ddl)+")")
	}
	for _, q := range append(qs, "DETACH f", "ATTACH "+quote(path)+" AS f (TYPE sqlite)",
		`INSERT INTO f._store VALUES (1, unhex('`+storeHex+`'), unhex('`+lineageHex+`'))`,
		`INSERT INTO f.ecd_component VALUES (1, 'pos', 'component', 8, 0), (2, 'red', 'tag', 0, 0),
  (3, 'note', 'body', 0, 1)`,
		`INSERT INTO f.entity VALUES (unhex('0000000000000000000000000000000a'), 1, NULL),
  (unhex('0000000000000000000000000000000b'), 2, NULL), (unhex('0000000000000000000000000000000c'), 3, NULL),
  (unhex('0000000000000000000000000000000d'), 4, 4)`,
		`INSERT INTO f.deed VALUES
  (unhex('000000000000000000000000000000d1'), 1, 0, epoch_ms(TIMESTAMP '2026-11-29 10:05:00'), NULL, NULL),
  (unhex('000000000000000000000000000000d2'), 2, 0, epoch_ms(TIMESTAMP '2026-11-29 10:30:00'), NULL, NULL),
  (unhex('000000000000000000000000000000d3'), 3, 0, epoch_ms(TIMESTAMP '2026-11-29 11:00:00'), NULL, NULL),
  (unhex('000000000000000000000000000000d4'), 3, 1, epoch_ms(TIMESTAMP '2026-11-29 11:10:00'), NULL, NULL),
  (unhex('000000000000000000000000000000d5'), 4, 0, epoch_ms(TIMESTAMP '2026-11-29 11:59:59'), NULL, NULL)`,
		"DETACH f",
	) {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return path
}

func openStore(t *testing.T) (*Duck, string) {
	t.Helper()
	path := makeStore(t)
	d, err := Open(path, extDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, path
}

func sum(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestViews(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	token := "ecr:" + storeHex + "=4"

	r, err := d.View(ctx, "ecr_store")
	if err != nil {
		t.Fatal(err)
	}
	wantCols := []string{"store", "lineage", "seq", "deeds", "live", "gone"}
	wantRows := [][]any{{storeHex, lineageHex, int64(4), int64(5), int64(3), int64(1)}}
	if !reflect.DeepEqual(r.Columns, wantCols) || !reflect.DeepEqual(r.Rows, wantRows) || r.Token != token {
		t.Fatalf("ecr_store = %v %#v %q, want %v %#v %q", r.Columns, r.Rows, r.Token, wantCols, wantRows, token)
	}

	r, err = d.View(ctx, "ecr_catalog")
	if err != nil {
		t.Fatal(err)
	}
	wantRows = [][]any{
		{int64(1), "pos", "component", int64(8), int64(0)},
		{int64(2), "red", "tag", int64(0), int64(0)},
		{int64(3), "note", "body", int64(0), int64(1)},
	}
	if !reflect.DeepEqual(r.Rows, wantRows) {
		t.Fatalf("ecr_catalog = %#v, want %#v", r.Rows, wantRows)
	}

	r, err = d.View(ctx, "ecr_deeds_by_hour")
	if err != nil {
		t.Fatal(err)
	}
	h10 := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	h11 := h10.Add(time.Hour)
	if len(r.Rows) != 2 || !r.Rows[0][0].(time.Time).Equal(h10) || r.Rows[0][1] != int64(2) ||
		!r.Rows[1][0].(time.Time).Equal(h11) || r.Rows[1][1] != int64(3) {
		t.Fatalf("ecr_deeds_by_hour = %v %#v", r.Columns, r.Rows)
	}

	if _, err := d.View(ctx, "nope"); !errors.Is(err, ErrUnknownView) {
		t.Fatalf("View(nope) = %v, want ErrUnknownView", err)
	}
	r, err = d.Query(ctx, "SELECT count(seq) AS n FROM ecr.deed")
	if err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(5)}}) || r.Token != token {
		t.Fatalf("count = %#v %q %v", r.Rows, r.Token, err)
	}
	// The sqlite extension sends SELECT ROWID for count(*), which a WITHOUT ROWID table has not: DuckDB's error,
	// no sentinel, so the door answers 400.
	_, err = d.Query(ctx, "SELECT count(*) FROM ecr.deed")
	if err == nil || errors.Is(err, ErrRefused) || errors.Is(err, ErrUnknownView) || errors.Is(err, ErrTooLarge) {
		t.Fatalf("count(*) over ecr.deed = %v, want DuckDB's error, no sentinel", err)
	}
	t.Logf("count(*) over ecr.deed: %v", err)
	v, err := d.Ping(ctx)
	if err != nil || !strings.HasPrefix(v, "v2.0.0 sqlite ") || len(v) == len("v2.0.0 sqlite ") {
		t.Fatalf("Ping = %q %v, want v2.0.0 sqlite <version>", v, err)
	}
	t.Logf("Ping %s", v)
}

func TestPingNeedsTheCopy(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	// The gate refuses DETACH; the engine itself runs it, so Ping must notice the copy is gone.
	if _, err := d.conn.ExecContext(ctx, "DETACH ecr"); err != nil {
		t.Fatal(err)
	}
	if v, err := d.Ping(ctx); err == nil {
		t.Fatalf("Ping after DETACH ecr = %q, want an error", v)
	}
}

func TestGateRefuses(t *testing.T) {
	d, path := openStore(t)
	ctx := context.Background()
	before := sum(t, path)
	for _, q := range []string{
		"ATTACH ':memory:' AS m",
		"DETACH ecr",
		"INSERT INTO ecr.entity SELECT * FROM ecr.entity",
		"SET threads = 4",
		"COPY ecr.deed TO '/tmp/x.csv'",
		"PRAGMA threads = 4",
		"SELECT 1; SELECT 2",
		"SELECT 1; INSERT INTO ecr.entity SELECT * FROM ecr.entity",
		"EXPLAIN SELECT 1",
		"CREATE TABLE t AS SELECT 1",
		"LOAD sqlite",
		"",
	} {
		if r, err := d.Query(ctx, q); !errors.Is(err, ErrRefused) {
			t.Errorf("Query(%q) = %v, %v; want ErrRefused", q, r.Rows, err)
		}
	}
	// A SELECT that does not bind answers DuckDB's error, so a consumer reads why; it is not a refusal.
	var de *duckdb.Error
	if _, err := d.Query(ctx, "SELECT nope FROM ecr.deed"); err == nil || errors.Is(err, ErrRefused) || !errors.As(err, &de) {
		t.Errorf("Query(unbound column) = %v, want DuckDB's binder error", err)
	}
	if _, err := d.Query(ctx, "COPY ecr.deed TO '/tmp/x.csv'"); !errors.As(err, &de) || de.Type != duckdb.ErrorTypePermission {
		t.Errorf("COPY's refusal unwraps to %v, want DuckDB's permission error", err)
	}
	r, err := d.View(ctx, "ecr_store")
	if err != nil || r.Rows[0][3] != int64(5) {
		t.Fatalf("after the refusals ecr_store = %#v %v", r.Rows, err)
	}
	if sum(t, path) != before {
		t.Fatal("the store's bytes changed")
	}
}

func TestEngineLocked(t *testing.T) {
	d, path := openStore(t)
	before := sum(t, path)
	other := makeStore(t)
	ctx := context.Background()
	// With external access off DuckDB still admits the attached copy's own path; every other file is refused.
	for _, q := range []string{
		"SELECT * FROM read_csv('/etc/passwd')",
		"SELECT * FROM sqlite_scan(" + quote(other) + ", 'deed')",
		"SELECT * FROM sqlite_scan('/tmp/other.db', 'x')",
		"SELECT * FROM read_text(" + quote(other) + ")",
		// sqlite_query would pass its text to SQLite itself, past DuckDB's binder, and is a SELECT to the type gate;
		// the name check (noCall in engine.go) refuses it before prepare, so none of these reaches SQLite.
		"SELECT * FROM sqlite_query('ecr', 'DELETE FROM deed')",
		"SELECT * FROM sqlite_query('ecr', 'VACUUM INTO ''/tmp/lake-e-vac.db''')",
		"SELECT * FROM sqlite_query(" + quote(other) + ", 'SELECT seq FROM deed')",
	} {
		if r, err := d.Query(ctx, q); err == nil {
			t.Errorf("Query(%q) = %d rows, want an error", q, len(r.Rows))
		} else {
			t.Logf("Query(%q): %v", q, err)
		}
	}
	// Behind the gate, the engine itself refuses: its configuration is locked and the copy is read-only.
	for _, q := range []string{
		"SET threads = 4",
		"SET enable_external_access = true",
		"INSERT INTO ecr.entity SELECT * FROM ecr.entity",
		"COPY ecr.deed TO '/tmp/lake-e-x.csv'",
	} {
		if _, err := d.conn.ExecContext(ctx, q); err == nil {
			t.Errorf("engine ran %q", q)
		} else {
			t.Logf("engine %q: %v", q, err)
		}
	}
	// The name check refuses each of these before prepare, so no ATTACH reaches SQLite. Car E measured them before
	// that check: SQLite ran the ATTACH, but each statement read through a SQLite connection of its own transaction,
	// so the attached file was gone by the next statement, and a read of it in the same statement was prepared
	// before the ATTACH ran. TestGuardRefusesByName asserts the refusal itself.
	attach := "sqlite_query('ecr', " + quote("ATTACH "+quote(other)+" AS o") + ")"
	_, err := d.Query(ctx, "SELECT * FROM "+attach)
	t.Logf("ATTACH through sqlite_query: %v", err)
	for _, q := range []string{
		"SELECT * FROM sqlite_query('ecr', 'SELECT count(seq) FROM o.deed')",
		"SELECT * FROM " + attach + ", sqlite_query('ecr', 'SELECT count(seq) FROM o.deed')",
	} {
		if r, err := d.Query(ctx, q); err == nil {
			t.Errorf("Query(%q) read the other file: %v", q, r.Rows)
		}
	}
	if _, err := os.Stat("/tmp/lake-e-vac.db"); err == nil {
		t.Error("VACUUM INTO wrote /tmp/lake-e-vac.db")
	}
	if sum(t, path) != before {
		t.Fatal("the store's bytes changed")
	}
}

func TestRowCap(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	if r, err := d.Query(ctx, "SELECT * FROM range(20000)"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("range(20000) = %d rows, %v; want ErrTooLarge", len(r.Rows), err)
	}
	r, err := d.Query(ctx, fmt.Sprintf("SELECT * FROM range(%d)", MaxRows))
	if err != nil || len(r.Rows) != MaxRows {
		t.Fatalf("range(MaxRows) = %d rows, %v", len(r.Rows), err)
	}
}
