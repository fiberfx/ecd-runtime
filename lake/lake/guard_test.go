package lake

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestGuardRefusesByName: a call of sqlite_query, sqlite_attach, query or json_execute_serialized_sql is ErrRefused
// before prepare, in any spelling DuckDB reads as that call; a SELECT that only names a refused word still answers.
func TestGuardRefusesByName(t *testing.T) {
	d, path := openStore(t)
	ctx := context.Background()
	before := sum(t, path)

	r, err := d.Query(ctx, "SELECT count(seq) AS n FROM ecr.deed")
	if err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(5)}}) {
		t.Fatalf("count = %#v %v", r.Rows, err)
	}
	for _, v := range []string{"ecr_store", "ecr_catalog", "ecr_deeds_by_hour"} {
		if r, err := d.View(ctx, v); err != nil || len(r.Rows) == 0 {
			t.Errorf("View(%s) = %#v %v", v, r.Rows, err)
		}
	}
	for _, q := range []string{
		"SELECT 1 AS query",
		"SELECT 'sqlite_query' AS s",
		"SELECT seq AS my_query FROM ecr.deed WHERE seq = 1 AND ord = 0",
	} {
		if r, err := d.Query(ctx, q); err != nil || len(r.Rows) != 1 {
			t.Errorf("Query(%q) = %#v %v, want one row", q, r.Rows, err)
		}
	}

	for _, q := range []string{
		"SELECT * FROM sqlite_query('ecr', 'select 1')",
		"SELECT * FROM SQLITE_QUERY('ecr', 'select 1')",
		`SELECT * FROM "sqlite_query"('ecr', 'select 1')`,
		"SELECT * FROM sqlite_query /*x*/ ('ecr', 'select 1')",
		"SELECT * FROM sqlite_query -- x\n('ecr', 'select 1')",
		"SELECT * FROM sqlite_query\t\n ('ecr', 'select 1')",
		"SELECT * FROM system.main.sqlite_query('ecr', 'select 1')",
		`SELECT * FROM "system"."main"."Sqlite_Query"('ecr', 'select 1')`,
		"SELECT * FROM sqlite_attach(" + quote(path) + ")",
		"SELECT * FROM SQLite_Attach /* y */ (" + quote(path) + ")",
		// query and json_execute_serialized_sql run text, so a name assembled inside them reaches the call.
		"SELECT * FROM query('SELECT * FROM sqlite_' || 'query(''ecr'', ''select 1'')')",
		`SELECT * FROM "Query" /* /* nested */ */ ('SELECT 1')`,
		"SELECT * FROM json_execute_serialized_sql(json_serialize_sql('SELECT 1'))",
	} {
		if r, err := d.Query(ctx, q); !errors.Is(err, ErrRefused) || len(r.Rows) != 0 {
			t.Errorf("Query(%q) = %#v %v; want ErrRefused", q, r.Rows, err)
		}
	}
	if sum(t, path) != before {
		t.Fatal("the store's bytes changed")
	}
}

// TestSpillFolder: the temp_directory is the engine's own folder of mode 0700 under os.TempDir(); a query over
// memory_limit=128MB spills there and nowhere under the working directory; the lock keeps the setting; Close removes
// the folder.
func TestSpillFolder(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cwdTmp := filepath.Join(wd, ".tmp")
	cwdBefore, _ := filepath.Glob(filepath.Join(cwdTmp, "*"))
	d, _ := openStore(t)
	ctx := context.Background()

	r, err := d.Query(ctx, "SELECT current_setting('temp_directory') AS t")
	if err != nil || len(r.Rows) != 1 {
		t.Fatalf("temp_directory = %#v %v", r.Rows, err)
	}
	dir, _ := r.Rows[0][0].(string)
	if dir != d.spill || !strings.HasPrefix(dir, filepath.Join(os.TempDir(), "ecr-lake-spill-")) {
		t.Fatalf("temp_directory = %q, want the engine's folder %q under %s", dir, d.spill, os.TempDir())
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("spill folder %s: %v %v, want a directory of mode 0700", dir, fi, err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "duckdb_temp_*")); len(m) != 0 {
		t.Fatalf("spill files before the large query: %v", m)
	}

	// 8 million rows ordered by random() do not fit in 128MB: the sort spills, about 117 MiB on m5, under the cap.
	r, err = d.Query(ctx, "SELECT count(*) AS n FROM (SELECT * FROM range(8000000) t(i) ORDER BY random())")
	if err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(8000000)}}) {
		t.Fatalf("large sort = %#v %v", r.Rows, err)
	}
	spilled, _ := filepath.Glob(filepath.Join(dir, "duckdb_temp_*"))
	if len(spilled) == 0 {
		t.Fatalf("the large sort left nothing under %s", dir)
	}
	t.Logf("spilled under %s: %v", dir, spilled)
	cwdAfter, _ := filepath.Glob(filepath.Join(cwdTmp, "*"))
	if !reflect.DeepEqual(cwdAfter, cwdBefore) {
		t.Fatalf("under the working directory %s before %v, after %v", cwdTmp, cwdBefore, cwdAfter)
	}

	if _, err := d.conn.ExecContext(ctx, "SET temp_directory = '.tmp'"); err == nil {
		t.Error("the engine changed its temp_directory after the lock")
	}
	d.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("after Close %s: %v, want it gone", dir, err)
	}
}

// TestTempCap: max_temp_directory_size is 256MiB and enforced; a sort that would spill past it, 30 million rows,
// answers DuckDB's error at the cap, and the engine still answers after it.
func TestTempCap(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	r, err := d.Query(ctx, "SELECT current_setting('max_temp_directory_size') AS m")
	if err != nil || len(r.Rows) != 1 || r.Rows[0][0] != "256.0 MiB" {
		t.Fatalf("max_temp_directory_size = %#v %v, want 256.0 MiB", r.Rows, err)
	}
	if _, err := d.conn.ExecContext(ctx, "SET max_temp_directory_size = '90%'"); err == nil {
		t.Error("the engine changed its max_temp_directory_size after the lock")
	}
	start := time.Now()
	r, err = d.Query(ctx, "SELECT count(*) AS n FROM (SELECT * FROM range(30000000) t(i) ORDER BY random())")
	if err == nil || errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "/256.0 MiB used") {
		t.Fatalf("a sort past the cap = %#v %v, want DuckDB's error at 256.0 MiB used", r.Rows, err)
	}
	t.Logf("past the cap after %v: %v", time.Since(start), err)
	if r, err := d.Query(ctx, "SELECT count(seq) AS n FROM ecr.deed"); err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(5)}}) {
		t.Fatalf("after the cap count = %#v %v", r.Rows, err)
	}
}

// longQuery counts 10^12 rows: far past any timeout, with no memory to speak of.
const longQuery = "SELECT count(*) AS n FROM range(1000000) a, range(1000000) b"

// TestQueryTimeout: Open sets QueryTimeout, 10 s; past its timeout a statement answers an error wrapping
// context.DeadlineExceeded, soon, and the engine answers the next one.
func TestQueryTimeout(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	if QueryTimeout != 10*time.Second || d.timeout != QueryTimeout {
		t.Fatalf("QueryTimeout %v, the engine's %v; want 10s both", QueryTimeout, d.timeout)
	}
	d.timeout = 300 * time.Millisecond
	if r, err := d.Query(ctx, "SELECT count(seq) AS n FROM ecr.deed"); err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(5)}}) {
		t.Fatalf("count under the timeout = %#v %v", r.Rows, err)
	}
	start := time.Now()
	r, err := d.Query(ctx, longQuery)
	took := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) || took > 3*time.Second {
		t.Fatalf("long query = %#v %v after %v; want context.DeadlineExceeded within 3s", r.Rows, err, took)
	}
	t.Logf("long query stopped after %v: %v", took, err)
	if r, err := d.Query(ctx, "SELECT count(seq) AS n FROM ecr.deed"); err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(5)}}) {
		t.Fatalf("after the timeout count = %#v %v", r.Rows, err)
	}
}

// TestPingDuringQuery: while a statement holds the engine, Ping answers the version read at Open at once; with the
// engine free it reads the copy again.
func TestPingDuringQuery(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	want, err := d.Ping(ctx)
	if err != nil || want != d.version {
		t.Fatalf("Ping with the engine free = %q %v, want %q", want, err, d.version)
	}
	d.timeout = 2 * time.Second
	done := make(chan error, 1)
	go func() {
		_, err := d.Query(ctx, longQuery)
		done <- err
	}()
	held := false
	for i := 0; i < 200 && !held; i++ {
		if d.mu.TryLock() {
			d.mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			continue
		}
		held = true
	}
	if !held {
		t.Fatal("the long query never held the engine")
	}
	pctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	start := time.Now()
	v, err := d.Ping(pctx)
	took := time.Since(start)
	if err != nil || v != want || took > 250*time.Millisecond {
		t.Fatalf("Ping during a query = %q %v after %v; want %q at once", v, err, took, want)
	}
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the long query = %v, want context.DeadlineExceeded", err)
	}
	// With the engine free again, Ping reads ecr._store: after DETACH it fails.
	if _, err := d.conn.ExecContext(ctx, "DETACH ecr"); err != nil {
		t.Fatal(err)
	}
	if v, err := d.Ping(ctx); err == nil {
		t.Fatalf("Ping after DETACH ecr = %q, want an error", v)
	}
}

// TestByteBudget: rows of exactly MaxBytes answer; one byte more is ErrTooLarge, and so is the reader's 300 MB
// answer, stopped before its rows reach the heap.
func TestByteBudget(t *testing.T) {
	d, _ := openStore(t)
	ctx := context.Background()
	r, err := d.Query(ctx, "SELECT repeat('x', 1024) AS s FROM range(8192)")
	if err != nil || len(r.Rows) != 8192 {
		t.Fatalf("8192 rows of 1024 bytes (MaxBytes) = %d rows, %v", len(r.Rows), err)
	}
	if r, err := d.Query(ctx, "SELECT repeat('x', 1024) || CASE WHEN i = 8191 THEN 'x' ELSE '' END AS s FROM range(8192) t(i)"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("MaxBytes + 1 = %d rows, %v; want ErrTooLarge", len(r.Rows), err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	r, err = d.Query(ctx, "SELECT repeat('x', 100000) AS s FROM range(3000)")
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("3000 rows of 100000 bytes = %d rows, %v; want ErrTooLarge", len(r.Rows), err)
	}
	alloc := after.TotalAlloc - before.TotalAlloc
	t.Logf("3000 rows of 100000 bytes: the Go heap allocated %d bytes", alloc)
	if alloc > 64<<20 {
		t.Fatalf("the Go heap allocated %d bytes, want under 64 MiB", alloc)
	}
}
