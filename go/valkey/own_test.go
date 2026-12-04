package valkey

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// The environment of the child process of VK-13: the server's address and the store's name. TestMain runs the child
// instead of the tests when childAddr is set.
const (
	childAddr = "ECR_VALKEY_VK13_ADDR"
	childName = "ECR_VALKEY_VK13_NAME"
)

func TestMain(m *testing.M) {
	if addr := os.Getenv(childAddr); addr != "" {
		os.Exit(ownChild(addr, os.Getenv(childName)))
	}
	os.Exit(m.Run())
}

// ownChild is the child process of VK-13: it opens the store named name at addr and prints "held" and returns 0 when
// Open answers an error that matches store.ErrHeld, prints "opened" and returns 1 when it opens it, and prints the
// error and returns 2 otherwise.
func ownChild(addr, name string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := Open(ctx, addr, name, Options{})
	switch {
	case errors.Is(err, store.ErrHeld):
		fmt.Println("held")
		return 0
	case err == nil:
		s.Close()
		fmt.Println("opened")
		return 1
	}
	fmt.Println("error:", err)
	return 2
}

// die ends s as a killed owner ends: the renewal stops and the connections close, and the lease stays in own until it
// expires.
func die(s *Store) {
	s.closed.Store(true)
	close(s.stop)
	<-s.done
	s.w.close()
	s.c.close()
}

func TestOwn(t *testing.T) {
	addr := server(t)
	admin := open(t, addr, 0)
	ctx := context.Background()

	t.Run("VK-13", func(t *testing.T) {
		const lease = 300 * time.Millisecond
		s, err := Create(ctx, addr, "vk13", testCatalog(), Options{Lease: lease})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		defer s.Close()

		// In this process: a second Open answers ErrHeld; a second Create finds the name taken, as SQLite's does.
		if s2, err := Open(ctx, addr, "vk13", Options{}); !errors.Is(err, store.ErrHeld) {
			if err == nil {
				s2.Close()
			}
			t.Fatalf("a second Open of a held store = %v; want an error that matches store.ErrHeld", err)
		}
		if s2, err := Create(ctx, addr, "vk13", testCatalog(), Options{}); !errors.Is(err, store.ErrExist) {
			if err == nil {
				s2.Close()
			}
			t.Fatalf("a second Create of a held store = %v; want an error that matches store.ErrExist", err)
		}

		// In another process: the test binary, run as VK-13's child, opens the store and finds it held.
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), childAddr+"="+addr, childName+"=vk13")
		out, err := child.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "held" {
			t.Fatalf("Open in another process answered %q, %v; want held", strings.TrimSpace(string(out)), err)
		}

		// The renewal keeps the lease past three leases.
		time.Sleep(3 * lease)
		if s2, err := Open(ctx, addr, "vk13", Options{}); !errors.Is(err, store.ErrHeld) {
			if err == nil {
				s2.Close()
			}
			t.Fatalf("Open after three leases of a renewed store = %v; want an error that matches store.ErrHeld", err)
		}

		// An owner whose token changed is poisoned with ErrHeld and leaves the other token in own, at its renewal and
		// at its Close.
		own := s.k.own()
		if err := admin.vk.Do(ctx, admin.vk.B().Arbitrary("SET", own, "another").Build()).Error(); err != nil {
			t.Fatalf("SET own: %v", err)
		}
		if err := s.renew(ctx); !errors.Is(err, store.ErrHeld) {
			t.Fatalf("renew after own changed = %v; want an error that matches store.ErrHeld", err)
		}
		if err := s.usable("commit"); !errors.Is(err, store.ErrHeld) {
			t.Fatalf("usable after the lease was lost = %v; want an error that matches store.ErrHeld", err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close of a poisoned store: %v", err)
		}
		if v, ok := get(t, admin, own); !ok || v != "another" {
			t.Fatalf("own after the poisoned owner's Close = %q, %v; want another", v, ok)
		}
		if err := s.usable("commit"); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("usable after Close = %v; want an error that matches store.ErrClosed", err)
		}

		// A Close releases the lease, and a dead owner's lease expires within one lease.
		if err := admin.vk.Do(ctx, admin.vk.B().Arbitrary("DEL", own).Build()).Error(); err != nil {
			t.Fatalf("DEL own: %v", err)
		}
		s3, err := Open(ctx, addr, "vk13", Options{Lease: lease})
		if err != nil {
			t.Fatalf("Open after the lease was freed: %v", err)
		}
		if err := s3.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if _, ok := get(t, admin, own); ok {
			t.Fatal("own is set after Close; want it released")
		}
		s4, err := Open(ctx, addr, "vk13", Options{Lease: lease})
		if err != nil {
			t.Fatalf("Open after a Close: %v", err)
		}
		die(s4)
		if s5, err := Open(ctx, addr, "vk13", Options{}); !errors.Is(err, store.ErrHeld) {
			if err == nil {
				s5.Close()
			}
			t.Fatalf("Open at once after the owner died = %v; want an error that matches store.ErrHeld", err)
		}
		time.Sleep(lease + 200*time.Millisecond)
		s6, err := Open(ctx, addr, "vk13", Options{})
		if err != nil {
			t.Fatalf("Open one lease after the owner died: %v", err)
		}
		s6.Close()
	})
}
