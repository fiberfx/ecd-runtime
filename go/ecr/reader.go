package ecr

import "github.com/fiberfx/ecd-runtime/go/sqlite"

// Reader is the reader-only open of package sqlite: a standby server, or an agent that diagnoses an entity, reads an
// owner store while its owner holds it, and can never change it. Its Rows, Scan, Log, LogTime and Body are the Store's,
// with the Store's signatures, each at one seq; it has no Commit and no Hydrate. A Reader is used by one goroutine at
// a time, and a read made while another read of it runs answers ErrNested.
type Reader = sqlite.Reader

// OpenReader is sqlite.OpenReader: it opens the store at path to read only, beside an owner that holds it. It takes no
// lock and never creates, repairs or migrates a file: a missing path is an error that makes no file, and a file that
// is not an owner store of user version 2 matches ErrSchema.
func OpenReader(path string) (*Reader, error) { return sqlite.OpenReader(path) }

// The sentinels of the store's lock, its reads and its commit at an expected seq, of package sqlite. Each holds the
// error of its package.
var (
	ErrHeld   = sqlite.ErrHeld   // Open, and Open with Create, of a store that another owner holds
	ErrNested = sqlite.ErrNested // a read of the store, or of a Reader, from the callback of another read of it
	ErrSeq    = sqlite.ErrSeq    // Store.CommitAt at a seq other than the store's seq plus one
)
