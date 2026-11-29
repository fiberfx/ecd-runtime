//go:build windows

package sqlite

// syncDir does nothing on Windows, where a directory cannot be opened and flushed as a file: the rename of a rebuild
// is not synced there, as the package's limits say.
func syncDir(path string) error { return nil }
