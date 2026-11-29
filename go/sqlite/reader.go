package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// Reader is an owner store opened to read only, beside the owner that holds it: a standby server, or an agent that
// diagnoses an entity, reads what the owner committed and can never change it. Its View is the Store's own, over one
// connection that cannot write: each view reads inside one read transaction, so every row, body or deed it answers is
// that of one seq, v.Seq(), while the owner commits. A Reader has no Commit and no Hydrate. It is used by one
// goroutine at a time: a View made while another View of the same Reader runs, from its callback or from another
// goroutine, answers an error that matches store.ErrNested at once and never waits. A goroutine that reads
// concurrently opens a Reader of its own.
type Reader struct{ s *Store }

var _ store.Reader = (*Reader)(nil)

// OpenReader opens the store at path to read only: one connection in mode ro, with busy_timeout 2000 ms and
// query_only, which the database refuses any write through. It takes no lock, so it opens while an owner holds the
// store, and it never creates, repairs or migrates a file: a missing path is an error that makes no file, and a file
// whose user version or journal mode is not the store's (2 and wal) is refused with an error that matches ErrSchema
// and left as it is. The connection is open when OpenReader returns. ctx bounds the open's work. On a store that no
// owner holds, SQLite makes the -wal and -shm files that a WAL reader needs when they are absent, and leaves them
// after Close; in a folder it cannot write, with no -shm file, OpenReader fails.
func OpenReader(ctx context.Context, path string) (*Reader, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	r, err := pool(dsn(abs, "ro", readerPragmas()))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", medium(err))
	}
	if err := check(ctx, r, "open reader"); err != nil {
		r.Close()
		return nil, err
	}
	return &Reader{s: &Store{r: r, path: abs}}, nil
}

// View is Store.View on the reader: f reads one read transaction at one seq, and f's error comes back unchanged.
func (r *Reader) View(ctx context.Context, f func(v *ecd.View) error) error { return r.s.View(ctx, f) }

// Close closes the connection. A second Close returns nil; a View after Close answers an error that matches
// store.ErrClosed.
func (r *Reader) Close() error {
	r.s.closed.Store(true)
	return r.s.r.Close()
}
