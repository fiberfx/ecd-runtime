package valkey

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
)

// server starts valkey-server from PATH on a free port of 127.0.0.1, with AOF fsynced at every write and no RDB, in a
// temporary directory, and stops it when the test ends. Without valkey-server on PATH the test is skipped as
// could-not-measure, before any subtest, so that its row reports CNM and never a pass.
func server(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("valkey-server")
	if err != nil {
		t.Skip("could-not-measure: valkey-server is not on PATH")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	ln.Close()
	dir := t.TempDir()
	logfile := filepath.Join(dir, "valkey.log")
	cmd := exec.Command(bin, "--port", port, "--bind", "127.0.0.1", "--appendonly", "yes", "--appendfsync", "always",
		"--save", "", "--dir", dir, "--logfile", logfile)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start valkey-server: %v", err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	for deadline := time.Now().Add(10 * time.Second); ; {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return addr
		}
		if time.Now().After(deadline) {
			log, _ := os.ReadFile(logfile)
			t.Fatalf("valkey-server does not listen on %s: %v\n%s", addr, err, log)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// open dials addr with the reply bound, and closes the client when the test ends.
func open(t *testing.T, addr string, bound time.Duration) *client {
	t.Helper()
	c, err := dial(addr, bound)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	t.Cleanup(c.close)
	return c
}

// testWriter dedicates a connection of c to a writer, closed when the test ends.
func testWriter(t *testing.T, c *client) *writer {
	t.Helper()
	w, err := c.openWriter(context.Background())
	if err != nil {
		t.Fatalf("openWriter: %v", err)
	}
	t.Cleanup(w.close)
	return w
}

// get reads key through c, a client of the server itself; ok is false when the key does not exist.
func get(t *testing.T, c *client, key string) (v string, ok bool) {
	t.Helper()
	v, err := c.vk.Do(context.Background(), c.vk.B().Arbitrary("GET", key).Build()).ToString()
	if valkeygo.IsValkeyNil(err) {
		return "", false
	}
	if err != nil {
		t.Fatalf("GET %s: %v", key, err)
	}
	return v, true
}

// clientFields returns the fields of the server's CLIENT LIST line for connection id, read through c.
func clientFields(t *testing.T, c *client, id int64) map[string]string {
	t.Helper()
	cmd := c.vk.B().Arbitrary("CLIENT", "LIST", "ID", strconv.FormatInt(id, 10)).Build()
	line, err := c.vk.Do(context.Background(), cmd).ToString()
	if err != nil {
		t.Fatalf("CLIENT LIST ID %d: %v", id, err)
	}
	// Under RESP3 the server answers CLIENT LIST as a verbatim string, which keeps its format prefix "txt:".
	line = strings.TrimPrefix(line, "txt:")
	f := make(map[string]string)
	for _, kv := range strings.Fields(line) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			f[k] = v
		}
	}
	if f["id"] != strconv.FormatInt(id, 10) {
		t.Fatalf("CLIENT LIST ID %d answered %q", id, line)
	}
	return f
}

// set is a pipeline whose transaction sets key to v.
func set(key, v string) pipeline {
	return pipeline{tx: [][]string{{"SET", key, v}}}
}

func TestConnection(t *testing.T) {
	addr := server(t)
	admin := open(t, addr, 0)

	t.Run("VK-01", func(t *testing.T) {
		w := testWriter(t, open(t, addr, 0))
		r, err := w.send(context.Background(), pipeline{
			pre: [][]string{{"CLIENT", "ID"}},
			tx:  [][]string{{"SET", "vk01:k", "v"}},
			aof: &barrier{local: 1, timeout: time.Second},
		})
		if err != nil || r.class != classDone {
			t.Fatalf("send = %v, %v; want done", r.class, err)
		}
		if id, err := r.pre[0].AsInt64(); err != nil || id != w.id {
			t.Fatalf("the commit's commands ran on connection %d (%v), want the writer's %d", id, err, w.id)
		}
		if r.aofErr != nil || r.aofLocal != 1 {
			t.Fatalf("WAITAOF answered local %d, %v; want local 1", r.aofLocal, r.aofErr)
		}
		if cmd := clientFields(t, admin, w.id)["cmd"]; cmd != "waitaof" {
			t.Fatalf("the last command of the writer's connection %d is %q, want waitaof", w.id, cmd)
		}
		if v, ok := get(t, admin, "vk01:k"); !ok || v != "v" {
			t.Fatalf("vk01:k = %q, %v; want v", v, ok)
		}
	})

	t.Run("VK-04", func(t *testing.T) {
		p := newProxy(t, addr)
		w := testWriter(t, open(t, p.addr, 0))
		if _, err := w.send(context.Background(), set("vk04:a", "1")); err != nil {
			t.Fatalf("send before the break: %v", err)
		}
		accepts, _ := p.counts()
		p.cut()
		r, err := w.send(context.Background(), set("vk04:b", "1"))
		if r.class != classLost || !errors.Is(err, errUnconfirmed) {
			t.Fatalf("send on the broken connection = %v, %v; want lost, errUnconfirmed", r.class, err)
		}
		r, err = w.send(context.Background(), set("vk04:c", "1"))
		if r.class != classNotSent || !errors.Is(err, errNotSent) || !errors.Is(err, errBroken) {
			t.Fatalf("send after the break = %v, %v; want not sent, errBroken", r.class, err)
		}
		if n, _ := p.counts(); n != accepts {
			t.Fatalf("the proxy accepted %d connections after the break, want 0", n-accepts)
		}
		if _, ok := get(t, admin, "vk04:c"); ok {
			t.Fatal("vk04:c exists: the send after the break reached the server")
		}
	})
}

func TestHandOver(t *testing.T) {
	addr := server(t)
	admin := open(t, addr, 0)

	t.Run("VK-02", func(t *testing.T) {
		w := testWriter(t, open(t, addr, 0))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r, err := w.send(ctx, set("vk02:k", "1"))
		if r.class != classNotSent || !errors.Is(err, errNotSent) || !errors.Is(err, context.Canceled) ||
			errors.Is(err, errUnconfirmed) {
			t.Fatalf("send with a done ctx = %v, %v; want not sent, context.Canceled", r.class, err)
		}
		if _, ok := get(t, admin, "vk02:k"); ok {
			t.Fatal("vk02:k exists: a send with a done ctx reached the server")
		}
		if r, err := w.send(context.Background(), set("vk02:k", "2")); err != nil || r.class != classDone {
			t.Fatalf("the next send = %v, %v; want done, the writer usable after a definite no-op", r.class, err)
		}
		if v, _ := get(t, admin, "vk02:k"); v != "2" {
			t.Fatalf("vk02:k = %q, want 2", v)
		}
	})

	t.Run("VK-03", func(t *testing.T) {
		p := newProxy(t, addr)
		w := testWriter(t, open(t, p.addr, 500*time.Millisecond))
		_, before := p.counts()
		p.drop()
		start := time.Now()
		r, err := w.send(context.Background(), pipeline{tx: [][]string{{"INCR", "vk03:n"}}})
		if r.class != classLost || !errors.Is(err, errUnconfirmed) || errors.Is(err, errNotSent) {
			t.Fatalf("send with its replies dropped = %v, %v; want lost, errUnconfirmed", r.class, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("send waited %v for the dropped replies, want about the bound of 500ms", d)
		}
		if _, after := p.counts(); after-before != 1 {
			t.Fatalf("the proxy forwarded %d EXECs, want 1: nothing is resent", after-before)
		}
		if v, _ := get(t, admin, "vk03:n"); v != "1" {
			t.Fatalf("vk03:n = %q, want 1: the transaction ran once", v)
		}
	})
}

func TestExec(t *testing.T) {
	addr := server(t)
	admin := open(t, addr, 0)
	ctx := context.Background()

	t.Run("VK-05", func(t *testing.T) {
		w := testWriter(t, open(t, addr, 0))
		if _, err := w.send(ctx, set("vk05:own", "a")); err != nil {
			t.Fatalf("send SET vk05:own: %v", err)
		}
		// EXEC answers Null: its condition IFEQ does not hold.
		null := set("vk05:k", "x")
		null.conds = []string{"IFEQ", "vk05:own", "b"}
		r, err := w.send(ctx, null)
		if r.class != classDiscarded || !errors.Is(err, errDiscarded) || !errors.Is(err, errNull) ||
			errors.Is(err, errUnconfirmed) {
			t.Fatalf("EXEC IFEQ on another value = %v, %v; want discarded, Null", r.class, err)
		}
		if _, ok := get(t, admin, "vk05:k"); ok {
			t.Fatal("vk05:k exists after EXEC answered Null")
		}
		// EXEC answers EXECABORT: SET without its value is refused while queued.
		abort := pipeline{tx: [][]string{{"SET", "vk05:k", "x"}, {"SET", "vk05:k"}}}
		r, err = w.send(ctx, abort)
		if r.class != classDiscarded || !errors.Is(err, errDiscarded) || !strings.Contains(err.Error(), "EXECABORT") ||
			errors.Is(err, errUnconfirmed) {
			t.Fatalf("EXEC after a refused command = %v, %v; want discarded, EXECABORT", r.class, err)
		}
		if _, ok := get(t, admin, "vk05:k"); ok {
			t.Fatal("vk05:k exists after EXEC answered EXECABORT")
		}
		// Both were definite no-ops: the writer is usable, and EXEC with a condition that holds runs.
		held := set("vk05:k", "y")
		held.conds = []string{"IFEQ", "vk05:own", "a"}
		if r, err := w.send(ctx, held); err != nil || r.class != classDone || len(r.exec) != 1 {
			t.Fatalf("EXEC IFEQ on the value = %v, %v, exec %d; want done, exec 1", r.class, err, len(r.exec))
		}
		if v, _ := get(t, admin, "vk05:k"); v != "y" {
			t.Fatalf("vk05:k = %q, want y", v)
		}
	})

	t.Run("partial", func(t *testing.T) {
		w := testWriter(t, open(t, addr, 0))
		r, err := w.send(ctx, pipeline{tx: [][]string{{"SET", "vk05:p", "abc"}, {"INCR", "vk05:p"}}})
		if r.class != classPartial || !errors.Is(err, errPartial) || errors.Is(err, errUnconfirmed) {
			t.Fatalf("EXEC with an error element = %v, %v; want partial", r.class, err)
		}
		if v, _ := get(t, admin, "vk05:p"); v != "abc" {
			t.Fatalf("vk05:p = %q, want abc: the SET before the error element ran", v)
		}
		if r, err := w.send(ctx, set("vk05:q", "1")); r.class != classNotSent || !errors.Is(err, errBroken) {
			t.Fatalf("send after a partial transaction = %v, %v; want not sent, errBroken", r.class, err)
		}
	})
}

func TestModule(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("could-not-measure: go is not on PATH")
	}

	t.Run("VK-06", func(t *testing.T) {
		names, err := filepath.Glob("*.go")
		if err != nil || len(names) == 0 {
			t.Fatalf("the module's Go files: %v, %v", names, err)
		}
		dir := t.TempDir()
		for _, name := range append(names, "go.mod", "go.sum") {
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		tidy := exec.Command(gobin, "mod", "tidy")
		tidy.Dir = dir
		tidy.Env = append(os.Environ(), "GOFLAGS=-mod=mod -modcacherw", "GOWORK=off")
		if out, err := tidy.CombinedOutput(); err != nil {
			t.Fatalf("go mod tidy: %v\n%s", err, out)
		}
		for _, name := range []string{"go.mod", "go.sum"} {
			want, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("go mod tidy changed %s:\n--- before\n%s--- after\n%s", name, want, got)
			}
		}
	})
}
