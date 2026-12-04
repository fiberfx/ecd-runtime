package valkey

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// testCatalog is a catalog of two components, declared out of CID order.
func testCatalog() *ecd.Catalog {
	return &ecd.Catalog{Components: []ecd.ComponentDef{
		{CID: 2, Name: "score", Form: ecd.Component, Size: 8},
		{CID: 1, Name: "flag", Form: ecd.Tag},
	}}
}

// startServer starts valkey-server from PATH as server does, with the persistence arguments persist in place of
// server's AOF fsynced at every write, and stops it when the test ends. Without valkey-server on PATH the test is
// skipped as could-not-measure.
func startServer(t *testing.T, persist ...string) string {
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
	args := append([]string{"--port", port, "--bind", "127.0.0.1"}, persist...)
	cmd := exec.Command(bin, append(args, "--save", "", "--dir", dir, "--logfile", logfile)...)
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

// adminDo runs one command through c, a client of the server itself, and fails the test on an error.
func adminDo(t *testing.T, c *client, cmd ...string) {
	t.Helper()
	if err := c.vk.Do(context.Background(), c.vk.B().Arbitrary(cmd...).Build()).Error(); err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
}

// adminStr runs one command through c, a client of the server itself, and answers its string answer.
func adminStr(c *client, cmd ...string) (string, error) {
	return c.vk.Do(context.Background(), c.vk.B().Arbitrary(cmd...).Build()).ToString()
}

// created creates the store named name at addr and closes it, so that the test can change its keys before an Open.
func created(t *testing.T, addr, name string) keys {
	t.Helper()
	s, err := Create(context.Background(), addr, name, testCatalog(), Options{})
	if err != nil {
		t.Fatalf("Create %q: %v", name, err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close %q: %v", name, err)
	}
	return s.k
}

// refused opens the store named name at addr and fails the test unless Open answers an error that matches want.
func refused(t *testing.T, addr, name string, want error) {
	t.Helper()
	s, err := Open(context.Background(), addr, name, Options{})
	if err == nil {
		s.Close()
	}
	if !errors.Is(err, want) {
		t.Fatalf("Open %q = %v; want an error that matches %v", name, err, want)
	}
}

func TestOpen(t *testing.T) {
	addr := server(t)
	admin := open(t, addr, 0)
	ctx := context.Background()

	t.Run("VK-14", func(t *testing.T) {
		// A good store reopens with its identity and its catalog record.
		cat := testCatalog()
		s, err := Create(ctx, addr, "vk14", cat, Options{})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		id := s.Identity()
		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		s, err = Open(ctx, addr, "vk14", Options{})
		if err != nil {
			t.Fatalf("Open of a good store: %v", err)
		}
		if s.Identity() != id {
			t.Errorf("Identity after the reopen = %v, want %v", s.Identity(), id)
		}
		if got, want := s.Catalog(), ecd.Record(cat); !reflect.DeepEqual(got, want) {
			t.Errorf("Catalog after the reopen = %+v, want %+v", got, want)
		}
		if err := store.Compare(s, cat); err != nil {
			t.Errorf("Compare after the reopen: %v", err)
		}
		s.Close()

		// A meta format other than ecr-valkey/1, left as it was.
		k := created(t, addr, "vk14-format")
		adminDo(t, admin, "HSET", k.meta(), metaFieldFormat, "ecr-valkey/0")
		refused(t, addr, "vk14-format", ErrFormat)
		if v, err := adminStr(admin, "HGET", k.meta(), metaFieldFormat); err != nil || v != "ecr-valkey/0" {
			t.Fatalf("meta format after the refusal = %q, %v; want ecr-valkey/0, unchanged", v, err)
		}
		if _, ok := get(t, admin, k.own()); ok {
			t.Fatal("own is set after Open refused the format; want the lease released")
		}

		// A catalog record that Open cannot read: another encoding, a record cut short, a digest of other components.
		k = created(t, addr, "vk14-cat")
		good, _ := get(t, admin, k.cat())
		renamed := good[:len(good)-33] + "x" + good[len(good)-32:] // the last name's last byte, before the digest
		for _, bad := range []string{"not a record", good[:len(good)-1], renamed} {
			adminDo(t, admin, "SET", k.cat(), bad)
			refused(t, addr, "vk14-cat", ErrFormat)
		}
		adminDo(t, admin, "SET", k.cat(), good)
		if s, err := Open(ctx, addr, "vk14-cat", Options{}); err != nil {
			t.Fatalf("Open with the record restored: %v", err)
		} else {
			s.Close()
		}

		// A server below 9.2.0: the version rule on its edges (no such server is in the run's inputs).
		for v, want := range map[string]bool{"9.2.0": true, "9.2.1": true, "9.10.0": true, "10.0.0": true,
			"9.1.9": false, "9.0.0": false, "8.9.9": false, "7.2.4": false, "": false, "9.2": false, "9.2.0-rc1": false} {
			if newEnough(v) != want {
				t.Errorf("newEnough(%q) = %v, want %v", v, !want, want)
			}
		}

		// A server without AOF: Create and Open refuse it and write nothing.
		noaof := startServer(t, "--appendonly", "no")
		if s, err := Create(ctx, noaof, "vk14-noaof", testCatalog(), Options{}); !errors.Is(err, ErrServer) {
			if err == nil {
				s.Close()
			}
			t.Fatalf("Create on a server without AOF = %v; want an error that matches ErrServer", err)
		}
		refused(t, noaof, "vk14-noaof", ErrServer)
		bare := open(t, noaof, 0)
		if n, err := bare.vk.Do(ctx, bare.vk.B().Arbitrary("DBSIZE").Build()).AsInt64(); err != nil || n != 0 {
			t.Fatalf("DBSIZE of the server without AOF after the refusals = %d, %v; want 0", n, err)
		}
	})

	t.Run("VK-15", func(t *testing.T) {
		s, err := Create(ctx, addr, "vk15", testCatalog(), Options{})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		k := s.k
		if c := s.Class(); c != store.D2 {
			t.Errorf("Class after Create = %v, want D2", c)
		}
		s.Close()
		if v, err := adminStr(admin, "HGET", k.meta(), metaFieldClass); err != nil || v != store.D2.String() {
			t.Errorf("meta class = %q, %v; want D2", v, err)
		}
		s, err = Open(ctx, addr, "vk15", Options{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer s.Close()
		if c := s.Class(); c != store.D2 {
			t.Errorf("Class after Open = %v, want D2", c)
		}
	})
}
