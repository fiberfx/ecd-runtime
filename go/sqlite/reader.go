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
type Reader struct {
	s     *Store
	id    store.Identity // the identity in _store of a store of version 3, read at OpenReader
	known bool           // the store is of version 3, and id is its identity
}

var _ store.Reader = (*Reader)(nil)

// OpenReader opens the store at path to read only: one connection in mode ro, with busy_timeout 2000 ms and query_only,
// which the database refuses any write through. It takes no lock, so it opens while an owner holds the store, and it
// never creates, repairs or migrates a file: a missing path is an error that makes no file, and a file whose journal
// mode is not wal, or whose user version is neither the store's, 3, nor 2, and a file that is not a SQLite database
// (SQLite's SQLITE_NOTADB), are refused with an error that matches ErrSchema and left as they are. A store of user
// version 2, which Open refuses, is read as one of version 3: its entity, state, deed and deed_body tables are those of
// version 3, so a view answers Log, Rows, Scan and Body on both, and a rebuild reads a store of version 2 through it.
// On a store of version 3, OpenReader reads the store's identity from _store, once, which Identity answers, and refuses
// a missing table of the three that describe the store, a _store that does not hold exactly one row and an identity
// that is not 16 bytes a half, with an error that matches ErrSchema; a store of version 2 has no identity. The Reader
// answers no record. The connection is open when OpenReader returns. ctx bounds the open's work. On a store that no
// owner holds, SQLite makes the -wal and -shm files that a WAL reader needs when they are absent, and leaves them after
// Close; in a folder it cannot write, with no -shm file, OpenReader fails.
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
	v, err := check(ctx, r, "open reader", true)
	if err != nil {
		r.Close()
		return nil, notSQLite(err)
	}
	rd := &Reader{s: &Store{r: r, path: abs}}
	if v == version {
		if rd.id, err = identity(ctx, r, "open reader"); err != nil {
			r.Close()
			return nil, err
		}
		rd.known = true
	}
	return rd, nil
}

// Identity answers the identity of the store, its store id and its lineage, that OpenReader read from _store, and
// true, on a store of version 3; on a store of version 2, which keeps no identity, it answers the zero Identity and
// false. A rebuild of the store passes the identity on, so that the new store keeps the store id and names this
// lineage as its parent, or the zero Identity for a store of version 2. The answer is the same on every call and
// after Close.
func (r *Reader) Identity() (store.Identity, bool) { return r.id, r.known }

// View is Store.View on the reader: f reads one read transaction at one seq, and f's error comes back unchanged.
func (r *Reader) View(ctx context.Context, f func(v *ecd.View) error) error { return r.s.View(ctx, f) }

// Close closes the connection. A second Close returns nil; a View after Close answers an error that matches
// store.ErrClosed.
func (r *Reader) Close() error {
	r.s.closed.Store(true)
	return r.s.r.Close()
}
