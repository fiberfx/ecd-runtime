//go:build unix

package sqlite

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// lockFile opens the lock file at path, making it when it is absent, and takes an exclusive flock on it without
// waiting. A lock held through another open of the file, in this process or another, answers store.ErrHeld. The kernel
// drops the lock when the file is closed, which the process's exit and a SIGKILL do too, and the file stays.
func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err // names the lock file and the cause
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, store.ErrHeld
		}
		return nil, fmt.Errorf("flock %s: %w", path, err)
	}
	return f, nil
}
