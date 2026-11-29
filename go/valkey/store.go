package valkey

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// ErrFormat is matched by Open of a store whose meta format is not ecr-valkey/1, whose meta, id or catalog record is
// missing, or whose catalog record or identity it cannot read. Open creates, repairs and migrates nothing.
var ErrFormat = errors.New("valkey: not a store of format " + metaFormat)

// ErrServer is matched by Create and Open on a server the store does not admit: one below Valkey 9.2.0, whose EXEC
// has no conditions, or one without AOF (aof_enabled:0), on which no commit can be synced (RUL-0440 item 4).
var ErrServer = errors.New("valkey: a server the store does not admit")

// errNotBuilt is the error of a method whose body a later car of rung 37 writes.
var errNotBuilt = errors.New("valkey: not built yet")

// Options tunes Create and Open. The zero value is the defaults.
type Options struct {
	// Lease is the owner lease: how long the owner's token outlives the owner's last renewal, so that the next Open
	// of a store whose owner died succeeds within one lease. The store renews it every third of a lease. 0 is
	// DefaultLease; a lease below 30 ms is refused.
	Lease time.Duration
	// Bound is how long a command waits for its reply once it was handed to the server; 0 is half the lease, at most
	// 10 s. It must be at least 10 ms and below Lease.
	Bound time.Duration
}

// DefaultLease is the owner lease of Options' zero value.
const DefaultLease = 10 * time.Second

// minLease is the shortest lease Options admits: a renewal every third of it still has 10 ms.
const minLease = 30 * time.Millisecond

// Store is an owner store on one Valkey server, under the keys of one instance. It holds the owner lease from Create
// or Open to Close and is used on the owner goroutine; its lease renewal runs on a goroutine of its own.
type Store struct {
	c     *client // the client of the server: views and reads take connections of it
	w     *writer // the owner's dedicated connection: the lease, a commit's reads, its MULTI/EXEC and WAITAOF
	k     keys    // the instance's keys
	name  string  // the name the store was created under; its name pointer holds inst
	inst  string  // the instance: 32 lower-case hex characters
	token string  // the owner's token in own: 32 lower-case hex characters
	lease time.Duration

	rec ecd.CatalogRecord // the catalog's record, written at Create and read from cat at Open
	id  store.Identity    // the identity, drawn at Create and read from id at Open

	closed atomic.Bool // Close has run: the guard of store.ErrClosed
	busy   atomic.Bool // a view or a Hydrate runs: the guard of store.ErrNested (car D)

	mu  sync.Mutex
	bad error // the cause that poisoned the store, nil while it is sound; it matches store.ErrUnconfirmed or store.ErrHeld

	stop chan struct{} // closed by Close: ends the lease renewal
	done chan struct{} // closed when the lease renewal has ended
}

// The Store is a store of package store that commits at a named seq and answers its identity; its durability class
// is D2.
var (
	_ store.Store      = (*Store)(nil)
	_ store.Importer   = (*Store)(nil)
	_ store.Identified = (*Store)(nil)
)

// Catalog answers the catalog's record that Create wrote in cat and Open read and validated, its components in CID
// order. The slice is the caller's: a change to it changes nothing the store answers.
func (s *Store) Catalog() ecd.CatalogRecord {
	return ecd.CatalogRecord{Components: slices.Clone(s.rec.Components)}
}

// Identity answers the store's identity, its store id and its lineage, that Create drew and wrote in id and Open
// read; it stays the same across every Open of the store.
func (s *Store) Identity() store.Identity { return s.id }

// Class answers store.D2: a deed that Commit answered ecd.Committed is in the server's AOF and synced to its storage,
// since Commit answers Committed only on WAITAOF answering local 1 on the owner's connection, and Open refuses a
// server without AOF.
func (s *Store) Class() store.Class { return store.D2 }

// Close ends the lease renewal, releases the owner lease when the store still holds it (a guarded EXEC that deletes
// own only while it holds the token), then closes the owner's connection and the client. A second Close returns nil;
// every other call after Close answers an error that matches store.ErrClosed.
func (s *Store) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	close(s.stop)
	<-s.done
	var err error
	if s.poisoned() == nil {
		err = release(context.Background(), s.w, s.k, s.token)
	}
	s.w.close()
	s.c.close()
	return err
}

// usable answers nil while the store is open and sound; after Close an error that matches store.ErrClosed, and once
// poisoned an error that wraps the cause, which matches store.ErrUnconfirmed or store.ErrHeld. op names the call.
func (s *Store) usable(op string) error {
	if s.closed.Load() {
		return fmt.Errorf("valkey: %s: %w", op, store.ErrClosed)
	}
	if bad := s.poisoned(); bad != nil {
		return fmt.Errorf("valkey: %s: refused until the store is reopened: %w", op, bad)
	}
	return nil
}

// poisoned answers the cause that poisoned the store, or nil.
func (s *Store) poisoned() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bad
}

// poison keeps cause, unless an earlier cause poisoned the store already: every later Commit and CommitAt answers
// usable's error, and Close leaves the lease to expire. cause matches store.ErrUnconfirmed when a commit's outcome is
// unknown, and store.ErrHeld when the store lost its lease.
func (s *Store) poison(cause error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bad == nil {
		s.bad = cause
	}
}

// unconfirmed answers the seam's error for an error of a send: an error whose pipeline was handed over and lost a
// reply (errUnconfirmed), or ran in part (errPartial), also matches store.ErrUnconfirmed; any other is returned as
// it is.
func unconfirmed(err error) error {
	if errors.Is(err, errUnconfirmed) || errors.Is(err, errPartial) {
		return &wrapped{store.ErrUnconfirmed, err}
	}
	return err
}

// isNotSent reports whether err is the error of a send that handed nothing over: a definite no-op.
func isNotSent(err error) bool { return errors.Is(err, errNotSent) }

// isDiscarded reports whether err is the error of a send whose EXEC answered Null or EXECABORT: a definite no-op.
func isDiscarded(err error) bool { return errors.Is(err, errDiscarded) }

// Commit is car C's (rung 37): it answers every deed ecd.Unknown and errNotBuilt.
func (s *Store) Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (uint64, error) {
	for i := range out {
		out[i] = ecd.Unknown
	}
	return 0, fmt.Errorf("valkey: commit: car C: %w", errNotBuilt)
}

// CommitAt is car C's (rung 37): it answers every deed ecd.Unknown and errNotBuilt.
func (s *Store) CommitAt(ctx context.Context, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (uint64, error) {
	for i := range out {
		out[i] = ecd.Unknown
	}
	return 0, fmt.Errorf("valkey: commit at: car C: %w", errNotBuilt)
}

// View is car D's (rung 37): it answers errNotBuilt.
func (s *Store) View(ctx context.Context, f func(v *ecd.View) error) error {
	return fmt.Errorf("valkey: view: car D: %w", errNotBuilt)
}

// Hydrate is car D's (rung 37): it answers errNotBuilt.
func (s *Store) Hydrate(ctx context.Context, e ecd.Engine, cat *ecd.Catalog) (uint64, error) {
	return 0, fmt.Errorf("valkey: hydrate: car D: %w", errNotBuilt)
}
