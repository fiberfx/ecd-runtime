package rt

import (
	"context"
	"errors"
	"fmt"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// Result is the answer of a flush that reached the store.
type Result struct {
	Seq      uint64        // the seq of the committed transaction; 0 when no deed was committed
	Deeds    []eid.ID      // the eid of each deed, in ord order
	Outcomes []ecd.Outcome // the outcome of each deed, in ord order
	// Committed holds the deeds answered Committed, in ord order, each with its ord, its trace id, its span id and its
	// ops, as the store keeps them: what Store.Log of the store of package sqlite returns for Seq. It holds no deed
	// answered Conflict, Refused or Unknown, and it is nil when Seq is 0. The deeds are those that the flush applied to
	// the engine, and the Runtime keeps none of them, so the host owns them.
	Committed []ecd.Deed

	spawns []spawnSet // the spawns of each deed, in ord order, which Spawned reads
}

// Flush turns the buffers that hold a record into deeds, commits them in one store transaction and applies the
// committed ones to the engine, in the steps and the order that the package comment states. It runs on the owner
// goroutine with no system running.
//
// With no record it returns the zero Result and nil, whatever ctx says. ctx bounds the flush up to the commit: a ctx
// error seen before the resolve step or just before the commit, or an error of the Committer that matches ctx.Err(),
// returns the zero Result and an error that names each stage with the number of records kept and matches ctx.Err().
// The buffers keep every record, Pending names them and the next Flush commits them; the eids minted for them are
// burnt, which is harmless. Once the store committed, the apply runs to its end whatever ctx says (E7). An owner loop
// that must not be interrupted passes context.WithoutCancel(ctx).
//
// Any other refusal of the resolve, mint, check or commit step returns the zero Result and an error that names each
// stage with the number of records dropped and matches its cause: ErrRef, the Minter's error, ecd.ErrKind, ecd.ErrOp
// or the Committer's error; every buffer that held a record is empty when Flush returns. An error of Apply is returned
// unchanged beside the Result, and every buffer that held a record is empty after a commit.
//
// The resolve step also refuses a SetRef record with ErrRef, naming the record and its component, when its target is
// not an entity of its buffer as SetRef states, or its component is not eid-typed. The build step writes the eid of a
// SetRef's target as the value of its op: the eid minted for the spawn of a placeholder, or the eid of an entity that
// exists.
//
// In a build with the tag ecrdebug, the first call of Flush makes its goroutine the owner of the Runtime, and a later
// call from another goroutine returns the zero Result and an error that matches ecd.ErrOwner, with every buffer as it
// was. The check is by goroutine, not by overlap: a Runtime handed on to another goroutine after its first Flush answers
// ErrOwner there too, and so does a Flush in a subtest after the test flushed. Without the tag no check runs.
func (r *Runtime) Flush(ctx context.Context) (Result, error) {
	if err := r.own.claim("Flush"); err != nil {
		return Result{}, err
	}
	bufs := r.collect()
	if len(bufs) == 0 {
		return Result{}, nil
	}
	if err := ctx.Err(); err != nil {
		return Result{}, kept(bufs, err)
	}
	if err := r.resolve(bufs); err != nil {
		return Result{}, dropped(bufs, err)
	}
	deeds, sets, err := r.build(bufs)
	if err != nil {
		return Result{}, dropped(bufs, err)
	}
	seq, out, err := r.commit(ctx, bufs, deeds)
	if err != nil {
		return Result{}, err
	}
	emptyAll(bufs)
	return r.apply(seq, deeds, out, sets)
}

// collect is step 1 of a flush: the buffers that hold a record, in flush order.
func (r *Runtime) collect() []*Buffer {
	var bufs []*Buffer
	for _, name := range r.order {
		b := r.byName[name]
		if b.Len() > 0 {
			bufs = append(bufs, b)
		}
	}
	return bufs
}

// resolve is step 2 of a flush, before any mint or change: it refuses, with an error that matches ErrRef, the first
// record whose Ref is the zero Ref or a placeholder that another buffer or an earlier flush issued, and the first
// SetRef record that does not resolve. It returns nil when every record of bufs resolves.
func (r *Runtime) resolve(bufs []*Buffer) error {
	for _, b := range bufs {
		for i, rec := range b.recs {
			if rec.ref.buf == nil {
				if rec.ref.id == (eid.ID{}) {
					return fmt.Errorf("rt: system %q record %d: %w", b.name, i, ErrRef)
				}
				continue
			}
			if rec.ref.buf != b || rec.ref.epoch != b.epoch {
				return fmt.Errorf("rt: system %q record %d: %w", b.name, i, ErrRef)
			}
		}
		if b.links > 0 {
			if err := r.index.links(b); err != nil {
				return err
			}
		}
	}
	return nil
}

// build is steps 3 to 5 of a flush: it mints in flush order, builds one deed per buffer with its ord and the spawns
// of each deed, and checks the deeds against the catalog. It returns the Minter's error, an error that matches
// ecd.ErrKind for a spawn eid of another kind, or the check's refusal.
func (r *Runtime) build(bufs []*Buffer) ([]ecd.Deed, []spawnSet, error) {
	deeds := make([]ecd.Deed, len(bufs))
	sets := make([]spawnSet, len(bufs))
	for ord, b := range bufs {
		deedID, err := r.minter.Mint(r.deedKind)
		if err != nil {
			return nil, nil, fmt.Errorf("rt: system %q deed: %w", b.name, err)
		}
		spawned := make([]eid.ID, 0, b.spawns)
		for i, rec := range b.recs {
			if rec.code != ecd.OpSpawn {
				continue
			}
			id, err := r.minter.Mint(rec.kind.Kind)
			if err != nil {
				return nil, nil, fmt.Errorf("rt: system %q record %d: %w", b.name, i, err)
			}
			if got := ecd.KindOf(id); got != rec.kind {
				return nil, nil, fmt.Errorf("rt: system %q record %d: minted kind %v, spawn kind %v: %w",
					b.name, i, got, rec.kind, ecd.ErrKind)
			}
			spawned = append(spawned, id)
		}
		ops := make([]ecd.Op, len(b.recs))
		for i, rec := range b.recs {
			e := rec.ref.id
			if rec.ref.buf != nil {
				e = spawned[rec.ref.n]
			}
			v := rec.val
			if rec.link {
				to := rec.to.id
				if rec.to.buf != nil {
					to = spawned[rec.to.n]
				}
				v = append(make([]byte, 0, len(to)), to[:]...)
			}
			ops[i] = ecd.Op{Code: rec.code, Entity: e, CID: rec.cid, Value: v}
		}
		deeds[ord] = ecd.Deed{ID: deedID, Ord: uint32(ord), TraceID: b.trace, SpanID: b.span, Ops: ops}
		sets[ord] = spawnSet{buf: b, epoch: b.epoch, ord: ord, ids: spawned}
	}
	if err := r.index.check(deeds); err != nil {
		return nil, nil, err
	}
	return deeds, sets, nil
}

// commit is step 6 of a flush: it commits deeds in one store transaction through the Committer and returns the seq
// and one outcome per deed. A ctx error seen just before the call, or a Commit error that matches ctx.Err(), is
// refused by kept; any other Commit error is refused by dropped. The error it returns is the refusal, formed.
func (r *Runtime) commit(ctx context.Context, bufs []*Buffer, deeds []ecd.Deed) (uint64, []ecd.Outcome, error) {
	if cause := ctx.Err(); cause != nil {
		return 0, nil, kept(bufs, cause)
	}
	out := make([]ecd.Outcome, len(deeds))
	seq, err := r.committer.Commit(ctx, deeds, out)
	if err != nil {
		err = fmt.Errorf("rt: commit: %w", err)
		if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
			return 0, nil, kept(bufs, err)
		}
		return 0, nil, dropped(bufs, err)
	}
	return seq, out, nil
}

// apply is step 7 of a flush, after the commit: it builds the Result of the transaction at seq and applies the deeds
// answered Committed to the engine in one Apply, with none committed no Apply. It takes no context: once the store
// committed, the engine reaches the seq (E7). An error of Apply is returned unchanged beside the Result.
func (r *Runtime) apply(seq uint64, deeds []ecd.Deed, out []ecd.Outcome, sets []spawnSet) (Result, error) {
	res := Result{Seq: seq, Deeds: make([]eid.ID, len(deeds)), Outcomes: out, spawns: sets}
	committed := make([]ecd.Deed, 0, len(deeds))
	for i := range deeds {
		res.Deeds[i] = deeds[i].ID
		if out[i] == ecd.Committed {
			committed = append(committed, deeds[i])
		}
	}
	if len(committed) == 0 {
		return res, nil
	}
	res.Committed = committed
	return res, r.engine.Apply(seq, committed)
}

// dropped is the refusal that drops the records of a flush: it wraps cause as refusal does and empties every buffer
// of bufs, so the placeholders they issued are refused afterwards.
func dropped(bufs []*Buffer, cause error) error {
	err := refusal("dropped", bufs, cause)
	emptyAll(bufs)
	return err
}

// kept is the refusal that keeps the records of a flush, for a cancel seen before the commit: it wraps cause as
// refusal does and leaves every buffer of bufs as it was, its records, its trace id and span id and its placeholders,
// for the next flush.
func kept(bufs []*Buffer, cause error) error {
	return refusal("kept", bufs, cause)
}

// refusal wraps cause with what a refused flush did with the records, dropped or kept: for each stage that holds a
// record, in stage order, the stage and the number of its records. bufs is the list that the flush collected, in
// flush order.
func refusal(what string, bufs []*Buffer, cause error) error {
	var list []byte
	for i := 0; i < len(bufs); {
		stage, n := bufs[i].stage, 0
		for ; i < len(bufs) && bufs[i].stage == stage; i++ {
			n += bufs[i].Len()
		}
		if len(list) > 0 {
			list = append(list, ", "...)
		}
		list = fmt.Appendf(list, "stage %d records %d", stage, n)
	}
	return fmt.Errorf("rt: flush refused: %s %s: %w", what, list, cause)
}

// emptyAll empties every buffer of bufs.
func emptyAll(bufs []*Buffer) {
	for _, b := range bufs {
		b.empty()
	}
}
