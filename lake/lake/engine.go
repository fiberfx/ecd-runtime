package lake

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/duckdb/duckdb-go/v2"
)

// MaxRows is the most rows one answer holds; a statement that yields more answers ErrTooLarge.
const MaxRows = 10000

// MaxBytes is the most row data one answer holds before JSON, counted by size: a string's or blob's bytes, 8 for any
// other value, a list's or map's members. A statement whose rows pass it answers ErrTooLarge.
const MaxBytes = 8 << 20

// QueryTimeout bounds one statement, from the moment it holds the engine; past it DuckDB is interrupted.
const QueryTimeout = 10 * time.Second

// views are the named queries over the attached copy: ids as lower hex, deed.at (Unix milliseconds, quoted, since
// AT is a keyword of DuckDB 2.0) by epoch_ms, the store's seq as the highest deed.seq, 0 with no deed. Counts name a
// NOT NULL column: over ECR's WITHOUT ROWID tables a count(*) makes the sqlite extension scan ROWID, which they lack.
var views = map[string]string{
	"ecr_store": `SELECT lower(hex(s.store_id)) AS store, lower(hex(s.lineage)) AS lineage,
  (SELECT coalesce(max(seq), 0) FROM ecr.deed) AS seq,
  (SELECT count(seq) FROM ecr.deed) AS deeds,
  (SELECT count(id) FROM ecr.entity WHERE gone IS NULL) AS live,
  (SELECT count(id) FROM ecr.entity WHERE gone IS NOT NULL) AS gone
FROM ecr._store AS s`,
	"ecr_catalog": `SELECT cid, name, form, size, pointers FROM ecr.ecd_component ORDER BY cid`,
	"ecr_deeds_by_hour": `SELECT date_trunc('hour', epoch_ms("at")) AS hour, count(seq) AS deeds
FROM ecr.deed GROUP BY 1 ORDER BY 1`,
}

// Duck is the Engine over one ECR store copy: an in-memory DuckDB with the copy attached READ_ONLY as ecr, its
// external access off and its configuration locked. One connection answers, one statement at a time.
type Duck struct {
	mu      sync.Mutex
	db      *sql.DB
	conn    *sql.Conn
	token   string
	ext     string        // the sqlite extension's version, read at Open
	version string        // Ping's answer as read at Open, given while a query holds the engine
	spill   string        // DuckDB's temp_directory, made at Open and removed at Close
	timeout time.Duration // QueryTimeout; a test shortens it
}

var _ Engine = (*Duck)(nil)

// Open opens the engine of decision 5: an in-memory DuckDB with threads=1, memory_limit=128MB, autoinstall and
// autoload off, extDir as its extension directory and a fresh folder of mode 0700 under os.TempDir() as its
// temp_directory, so a query over the memory limit spills there, not under the working directory; then, once and in
// this order, LOAD sqlite, ATTACH the store READ_ONLY as ecr, SET enable_external_access=false, SET
// max_temp_directory_size='256MiB', so a query that would spill more answers DuckDB's error rather than fill the disk,
// and SET lock_configuration=true, which keeps all of them. DuckDB 2.0 reads max_temp_directory_size back from the
// connector's values but enforces it only when SET (measured), so it is a statement here. Between LOAD and ATTACH it
// reads the sqlite extension's version and DuckDB's from duckdb_extensions(), which scans the extension directory and
// so cannot run once external access is off; after them it reads the Lake-Tokens value ecr:<store>=<seq> once.
func Open(storePath, extDir string) (*Duck, error) {
	v := url.Values{}
	v.Set("threads", "1")
	v.Set("memory_limit", "128MB")
	v.Set("autoinstall_known_extensions", "false")
	v.Set("autoload_known_extensions", "false")
	v.Set("extension_directory", extDir)
	spill, err := os.MkdirTemp("", "ecr-lake-spill-")
	if err != nil {
		return nil, fmt.Errorf("lake: open: the spill folder: %w", err)
	}
	v.Set("temp_directory", spill)
	c, err := duckdb.NewConnector("?"+v.Encode(), nil)
	if err != nil {
		os.RemoveAll(spill)
		return nil, fmt.Errorf("lake: open: %w", err)
	}
	db := sql.OpenDB(c)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		os.RemoveAll(spill)
		return nil, fmt.Errorf("lake: open: %w", err)
	}
	d := &Duck{db: db, conn: conn, spill: spill, timeout: QueryTimeout}
	if _, err := conn.ExecContext(ctx, "LOAD sqlite"); err != nil {
		d.Close()
		return nil, fmt.Errorf("lake: open: LOAD sqlite: %w", err)
	}
	var version string
	err = conn.QueryRowContext(ctx, `SELECT version(), extension_version FROM duckdb_extensions()
WHERE (extension_name = 'sqlite' OR list_contains(aliases, 'sqlite')) AND loaded`).Scan(&version, &d.ext)
	if err != nil {
		d.Close()
		return nil, fmt.Errorf("lake: open: the sqlite extension is not loaded: %w", err)
	}
	d.version = version + " sqlite " + d.ext
	for _, q := range []string{
		"ATTACH " + quote(storePath) + " AS ecr (TYPE sqlite, READ_ONLY)",
		"SET enable_external_access = false",
		"SET max_temp_directory_size = '256MiB'",
		"SET lock_configuration = true",
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			d.Close()
			return nil, fmt.Errorf("lake: open: %s: %w", q, err)
		}
	}
	var store string
	var seq int64
	err = conn.QueryRowContext(ctx, `SELECT lower(hex(store_id)), (SELECT coalesce(max(seq), 0) FROM ecr.deed)
FROM ecr._store`).Scan(&store, &seq)
	if err != nil {
		d.Close()
		return nil, fmt.Errorf("lake: open: read the store's identity: %w", err)
	}
	d.token = fmt.Sprintf("ecr:%s=%d", store, seq)
	return d, nil
}

// Close closes the connection and the database, then removes the spill folder.
func (d *Duck) Close() error {
	return errors.Join(d.conn.Close(), d.db.Close(), os.RemoveAll(d.spill))
}

// Ping answers "<DuckDB's version> sqlite <the extension's version>", as "v2.0.0 sqlite <ext>", only when a read of
// ecr._store finds its one row: the attached copy answers, and only the loaded sqlite extension reads it. While a
// statement holds the engine Ping does not wait for it, so health never hangs behind a query: it answers the version
// read at Open, and the running statement, bounded by QueryTimeout, is the engine answering.
func (d *Duck) Ping(ctx context.Context) (string, error) {
	if !d.mu.TryLock() {
		return d.version, nil
	}
	defer d.mu.Unlock()
	var version string
	var stores int64
	err := d.conn.QueryRowContext(ctx, `SELECT version(), (SELECT count(*) FROM ecr._store)`).Scan(&version, &stores)
	if err != nil {
		return "", fmt.Errorf("lake: ping: %w", err)
	}
	if stores != 1 {
		return "", fmt.Errorf("lake: ping: ecr._store holds %d rows, want 1", stores)
	}
	return version + " sqlite " + d.ext, nil
}

// View answers the named view, or ErrUnknownView.
func (d *Duck) View(ctx context.Context, name string) (Result, error) {
	q, ok := views[name]
	if !ok {
		return Result{}, ErrUnknownView
	}
	return d.Query(ctx, q)
}

// Query answers one SELECT. The gate prepares the text with duckdb.Conn.Prepare, which refuses more than one
// statement before it prepares or runs any (PrepareContext would run all but the last), and admits only a statement
// whose (*duckdb.Stmt).StatementType is STATEMENT_TYPE_SELECT; anything else is ErrRefused, and nothing ran. A
// statement that the engine's permissions stop at prepare, as COPY ... TO a file whose bind already fails, is
// refused too, its DuckDB error kept behind Unwrap; any other prepare error is DuckDB's, so a consumer reads why its
// SELECT did not bind. Before all that, a text that calls a function of noCall is ErrRefused. More than MaxRows
// rows or MaxBytes of row data answer ErrTooLarge. Once it holds the engine the statement has d.timeout, QueryTimeout,
// to answer; past it DuckDB is interrupted and the error wraps context.DeadlineExceeded.
func (d *Duck) Query(ctx context.Context, query string) (Result, error) {
	if noCall.MatchString(query) {
		return Result{}, ErrRefused
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	var res Result
	err := d.conn.Raw(func(dc any) error {
		c, ok := dc.(*duckdb.Conn)
		if !ok {
			return fmt.Errorf("lake: driver connection %T", dc)
		}
		ds, err := c.Prepare(query)
		if err != nil {
			var de *duckdb.Error
			if !errors.As(err, &de) {
				return ErrRefused // more than one statement, or none
			}
			if de.Type == duckdb.ErrorTypePermission {
				return refusal{err}
			}
			return err
		}
		st := ds.(*duckdb.Stmt)
		defer st.Close()
		if t, err := st.StatementType(); err != nil || t != duckdb.STATEMENT_TYPE_SELECT {
			return ErrRefused
		}
		rows, err := st.QueryContext(ctx, nil)
		if err != nil {
			return err
		}
		defer rows.Close()
		res, err = collect(rows)
		return err
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && !errors.Is(err, ErrTooLarge) {
			return Result{}, fmt.Errorf("lake: the statement ran over %s: %w", d.timeout, context.DeadlineExceeded)
		}
		return Result{}, err
	}
	res.Token = d.token
	return res, nil
}

// noCall finds a call of a function the door refuses by name, as defence in depth: no DuckDB 2.0 setting disables one
// function and DROP FUNCTION refuses an internal entry. sqlite_query hands its text to SQLite past DuckDB's binder
// and sqlite_attach attaches a file through SQLite; query and json_execute_serialized_sql run SQL text they receive,
// so a name assembled inside them, as 'sqlite_' || 'query', would pass a check of the name alone. A name matches in
// any letter case, whole, bare, double-quoted or qualified, when after spaces or a closing quote its next character
// is "(" or the "/" or "-" that opens a comment. The check reads the text, not SQL: it refuses such a name inside a
// string literal or a comment too, and a column named query before a minus or a division sign; that is accepted.
var noCall = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_$])"?(?:sqlite_query|sqlite_attach|query|json_execute_serialized_sql)[\s\v"]*[(/-]`)

// refusal is ErrRefused, with its text, for a statement the engine stopped at prepare; Unwrap answers DuckDB's error.
type refusal struct{ cause error }

func (r refusal) Error() string        { return ErrRefused.Error() }
func (r refusal) Is(target error) bool { return target == ErrRefused }
func (r refusal) Unwrap() error        { return r.cause }

func collect(rows driver.Rows) (Result, error) {
	cols := rows.Columns()
	res := Result{Columns: cols, Rows: [][]any{}}
	n := 0
	for {
		dest := make([]driver.Value, len(cols))
		if err := rows.Next(dest); err == io.EOF {
			return res, nil
		} else if err != nil {
			return Result{}, err
		}
		if len(res.Rows) == MaxRows {
			return Result{}, ErrTooLarge
		}
		row := make([]any, len(dest))
		for i, v := range dest {
			if n += size(v); n > MaxBytes {
				return Result{}, ErrTooLarge
			}
			row[i] = jsonValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
}

// size is a value's share of MaxBytes.
func size(v any) int {
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		return len(x)
	case []byte:
		return len(x)
	case []any:
		n := 0
		for _, e := range x {
			n += size(e)
		}
		return n
	case map[string]any:
		n := 0
		for k, e := range x {
			n += len(k) + size(e)
		}
		return n
	case duckdb.Map:
		n := 0
		for k, e := range x {
			n += size(k) + size(e)
		}
		return n
	}
	return 8
}

// jsonValue turns the values encoding/json cannot write as DuckDB means them into ones it can: a MAP into its
// key-value pairs, a DECIMAL and a UUID into their text.
func jsonValue(v driver.Value) any {
	switch x := v.(type) {
	case duckdb.Map:
		pairs := make([][2]any, 0, len(x))
		for k, e := range x {
			pairs = append(pairs, [2]any{jsonValue(k), jsonValue(e)})
		}
		return pairs
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = jsonValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = jsonValue(e)
		}
		return out
	case duckdb.Decimal:
		return x.String()
	case duckdb.UUID:
		return x.String()
	case *duckdb.UUID:
		return x.String()
	}
	return v
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
