package sqlite

import (
	"os"
	"path/filepath"
)

// HoldLock takes the lock of the store at path as Open takes it, for the tests of Upgrade in package sqlite_test, and
// returns the lock file, whose Close drops it.
func HoldLock(path string) (*os.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return lockFile(lockPath(abs))
}
