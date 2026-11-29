package lake

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// servedAPI is the set of routes NewHandler registers under /api, read from the list it registers them from.
func servedAPI() []string {
	var out []string
	for _, rt := range apiRoutes {
		out = append(out, rt.method+" "+rt.path)
	}
	return out
}

// apiDrift names every route served but not in the document, and every operation in the document but not served.
func apiDrift(doc []byte, served []string) ([]string, error) {
	_, ops, err := parseOpenAPI(doc)
	if err != nil {
		return nil, err
	}
	documented, isServed := map[string]bool{}, map[string]bool{}
	for _, o := range ops {
		documented[o.method+" "+o.path] = true
	}
	var drift []string
	for _, r := range served {
		isServed[r] = true
		if !documented[r] {
			drift = append(drift, "served, not in openapi.json: "+r)
		}
	}
	for _, o := range ops {
		if k := o.method + " " + o.path; !isServed[k] {
			drift = append(drift, "in openapi.json, not served: "+k)
		}
	}
	sort.Strings(drift)
	return drift, nil
}

// mutateDoc answers a copy of the embedded document after f changes its paths.
func mutateDoc(t *testing.T, f func(paths map[string]any)) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(openapiJSON, &doc); err != nil {
		t.Fatal(err)
	}
	f(doc["paths"].(map[string]any))
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestOpenAPIDocument: the embedded document is JSON of OpenAPI 3.1.x, its body limit is MaxBody, and the pages
// render from it.
func TestOpenAPIDocument(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(openapiJSON, &doc); err != nil {
		t.Fatalf("openapi.json is not JSON: %v", err)
	}
	if v, _ := doc["openapi"].(string); !strings.HasPrefix(v, "3.1.") {
		t.Errorf("openapi = %q, want 3.1.x", v)
	}
	_, ops, err := parseOpenAPI(openapiJSON)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.method == "POST" && o.path == "/api/v1/sql" {
			if rb := o.op.RequestBody; rb == nil || rb.MaxBytes != MaxBody {
				t.Errorf("POST /api/v1/sql: x-max-body-bytes is not MaxBody %d", MaxBody)
			}
		}
	}
	if _, err := renderDocs(openapiJSON); err != nil {
		t.Errorf("the pages do not render: %v", err)
	}
}

// TestAPIDrift: every route served under /api is in openapi.json, and every operation there is served; all of them
// are under /api/v1, the lake's part of the jonnify application's /api.
func TestAPIDrift(t *testing.T) {
	drift, err := apiDrift(openapiJSON, servedAPI())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range drift {
		t.Error(d)
	}
	for _, rt := range apiRoutes {
		if !strings.HasPrefix(rt.path, "/api/v1/") {
			t.Errorf("%s %s is in apiRoutes but not under /api/v1/", rt.method, rt.path)
		}
	}

	// The list is what the handler serves: each route answers its own handler, not the router's 404 or 405.
	s := newStand(t)
	for _, rt := range apiRoutes {
		path := strings.Replace(rt.path, "{name}", "ecr_store", 1)
		body := ""
		if rt.method == "POST" {
			body = sqlBody("SELECT 1")
		}
		w := s.do(rt.method, path, s.both, body)
		if w.Code != 200 || strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("%s %s = %d %s, want its handler's 200", rt.method, path, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// TestAPIDriftViolating: a copy of the document without a served path, or with a path nobody serves, and a route
// list without a documented route, each fail the drift check by name.
func TestAPIDriftViolating(t *testing.T) {
	for _, c := range []struct {
		name   string
		doc    []byte
		served []string
		want   string
	}{
		{"sql path dropped from the document",
			mutateDoc(t, func(p map[string]any) { delete(p, "/api/v1/sql") }), servedAPI(),
			"served, not in openapi.json: POST /api/v1/sql"},
		{"a path nobody serves",
			mutateDoc(t, func(p map[string]any) { p["/api/v1/nope"] = map[string]any{"get": map[string]any{}} }), servedAPI(),
			"in openapi.json, not served: GET /api/v1/nope"},
		{"health route dropped from the list",
			openapiJSON, servedAPI()[1:],
			"in openapi.json, not served: GET /api/v1/health"},
	} {
		t.Run(c.name, func(t *testing.T) {
			drift, err := apiDrift(c.doc, c.served)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(drift, []string{c.want}) {
				t.Errorf("drift = %q, want exactly %q", drift, c.want)
			}
		})
	}
}

// TestAPIPages: the documents answer 200 without a token, with no-store, list every operation and carry no script.
func TestAPIPages(t *testing.T) {
	s := newStand(t)
	_, ops, err := parseOpenAPI(openapiJSON)
	if err != nil {
		t.Fatal(err)
	}
	w := s.do("GET", "/api/v1/openapi.json", "", "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != string(openapiJSON) {
		t.Errorf("GET /api/v1/openapi.json = %d %q, body equal %v", w.Code, w.Header().Get("Content-Type"), w.Body.String() == string(openapiJSON))
	}
	pages := map[string]string{}
	for _, c := range []struct{ path, contentType string }{
		{"/api/v1/docs", "text/html; charset=utf-8"},
		{"/api/v1/docs.md", "text/markdown; charset=utf-8"},
	} {
		w := s.do("GET", c.path, "", "")
		body := w.Body.String()
		pages[c.path] = body
		if w.Code != 200 || w.Header().Get("Content-Type") != c.contentType {
			t.Errorf("GET %s = %d %q", c.path, w.Code, w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") != docCSP {
			t.Errorf("GET %s: Cache-Control %q, CSP %q", c.path, w.Header().Get("Cache-Control"), w.Header().Get("Content-Security-Policy"))
		}
		if strings.Contains(strings.ToLower(body), "<script") {
			t.Errorf("GET %s holds <script", c.path)
		}
		for _, o := range ops {
			want := "### " + o.method + " " + o.path + "\n"
			if c.path != "/api/v1/docs.md" {
				want = `<h3 id="` + anchor(o.method+" "+o.path) + `-title"><span class="method">` + o.method + `</span> <code>` + o.path + `</code></h3>`
			}
			if !strings.Contains(body, want) {
				t.Errorf("GET %s lacks the operation %s %s", c.path, o.method, o.path)
			}
		}
		for _, want := range []string{"/api/v1/openapi.json", "bearer token with scope views", "bearer token with scope sql", "mx module"} {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s lacks %q", c.path, want)
			}
		}
	}
	if !strings.Contains(pages["/api/v1/docs"], `href="/api/v1/docs.md"`) || !strings.Contains(pages["/api/v1/docs"], `href="/api/v1/openapi.json"`) {
		t.Error("GET /api/v1/docs does not link /api/v1/docs.md and /api/v1/openapi.json")
	}
}

// TestAPINotServed: the jonnify application owns /api outside /api/v1, so the lake answers the router's 404 there,
// with any token.
func TestAPINotServed(t *testing.T) {
	s := newStand(t)
	for _, path := range []string{"/api/openapi.json", "/api/docs", "/api/docs.md", "/api", "/api/", "/api/swagger",
		"/api.md", "/api/eid/x", "/api/v2/health"} {
		for _, tok := range []string{"", s.both} {
			w := s.do("GET", path, tok, "")
			if w.Code != 404 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
				t.Errorf("GET %s = %d %q, want the router's 404", path, w.Code, w.Header().Get("Content-Type"))
			}
		}
	}
}

// TestAPIParity: each door route answers under /api exactly as without the prefix, for every token.
func TestAPIParity(t *testing.T) {
	s := newStand(t)
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/v1/health", ""},
		{"GET", "/v1/views/ecr_store", ""},
		{"GET", "/v1/views/nope", ""},
		{"POST", "/v1/sql", sqlBody("SELECT count(*) AS n FROM ecr.deed")},
		{"POST", "/v1/sql", sqlBody("DETACH ecr")},
		{"POST", "/v1/sql", `{"sql":1}`},
	} {
		for who, tok := range map[string]string{"none": "", "views": s.views, "sql": s.sql, "both": s.both, "expired": s.expired} {
			plain := s.do(c.method, c.path, tok, c.body)
			api := s.do(c.method, "/api"+c.path, tok, c.body)
			if api.Code != plain.Code || api.Body.String() != plain.Body.String() || !reflect.DeepEqual(api.Header(), plain.Header()) {
				t.Errorf("%s /api%s, token %s = %d %s %v; %s = %d %s %v", c.method, c.path, who,
					api.Code, api.Body, api.Header(), c.path, plain.Code, plain.Body, plain.Header())
			}
		}
	}
	// POST /api/v1/sql by name: 401 without a token, 403 with the views scope, 200 with the sql scope.
	q := sqlBody("SELECT count(*) AS n FROM ecr.deed")
	check(t, s.do("POST", "/api/v1/sql", "", q), 401)
	check(t, s.do("POST", "/api/v1/sql", s.views, q), 403)
	check(t, s.do("POST", "/api/v1/sql", s.sql, q), 200)
}

// TestAPIStatuses: the statuses the door answers on each /api/v1 operation, over every cause http.go has, are exactly
// the statuses openapi.json documents for it.
func TestAPIStatuses(t *testing.T) {
	big := `{"sql":"SELECT 1"` + strings.Repeat(" ", MaxBody) + "}"
	causes := []struct {
		op, path, who, body string
		setup               func(*stand)
	}{
		{"GET /api/v1/health", "/api/v1/health", "", "", nil},
		{"GET /api/v1/health", "/api/v1/health", "", "", func(s *stand) { s.e.pingErr = errors.New("closed") }},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "views", "", nil},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "", "", nil},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "sql", "", nil},
		{"GET /api/v1/views/{name}", "/api/v1/views/nope", "views", "", nil},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "views", "", func(s *stand) { s.e.viewErr = ErrTooLarge }},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "views", "", func(s *stand) { s.e.viewErr = errors.New("Catalog Error") }},
		{"GET /api/v1/views/{name}", "/api/v1/views/ecr_store", "views", "", func(s *stand) {
			s.e.views["ecr_store"] = Result{Columns: []string{"x"}, Rows: [][]any{{math.NaN()}}}
		}},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", sqlBody("SELECT 1"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", sqlBody("DETACH ecr"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", sqlBody("SELECT * FROM read_csv('/etc/passwd')"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", `{"sql":"SELECT 1","x":1}`, nil},
		{"POST /api/v1/sql", "/api/v1/sql", "", sqlBody("SELECT 1"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "views", sqlBody("SELECT 1"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", sqlBody("SELECT * FROM range(20000)"), nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", big, nil},
		{"POST /api/v1/sql", "/api/v1/sql", "sql", sqlBody("SELECT 'nan'::DOUBLE"), func(s *stand) {
			s.e.query = func(string) (Result, error) { return Result{Columns: []string{"x"}, Rows: [][]any{{math.NaN()}}}, nil }
		}},
		{"GET /api/v1/openapi.json", "/api/v1/openapi.json", "", "", nil},
		{"GET /api/v1/docs", "/api/v1/docs", "", "", nil},
		{"GET /api/v1/docs.md", "/api/v1/docs.md", "", "", nil},
	}
	answered := map[string]map[string]bool{}
	for _, c := range causes {
		s := newStand(t)
		if c.setup != nil {
			c.setup(s)
		}
		tok := map[string]string{"": "", "views": s.views, "sql": s.sql}[c.who]
		method, _, _ := strings.Cut(c.op, " ")
		w := s.do(method, c.path, tok, c.body)
		if w.Header().Get("Content-Type") == "application/json" {
			check(t, w, w.Code)
		}
		if answered[c.op] == nil {
			answered[c.op] = map[string]bool{}
		}
		answered[c.op][strconv.Itoa(w.Code)] = true
	}
	_, ops, err := parseOpenAPI(openapiJSON)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		op := o.method + " " + o.path
		documented := map[string]bool{}
		for status := range o.op.Responses {
			documented[status] = true
		}
		if !reflect.DeepEqual(documented, answered[op]) {
			t.Errorf("%s: documented %v, answered %v", op, sortedKeys(documented), sortedKeys(answered[op]))
		}
		delete(answered, op)
	}
	for op := range answered {
		t.Errorf("%s answers but is not in openapi.json", op)
	}
}
