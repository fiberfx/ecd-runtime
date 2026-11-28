package sqlite

import (
	"fmt"
	"os"
	"path/filepath"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// Reader is an owner store opened to read only, beside the owner that holds it: a standby server, or an agent that
// diagnoses an entity, reads what the owner committed and can never change it. Its reads are the Store's own, with
// the Store's signatures, over one connection that cannot write: each Rows, Scan, Log, LogTime or Body reads inside
// one read transaction, so every row or deed it yields is that of one seq, the at that Rows and Scan pass, while the
// owner commits. A Reader has no Commit and no Hydrate. It is used by one goroutine at a time: a read made while
// another read of the same Reader runs, from its callback or from another goroutine, answers an error that matches
// ErrNested at once and never waits. A goroutine that reads concurrently opens a Reader of its own.
type Reader struct{ s *Store }

// OpenReader opens the store at path to read only: one connection in mode ro, with busy_timeout 2000 ms and
// query_only, which the database refuses any write through. It takes no lock, so it opens while an owner holds the
// store, and it never creates, repairs or migrates a file: a missing path is an error that makes no file, and a file
// whose user version or journal mode is not the store's (2 and wal) is refused with an error that matches ErrSchema
// and left as it is. The connection is open when OpenReader returns. On a store that no owner holds, SQLite makes
// the -wal and -shm files that a WAL reader needs when they are absent, and leaves them after Close; in a folder it
// cannot write, with no -shm file, OpenReader fails.
func OpenReader(path string) (*Reader, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	r, err := pool(dsn(abs, "ro", readerPragmas()))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open reader: %w", err)
	}
	if err := check(r, "open reader"); err != nil {
		r.Close()
		return nil, err
	}
	return &Reader{s: &Store{r: r, path: abs}}, nil
}

// Rows is Store.Rows on the reader: the stored values of the entities ids of kind k, at one seq.
func (r *Reader) Rows(k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	return r.s.Rows(k, ids, f)
}

// Scan is Store.Scan on the reader: the stored values of component c of kind k above after, at one seq.
func (r *Reader) Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	return r.s.Scan(k, c, after, f)
}

// Log is Store.Log on the reader: the committed deeds above after, from one read transaction.
func (r *Reader) Log(after uint64, f func(seq uint64, d ecd.Deed) error) error {
	return r.s.Log(after, f)
}

// LogTime is Store.LogTime on the reader: Log with each deed's commit time in Unix milliseconds.
func (r *Reader) LogTime(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	return r.s.LogTime(after, f)
}

// Body is Store.Body on the reader: the stored value of component c of entity id, appended to dst, with the seq.
func (r *Reader) Body(id eid.ID, c ecd.CID, dst []byte) (at uint64, b []byte, ok bool, err error) {
	return r.s.Body(id, c, dst)
}

// Close closes the connection. A second Close returns nil.
func (r *Reader) Close() error { return r.s.r.Close() }

// storeReader is the method set of ecd.StoreReader, the source of the generated typed reads: Rows, with Scan and Body
// through ecd.Scanner and ecd.BodyReader. The Store and the Reader both have it, with the same signatures.
type storeReader interface {
	Rows(k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error
	ecd.Scanner
	ecd.BodyReader
}

var (
	_ ecd.Scanner    = (*Reader)(nil)
	_ ecd.BodyReader = (*Reader)(nil)
	_ storeReader    = (*Store)(nil)
	_ storeReader    = (*Reader)(nil)
)
