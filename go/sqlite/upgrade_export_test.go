package sqlite

import (
	"os"
	"path/filepath"
	"testing"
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

// FailRename makes the k-th rename of Upgrade's move, counted from 1, fail with err. With once false every rename
// after it fails too, the reversal's among them, so the files are left as a crash before the k-th rename leaves them;
// with once true only the k-th fails, and the reversal runs. restore, and the test's Cleanup, put os.Rename back.
func FailRename(t testing.TB, k int, err error, once bool) (restore func()) {
	n := 0
	upgradeRename = func(from, to string) error {
		n++
		if n == k || (n > k && !once) {
			return err
		}
		return os.Rename(from, to)
	}
	restore = func() { upgradeRename = os.Rename }
	t.Cleanup(restore)
	return restore
}

// AfterRename runs f after the k-th rename of Upgrade's move, counted from 1, has succeeded, as a connection beside
// the move would act there. restore, and the test's Cleanup, put os.Rename back.
func AfterRename(t testing.TB, k int, f func()) (restore func()) {
	n := 0
	upgradeRename = func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		if n++; n == k {
			f()
		}
		return nil
	}
	restore = func() { upgradeRename = os.Rename }
	t.Cleanup(restore)
	return restore
}
