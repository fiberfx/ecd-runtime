package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// errInjected is the error of the COMMIT that the tests of contract row L08 inject through commitTx.
var errInjected = errors.New("injected: disk I/O error")

// swapCommit replaces commitTx with f. restore puts back the commitTx it replaced; t's cleanup calls it as well.
func swapCommit(t *testing.T, f func(tx *sql.Tx) error) (restore func()) {
	t.Helper()
	orig := commitTx
	restore = func() { commitTx = orig }
	t.Cleanup(restore)
	commitTx = f
	return restore
}

// failCommit replaces commitTx with a COMMIT that fails with errInjected: one that rolls the transaction back, so
// nothing commits, or, when land is true, one that commits and then fails, so the deeds commit while the store hears
// an error. restore puts the real COMMIT back; t's cleanup calls it as well.
func failCommit(t *testing.T, land bool) (restore func()) {
	t.Helper()
	return swapCommit(t, func(tx *sql.Tx) error {
		if land {
			if err := tx.Commit(); err != nil {
				return err
			}
		} else if err := tx.Rollback(); err != nil {
			return err
		}
		return errInjected
	})
}

// l08Store creates a store for one test and answers its path; t's cleanup closes it.
func l08Store(t *testing.T) (string, *Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "owner.db")
	s, err := Create(bg, path, oneCatalog())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return path, s
}

// l08Reopen closes s and opens the store at path again; t's cleanup closes the store opened.
func l08Reopen(t *testing.T, path string, s *Store) *Store {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatalf("Close of the poisoned store: %v", err)
	}
	s2, err := Open(bg, path)
	if err != nil {
		t.Fatalf("Open after Close: %v", err)
	}
	t.Cleanup(func() { s2.Close() })
	return s2
}

// l08Deed answers deed n of the tests: eid n, Ord n, and one op that spawns entity n, which no other deed spawns.
func l08Deed(n uint32) ecd.Deed {
	sys := eid.MustCode("tst")
	e, _ := eid.FromParts(sys, eid.MustCode("aaa"), 1795271400000, 1, n)
	d, _ := eid.FromParts(sys, eid.MustCode("ded"), 1795271400000, 1, n)
	return ecd.Deed{ID: d, Ord: n, Ops: []ecd.Op{{Code: ecd.OpSpawn, Entity: e}}}
}

// l08Log answers the log of s, read in one view, as the seq of each deed's eid.
func l08Log(t *testing.T, s *Store) map[eid.ID]uint64 {
	t.Helper()
	got := map[eid.ID]uint64{}
	err := s.View(bg, func(v *ecd.View) error {
		return v.Log(0, func(seq uint64, _ int64, d ecd.Deed) error {
			got[d.ID] = seq
			return nil
		})
	})
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	return got
}

// TestUnconfirmedCommit holds contract row L08 on the store, story 56's A3: a COMMIT that fails answers every deed
// ecd.Unknown and an error that matches store.ErrUnconfirmed and the COMMIT's own (R35-L1), and poisons the store,
// whose later Commit and CommitAt each answer the same and say so before any SQL, so that the real COMMIT, put back,
// is never reached and the file holds nothing of them (R35-L2). A new Open after Close is not poisoned and commits,
// and its view settles the deed by its eid: absent when the COMMIT rolled back, in the log at its seq when it
// committed before the error (R35-L3). Violating case: an error before the COMMIT, a ctx done before BEGIN, a
// CommitAt at the wrong seq inside the transaction, a ctx done after the last check that database/sql answers from
// Tx.Commit without sending the COMMIT, or a statement's error, rolls back and does not poison, so the next Commit
// commits (R35-L4). The subtests replace commitTx and run one after another, never in parallel.
func TestUnconfirmedCommit(t *testing.T) {
	t.Run("R35-L1", func(t *testing.T) {
		_, s := l08Store(t)
		failCommit(t, false)
		out := make([]ecd.Outcome, 2)
		seq, err := s.Commit(bg, []ecd.Deed{l08Deed(1), l08Deed(2)}, out)
		if seq != 0 || !errors.Is(err, store.ErrUnconfirmed) || !errors.Is(err, errInjected) {
			t.Errorf("Commit whose COMMIT failed: seq %d, %v; want 0 and an error that matches store.ErrUnconfirmed "+
				"and the COMMIT's error", seq, err)
		}
		for i, o := range out {
			if o != ecd.Unknown {
				t.Errorf("Commit whose COMMIT failed: deed %d answered %v; want unknown", i, o)
			}
		}
	})

	t.Run("R35-L2", func(t *testing.T) {
		path, s := l08Store(t)
		restore := failCommit(t, false)
		out := make([]ecd.Outcome, 1)
		if _, err := s.Commit(bg, []ecd.Deed{l08Deed(1)}, out); !errors.Is(err, store.ErrUnconfirmed) {
			t.Fatalf("Commit whose COMMIT failed: %v; want an error that matches store.ErrUnconfirmed", err)
		}
		restore() // the real COMMIT from here: a later call that reached it would commit
		for _, c := range []struct {
			call   string
			commit func(out []ecd.Outcome) (uint64, error)
		}{
			{"Commit", func(out []ecd.Outcome) (uint64, error) {
				return s.Commit(bg, []ecd.Deed{l08Deed(2)}, out)
			}},
			{"CommitAt", func(out []ecd.Outcome) (uint64, error) {
				return s.CommitAt(bg, 1, 0, []ecd.Deed{l08Deed(3)}, out)
			}},
		} {
			out := []ecd.Outcome{ecd.Committed}
			seq, err := c.commit(out)
			if seq != 0 || !errors.Is(err, store.ErrUnconfirmed) || !strings.Contains(err.Error(), "poisoned") ||
				!strings.Contains(err.Error(), "reopened") {
				t.Errorf("%s of the poisoned store: seq %d, %v; want 0 and an error that matches "+
					"store.ErrUnconfirmed and says the store is poisoned until it is reopened", c.call, seq, err)
			}
			if out[0] != ecd.Unknown {
				t.Errorf("%s of the poisoned store: the deed answered %v; want unknown", c.call, out[0])
			}
		}
		if got := l08Log(t, l08Reopen(t, path, s)); len(got) != 0 {
			t.Errorf("the log after the reopen: %v; want no deed, since every call after the poison ran no SQL", got)
		}
	})

	t.Run("R35-L3", func(t *testing.T) {
		for _, c := range []struct {
			name string
			land bool // the COMMIT commits, then fails
		}{{"rolled-back", false}, {"committed", true}} {
			t.Run(c.name, func(t *testing.T) {
				path, s := l08Store(t)
				out := make([]ecd.Outcome, 1)
				if seq, err := s.Commit(bg, []ecd.Deed{l08Deed(1)}, out); err != nil || seq != 1 {
					t.Fatalf("the first Commit: seq %d, %v; want 1", seq, err)
				}
				restore := failCommit(t, c.land)
				if _, err := s.Commit(bg, []ecd.Deed{l08Deed(2)}, out); !errors.Is(err, store.ErrUnconfirmed) {
					t.Fatalf("Commit whose COMMIT failed: %v; want an error that matches store.ErrUnconfirmed", err)
				}
				restore()
				s2 := l08Reopen(t, path, s)
				got := l08Log(t, s2)
				if seq, ok := got[l08Deed(1).ID]; !ok || seq != 1 {
					t.Errorf("the log after the reopen: deed 1 at seq %d, logged %v; want seq 1", seq, ok)
				}
				seq, ok := got[l08Deed(2).ID]
				if c.land && (!ok || seq != 2) {
					t.Errorf("the log after the reopen: deed 2 at seq %d, logged %v; want seq 2, since its COMMIT "+
						"committed before the error", seq, ok)
				}
				if !c.land && ok {
					t.Errorf("the log after the reopen: deed 2 at seq %d; want it absent, since its COMMIT rolled "+
						"back", seq)
				}
				next := uint64(2)
				if c.land {
					next = 3
				}
				if seq, err := s2.Commit(bg, []ecd.Deed{l08Deed(3)}, out); err != nil || seq != next ||
					out[0] != ecd.Committed {
					t.Errorf("Commit of the store opened again: seq %d, %v, %v; want seq %d, nil, committed: a new "+
						"Open is not poisoned", seq, err, out[0], next)
				}
			})
		}
	})

	t.Run("R35-L4", func(t *testing.T) {
		_, s := l08Store(t)
		out := make([]ecd.Outcome, 1)
		done, cancel := context.WithCancel(bg)
		cancel()
		if _, err := s.Commit(done, []ecd.Deed{l08Deed(1)}, out); !errors.Is(err, context.Canceled) ||
			errors.Is(err, store.ErrUnconfirmed) || out[0] != ecd.Unknown {
			t.Errorf("Commit with a ctx done before BEGIN: %v, %v; want unknown and an error that matches "+
				"context.Canceled and not store.ErrUnconfirmed", out[0], err)
		}
		if _, err := s.CommitAt(bg, 2, 0, []ecd.Deed{l08Deed(1)}, out); !errors.Is(err, store.ErrSeq) ||
			errors.Is(err, store.ErrUnconfirmed) {
			t.Errorf("CommitAt at the wrong seq: %v; want an error that matches store.ErrSeq and not "+
				"store.ErrUnconfirmed", err)
		}
		// A ctx done after the last check and before the COMMIT: database/sql's Tx.Commit answers ctx's error, or
		// sql.ErrTxDone once its watcher rolled the transaction back, and sends no COMMIT.
		late, cancelLate := context.WithCancel(bg)
		defer cancelLate()
		restore := swapCommit(t, func(tx *sql.Tx) error {
			cancelLate()
			return tx.Commit()
		})
		if _, err := s.Commit(late, []ecd.Deed{l08Deed(1)}, out); !errors.Is(err, context.Canceled) ||
			errors.Is(err, store.ErrUnconfirmed) || out[0] != ecd.Unknown {
			t.Errorf("Commit with a ctx done before the COMMIT was sent: %v, %v; want unknown and an error that "+
				"matches context.Canceled and not store.ErrUnconfirmed", out[0], err)
		}
		restore()
		// A statement's error inside the transaction: a TEMP trigger on the writer's one connection refuses the
		// deed's body.
		trigger := `CREATE TEMP TRIGGER refuse BEFORE INSERT ON deed_body BEGIN
SELECT RAISE(ABORT, 'injected: a statement error'); END`
		if _, err := s.w.Exec(trigger); err != nil {
			t.Fatalf("creating the trigger: %v", err)
		}
		if _, err := s.Commit(bg, []ecd.Deed{l08Deed(1)}, out); err == nil || errors.Is(err, store.ErrUnconfirmed) {
			t.Errorf("Commit whose statement failed: %v; want an error that does not match store.ErrUnconfirmed", err)
		}
		if _, err := s.w.Exec(`DROP TRIGGER temp.refuse`); err != nil {
			t.Fatalf("dropping the trigger: %v", err)
		}
		if seq, err := s.Commit(bg, []ecd.Deed{l08Deed(1)}, out); err != nil || seq != 1 || out[0] != ecd.Committed {
			t.Errorf("Commit after four errors before the COMMIT: seq %d, %v, %v; want seq 1, nil, committed: an "+
				"error before the COMMIT does not poison", seq, err, out[0])
		}
	})
}
