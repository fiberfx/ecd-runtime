package valkey

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"

	"github.com/fiberfx/ecd-runtime/go/store"
)

// The owner lease. One owner holds a store: its token, 16 random bytes in hex, is in own, set by SET NX PX, so that a
// second Create or Open, in this process or another, finds it and answers store.ErrHeld. The owner renews it every
// third of a lease with SET IFEQ PX on its own connection, and a commit fences a stale owner at EXEC with IFEQ own
// (car C). A renewal that finds another token, or no token since the lease lapsed, poisons the store with an error
// that matches store.ErrHeld: it commits nothing more. A dead owner's lease expires, so the next Open succeeds within
// one lease.

// newToken draws 16 bytes from crypto/rand and answers them as 32 lower-case hex characters: an owner's token or an
// instance.
func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// leaseMS is a lease in whole milliseconds, as PX takes it.
func leaseMS(lease time.Duration) string { return strconv.FormatInt(lease.Milliseconds(), 10) }

// acquireCmd takes the lease for token when own is absent.
func acquireCmd(k keys, token string, lease time.Duration) []string {
	return []string{"SET", k.own(), token, "NX", "PX", leaseMS(lease)}
}

// renewCmd extends the lease of token while own holds token, and sets nothing otherwise. A commit may put it before
// its reads, in the same pipeline, and read its answer with renewed.
func renewCmd(k keys, token string, lease time.Duration) []string {
	return []string{"SET", k.own(), token, "IFEQ", token, "PX", leaseMS(lease)}
}

// held is the error that matches store.ErrHeld for the store under k, with what, formatted with a, saying why.
func held(k keys, what string, a ...any) error {
	return fmt.Errorf("valkey: %s: %s: %w", k.prefix(), fmt.Sprintf(what, a...), store.ErrHeld)
}

// acquire takes the lease of the store under k for token over w: SET own NX PX. A lease that another token holds
// answers an error that matches store.ErrHeld; an error of the send is returned as it is.
func acquire(ctx context.Context, w *writer, k keys, token string, lease time.Duration) error {
	r, err := w.send(ctx, pipeline{pre: [][]string{acquireCmd(k, token, lease)}})
	if err != nil {
		return err
	}
	return taken(k, r.pre[0])
}

// taken reads the answer of acquireCmd: nil for OK, an error that matches store.ErrHeld for Null (another token
// holds the lease), and the server's error otherwise.
func taken(k keys, res valkeygo.ValkeyResult) error {
	err := res.Error()
	switch {
	case valkeygo.IsValkeyNil(err):
		return held(k, "another owner holds the lease")
	case err != nil:
		return fmt.Errorf("valkey: %s: SET own NX: %w", k.prefix(), err)
	}
	return nil
}

// renewed reads the answer of renewCmd: nil for OK, an error that matches store.ErrHeld for Null (own holds another
// token, or none since the lease lapsed), and the server's error otherwise.
func renewed(k keys, res valkeygo.ValkeyResult) error {
	err := res.Error()
	switch {
	case valkeygo.IsValkeyNil(err):
		return held(k, "the owner's token is no longer in own: the lease was lost")
	case err != nil:
		return fmt.Errorf("valkey: %s: SET own IFEQ: %w", k.prefix(), err)
	}
	return nil
}

// release deletes own over w only while it holds token: MULTI, DEL own, EXEC IFEQ own token. A lease that lapsed or
// that another token holds is left as it is, without an error; an error of the send otherwise is returned.
func release(ctx context.Context, w *writer, k keys, token string) error {
	_, err := w.send(ctx, pipeline{tx: [][]string{{"DEL", k.own()}}, conds: []string{"IFEQ", k.own(), token}})
	if err != nil && !isDiscarded(err) {
		return fmt.Errorf("valkey: %s: release the lease: %w", k.prefix(), err)
	}
	return nil
}

// renew extends the store's lease. A lease lost poisons the store with an error that matches store.ErrHeld, and a
// send that lost its reply poisons it with that error; either is returned.
func (s *Store) renew(ctx context.Context) error {
	r, err := s.w.send(ctx, pipeline{pre: [][]string{renewCmd(s.k, s.token, s.lease)}})
	if err != nil {
		if !isNotSent(err) {
			s.poison(fmt.Errorf("valkey: %s: the lease's renewal: %w", s.k.prefix(), err))
		}
		return err
	}
	if err := renewed(s.k, r.pre[0]); err != nil {
		s.poison(err)
		return err
	}
	return nil
}

// keep renews the lease every third of a lease until stop is closed or a renewal fails, then closes done.
func (s *Store) keep() {
	defer close(s.done)
	t := time.NewTicker(s.lease / 3)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			if s.renew(context.Background()) != nil {
				return
			}
		}
	}
}
