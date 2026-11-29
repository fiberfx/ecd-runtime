package lake

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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

	// 30 million rows ordered by random() do not fit in 128MB: the sort spills.
	r, err = d.Query(ctx, "SELECT count(*) AS n FROM (SELECT * FROM range(30000000) t(i) ORDER BY random())")
	if err != nil || !reflect.DeepEqual(r.Rows, [][]any{{int64(30000000)}}) {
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
