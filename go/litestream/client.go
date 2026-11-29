package litestream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// ErrUnavailable is the error of a control socket that cannot be reached: a path that does not exist or is not a
// socket, or a sidecar that does not answer GET /info.
var ErrUnavailable = errors.New("litestream: control socket unavailable")

// ErrNotFound is the error of a database that the sidecar does not replicate (HTTP 404).
var ErrNotFound = errors.New("litestream: database not found")

// ErrNotOpen is the error of a database that the sidecar replicates but has not opened (HTTP 409).
var ErrNotOpen = errors.New("litestream: database not open")

// ErrUnconfirmed is the error of a SyncWait whose answer does not prove that the replica holds every transaction the
// sidecar had seen: a status other than "synced" or "no_change", a replicated TXID below the TXID, an HTTP status of
// 500 or another not mapped to a sentinel, an answer that does not decode, the caller's context ending and a dropped
// connection. The error wraps its cause.
var ErrUnconfirmed = errors.New("litestream: sync not confirmed")

// ErrVersion is the error of CheckVersion when the sidecar's version is not the pinned one.
var ErrVersion = errors.New("litestream: sidecar version is not the pinned version")

// ErrClosed is the error of every call on a Client after Close.
var ErrClosed = errors.New("litestream: client closed")

// serverWait is the seconds a sync waits on the server when the caller's context has no deadline: the server's own
// default, which it applies to a timeout of 0.
const serverWait = 30

// maxBody is the most bytes of an answer the client reads.
const maxBody = 1 << 20

// ServerError is an answer of the sidecar with an HTTP status other than 200. Its Unwrap returns ErrNotFound for 404,
// ErrNotOpen for 409 and nil for any other status.
type ServerError struct {
	// Status is the HTTP status code of the answer.
	Status int

	// Msg is the answer's "error" text, followed by its "details" when it holds any, or the raw body when the answer
	// is not the JSON of an error.
	Msg string
}

// Error returns the status and the message of the answer.
func (e *ServerError) Error() string {
	return fmt.Sprintf("litestream: server answered %d: %s", e.Status, e.Msg)
}

// Unwrap returns the sentinel of the status, so that errors.Is matches ErrNotFound for 404 and ErrNotOpen for 409.
func (e *ServerError) Unwrap() error {
	switch e.Status {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusConflict:
		return ErrNotOpen
	}
	return nil
}

// wrapped is the error of a sentinel with its cause; errors.Is and errors.As match either.
type wrapped struct {
	sentinel error
	cause    error
}

// Error returns the sentinel's text and the cause's, without a second prefix.
func (w *wrapped) Error() string {
	return w.sentinel.Error() + ": " + strings.TrimPrefix(w.cause.Error(), "litestream: ")
}

// Unwrap returns the sentinel and the cause.
func (w *wrapped) Unwrap() []error { return []error{w.sentinel, w.cause} }

// Info is the answer of GET /info.
type Info struct {
	// Version is the sidecar's version, as the sidecar reports it.
	Version string

	// PID is the process id of the sidecar.
	PID int

	// StartedAt is when the sidecar started; the zero time when the answer holds no time in RFC 3339 form.
	StartedAt time.Time
}

// DB is one database of the answer of GET /list.
type DB struct {
	// Path is the database path as the sidecar was configured with it.
	Path string

	// Status is the sidecar's status of the database, as it reports it.
	Status string

	// LastSyncAt is the time of the database's last sync; the zero time when the answer holds no time in RFC 3339
	// form.
	LastSyncAt time.Time
}

// Pos is the position that a SyncWait read from the sidecar's answer.
type Pos struct {
	// TXID is the last transaction of the database that the sidecar has seen. It is Litestream's id, opaque, and
	// compared only with ReplicatedTXID of the same answer.
	TXID uint64

	// ReplicatedTXID is the last transaction that the sidecar has uploaded to the replica (wire name
	// replicated_txid).
	ReplicatedTXID uint64
}

// Client is a client of one sidecar's control socket. Its methods may be called from several goroutines.
type Client struct {
	hc     *http.Client
	tr     *http.Transport
	closed atomic.Bool
}

// Dial returns a client of the control socket at socketPath after it has asked the sidecar for its Info once. A path
// that does not exist or is not a socket answers ErrUnavailable before any connection is made; a sidecar that does not
// answer answers ErrUnavailable, and one that answers GET /info with a status other than 200 a *ServerError.
func Dial(ctx context.Context, socketPath string) (*Client, error) {
	fi, err := os.Stat(socketPath)
	if err != nil {
		return nil, &wrapped{ErrUnavailable, err}
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return nil, &wrapped{ErrUnavailable, fmt.Errorf("%s is not a socket", socketPath)}
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
	}
	c := &Client{hc: &http.Client{Transport: tr}, tr: tr}
	if _, err := c.Info(ctx); err != nil {
		tr.CloseIdleConnections()
		return nil, err
	}
	return c, nil
}

// CheckVersion returns nil when info.Version equals pin, and ErrVersion otherwise, an empty pin included. The pin is
// the host's; the package holds none.
func CheckVersion(info Info, pin string) error {
	if pin == "" || info.Version != pin {
		return &wrapped{ErrVersion, fmt.Errorf("sidecar %q, pin %q", info.Version, pin)}
	}
	return nil
}

// Close ends the client and closes its idle connections. A call that runs when Close is called ends as it would
// have; every later call, a second Close included, answers ErrClosed.
func (c *Client) Close() error {
	if c.closed.Swap(true) {
		return ErrClosed
	}
	c.tr.CloseIdleConnections()
	return nil
}

// Info returns the answer of GET /info. An unreachable sidecar answers ErrUnavailable, wrapping the cause.
func (c *Client) Info(ctx context.Context) (Info, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/info", nil)
	if err != nil {
		return Info{}, unavailable(err)
	}
	if status != http.StatusOK {
		return Info{}, serverError(status, data)
	}
	var w infoWire
	if err := json.Unmarshal(data, &w); err != nil {
		return Info{}, fmt.Errorf("litestream: info answer: %w", err)
	}
	return Info{Version: w.Version, PID: w.PID, StartedAt: parseTime(w.StartedAt)}, nil
}

// List returns the databases of the answer of GET /list, a JSON array of them or an object that holds the array as
// "databases". An unreachable sidecar answers ErrUnavailable, wrapping the cause.
func (c *Client) List(ctx context.Context) ([]DB, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/list", nil)
	if err != nil {
		return nil, unavailable(err)
	}
	if status != http.StatusOK {
		return nil, serverError(status, data)
	}
	var rows []dbWire
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		err = json.Unmarshal(data, &rows)
	} else {
		var w struct {
			Databases []dbWire `json:"databases"`
		}
		err = json.Unmarshal(data, &w)
		rows = w.Databases
	}
	if err != nil {
		return nil, fmt.Errorf("litestream: list answer: %w", err)
	}
	dbs := make([]DB, 0, len(rows))
	for _, r := range rows {
		dbs = append(dbs, DB{Path: r.Path, Status: r.Status, LastSyncAt: parseTime(r.LastSyncAt)})
	}
	return dbs, nil
}

// SyncWait asks the sidecar to sync the database at dbPath, exactly as the sidecar was configured with it, and to
// wait for the upload. It sends wait true and a timeout of the seconds left of ctx's deadline, rounded up and at least
// 1 (30, the server's default, without a deadline), so that the server stops waiting no later than the client.
//
// It returns nil only on HTTP 200 with the status "synced" or "no_change" and a replicated TXID at least the TXID.
// HTTP 404 answers a *ServerError that matches ErrNotFound, 409 one that matches ErrNotOpen, and 400 a *ServerError.
// Every other outcome answers ErrUnconfirmed, wrapping the cause, with the Pos of the answer when one was read.
func (c *Client) SyncWait(ctx context.Context, dbPath string) (Pos, error) {
	body, err := json.Marshal(syncRequest{Path: dbPath, Wait: true, Timeout: waitSeconds(ctx, time.Now())})
	if err != nil {
		return Pos{}, fmt.Errorf("litestream: sync request: %w", err)
	}
	status, data, err := c.do(ctx, http.MethodPost, "/sync", body)
	if errors.Is(err, ErrClosed) {
		return Pos{}, err
	}
	if err != nil {
		return Pos{}, &wrapped{ErrUnconfirmed, err}
	}
	switch status {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict:
		return Pos{}, serverError(status, data)
	default:
		return Pos{}, &wrapped{ErrUnconfirmed, serverError(status, data)}
	}
	var w syncAnswer
	if err := json.Unmarshal(data, &w); err != nil {
		return Pos{}, &wrapped{ErrUnconfirmed, fmt.Errorf("sync answer: %w", err)}
	}
	pos := Pos{TXID: uint64(w.TXID), ReplicatedTXID: uint64(w.ReplicatedTXID)}
	switch {
	case w.Status != "synced" && w.Status != "no_change":
		return pos, &wrapped{ErrUnconfirmed, fmt.Errorf("status %q", w.Status)}
	case pos.ReplicatedTXID < pos.TXID:
		return pos, &wrapped{ErrUnconfirmed, fmt.Errorf("replicated txid %d below txid %d", pos.ReplicatedTXID, pos.TXID)}
	}
	return pos, nil
}

// waitSeconds is the timeout that SyncWait sends at now: the seconds left of ctx's deadline, rounded up and at least
// 1, or serverWait when ctx has no deadline.
func waitSeconds(ctx context.Context, now time.Time) int {
	deadline, ok := ctx.Deadline()
	if !ok {
		return serverWait
	}
	secs := int(math.Ceil(deadline.Sub(now).Seconds()))
	if secs < 1 {
		secs = 1
	}
	return secs
}

// do sends one request over the socket and returns the answer's status and body, or ErrClosed after Close.
func (c *Client) do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	if c.closed.Load() {
		return 0, nil, ErrClosed
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://litestream"+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, data, nil
}

// unavailable is the error of Info and List for an error of do: ErrClosed as it is, any other wrapped in
// ErrUnavailable.
func unavailable(err error) error {
	if errors.Is(err, ErrClosed) {
		return err
	}
	return &wrapped{ErrUnavailable, err}
}

// serverError reads the answer of a status other than 200: {"error": text, "details": optional}.
func serverError(status int, data []byte) *ServerError {
	var w struct {
		Error   string          `json:"error"`
		Details json.RawMessage `json:"details"`
	}
	msg := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &w) == nil && w.Error != "" {
		msg = w.Error
		var d string
		if json.Unmarshal(w.Details, &d) == nil {
			if d != "" {
				msg += ": " + d
			}
		} else if len(w.Details) > 0 && string(w.Details) != "null" {
			msg += ": " + string(w.Details)
		}
	}
	return &ServerError{Status: status, Msg: msg}
}

// parseTime reads a time in RFC 3339 form, and answers the zero time for any other text.
func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// txid is a TXID on the wire: a JSON number, or a string of hexadecimal digits, the form in which Litestream prints a
// TXID. A null is 0.
type txid uint64

// UnmarshalJSON reads a JSON number or a string of hexadecimal digits.
func (t *txid) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		v, err := strconv.ParseUint(s, 16, 64)
		if err != nil {
			return fmt.Errorf("litestream: txid %q: %w", s, err)
		}
		*t = txid(v)
		return nil
	}
	var v uint64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*t = txid(v)
	return nil
}

// infoWire is the wire form of the answer of GET /info.
type infoWire struct {
	Version   string `json:"version"`
	PID       int    `json:"pid"`
	StartedAt string `json:"started_at"`
}

// dbWire is the wire form of one database of the answer of GET /list.
type dbWire struct {
	Path       string `json:"path"`
	Status     string `json:"status"`
	LastSyncAt string `json:"last_sync_at"`
}

// syncRequest is the body of POST /sync.
type syncRequest struct {
	Path    string `json:"path"`
	Wait    bool   `json:"wait"`
	Timeout int    `json:"timeout"`
}

// syncAnswer is the wire form of the answer 200 of POST /sync.
type syncAnswer struct {
	Status         string `json:"status"`
	TXID           txid   `json:"txid"`
	ReplicatedTXID txid   `json:"replicated_txid"`
}
