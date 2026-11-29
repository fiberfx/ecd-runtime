package lake

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// MaxBody is the largest POST /v1/sql body the door reads, in bytes.
const MaxBody = 64 << 10

// NewHandler is the door: GET /healthz and GET /v1/health answer without a token; GET /v1/views/{name}
// needs a token with scope views and POST /v1/sql (body {"sql":...}, at most MaxBody bytes) one with
// scope sql. Answers are JSON with Cache-Control: no-store; a result carries Lake-Tokens from its Token.
// The same routes answer under /api/v1, beside the documents of apiRoutes, which need no token. The lake serves
// nothing else under /api: the jonnify application owns /api/openapi.json, /api/docs and the rest.
// A nil a admits no token.
func NewHandler(e Engine, a *Access) http.Handler {
	if a == nil {
		a = &Access{now: time.Now}
	}
	d := &door{e: e, a: a}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", d.health)
	mux.HandleFunc("GET /v1/health", d.health)
	mux.HandleFunc("GET /v1/views/{name}", d.view)
	mux.HandleFunc("POST /v1/sql", d.sql)
	for _, rt := range apiRoutes {
		mux.HandleFunc(rt.method+" "+rt.path, func(w http.ResponseWriter, r *http.Request) { rt.serve(d, w, r) })
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// apiRoutes are every route the lake serves under /api, all of them under /api/v1: NewHandler registers exactly
// these, and openapi.json describes exactly these (api_test.go reads this list against it).
var apiRoutes = []struct {
	method, path string
	serve        func(*door, http.ResponseWriter, *http.Request)
}{
	{"GET", "/api/v1/health", (*door).health},
	{"GET", "/api/v1/views/{name}", (*door).view},
	{"POST", "/api/v1/sql", (*door).sql},
	{"GET", "/api/v1/openapi.json", (*door).openapi},
	{"GET", "/api/v1/docs", (*door).docs},
	{"GET", "/api/v1/docs.md", (*door).markdown},
}

type door struct {
	e Engine
	a *Access
}

// openapi, docs and markdown answer the documents: openapi.json as embedded, and the pages rendered from it.
func (d *door) openapi(w http.ResponseWriter, r *http.Request) {
	writeDoc(w, "application/json", openapiJSON)
}

func (d *door) docs(w http.ResponseWriter, r *http.Request) {
	writeDoc(w, "text/html; charset=utf-8", apiDocs.html)
}

func (d *door) markdown(w http.ResponseWriter, r *http.Request) {
	writeDoc(w, "text/markdown; charset=utf-8", apiDocs.md)
}

// docCSP lets a document load nothing but its own inline style, so the pages run no script even if one slipped in.
const docCSP = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func writeDoc(w http.ResponseWriter, contentType string, b []byte) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", docCSP)
	w.WriteHeader(http.StatusOK)
	w.Write(b)
}

type healthBody struct {
	OK     bool   `json:"ok"`
	DuckDB string `json:"duckdb,omitempty"`
	Door   string `json:"door,omitempty"`
}

func (d *door) health(w http.ResponseWriter, r *http.Request) {
	version, err := d.e.Ping(r.Context())
	if err != nil {
		log.Printf("lake: health: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, healthBody{Door: "duckdb"})
		return
	}
	writeJSON(w, http.StatusOK, healthBody{OK: true, DuckDB: version})
}

func (d *door) view(w http.ResponseWriter, r *http.Request) {
	if !d.allow(w, r, scopeViews) {
		return
	}
	res, err := d.e.View(r.Context(), r.PathValue("name"))
	if err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	writeResult(w, res)
}

func (d *door) sql(w http.ResponseWriter, r *http.Request) {
	if !d.allow(w, r, scopeSQL) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("body over %d bytes", MaxBody))
			return
		}
		writeError(w, http.StatusBadRequest, "body unreadable")
		return
	}
	var req struct {
		SQL string `json:"sql"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "body: "+err.Error())
		return
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "body: one JSON object only")
		return
	}
	if strings.TrimSpace(req.SQL) == "" {
		writeError(w, http.StatusBadRequest, `body: "sql" missing`)
		return
	}
	res, err := d.e.Query(r.Context(), req.SQL)
	if err != nil {
		// Not one of api.go's errors: the engine refused the statement itself (A5's read_csv, sqlite_scan).
		fail(w, err, http.StatusBadRequest)
		return
	}
	writeResult(w, res)
}

// allow answers 401 (one body for every cause) or 403 and false unless the request's token holds want.
func (d *door) allow(w http.ResponseWriter, r *http.Request, want scope) bool {
	switch d.a.authorize(r, want) {
	case 0:
		return true
	case http.StatusForbidden:
		writeError(w, http.StatusForbidden, "forbidden: the token lacks scope "+want.String())
	default:
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized")
	}
	return false
}

// engineErrors maps api.go's errors to their status; each answers with its own text.
var engineErrors = []struct {
	err  error
	code int
}{
	{ErrRefused, http.StatusBadRequest},
	{ErrUnknownView, http.StatusNotFound},
	{ErrTooLarge, http.StatusRequestEntityTooLarge},
}

// fail answers an engine error: one of api.go's by its status and text; any other by fallback,
// with the engine's message below 500 and a logged, generic one from 500.
func fail(w http.ResponseWriter, err error, fallback int) {
	for _, m := range engineErrors {
		if errors.Is(err, m.err) {
			writeError(w, m.code, m.err.Error())
			return
		}
	}
	if fallback >= http.StatusInternalServerError {
		log.Printf("lake: engine: %v", err)
		writeError(w, fallback, "engine failed")
		return
	}
	writeError(w, fallback, err.Error())
}

func writeResult(w http.ResponseWriter, res Result) {
	if res.Columns == nil {
		res.Columns = []string{}
	}
	if res.Rows == nil {
		res.Rows = [][]any{}
	}
	b, err := json.Marshal(res)
	if err != nil {
		log.Printf("lake: result: %v", err)
		writeError(w, http.StatusInternalServerError, "result not encodable as JSON")
		return
	}
	if res.Token != "" {
		w.Header().Set("Lake-Tokens", res.Token)
	}
	writeBody(w, http.StatusOK, b)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, struct {
		Error string `json:"error"`
	}{msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // the door's own bodies always encode
	}
	writeBody(w, code, b)
}

func writeBody(w http.ResponseWriter, code int, b []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	w.Write(append(b, '\n'))
}
