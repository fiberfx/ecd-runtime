package litestream

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// fakeDB is the one database path that the fake sidecar replicates.
const fakeDB = "/data/app.db"

// fake is a sidecar's control socket for the tests: an http.Server on a unix socket that answers GET /info, GET /list
// and POST /sync as Litestream v0.5.18 does, checks the body of each sync and answers as its injections say. The
// counter written is the database's last transaction and uploaded the replica's; a sync copies written to uploaded.
type fake struct {
	sock string

	mu        sync.Mutex
	version   string
	written   uint64
	uploaded  uint64
	syncs     int
	last      syncRequest
	bad       string
	listArray bool

	// The injections of POST /sync.
	delay time.Duration // answer after delay, unless the request is cancelled first
	hang  bool          // answer nothing until the request is cancelled
	drop  bool          // close the connection after the body is read
	lag   bool          // answer a replicated_txid one below the txid
	code  int           // answer this status with an error body
	local bool          // answer synced_local, with a replicated_txid equal to the txid
}

// newFake starts a fake on a socket in a new directory under os.TempDir, short because darwin caps a socket path near
// 104 bytes, and stops it when the test ends.
func newFake(t *testing.T) *fake {
	t.Helper()
	dir, err := os.MkdirTemp("", "ls")
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{sock: filepath.Join(dir, "s"), version: "0.5.18"}
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", f.info)
	mux.HandleFunc("GET /list", f.list)
	mux.HandleFunc("POST /sync", f.sync)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	t.Cleanup(func() {
		srv.Close()
		os.RemoveAll(dir)
	})
	return f
}

// set changes the fake under its lock.
func (f *fake) set(fn func(f *fake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// write commits one transaction to the database and returns its TXID.
func (f *fake) write() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.written++
	return f.written
}

// state returns the replica's TXID, the number of syncs received, the last sync body and the last body check that
// failed, empty when none did.
func (f *fake) state() (uploaded uint64, syncs int, last syncRequest, bad string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploaded, f.syncs, f.last, f.bad
}

func (f *fake) info(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	v := f.version
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        v,
		"pid":            4242,
		"uptime_seconds": 12,
		"started_at":     "2026-11-29T06:00:00Z",
		"database_count": 1,
	})
}

func (f *fake) list(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	array := f.listArray
	f.mu.Unlock()
	dbs := []map[string]any{{"path": fakeDB, "status": "open", "last_sync_at": "2026-11-29T06:01:00Z"}}
	if array {
		writeJSON(w, http.StatusOK, dbs)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"databases": dbs})
}

func (f *fake) sync(w http.ResponseWriter, r *http.Request) {
	var b syncRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&b)
	reason := ""
	switch {
	case err != nil:
		reason = "body: " + err.Error()
	case b.Path == "" || !filepath.IsAbs(b.Path):
		reason = "path " + strconv.Quote(b.Path) + " is not absolute"
	case !b.Wait:
		reason = "wait is false"
	case b.Timeout < 1:
		reason = "timeout " + strconv.Itoa(b.Timeout) + " is below 1"
	}
	f.mu.Lock()
	f.syncs++
	f.last = b
	if reason != "" {
		f.bad = reason
	}
	code, delay, hang, drop := f.code, f.delay, f.hang, f.drop
	f.mu.Unlock()
	switch {
	case reason != "":
		writeError(w, http.StatusBadRequest, reason, "")
		return
	case b.Path != fakeDB:
		writeError(w, http.StatusNotFound, "database not found", "")
		return
	case code == http.StatusNotFound:
		writeError(w, code, "database not found", "")
		return
	case code == http.StatusConflict:
		writeError(w, code, "database not open", "")
		return
	case code != 0:
		writeError(w, code, "sync failed", "upload: injected")
		return
	}
	if drop {
		time.Sleep(50 * time.Millisecond)
		hj, ok := w.(http.Hijacker)
		if !ok {
			writeError(w, http.StatusInternalServerError, "no hijacker", "")
			return
		}
		conn, _, err := hj.Hijack()
		if err == nil {
			conn.Close()
		}
		return
	}
	if hang {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return
	}
	if delay > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(delay):
		}
	}
	f.mu.Lock()
	a := map[string]any{"path": b.Path, "txid": f.written}
	switch {
	case f.local:
		a["status"] = "synced_local"
		a["replicated_txid"] = f.written // the worst case: only the status tells that nothing was uploaded
	case f.uploaded == f.written:
		a["status"] = "no_change"
		a["replicated_txid"] = f.uploaded
	default:
		f.uploaded = f.written
		a["status"] = "synced"
		a["replicated_txid"] = f.uploaded
	}
	if f.lag && f.written > 0 {
		a["replicated_txid"] = f.written - 1
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, a)
}

// writeError answers an error as the sidecar does: {"error": msg, "details": details}, details only when not empty.
func writeError(w http.ResponseWriter, status int, msg, details string) {
	body := map[string]any{"error": msg}
	if details != "" {
		body["details"] = details
	}
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
