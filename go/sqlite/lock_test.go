//go:build unix

package sqlite_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fiberfx/ecd-runtime/go/rt"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// lockChild is the environment variable that makes TestLockChild a child process of a lock test: "MODE PATH".
const lockChild = "ECDRT_LOCK_CHILD"

// TestLockChild is the child process of TestLockHeld and TestLockRelease, and skips unless lockChild names its mode
// and the store's path. Mode open opens the store and prints "held" when Open answers ErrHeld, "open" when it opens
// (and closes it), and "other" with the error otherwise. Mode exit opens the store, prints "ready" and exits without
// Close. Mode hold opens the store, prints "ready" and waits to be killed.
func TestLockChild(t *testing.T) {
	mode, path, ok := strings.Cut(os.Getenv(lockChild), " ")
	if !ok {
		t.Skip("the child process of the lock tests")
	}
	s, err := sqlite.Open(path)
	switch {
	case mode == "open" && errors.Is(err, sqlite.ErrHeld):
		fmt.Println("held")
	case mode == "open" && err == nil:
		fmt.Println("open")
		s.Close()
	case err != nil:
		fmt.Println("other", err)
	case mode == "exit":
		fmt.Println("ready")
		os.Exit(0) // the store is not closed: the exit drops the lock
	case mode == "hold":
		fmt.Println("ready")
		time.Sleep(time.Minute) // until the parent kills the process
	}
}

// child starts the test binary as TestLockChild in mode on the store at path, and returns the command and a reader
// of its output.
func child(t *testing.T, mode, path string) (*exec.Cmd, *bufio.Reader) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), lockChild+"="+mode+" "+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("child %s: %v", mode, err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("child %s: start: %v", mode, err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cmd, bufio.NewReader(out)
}

// line reads the first line of the child's output.
func line(t *testing.T, mode string, r *bufio.Reader) string {
	t.Helper()
	l, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("child %s: reading its output: %q, %v", mode, l, err)
	}
	return strings.TrimSpace(l)
}

// TestLockHeld holds criterion A1 of story 44: one owner per store. While a store is held through Open, a second Open
// of the file, in this process and in another, answers an error that names the store and matches ErrHeld, and writes
// nothing: the file and its -wal are unchanged, and the first store's next Commit commits at the next seq, then
// reads it back. A Create of a missing path whose lock is held answers ErrHeld too and makes no file; a Create of the
// held store's path answers ErrExist. Violating case: before the first Open, and after its Close, a second Open
// succeeds, so the refusal is the lock's.
func TestLockHeld(t *testing.T) {
	path, s := newStore(t)
	m := &countMinter{}
	e := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
		[]rt.Outcome{rt.Committed}, 1)
	before, wal := files(t, path), files(t, path+"-wal")

	s2, err := sqlite.Open(path)
	if err == nil {
		s2.Close()
	}
	if !errors.Is(err, sqlite.ErrHeld) || !strings.Contains(fmt.Sprint(err), path) {
		t.Fatalf("a second Open in this process: %v; want an error that names %s and matches ErrHeld", err, path)
	}
	_, out := child(t, "open", path)
	if got := line(t, "open", out); got != "held" {
		t.Errorf("a second Open in another process: %q; want held", got)
	}
	if after := files(t, path); !bytes.Equal(after, before) {
		t.Errorf("the refused Opens changed the store file")
	}
	if after := files(t, path+"-wal"); !bytes.Equal(after, wal) {
		t.Errorf("the refused Opens changed the -wal file")
	}
	f := m.must(t, kindAll.Kind)
	commitWant(t, s, "spawn F after the refusals", deedsOf(t, m, ops(spawnOp(f), setOp(f, cidOne, val(2, 0, 1)))),
		[]rt.Outcome{rt.Committed}, 2)
	if l := readLog(t, s, 1); len(l) != 1 || l[0].seq != 2 {
		t.Errorf("Log(1) after the refusals: %d deeds; want the deed of seq 2", len(l))
	}
	if err := sqlite.Create(path); !errors.Is(err, sqlite.ErrExist) {
		t.Errorf("Create of the held store's path: %v; want ErrExist", err)
	}

	// A held lock with no store file: Create answers ErrHeld and makes no file.
	held := filepath.Join(t.TempDir(), "held.db")
	lock, err := os.Create(held + ".lock")
	if err != nil {
		t.Fatalf("making the lock file: %v", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("flock: %v", err)
	}
	if err := sqlite.Create(held); !errors.Is(err, sqlite.ErrHeld) {
		t.Errorf("Create while its lock is held: %v; want ErrHeld", err)
	}
	for _, p := range []string{held, held + "-wal", held + "-shm"} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after the refused Create, Lstat(%s): %v; want no file", p, err)
		}
	}

	closeStore(t, s)
	s3 := openStore(t, path)
	closeStore(t, s3)
}

// files returns the bytes of the file at path, nil when it is absent.
func files(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	return b
}

// TestLockRelease holds D1 of story 44: the lock is dropped on Close, on the owner process's exit without Close and
// on its SIGKILL, and each time a new Open succeeds with no file removed by hand; a store opened through a symlink
// and through its real path is one store, so the second Open answers ErrHeld. Violating case: while the child holds
// the store, this process's Open answers ErrHeld, so each success follows the release.
func TestLockRelease(t *testing.T) {
	path, s := newStore(t)
	closeStore(t, s)
	s = openStore(t, path) // Close released the lock
	closeStore(t, s)

	for _, mode := range []string{"exit", "hold"} {
		cmd, out := child(t, mode, path)
		if got := line(t, mode, out); got != "ready" {
			t.Fatalf("child %s: %q; want ready", mode, got)
		}
		if s, err := sqlite.Open(path); !errors.Is(err, sqlite.ErrHeld) {
			if err == nil {
				s.Close()
			}
			// The exit child may be gone already; only the holding child must hold.
			if mode == "hold" {
				t.Fatalf("Open while the child holds the store: %v; want ErrHeld", err)
			}
		}
		if mode == "hold" {
			if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
				t.Fatalf("SIGKILL: %v", err)
			}
		}
		err := cmd.Wait()
		if mode == "exit" && err != nil {
			t.Fatalf("child exit: %v", err)
		}
		s, err := sqlite.Open(path)
		if err != nil {
			t.Fatalf("Open after the child's %s: %v; want the store", mode, err)
		}
		if seq, err := s.Hydrate(emptyEngine(t, engineCases[0], storeCatalog()), storeCatalog()); err != nil {
			t.Errorf("Hydrate after the child's %s: seq %d, %v", mode, seq, err)
		}
		closeStore(t, s)
	}

	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(path, link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	s = openStore(t, link)
	if s2, err := sqlite.Open(path); !errors.Is(err, sqlite.ErrHeld) {
		if err == nil {
			s2.Close()
		}
		t.Errorf("Open of the real path while the symlink's Open holds the store: %v; want ErrHeld", err)
	}
	closeStore(t, s)
}

// TestCreateStale holds criterion A2 of story 44: Create of a path with no file but a -wal file, or a -shm file,
// answers an error that matches ErrExist and names that file, and the file keeps its bytes and is the only file at
// the path. Violating case: once the stale file is removed, Create makes the store.
func TestCreateStale(t *testing.T) {
	for _, suffix := range []string{"-wal", "-shm"} {
		t.Run(suffix[1:], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "owner.db")
			stale := []byte("a stale " + suffix + " file")
			if err := os.WriteFile(path+suffix, stale, 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			err := sqlite.Create(path)
			if !errors.Is(err, sqlite.ErrExist) || !strings.Contains(fmt.Sprint(err), path+suffix) {
				t.Fatalf("Create with a stale %s: %v; want an error that names it and matches ErrExist", suffix, err)
			}
			if got := files(t, path+suffix); !bytes.Equal(got, stale) {
				t.Errorf("after Create, the %s file holds %q; want %q", suffix, got, stale)
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 {
				t.Errorf("after Create, the folder holds %d entries, %v; want the %s file alone", len(entries), err, suffix)
			}
			if err := os.Remove(path + suffix); err != nil {
				t.Fatalf("Remove: %v", err)
			}
			if err := sqlite.Create(path); err != nil {
				t.Fatalf("Create once the %s file is removed: %v", suffix, err)
			}
		})
	}
}

// TestLockUnwritable holds the bad input of story 44: when the lock file cannot be opened for writing, because it is
// a folder or a file without write permission, Open answers an error that names the lock file and its cause and does
// not match ErrHeld, and opens no connection, so no -wal or -shm file appears beside the closed store. Violating case:
// once the lock file is writable, Open succeeds.
func TestLockUnwritable(t *testing.T) {
	for _, c := range []struct {
		name  string
		make  func(string) error
		cause error
	}{
		{"folder", func(p string) error { return os.Mkdir(p, 0o755) }, nil},
		{"read-only", func(p string) error { return os.WriteFile(p, nil, 0o444) }, fs.ErrPermission},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.cause == fs.ErrPermission && os.Geteuid() == 0 {
				t.Skip("root writes a read-only file")
			}
			path, s := newStore(t)
			closeStore(t, s)
			lock := path + ".lock"
			if err := os.RemoveAll(lock); err != nil {
				t.Fatalf("RemoveAll: %v", err)
			}
			if err := c.make(lock); err != nil {
				t.Fatalf("making the lock file: %v", err)
			}
			s, err := sqlite.Open(path)
			if err == nil {
				s.Close()
				t.Fatalf("Open with a %s lock file: no error", c.name)
			}
			var pe *fs.PathError
			if errors.Is(err, sqlite.ErrHeld) || !errors.As(err, &pe) || pe.Path != lock ||
				(c.cause != nil && !errors.Is(err, c.cause)) {
				t.Errorf("Open with a %s lock file: %v; want an error that names %s and its cause, not ErrHeld",
					c.name, err, lock)
			}
			for _, p := range []string{path + "-wal", path + "-shm"} {
				if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("after the refused Open, Lstat(%s): %v; want no file, as no connection opened", p, err)
				}
			}
			if err := os.RemoveAll(lock); err != nil {
				t.Fatalf("RemoveAll: %v", err)
			}
			closeStore(t, openStore(t, path))
		})
	}
}
