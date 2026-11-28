//go:build !ecrdebug

package rt

// owner is the owner check of a Runtime. Without the build tag ecrdebug it holds nothing and runs no check; the file
// owner_debug.go holds the check of a build with the tag.
type owner struct{}

// claim answers nil: without the tag ecrdebug no check runs.
func (*owner) claim(string) error { return nil }

// check answers nil: without the tag ecrdebug no check runs.
func (*owner) check(string) error { return nil }
