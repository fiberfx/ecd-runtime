package litestream

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dial returns a client of the fake, closed when the test ends.
func dial(t *testing.T, f *fake) *Client {
	t.Helper()
	c, err := Dial(context.Background(), f.sock)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// checkBody fails the test when the fake refused a sync body.
func checkBody(t *testing.T, f *fake) {
	t.Helper()
	if _, _, _, bad := f.state(); bad != "" {
		t.Fatalf("the fake refused a sync body: %s", bad)
	}
}

func TestDial(t *testing.T) {
	t.Run("LS-01", func(t *testing.T) {
		dir := t.TempDir()
		_, err := Dial(context.Background(), filepath.Join(dir, "absent"))
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Dial(missing socket) = %v, want ErrUnavailable", err)
		}
		file := filepath.Join(dir, "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = Dial(context.Background(), file)
		if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "not a socket") {
			t.Fatalf("Dial(regular file) = %v, want ErrUnavailable naming it not a socket", err)
		}
		f := newFake(t)
		c, err := Dial(context.Background(), f.sock)
		if err != nil {
			t.Fatalf("Dial(socket) = %v, want nil", err)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("Close = %v, want nil", err)
		}
	})
}

func TestVersion(t *testing.T) {
	t.Run("LS-02", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		info, err := c.Info(context.Background())
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		started := time.Date(2026, 11, 29, 6, 0, 0, 0, time.UTC)
		if info.Version != "0.5.18" || info.PID != 4242 || !info.StartedAt.Equal(started) {
			t.Fatalf("Info = %+v, want version 0.5.18, pid 4242, started at %v", info, started)
		}
		if err := CheckVersion(info, "0.5.18"); err != nil {
			t.Fatalf("CheckVersion(equal pin) = %v, want nil", err)
		}
		if err := CheckVersion(info, "0.5.17"); !errors.Is(err, ErrVersion) {
			t.Fatalf("CheckVersion(other pin) = %v, want ErrVersion", err)
		}
		if err := CheckVersion(info, ""); !errors.Is(err, ErrVersion) {
			t.Fatalf("CheckVersion(empty pin) = %v, want ErrVersion", err)
		}
	})
}

func TestList(t *testing.T) {
	for _, array := range []bool{false, true} {
		name := "object"
		if array {
			name = "array"
		}
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.set(func(f *fake) { f.listArray = array })
			c := dial(t, f)
			dbs, err := c.List(context.Background())
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			at := time.Date(2026, 11, 29, 6, 1, 0, 0, time.UTC)
			if len(dbs) != 1 || dbs[0].Path != fakeDB || dbs[0].Status != "open" || !dbs[0].LastSyncAt.Equal(at) {
				t.Fatalf("List = %+v, want one database %s, open, last synced at %v", dbs, fakeDB, at)
			}
		})
	}
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	t.Run("LS-03", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.write()
		if _, err := c.SyncWait(ctx, fakeDB); err != nil {
			t.Fatalf("SyncWait after a write = %v, want nil", err)
		}
		checkBody(t, f)
		_, syncs, last, _ := f.state()
		if syncs != 1 || last.Path != fakeDB || !last.Wait || last.Timeout != serverWait {
			t.Fatalf("syncs %d, body %+v, want one sync of %s with wait true and timeout %d", syncs, last, fakeDB, serverWait)
		}
		f.set(func(f *fake) { f.local = true })
		f.write()
		if _, err := c.SyncWait(ctx, fakeDB); !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait answered synced_local = %v, want ErrUnconfirmed", err)
		}
	})
	t.Run("LS-04", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		var se *ServerError
		_, err := c.SyncWait(ctx, "/data/other.db")
		if !errors.Is(err, ErrNotFound) || !errors.As(err, &se) || se.Status != 404 || errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait(unknown database) = %v, want a ServerError 404 matching ErrNotFound", err)
		}
		f.set(func(f *fake) { f.code = 404 })
		_, err = c.SyncWait(ctx, fakeDB)
		if !errors.Is(err, ErrNotFound) || !errors.As(err, &se) || se.Status != 404 {
			t.Fatalf("SyncWait(injected 404) = %v, want a ServerError 404 matching ErrNotFound", err)
		}
		f.set(func(f *fake) { f.code = 409 })
		_, err = c.SyncWait(ctx, fakeDB)
		if !errors.Is(err, ErrNotOpen) || !errors.As(err, &se) || se.Status != 409 || errors.Is(err, ErrNotFound) {
			t.Fatalf("SyncWait(database not open) = %v, want a ServerError 409 matching ErrNotOpen", err)
		}
		f.set(func(f *fake) { f.code = 0 })
		_, err = c.SyncWait(ctx, "")
		if !errors.As(err, &se) || se.Status != 400 || errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait(empty path) = %v, want a ServerError 400", err)
		}
	})
	t.Run("LS-05", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.write()
		f.set(func(f *fake) { f.code = 500 })
		var se *ServerError
		_, err := c.SyncWait(ctx, fakeDB)
		if !errors.Is(err, ErrUnconfirmed) || !errors.As(err, &se) || se.Status != 500 {
			t.Fatalf("SyncWait answered 500 = %v, want ErrUnconfirmed wrapping a ServerError 500", err)
		}
		if !strings.Contains(se.Msg, "sync failed") {
			t.Fatalf("ServerError message %q, want the answer's error text", se.Msg)
		}
		checkBody(t, f)
	})
	t.Run("LS-06", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.write()
		f.set(func(f *fake) { f.delay = 2 * time.Second })
		short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := c.SyncWait(short, fakeDB)
		if !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait past its deadline = %v, want ErrUnconfirmed", err)
		}
		if d := time.Since(start); d > 1500*time.Millisecond {
			t.Fatalf("SyncWait returned after %v, past its deadline of 300ms", d)
		}
		checkBody(t, f)
		if _, _, last, _ := f.state(); last.Timeout != 1 {
			t.Fatalf("sent timeout %d with 300ms left, want 1", last.Timeout)
		}
		now := time.Now()
		for _, tc := range []struct {
			left time.Duration
			want int
		}{{2500 * time.Millisecond, 3}, {time.Second, 1}, {0, 1}, {-time.Second, 1}} {
			dctx, dcancel := context.WithDeadline(ctx, now.Add(tc.left))
			if got := waitSeconds(dctx, now); got != tc.want {
				t.Errorf("waitSeconds with %v left = %d, want %d", tc.left, got, tc.want)
			}
			dcancel()
		}
		if got := waitSeconds(ctx, now); got != serverWait {
			t.Errorf("waitSeconds without a deadline = %d, want %d", got, serverWait)
		}
		f.set(func(f *fake) { f.delay, f.hang = 0, true })
		hung, hcancel := context.WithCancel(ctx)
		time.AfterFunc(100*time.Millisecond, hcancel)
		if _, err := c.SyncWait(hung, fakeDB); !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait cancelled while the server hangs = %v, want ErrUnconfirmed", err)
		}
		if _, _, last, _ := f.state(); last.Timeout != serverWait {
			t.Fatalf("sent timeout %d without a deadline, want %d", last.Timeout, serverWait)
		}
	})
	t.Run("LS-07", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.write()
		f.set(func(f *fake) { f.lag = true })
		pos, err := c.SyncWait(ctx, fakeDB)
		if !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait with a lagging replicated_txid = %v, want ErrUnconfirmed", err)
		}
		if pos.TXID != 1 || pos.ReplicatedTXID != 0 {
			t.Fatalf("Pos = %+v, want txid 1 and replicated txid 0", pos)
		}
		checkBody(t, f)
	})
	t.Run("LS-08", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.write()
		f.set(func(f *fake) { f.drop = true })
		_, err := c.SyncWait(ctx, fakeDB)
		if err == nil {
			t.Fatal("SyncWait over a dropped connection = nil, want an error")
		}
		if !errors.Is(err, ErrUnconfirmed) {
			t.Fatalf("SyncWait over a dropped connection = %v, want ErrUnconfirmed", err)
		}
		if _, syncs, _, _ := f.state(); syncs != 1 {
			t.Fatalf("the fake received %d syncs, want 1: the connection was not dropped mid-wait", syncs)
		}
		checkBody(t, f)
	})
	t.Run("LS-09", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		f.set(func(f *fake) { f.written, f.uploaded = 7, 7 })
		pos, err := c.SyncWait(ctx, fakeDB)
		if err != nil {
			t.Fatalf("SyncWait answered no_change = %v, want nil", err)
		}
		if pos != (Pos{TXID: 7, ReplicatedTXID: 7}) {
			t.Fatalf("Pos = %+v, want txid 7 and replicated txid 7", pos)
		}
		checkBody(t, f)
	})
	t.Run("LS-11", func(t *testing.T) {
		f := newFake(t)
		c := dial(t, f)
		for _, writes := range []int{1, 2} {
			var n uint64
			for range writes {
				n = f.write()
			}
			pos, err := c.SyncWait(ctx, fakeDB)
			if err != nil {
				t.Fatalf("SyncWait after the write of txid %d = %v, want nil", n, err)
			}
			if pos.TXID < n || pos.ReplicatedTXID < n {
				t.Fatalf("Pos = %+v, want txid and replicated txid at least %d", pos, n)
			}
			if up, _, _, _ := f.state(); up != n {
				t.Fatalf("the replica holds txid %d, want %d", up, n)
			}
		}
		checkBody(t, f)
	})
}

func TestClose(t *testing.T) {
	t.Run("LS-10", func(t *testing.T) {
		f := newFake(t)
		c, err := Dial(context.Background(), f.sock)
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("Close = %v, want nil", err)
		}
		ctx := context.Background()
		if _, err := c.Info(ctx); !errors.Is(err, ErrClosed) {
			t.Errorf("Info after Close = %v, want ErrClosed", err)
		}
		if _, err := c.List(ctx); !errors.Is(err, ErrClosed) {
			t.Errorf("List after Close = %v, want ErrClosed", err)
		}
		if _, err := c.SyncWait(ctx, fakeDB); !errors.Is(err, ErrClosed) || errors.Is(err, ErrUnconfirmed) {
			t.Errorf("SyncWait after Close = %v, want ErrClosed", err)
		}
		if err := c.Close(); !errors.Is(err, ErrClosed) {
			t.Errorf("a second Close = %v, want ErrClosed", err)
		}
		if _, syncs, _, _ := f.state(); syncs != 0 {
			t.Errorf("the fake received %d syncs after Close, want 0", syncs)
		}
	})
}

func TestTXID(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want uint64
		ok   bool
	}{{`7`, 7, true}, {`"000000000000000a"`, 10, true}, {`null`, 0, true}, {`"zz"`, 0, false}, {`-1`, 0, false}} {
		var v txid
		err := json.Unmarshal([]byte(tc.in), &v)
		if (err == nil) != tc.ok || (tc.ok && uint64(v) != tc.want) {
			t.Errorf("txid %s = %d, %v; want %d, ok %v", tc.in, v, err, tc.want, tc.ok)
		}
	}
}
