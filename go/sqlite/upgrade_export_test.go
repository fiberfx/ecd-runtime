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

// FailRename makes every rename of Upgrade's move from the k-th on, counted from 1, fail with err, as a crash before
// that rename leaves the files, until the function it returns restores os.Rename.
func FailRename(k int, err error) (restore func()) {
	n := 0
	upgradeRename = func(from, to string) error {
		n++
		if n >= k {
			return err
		}
		return os.Rename(from, to)
	}
	return func() { upgradeRename = os.Rename }
}
