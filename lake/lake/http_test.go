package lake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeEngine answers views from a map and queries by a function, and records what reached it.
type fakeEngine struct {
	version string
	pingErr error
	views   map[string]Result
	viewErr error
	query   func(sql string) (Result, error)
	calls   int
	lastSQL string
}

func (f *fakeEngine) Ping(context.Context) (string, error) { return f.version, f.pingErr }

func (f *fakeEngine) View(_ context.Context, name string) (Result, error) {
	f.calls++
	if f.viewErr != nil {
		return Result{}, f.viewErr
	}
	res, ok := f.views[name]
	if !ok {
		return Result{}, ErrUnknownView
	}
	return res, nil
}

func (f *fakeEngine) Query(_ context.Context, sql string) (Result, error) {
	f.calls++
	f.lastSQL = sql
	return f.query(sql)
}

const storeToken = "ecr:0123456789abcdef0123456789abcdef=144"

type stand struct {
	e                                 *fakeEngine
	h                                 http.Handler
	views, sql, both, expired, disabl string
}

func newStand(t *testing.T) *stand {
	t.Helper()
	s := &stand{e: &fakeEngine{
		version: "v2.0.0",
		views: map[string]Result{
			"ecr_store": {Columns: []string{"store", "seq"}, Rows: [][]any{{"0123456789abcdef0123456789abcdef", 144}}, Token: storeToken},
		},
		query: func(sql string) (Result, error) {
			switch {
			case strings.HasPrefix(sql, "SELECT count(*)"):
				return Result{Columns: []string{"n"}, Rows: [][]any{{144}}, Token: storeToken}, nil
			case strings.Contains(sql, "read_csv"):
				return Result{}, errors.New("Permission Error: file system operations are disabled by configuration")
			case strings.Contains(sql, "range(20000)"):
				return Result{}, ErrTooLarge
			case strings.HasPrefix(sql, "SELECT"):
				return Result{Columns: []string{"x"}, Token: storeToken}, nil
			}
			return Result{}, fmt.Errorf("%w: statement type %s", ErrRefused, strings.Fields(sql)[0])
		},
	}}
	var hv, hs, hb, he, hd string
	s.views, hv = mint(t, TokenBytes)
	s.sql, hs = mint(t, TokenBytes)
	s.both, hb = mint(t, TokenBytes)
	s.expired, he = mint(t, TokenBytes)
	s.disabl, hd = mint(t, TokenBytes)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Second).UTC().Format(time.RFC3339)
	a, err := ParseAccess(table(
		"views\t"+hv+"\tviews\t"+future+"\t0",
		"sql\t"+hs+"\tsql\t-\t0",
		"both\t"+hb+"\tviews,sql\t-\t0",
		"expired\t"+he+"\tviews,sql\t"+past+"\t0",
		"disabled\t"+hd+"\tviews,sql\t-\t1",
	))
	if err != nil {
		t.Fatal(err)
	}
	s.h = NewHandler(s.e, a)
	return s
}

// do sends one request; token "" sends no Authorization.
func (s *stand) do(method, path, token, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func sqlBody(sql string) string {
	b, _ := json.Marshal(map[string]string{"sql": sql})
	return string(b)
}

// check asserts the status, the headers every answer carries, and that the body is one JSON value.
func check(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body %s", w.Code, status, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	for k := range w.Header() {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Errorf("CORS header %s present", k)
		}
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q is not a JSON object: %v", w.Body, err)
	}
	return v
}

func TestHealth(t *testing.T) {
	s := newStand(t)
	for _, path := range []string{"/healthz", "/v1/health"} {
		w := s.do("GET", path, "", "")
		check(t, w, 200)
		if got := strings.TrimSpace(w.Body.String()); got != `{"ok":true,"duckdb":"v2.0.0"}` {
			t.Errorf("%s body = %s", path, got)
		}
	}
	s.e.pingErr = errors.New("connection closed")
	for _, path := range []string{"/healthz", "/v1/health"} {
		w := s.do("GET", path, "", "")
		v := check(t, w, 503)
		if v["ok"] != false || v["door"] != "duckdb" {
			t.Errorf("%s body = %s", path, w.Body)
		}
	}
}

func TestHTTPViews(t *testing.T) {
	s := newStand(t)
	for _, tok := range []string{s.views, s.both} {
		w := s.do("GET", "/v1/views/ecr_store", tok, "")
		v := check(t, w, 200)
		if got := w.Header().Get("Lake-Tokens"); got != storeToken {
			t.Errorf("Lake-Tokens = %q", got)
		}
		if got := strings.TrimSpace(w.Body.String()); got != `{"columns":["store","seq"],"rows":[["0123456789abcdef0123456789abcdef",144]],"truncated":false}` {
			t.Errorf("body = %s", got)
		}
		if _, ok := v["Token"]; ok {
			t.Error("Token leaked into the body")
		}
	}

	w := s.do("GET", "/v1/views/nope", s.views, "")
	if v := check(t, w, 404); v["error"] != "unknown view" {
		t.Errorf("404 body = %s", w.Body)
	}
	if w.Header().Get("Lake-Tokens") != "" {
		t.Error("Lake-Tokens on an error")
	}

	calls := s.e.calls
	w = s.do("GET", "/v1/views/ecr_store", s.sql, "")
	if v := check(t, w, 403); v["error"] != "forbidden: the token lacks scope views" {
		t.Errorf("403 body = %s", w.Body)
	}
	if s.e.calls != calls {
		t.Error("the engine ran for a 403")
	}

	s.e.viewErr = errors.New("Catalog Error: table ecr.deed does not exist")
	w = s.do("GET", "/v1/views/ecr_store", s.views, "")
	if v := check(t, w, 500); v["error"] != "engine failed" {
		t.Errorf("500 body = %s", w.Body)
	}
}

// TestUnauthorized: every cause answers 401 with one body, and the engine never runs.
func TestUnauthorized(t *testing.T) {
	s := newStand(t)
	short, _ := mint(t, TokenBytes-1)
	long, _ := mint(t, TokenBytes+1)
	unknown, _ := mint(t, TokenBytes)
	tokens := map[string]string{
		"none": "", "unknown": unknown, "31 bytes": short, "33 bytes": long,
		"not base64url": "!!!!", "expired": s.expired, "disabled": s.disabl,
	}
	var first string
	for name, tok := range tokens {
		for _, req := range []struct{ method, path, body string }{
			{"GET", "/v1/views/ecr_store", ""},
			{"GET", "/v1/views/nope", ""},
			{"POST", "/v1/sql", sqlBody("SELECT count(*) AS n FROM ecr.deed")},
		} {
			w := s.do(req.method, req.path, tok, req.body)
			check(t, w, 401)
			if w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s %s: WWW-Authenticate = %q", name, req.path, w.Header().Get("WWW-Authenticate"))
			}
			if first == "" {
				first = w.Body.String()
			}
			if w.Body.String() != first {
				t.Errorf("%s %s: body %q, want the one body %q", name, req.path, w.Body, first)
			}
		}
	}
	if s.e.calls != 0 {
		t.Errorf("the engine ran %d times for 401s", s.e.calls)
	}
}

func TestSQL(t *testing.T) {
	s := newStand(t)
	w := s.do("POST", "/v1/sql", s.sql, sqlBody("SELECT count(*) AS n FROM ecr.deed"))
	check(t, w, 200)
	if got := strings.TrimSpace(w.Body.String()); got != `{"columns":["n"],"rows":[[144]],"truncated":false}` {
		t.Errorf("body = %s", got)
	}
	if got := w.Header().Get("Lake-Tokens"); got != storeToken {
		t.Errorf("Lake-Tokens = %q", got)
	}
	if s.e.lastSQL != "SELECT count(*) AS n FROM ecr.deed" {
		t.Errorf("engine got %q", s.e.lastSQL)
	}

	// Nil rows answer [], not null.
	w = s.do("POST", "/v1/sql", s.both, sqlBody("SELECT 1 WHERE false"))
	if v := check(t, w, 200); fmt.Sprint(v["rows"]) != "[]" {
		t.Errorf("empty result body = %s", w.Body)
	}

	calls := s.e.calls
	w = s.do("POST", "/v1/sql", s.views, sqlBody("SELECT 1"))
	if v := check(t, w, 403); v["error"] != "forbidden: the token lacks scope sql" {
		t.Errorf("403 body = %s", w.Body)
	}
	if s.e.calls != calls {
		t.Error("the engine ran for a 403")
	}

	for _, sql := range []string{"ATTACH ':memory:' AS m", "DETACH ecr", "INSERT INTO ecr.entity SELECT * FROM ecr.entity", "SET threads=4", "COPY ecr.deed TO '/tmp/x.csv'", "PRAGMA version"} {
		w := s.do("POST", "/v1/sql", s.sql, sqlBody(sql))
		if v := check(t, w, 400); v["error"] != "refused: not exactly one query" {
			t.Errorf("%s: body = %s", sql, w.Body)
		}
		if w.Header().Get("Lake-Tokens") != "" {
			t.Errorf("%s: Lake-Tokens on a refusal", sql)
		}
	}

	w = s.do("POST", "/v1/sql", s.sql, sqlBody("SELECT * FROM read_csv('/etc/passwd')"))
	if v := check(t, w, 400); !strings.Contains(fmt.Sprint(v["error"]), "Permission Error") {
		t.Errorf("engine refusal body = %s", w.Body)
	}

	w = s.do("POST", "/v1/sql", s.sql, sqlBody("SELECT * FROM range(20000)"))
	if v := check(t, w, 413); v["error"] != "result over the row cap" {
		t.Errorf("413 body = %s", w.Body)
	}
}

func TestSQLBody(t *testing.T) {
	s := newStand(t)
	calls := s.e.calls
	for name, body := range map[string]string{
		"not JSON":      "SELECT 1",
		"empty":         "",
		"array":         `["SELECT 1"]`,
		"null":          "null",
		"no sql":        `{}`,
		"blank sql":     `{"sql":"  "}`,
		"sql not text":  `{"sql":1}`,
		"unknown field": `{"sql":"SELECT 1","snapshot":3}`,
		"two objects":   `{"sql":"SELECT 1"}{"sql":"SELECT 2"}`,
		"trailing":      `{"sql":"SELECT 1"} x`,
	} {
		w := s.do("POST", "/v1/sql", s.sql, body)
		if v := check(t, w, 400); !strings.HasPrefix(fmt.Sprint(v["error"]), "body") {
			t.Errorf("%s: body = %s", name, w.Body)
		}
	}
	if s.e.calls != calls {
		t.Errorf("the engine ran for a bad body")
	}

	// Exactly MaxBody bytes is read; one more is 413 before the engine.
	pad := func(n int) string { return `{"sql":"SELECT 1"` + strings.Repeat(" ", n) + "}" }
	exact := pad(MaxBody - len(pad(0)))
	if len(exact) != MaxBody {
		t.Fatalf("exact body is %d bytes", len(exact))
	}
	w := s.do("POST", "/v1/sql", s.sql, exact)
	check(t, w, 200)
	if s.e.lastSQL != "SELECT 1" {
		t.Errorf("engine got %q", s.e.lastSQL)
	}
	calls = s.e.calls
	w = s.do("POST", "/v1/sql", s.sql, exact+" ")
	if v := check(t, w, 413); v["error"] != fmt.Sprintf("body over %d bytes", MaxBody) {
		t.Errorf("413 body = %s", w.Body)
	}
	if s.e.calls != calls {
		t.Error("the engine ran for a body over the limit")
	}
}

// TestRoutes: an unknown route or method answers the mux's 404 or 405, still with no-store and no CORS;
// GET routes answer HEAD.
func TestRoutes(t *testing.T) {
	s := newStand(t)
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/", 404},
		{"GET", "/v1/views/", 404},
		{"GET", "/v1/sql", 405},
		{"POST", "/healthz", 405},
		{"OPTIONS", "/v1/sql", 405},
		{"DELETE", "/v1/views/ecr_store", 405},
		{"HEAD", "/healthz", 200},
	} {
		w := s.do(c.method, c.path, s.both, "")
		if w.Code != c.status {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, w.Code, c.status)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: Cache-Control = %q", c.method, c.path, w.Header().Get("Cache-Control"))
		}
		for k := range w.Header() {
			if strings.HasPrefix(k, "Access-Control-") {
				t.Errorf("%s %s: CORS header %s", c.method, c.path, k)
			}
		}
	}
}

// TestUnencodableResult: a value JSON cannot hold answers 500, not a half-written 200.
func TestUnencodableResult(t *testing.T) {
	s := newStand(t)
	s.e.query = func(string) (Result, error) {
		return Result{Columns: []string{"x"}, Rows: [][]any{{math.NaN()}}, Token: storeToken}, nil
	}
	w := s.do("POST", "/v1/sql", s.sql, sqlBody("SELECT 'nan'::DOUBLE"))
	if v := check(t, w, 500); v["error"] != "result not encodable as JSON" {
		t.Errorf("body = %s", w.Body)
	}
	if w.Header().Get("Lake-Tokens") != "" {
		t.Error("Lake-Tokens on a 500")
	}
}

// TestNilAccess: a handler without a table admits no token but still answers health.
func TestNilAccess(t *testing.T) {
	s := newStand(t)
	s.h = NewHandler(s.e, nil)
	check(t, s.do("GET", "/healthz", "", ""), 200)
	check(t, s.do("GET", "/v1/views/ecr_store", s.views, ""), 401)
}
