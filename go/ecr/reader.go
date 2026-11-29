package ecr

import (
	"context"

	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// Reader is the reader-only open of package sqlite: a standby server, or an agent that diagnoses an entity, reads an
// owner store while its owner holds it, and can never change it. Its View is the Store's: f receives a View of one
// read transaction at one seq, and f's error comes back unchanged. It has no Commit and no Hydrate. A Reader is used
// by one goroutine at a time, and a View made while another View of it runs answers ErrNested.
type Reader = sqlite.Reader

// OpenReader is sqlite.OpenReader: it opens the store at path to read only, beside an owner that holds it. It takes no
// lock and never creates, repairs or migrates a file: a missing path is an error that makes no file, and a file that
// is not an owner store of user version 3 or 2 matches ErrSchema. A store of user version 2, which OpenStore refuses,
// reads as one of version 3, so a rebuild reads it through a Reader. ctx bounds the open; a ctx that is done fails it
// with an error that matches ctx.Err().
func OpenReader(ctx context.Context, path string) (*Reader, error) {
	return sqlite.OpenReader(ctx, path)
}

// The sentinels of package store, which every store matches: of its lock, its views, its commit at an expected seq,
// a rebuild, its Close, its medium and an unconfirmed commit. Each holds the error of package store.
var (
	ErrHeld        = store.ErrHeld        // OpenStore and CreateStore of a store that another owner holds
	ErrNested      = store.ErrNested      // a View or a Hydrate from the callback of a View of the same store
	ErrSeq         = store.ErrSeq         // Store.CommitAt at a seq other than the store's seq plus one
	ErrReplay      = store.ErrReplay      // ecr.Rebuild of a deed that the new store answered other than Committed
	ErrExist       = store.ErrExist       // CreateStore of a path at which anything exists
	ErrClosed      = store.ErrClosed      // a call of a Store or a Reader after its Close
	ErrBusy        = store.ErrBusy        // a call that SQLite answered busy under another connection's lock
	ErrUnconfirmed = store.ErrUnconfirmed // an unconfirmed Commit, and every later Commit until a reopen
)
