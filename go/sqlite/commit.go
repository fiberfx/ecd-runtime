package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// sqlSeq is the store's seq: the highest committed deed.seq, or 0. Commit and Hydrate read it.
const sqlSeq = `SELECT coalesce(max(seq), 0) FROM deed`

// The statements of a deed and its ops. In each, ?1 is an eid. In sqlDeed, ?5 and ?6 are the deed's trace id and
// span id, which bind NULL for the zero values.
const sqlDeed = `INSERT INTO deed (id, seq, ord, at, trace_id, span_id) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
ON CONFLICT (id) DO NOTHING`

const sqlBody = `INSERT INTO deed_body (id, body) VALUES (?1, ?2)`

const sqlSpawn = `INSERT INTO entity (id, seq) VALUES (?1, ?2) ON CONFLICT DO NOTHING`

const sqlTouch = `UPDATE entity SET seq = ?2 WHERE id = ?1 AND gone IS NULL`

const sqlSet = `INSERT INTO state (id, cid, value, seq) VALUES (?1, ?2, ?3, ?4)
ON CONFLICT (id, cid) DO UPDATE SET value = excluded.value, seq = excluded.seq`

const sqlUnset = `DELETE FROM state WHERE id = ?1 AND cid = ?2`

const sqlGone = `UPDATE entity SET gone = ?2, seq = ?2 WHERE id = ?1 AND gone IS NULL`

const sqlClear = `DELETE FROM state WHERE id = ?1`

// Commit commits the deeds of one flush in one SQLite transaction, begun BEGIN IMMEDIATE, and writes one outcome
// per deed into out, whose length must equal the length of deeds. Each deed runs in its own savepoint, in slice
// order: its deed row, its body, then its ops in list order. A deed whose eid is committed is answered
// ecd.Conflict; a deed with an op the store's state refuses is answered ecd.Refused; both are rolled back to their
// savepoint and leave nothing. Commit returns the transaction's seq, the store's seq plus one, or 0 with the
// transaction rolled back when no deed committed. A SQL error before the COMMIT rolls the transaction back, answers
// every deed ecd.Unknown and returns 0 and the error; a busy store's matches store.ErrBusy. A ctx done before the
// COMMIT rolls the transaction back, answers every deed ecd.Unknown and returns 0 and an error that matches ctx.Err();
// once the COMMIT succeeded, Commit returns the seq and nil whatever ctx says. A ctx done after the last check but
// before database/sql sends the COMMIT, which Tx.Commit answers with ctx's error or sql.ErrTxDone, is a ctx done
// before the COMMIT. An error of a COMMIT sent, as an I/O error, answers every deed ecd.Unknown and returns 0 and an
// error that matches store.ErrUnconfirmed beside what it matches otherwise (store.ErrBusy, ctx.Err()): the deeds may
// have committed, and the store is poisoned. A
// poisoned store refuses every later Commit and CommitAt before any SQL, answering every deed ecd.Unknown and an error
// that matches store.ErrUnconfirmed, until it is closed and opened again; a view of the store opened again settles
// each deed by its eid, in Log at its seq or absent. On ErrUnconfirmed the host closes the store and opens it again,
// by a new Open, or by ecr.OpenStore and a new ecr.Open over it, and settles each deed through that store's view; an
// owner loop over the poisoned store restarts to settle. Commit keeps no deed and no value after it returns. Commit
// runs on the writer, so a Commit from the callback of a view succeeds, and the view goes on answering the values at
// its seq.
func (s *Store) Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (seq uint64, err error) {
	return s.commitIf(ctx, false, 0, 0, deeds, out)
}

// CommitAt commits as Commit does, only at the seq want and with the commit time ms, in Unix milliseconds, which
// deed.at keeps and Log yields for every deed of the transaction: an ms of 0 means now, the time Commit stamps, and
// any other value is stored as given. Inside the transaction, before any deed is written, a store whose seq plus one
// is not want refuses with an error that matches store.ErrSeq, rolls back and commits nothing, and every deed is
// answered ecd.Unknown, as on any error of Commit; the error names want and the store's next seq, and says which seq
// is missing, that want is already committed, or that no transaction has seq 0, in the words of go/store/mem. A want
// of 0 is always refused. With no deed CommitAt returns 0 and nil, as Commit does, and claims no seq. So a replay of
// a view's Log into a new store, one CommitAt per seq with the deeds and the commit time of that seq, keeps each
// deed's seq and time, and a seq missing from the replay, or a group whose every deed is refused, stops it at the
// next CommitAt instead of shifting every later deed. An error of its COMMIT matches store.ErrUnconfirmed and poisons
// the store, and a poisoned store refuses it, as for Commit; the host then closes the store and opens it again, as
// Commit says, and settles each deed by its eid before it goes on. CommitAt implements store.Importer.
func (s *Store) CommitAt(ctx context.Context, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (seq uint64, err error) {
	return s.commitIf(ctx, true, want, ms, deeds, out)
}

// commitIf is Commit, and CommitAt when expect is true; ms is the commit time, 0 for now. Every error of the
// transaction passes through medium, the one wrapper of the store's errors: Commit takes no callback, so each is the
// store's. An error seen while ctx is done matches ctx.Err() as well. The error of the COMMIT itself matches
// store.ErrUnconfirmed too and poisons the store (contract row L08), whose every later call is refused before any SQL
// until a new Open; an error before the COMMIT, or a COMMIT that database/sql did not send, committed nothing and
// poisons nothing.
func (s *Store) commitIf(ctx context.Context, expect bool, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (uint64, error) {
	if len(out) != len(deeds) {
		return 0, fmt.Errorf("sqlite: commit: %d outcomes for %d deeds", len(out), len(deeds))
	}
	if len(deeds) == 0 {
		return 0, nil
	}
	if s.closed.Load() {
		unknown(out)
		return 0, fmt.Errorf("sqlite: commit: %w", store.ErrClosed)
	}
	if s.poisoned.Load() {
		unknown(out)
		return 0, fmt.Errorf("sqlite: commit: poisoned by an unconfirmed COMMIT until the store is reopened: %w",
			store.ErrUnconfirmed)
	}
	seq, sent, err := s.commit(ctx, deeds, out, expect, want, ms)
	if err != nil {
		unknown(out)
		err = medium(err)
		if sent {
			s.poisoned.Store(true)
			err = fmt.Errorf("the COMMIT failed, and the deeds may have committed: %w: %w", store.ErrUnconfirmed, err)
		}
		if cerr := ctx.Err(); cerr != nil && !errors.Is(err, cerr) {
			return 0, fmt.Errorf("sqlite: commit: %w: %w", cerr, err)
		}
		return 0, fmt.Errorf("sqlite: commit: %w", err)
	}
	return seq, nil
}

// unknown answers every deed ecd.Unknown.
func unknown(out []ecd.Outcome) {
	for i := range out {
		out[i] = ecd.Unknown
	}
}

// seqError is the refusal of CommitAt at the seq want by a store whose next seq is next, a seq other than want: it
// matches store.ErrSeq and names want, the store's next seq and the seq that is missing, already committed or 0.
func seqError(want, next uint64) error {
	switch {
	case want == 0:
		return fmt.Errorf("CommitAt at seq 0: no transaction has seq 0, the store's next seq is %d: %w", next,
			store.ErrSeq)
	case want < next:
		return fmt.Errorf("CommitAt at seq %d: seq %d is already committed, the store's next seq is %d: %w", want,
			want, next, store.ErrSeq)
	}
	return fmt.Errorf("CommitAt at seq %d: seq %d is missing, since the store is at seq %d: %w", want, next, next-1,
		store.ErrSeq)
}

// commitTx sends the COMMIT of tx: the one seam between a transaction and its COMMIT, which a test replaces to inject
// a COMMIT that fails.
var commitTx = func(tx *sql.Tx) error { return tx.Commit() }

// commit runs the transaction of Commit, and refuses a transaction whose seq is not want when expect is true. Its
// deeds get the commit time ms, or the time now when ms is 0. Every error it returns but that refusal and ctx's is a
// SQL error. sent is true only with the error of a COMMIT sent, after which the deeds may have committed; with every
// other error, a COMMIT that database/sql did not send included, the transaction is rolled back. ctx is checked
// before BEGIN and before the COMMIT, and the transaction is begun with it, so database/sql rolls it back when ctx is
// done before the COMMIT.
func (s *Store) commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome, expect bool, want uint64,
	ms int64) (seq uint64, sent bool, err error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback() // after Commit or Rollback it changes nothing
	var prev uint64
	if err := tx.QueryRow(sqlSeq).Scan(&prev); err != nil {
		return 0, false, err
	}
	next := prev + 1
	if expect && next != want {
		return 0, false, seqError(want, next)
	}
	at := ms
	if at == 0 {
		at = time.Now().UnixMilli()
	}
	committed := 0
	for i := range deeds {
		if _, err := tx.Exec("SAVEPOINT deed"); err != nil {
			return 0, false, err
		}
		o, err := write(tx, &deeds[i], int64(next), at)
		if err != nil {
			return 0, false, err
		}
		out[i] = o
		if o == ecd.Committed {
			if _, err := tx.Exec("RELEASE deed"); err != nil {
				return 0, false, err
			}
			committed++
			continue
		}
		if _, err := tx.Exec("ROLLBACK TO deed"); err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec("RELEASE deed"); err != nil {
			return 0, false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err // the deferred Rollback ends the transaction
	}
	if committed == 0 {
		return 0, false, tx.Rollback()
	}
	if err := commitTx(tx); err != nil {
		return 0, !unsent(ctx, err), err // the COMMIT's own error, unless database/sql never sent it
	}
	return next, false, nil
}

// unsent reports whether err, the error of commitTx, is database/sql's refusal to send the COMMIT: Tx.Commit answers
// sql.ErrTxDone, or the error of tx's ctx, which is ctx's, when that ctx is done before it sends the COMMIT, and the
// transaction is rolled back. The driver's own COMMIT takes no ctx (modernc.org/sqlite runs it under
// context.Background()), so an error of a COMMIT sent never matches ctx's.
func unsent(ctx context.Context, err error) bool {
	return errors.Is(err, sql.ErrTxDone) || (ctx.Err() != nil && errors.Is(err, ctx.Err()))
}

// write writes one deed at seq and answers its outcome. Conflict and Refused each come from a statement that
// changed no row.
func write(tx *sql.Tx, d *ecd.Deed, seq, at int64) (ecd.Outcome, error) {
	ok, err := changed(tx.Exec(sqlDeed, d.ID[:], seq, int64(d.Ord), at, d.TraceID, d.SpanID))
	if err != nil {
		return 0, err
	}
	if !ok {
		return ecd.Conflict, nil
	}
	// The dst is not nil, so a deed with no op binds a body of length 0, never NULL.
	if _, err := tx.Exec(sqlBody, d.ID[:], ecd.AppendOps([]byte{}, d.Ops)); err != nil {
		return 0, err
	}
	for i := range d.Ops {
		ok, err := apply(tx, &d.Ops[i], seq)
		if err != nil {
			return 0, err
		}
		if !ok {
			return ecd.Refused, nil
		}
	}
	return ecd.Committed, nil
}

// apply writes one op at seq. It answers false when the store's state refuses the op: its first statement changed
// no row, or its code is not an op.
func apply(tx *sql.Tx, op *ecd.Op, seq int64) (bool, error) {
	id := op.Entity[:]
	switch op.Code {
	case ecd.OpSpawn:
		return changed(tx.Exec(sqlSpawn, id, seq))
	case ecd.OpSet:
		if ok, err := changed(tx.Exec(sqlTouch, id, seq)); !ok || err != nil {
			return false, err
		}
		_, err := tx.Exec(sqlSet, id, int64(op.CID), blob(op.Value), seq)
		return true, err
	case ecd.OpUnset:
		if ok, err := changed(tx.Exec(sqlTouch, id, seq)); !ok || err != nil {
			return false, err
		}
		_, err := tx.Exec(sqlUnset, id, int64(op.CID))
		return true, err
	case ecd.OpDestroy:
		if ok, err := changed(tx.Exec(sqlGone, id, seq)); !ok || err != nil {
			return false, err
		}
		_, err := tx.Exec(sqlClear, id)
		return true, err
	}
	return false, nil
}

// changed answers whether a statement changed a row.
func changed(r sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// blob binds a value of length 0, a tag or a nil value, as NULL.
func blob(v []byte) any {
	if len(v) == 0 {
		return nil
	}
	return v
}
