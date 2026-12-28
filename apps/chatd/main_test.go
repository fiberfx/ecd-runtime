package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"code.jonnify.com/ecd-runtime/ecr"
	"code.jonnify.com/ecd-runtime/ecr/inspect"
)

// serveEnv makes the test binary chatd itself, so that a test runs the code it was built with as fv's leaf.
const serveEnv = "CHATD_SERVE"

func TestMain(m *testing.M) {
	if os.Getenv(serveEnv) != "" {
		main()
	}
	os.Exit(m.Run())
}

// The ids of a caller, as in the traceparent it sends, and a correlation id.
const (
	callerTrace = "4bf92f3577b34da6a3ce929d0e0e4736"
	callerSpan  = "00f067aa0ba902b7"
	caller      = "00-" + callerTrace + "-" + callerSpan + "-01"
	flow        = "3cl_cor_2n2oahe7u2222kn2226o"
)

// server is a chatd that a test started on a new store, and Fibervisor's records of it.
type server struct {
	t     *testing.T
	fv    string // the fv binary, "" without Fibervisor
	env   []string
	store string
	url   string
	lobby string
}

// held starts chatd under `fv run --calls lines`, with the fv that $FV names or that PATH holds. Without one the test
// measures nothing and is skipped.
func held(t *testing.T) *server {
	t.Helper()
	fv := os.Getenv("FV")
	if fv == "" {
		var err error
		if fv, err = exec.LookPath("fv"); err != nil {
			t.Skip("no fv: name one in FV or put it on PATH")
		}
	}
	return begin(t, fv)
}

// begin starts chatd, under fv when it names one, and stops it when the test ends.
func begin(t *testing.T, fv string) *server {
	t.Helper()
	dir := t.TempDir()
	s := &server{t: t, fv: fv, store: filepath.Join(dir, "chat.db")}
	for _, kv := range os.Environ() { // the test's own caller and supervisor are not chatd's
		if name, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(name, "FV_") && !strings.HasPrefix(name, "TRACE") && name != "X_CORRELATION_ID" {
			s.env = append(s.env, kv)
		}
	}
	s.env = append(s.env, "FV_STATE="+filepath.Join(dir, "fv"), serveEnv+"=1")
	args := []string{os.Args[0], "-addr", "127.0.0.1:0", "-store", s.store}
	if fv != "" {
		args = append([]string{fv, "run", "--grace", "5000", "--calls", "lines", "--"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = s.env
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections() // the drain waits for a connection that has sent no request
		cmd.Process.Signal(syscall.SIGTERM)
		kill := time.AfterFunc(10*time.Second, func() { cmd.Process.Kill() })
		defer kill.Stop()
		io.Copy(io.Discard, out)
		if err := cmd.Wait(); err != nil {
			t.Errorf("chatd did not stop cleanly: %v\n%s", err, errs.Bytes())
		}
	})
	lines := bufio.NewScanner(out)
	for s.url == "" && lines.Scan() {
		if id, ok := strings.CutPrefix(lines.Text(), "lobby "); ok {
			s.lobby = id
		} else if strings.HasPrefix(lines.Text(), "127.0.0.1:") {
			s.url = "http://" + lines.Text()
		}
	}
	if s.url == "" || s.lobby == "" {
		t.Fatalf("chatd did not start: address %q, lobby %q", s.url, s.lobby)
	}
	return s
}

// call sends one request with the headers head, as name, value pairs, and returns the answer, whose status must be
// want.
func (s *server) call(method, path, body string, want int, head ...string) (written, error) {
	var out written
	r, err := http.NewRequest(method, s.url+path, strings.NewReader(body))
	if err != nil {
		return out, err
	}
	for i := 0; i < len(head); i += 2 {
		r.Header.Set(head[i], head[i+1])
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return out, err
	}
	if res.StatusCode != want {
		return out, fmt.Errorf("%s %s answered %d %s, want %d", method, path, res.StatusCode, b, want)
	}
	return out, json.Unmarshal(b, &out)
}

// ok is call for a request that must succeed.
func (s *server) ok(method, path, body string, want int, head ...string) written {
	s.t.Helper()
	out, err := s.call(method, path, body, want, head...)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// deeds reads the deeds of the store, beside the owner that holds it.
func (s *server) deeds() (deeds []ecr.Deed) {
	s.t.Helper()
	ctx := context.Background()
	r, err := ecr.OpenReader(ctx, s.store)
	if err != nil {
		s.t.Fatal(err)
	}
	defer r.Close()
	if err := r.View(ctx, func(v *ecr.View) error {
		return v.Log(0, func(_ uint64, _ int64, d ecr.Deed) error {
			d.Ops = slices.Clone(d.Ops)
			deeds = append(deeds, d)
			return nil
		})
	}); err != nil {
		s.t.Fatal(err)
	}
	return deeds
}

// last is the deed committed last.
func (s *server) last() ecr.Deed {
	s.t.Helper()
	deeds := s.deeds()
	return deeds[len(deeds)-1]
}

// line is what Fibervisor holds of one call: the part of chatd's observation that the tests read.
type line struct{ Link, Cor, Method, Pattern string }

// node is what `fv show` answers for a span id.
type node struct {
	Kind, Trace string
	Lines       []struct {
		Call struct {
			line
			Status int
		}
	}
}

// show runs `fv show` on the span id of d. A call's line reaches fv after the client has its answer, so show waits for
// a node that fv does not know yet.
func (s *server) show(d ecr.Deed) (n node) {
	s.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, err := s.ask("show", d.SpanID.String())
		if err == nil {
			if err := json.Unmarshal(out, &n); err != nil {
				s.t.Fatalf("fv show %v: %v\n%s", d.SpanID, err, out)
			}
			return n
		}
		if time.Now().After(end) {
			s.t.Fatalf("fv show %v: %v", d.SpanID, err)
		}
	}
}

// ask runs one reading command of fv on the state of this run.
func (s *server) ask(args ...string) ([]byte, error) {
	cmd := exec.Command(s.fv, args...)
	cmd.Env = s.env
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("%w: %s", err, exit.Stderr)
	}
	return out, err
}

// names fails the test unless the span id of d is the node of the call that l and status describe.
func (s *server) names(d ecr.Deed, l line, status int) node {
	s.t.Helper()
	n := s.show(d)
	if n.Kind != "call" || len(n.Lines) != 1 || n.Lines[0].Call.line != l || n.Lines[0].Call.Status != status {
		s.t.Fatalf("fv show %v answers %+v, want the call %+v with status %d", d.SpanID, n, l, status)
	}
	return n
}

// TestCall holds that the span id of a deed leads to the request that made it (A1).
func TestCall(t *testing.T) {
	s := held(t)
	msg := s.ok("POST", "/rooms/"+s.lobby+"/messages", `{"text":"hello"}`, 201, "traceparent", caller, "X-Correlation-ID", flow)
	d := s.last()
	if d.Ops[0].Entity != msg.ID {
		t.Fatalf("the last deed made %v, want %v", d.Ops[0].Entity, msg.ID)
	}
	s.names(d, line{Link: caller, Cor: flow, Method: "POST", Pattern: "POST /rooms/{room}/messages"}, 201)
}

// TestTrace holds that the trace id of a deed is the caller's, and the run's for a request with no caller (A2).
func TestTrace(t *testing.T) {
	s := held(t)
	s.ok("POST", "/rooms", `{"name":"traced"}`, 201, "traceparent", caller)
	if d := s.last(); d.TraceID.String() != callerTrace {
		t.Errorf("a traced request's deed has the trace %v, want the caller's %s", d.TraceID, callerTrace)
	}
	s.ok("POST", "/rooms", `{"name":"untraced"}`, 201)
	d := s.last()
	if run := s.show(d).Trace; d.TraceID.String() != run {
		t.Errorf("an untraced request's deed has the trace %v, want the run's %s", d.TraceID, run)
	}
}

// TestNothingRecorded holds that a request that records nothing gives its ids to no later deed.
func TestNothingRecorded(t *testing.T) {
	s := held(t)
	msg := s.ok("POST", "/rooms/"+s.lobby+"/messages", `{"text":"hello"}`, 201)
	pin := "/messages/" + msg.ID.String() + "/pin"
	s.ok("PUT", pin, "", 200)
	made := len(s.deeds())
	if again := s.ok("PUT", pin, "", 200, "traceparent", caller); again.Seq != 0 || len(s.deeds()) != made {
		t.Fatalf("the second pin answered seq %d and made %d deeds, want none", again.Seq, len(s.deeds())-made)
	}
	s.ok("POST", "/rooms", `{"name":"next"}`, 201)
	d := s.last()
	n := s.names(d, line{Link: "none", Method: "POST", Pattern: "POST /rooms"}, 201)
	if d.TraceID.String() != n.Trace {
		t.Errorf("the deed after it has the trace %v, want the run's %s", d.TraceID, n.Trace)
	}
}

// TestMalformed holds that a malformed traceparent is no caller: the request is served, and its deed names the call.
func TestMalformed(t *testing.T) {
	s := held(t)
	for _, bad := range []string{"00-xyz", "00-" + callerTrace + "-0000000000000000-01", strings.ToUpper(caller)} {
		s.ok("POST", "/rooms", `{"name":"served"}`, 201, "traceparent", bad)
		d := s.last()
		n := s.names(d, line{Link: "none", Method: "POST", Pattern: "POST /rooms"}, 201)
		if d.TraceID.String() != n.Trace {
			t.Errorf("traceparent %q: the deed has the trace %v, want the run's %s", bad, d.TraceID, n.Trace)
		}
	}
}

// TestAlone holds that without Fibervisor a deed carries the caller's two ids, or none (A4).
func TestAlone(t *testing.T) {
	s := begin(t, "")
	for _, c := range []struct {
		name  string
		head  []string
		trace string
		span  string
	}{
		{"a caller", []string{"traceparent", caller}, callerTrace, callerSpan},
		{"no caller", nil, ecr.TraceID{}.String(), ecr.SpanID{}.String()},
		{"a malformed caller", []string{"traceparent", "00-xyz"}, ecr.TraceID{}.String(), ecr.SpanID{}.String()},
	} {
		s.ok("POST", "/rooms", `{"name":"alone"}`, 201, c.head...)
		if d := s.last(); d.TraceID.String() != c.trace || d.SpanID.String() != c.span {
			t.Errorf("%s: the deed has %v and %v, want %s and %s", c.name, d.TraceID, d.SpanID, c.trace, c.span)
		}
	}
	if d := s.deeds()[0]; !d.TraceID.IsZero() || !d.SpanID.IsZero() {
		t.Errorf("the start-up deed has %v and %v, want none", d.TraceID, d.SpanID)
	}
}

// TestStartUp holds that a deed that no request made names the attempt (A3).
func TestStartUp(t *testing.T) {
	s := held(t)
	d := s.deeds()[0]
	if d.Ops[0].Entity.String() != s.lobby {
		t.Fatalf("the first deed made %v, want the lobby %s", d.Ops[0].Entity, s.lobby)
	}
	if n := s.show(d); n.Kind != "attempt" || d.TraceID.String() != n.Trace {
		t.Errorf("fv show %v answers %+v, want the attempt, in the deed's trace %v", d.SpanID, n, d.TraceID)
	}
}

// TestAtOnce holds that each of 100 writes made at once names its own call: the ids are set on the owner's goroutine.
func TestAtOnce(t *testing.T) {
	s := held(t)
	const n = 100
	callers := make(map[ecr.ID]string, n) // the traceparent of the request that made each room
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			tp := fmt.Sprintf("00-%032x-%016x-01", i+1, i+1)
			room, err := s.call("POST", "/rooms", fmt.Sprintf(`{"name":"room %d"}`, i), 201, "traceparent", tp)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			callers[room.ID] = tp
		})
	}
	wg.Wait()
	deeds := s.deeds()[1:] // the first made the lobby
	if len(deeds) != n || len(callers) != n {
		t.Fatalf("%d requests made %d rooms and %d deeds", n, len(callers), len(deeds))
	}
	links := make(map[string]string, n) // the traceparent that each call carried, by its node
	for _, c := range s.calls(n) {
		links[c.Node] = c.Call.Link
	}
	for _, d := range deeds {
		want := callers[d.Ops[0].Entity]
		if got := links[d.SpanID.String()]; got != want || !strings.Contains(want, d.TraceID.String()) {
			t.Errorf("the deed of %v has the trace %v and names the call of %q, want %q", d.Ops[0].Entity, d.TraceID, got, want)
		}
	}
}

// TestFlow holds that the calls of a correlation id lead to what the flow changed, and to nothing of another flow.
func TestFlow(t *testing.T) {
	s := held(t)
	s.ok("POST", "/rooms", `{"name":"another flow"}`, 201)
	room := s.ok("POST", "/rooms", `{"name":"flow"}`, 201, "X-Correlation-ID", flow)
	s.ok("GET", "/rooms/"+room.ID.String(), "", 200, "X-Correlation-ID", flow)
	msg := s.ok("POST", "/rooms/"+room.ID.String()+"/messages", `{"text":"hello"}`, 201, "X-Correlation-ID", flow)
	var nodes []string
	var read string
	for _, c := range s.calls(4) {
		if c.Call.Cor == flow {
			nodes = append(nodes, c.Node)
		}
		if c.Call.Method == "GET" {
			read = c.Node
		}
	}
	rep, err := inspect.InspectSpans(nodes, inspect.Options{Store: s.store, Catalog: "../chatlog/chat/chat.catalog.json"})
	if err != nil {
		t.Fatalf("the deeds of the calls %v: %v", nodes, err)
	}
	if len(rep.Deeds) != 2 || !slices.Equal(rep.Deeds[0].Entities, []string{room.ID.String()}) ||
		!slices.Equal(rep.Deeds[1].Entities, []string{msg.ID.String(), room.ID.String()}) {
		t.Errorf("the flow's deeds are %+v, want the room's and the message's", rep.Deeds)
	}
	if !slices.Equal(rep.Without, []string{read}) {
		t.Errorf("the calls with no deed are %v, want the read %s", rep.Without, read)
	}
}

// callLine is one line of `fv calls --json`.
type callLine struct {
	Node string
	Call line
}

// calls returns the lines of the calls that fv holds of the run, once there are n: a line reaches fv after the client
// has its answer.
func (s *server) calls(n int) []callLine {
	s.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, err := s.ask("calls", "last", "--json")
		if err != nil {
			s.t.Fatal(err)
		}
		var all []callLine
		for dec := json.NewDecoder(bytes.NewReader(out)); ; {
			var c callLine
			if err := dec.Decode(&c); err == io.EOF {
				break
			} else if err != nil {
				s.t.Fatalf("fv calls: %v", err)
			}
			all = append(all, c)
		}
		if len(all) >= n {
			return all
		}
		if time.Now().After(end) {
			s.t.Fatalf("fv holds %d calls, want %d", len(all), n)
		}
	}
}
