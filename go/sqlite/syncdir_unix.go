//go:build unix

package sqlite

import "os"

// syncDir syncs the directory at path, so that a rename into it survives a power loss: the directory's entry, not
// only the file's bytes, reaches the storage.
func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}
