package store

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// The sentinels of the seam. A store's error matches one of them with errors.Is; a store wraps them with its own
// context and never wraps an error of a caller's callback.
var (
	// ErrHeld is matched by the open of a store whose ownership another owner holds, in this process or another.
	ErrHeld = errors.New("store: held by another owner")
	// ErrNested is matched by a View or a Hydrate made inside the callback of a View of the same store, and by a read
	// inside a view's callback that the store does not admit.
	ErrNested = errors.New("store: nested in a running view of the same store")
	// ErrSeq is matched by CommitAt when the seq the caller expects is not the seq of the transaction.
	ErrSeq = errors.New("store: commit at a seq other than the expected one")
	// ErrReplay is matched by Rebuild when the destination answers a replayed deed other than ecd.Committed.
	ErrReplay = errors.New("store: rebuild: a deed did not replay as Committed")
	// ErrExist is matched by the create of a store where a store, or anything else, already is.
	ErrExist = errors.New("store: store exists")
	// ErrClosed is matched by a call of a store or a reader after its Close.
	ErrClosed = errors.New("store: closed")
	// ErrBusy is matched by a call that the store's medium refused because another holder of it is busy, as SQLite's
	// busy result under another connection's lock. It names an error of the store, never one of a callback.
	ErrBusy = errors.New("store: busy")
	// ErrUnconfirmed is matched by a Commit or a CommitAt whose outcome the store cannot confirm, as on a lost reply,
	// short durability evidence or an I/O error on COMMIT: the deeds may have committed, and every deed answers
	// ecd.Unknown. The store then refuses every later Commit and CommitAt, with an error that matches ErrUnconfirmed,
	// until it is reopened; a view after the reopen settles each deed by its eid.
	ErrUnconfirmed = errors.New("store: commit unconfirmed")
	// ErrCatalog is matched by the error of Compare when a declared catalog differs from the record of the catalog
	// that a store was created with: a *CatalogError, which names each difference.
	ErrCatalog = errors.New("store: the catalog differs from the store's record")
)

// Viewer is what reads a store: one read transaction at one seq, handed to f as an ecd.View.
type Viewer interface {
	// View calls f once with a view of one read transaction at one seq and returns f's error unchanged, never
	// wrapped. ctx bounds the start of the transaction; the reads inside the view take no context. The view is valid
	// only until f returns. A commit that lands while f runs changes nothing the view answers, and the view never
	// blocks the writer. A View inside the callback of a View of the same store answers an error that matches
	// ErrNested at once.
	View(ctx context.Context, f func(v *ecd.View) error) error
}

// Reader is a store opened to read: a Viewer that holds resources until Close.
type Reader interface {
	Viewer
	// Close releases what the reader holds. A call after Close answers an error that matches ErrClosed.
	Close() error
}

// Store is an owner store: the record of the deeds of one host and of the state they built. It is owned from open to
// Close, so a second open of it answers ErrHeld; it is used on the owner goroutine.
type Store interface {
	Reader
	// Commit commits deeds in one transaction and writes one outcome per deed into out, whose length equals the
	// length of deeds. A deed whose eid is committed answers ecd.Conflict, and a deed with an op the store's state
	// refuses answers ecd.Refused; each leaves nothing. Commit returns the transaction's seq, the store's seq plus
	// one, or 0 when no deed committed, so the seq advances only when a deed commits. An error answers every deed
	// ecd.Unknown and commits nothing, except an error that matches ErrUnconfirmed: the deeds may have committed, the
	// store refuses every later Commit and CommitAt until it is reopened, and a view after the reopen settles each
	// deed by its eid. A ctx done before the transaction commits rolls it back and returns an error that matches
	// ctx.Err(). Commit keeps neither deeds nor any Op.Value after it returns.
	Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (seq uint64, err error)
	// Hydrate loads every All kind of cat into e from one read transaction, at one seq, and returns that seq. Each
	// kind loads whole or not at all: an error of a kind leaves e's state of that kind as it was. When cat has no All
	// kind and the seq is above 0, Hydrate calls e.Start with the seq. ctx is checked before the transaction begins
	// and between kinds. A Hydrate inside the callback of a View answers an error that matches ErrNested at once.
	Hydrate(ctx context.Context, e ecd.Engine, cat *ecd.Catalog) (seq uint64, err error)
	// Class returns the durability class of a deed that Commit answered ecd.Committed.
	Class() Class
	// Catalog returns the record of the catalog the store was created with, as ecd.Record made it at create: the
	// components sorted by CID, the same for the store's life. A store that keeps its data across Close reads and
	// validates the record at open. The record is the caller's: a change of it changes nothing the store answers.
	Catalog() ecd.CatalogRecord
}

// CatalogError is the error of Compare when a declared catalog differs from a store's record: Diffs holds every
// difference, as ecd.Diff answers them, in CID order. It matches ErrCatalog.
type CatalogError struct {
	Diffs []ecd.Difference
}

// Error returns the text of ErrCatalog, a colon and each difference as ecd.Difference names it, separated by "; ", as
// in `store: the catalog differs from the store's record: component 3 "score" resized 8 to 16; component 7 "note"
// dropped`.
func (e *CatalogError) Error() string {
	var b strings.Builder
	b.WriteString(ErrCatalog.Error())
	for i, d := range e.Diffs {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(d.String())
	}
	return b.String()
}

// Is reports whether target is ErrCatalog, so errors.Is matches a CatalogError with it.
func (e *CatalogError) Is(target error) bool { return target == ErrCatalog }

// Compare is the one comparison of a declared catalog with a store's record: it returns nil when ecd.Diff of
// s.Catalog() and ecd.Record(cat) answers no difference, and otherwise a *CatalogError of every difference, which
// matches ErrCatalog. Only the components count: a change of the kinds, their residency or budgets, or the queries
// is no difference. A host compares after the store opens and before it hydrates.
func Compare(s Store, cat *ecd.Catalog) error {
	if d := ecd.Diff(s.Catalog(), ecd.Record(cat)); len(d) > 0 {
		return &CatalogError{Diffs: d}
	}
	return nil
}

// Identity is a store's identity. StoreID is drawn at create and kept for good, a rebuild included; Lineage names
// the line of history the store's seqs belong to, drawn at create and drawn again when a rebuild, a restore or a
// takeover starts a new line. Both are 16 bytes from crypto/rand, opaque.
type Identity struct {
	StoreID [16]byte
	Lineage [16]byte
}

// String returns the store id and the lineage, each as 32 lower-case hex characters, separated by a slash.
func (id Identity) String() string {
	return hex.EncodeToString(id.StoreID[:]) + "/" + hex.EncodeToString(id.Lineage[:])
}

// Identified is a store that knows its identity: a capability that a caller finds by a type assertion on a Store.
// The token of an identity with a seq waits for a later rung.
type Identified interface {
	// Identity returns the store's identity: the same on every call and, for a store that keeps its data across
	// Close, after a reopen.
	Identity() Identity
}

// Importer is a store that commits at a seq the caller names and with the commit time the caller names: how a
// replay of a log into a new store keeps each deed's seq and time. A caller finds it by a type assertion on a Store.
type Importer interface {
	// CommitAt commits as Commit does, only at the seq want and with the commit time ms, in Unix milliseconds, which
	// Log then yields for every deed of the transaction; an ms of 0 means now, the time Commit stamps, and any other
	// value is kept as given. A store whose seq plus one is not want refuses with an error that matches ErrSeq,
	// commits nothing and answers every deed ecd.Unknown; the error names want and the store's next seq, and says
	// which seq is missing when want is above it, that want is already committed when it is below it, or that no
	// transaction has seq 0. A want of 0 is always refused. With no deed it returns 0 and nil and claims no seq. An
	// error answers every deed ecd.Unknown and commits nothing, except an error that matches ErrUnconfirmed, which
	// means for CommitAt what it means for Commit.
	CommitAt(ctx context.Context, want uint64, ms int64, deeds []ecd.Deed, out []ecd.Outcome) (uint64, error)
}

// DeedSource is a source of committed deeds, as a replay reads them: it calls f with each deed whose seq is above
// after, in seq order, then ord order, with the deed's seq and its commit time in Unix milliseconds (ms), 0 when the
// source does not know it, and stops at the first error of f, which it returns unchanged. The deed and its slices
// are valid only until f returns: a source may reuse them for the next deed. The Log method of an ecd.View is one,
// as the method value v.Log, valid while the view is.
type DeedSource func(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error

// Class is the durability class of a store: what has survived when Commit answers a deed ecd.Committed.
type Class uint8

// The durability classes, from the weakest. Committed at D0 means held in the process's memory, lost with the
// process; at D1, written to the operating system, so it survives the process and is lost with the host's power; at
// D2, synced to the host's storage, so it survives a power loss and is lost with that storage; at D3, committed
// locally as at D2, with its confirmation off the host to follow (a replication confirm, which arrives with its first
// implementer).
const (
	D0 Class = iota // memory
	D1              // OS cache
	D2              // local sync
	D3              // off-host
)

// String returns "D0", "D1", "D2" or "D3", and "class(N)" for a value N that names no class.
func (c Class) String() string {
	if c <= D3 {
		return "D" + strconv.Itoa(int(c))
	}
	return "class(" + strconv.Itoa(int(c)) + ")"
}
