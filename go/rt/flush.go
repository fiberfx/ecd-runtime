package rt

import (
	"fmt"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// Result is the answer of a flush that reached the store.
type Result struct {
	Seq      uint64    // the seq of the committed transaction; 0 when no deed was committed
	Deeds    []eid.ID  // the eid of each deed, in ord order
	Outcomes []Outcome // the outcome of each deed, in ord order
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
// With no record it returns the zero Result and nil. A refusal of the resolve, mint, check or commit step returns
// the zero Result and an error that names each stage with the number of records dropped and matches its cause:
// ErrRef, the Minter's error, ecd.ErrKind, ecd.ErrOp or the Committer's error. An error of Apply is returned
// unchanged beside the Result. Every buffer that held a record is empty when Flush returns, on every path.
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
func (r *Runtime) Flush() (Result, error) {
	if err := r.own.claim("Flush"); err != nil {
		return Result{}, err
	}
	var bufs []*Buffer
	for _, name := range r.order {
		b := r.byName[name]
		if b.Len() > 0 {
			bufs = append(bufs, b)
		}
	}
	if len(bufs) == 0 {
		return Result{}, nil
	}
	defer func() {
		for _, b := range bufs {
			b.empty()
		}
	}()

	// Resolve, before any mint or change.
	for _, b := range bufs {
		for i, rec := range b.recs {
			if rec.ref.buf == nil {
				if rec.ref.id == (eid.ID{}) {
					return Result{}, dropped(bufs, fmt.Errorf("rt: system %q record %d: %w", b.name, i, ErrRef))
				}
				continue
			}
			if rec.ref.buf != b || rec.ref.epoch != b.epoch {
				return Result{}, dropped(bufs, fmt.Errorf("rt: system %q record %d: %w", b.name, i, ErrRef))
			}
		}
		if b.links > 0 {
			if err := r.index.links(b); err != nil {
				return Result{}, dropped(bufs, err)
			}
		}
	}

	// Mint in flush order, and build one deed per buffer.
	deeds := make([]ecd.Deed, len(bufs))
	sets := make([]spawnSet, len(bufs))
	for ord, b := range bufs {
		deedID, err := r.minter.Mint(r.deedKind)
		if err != nil {
			return Result{}, dropped(bufs, fmt.Errorf("rt: system %q deed: %w", b.name, err))
		}
		spawned := make([]eid.ID, 0, b.spawns)
		for i, rec := range b.recs {
			if rec.code != ecd.OpSpawn {
				continue
			}
			id, err := r.minter.Mint(rec.kind.Kind)
			if err != nil {
				return Result{}, dropped(bufs, fmt.Errorf("rt: system %q record %d: %w", b.name, i, err))
			}
			if got := ecd.KindOf(id); got != rec.kind {
				return Result{}, dropped(bufs, fmt.Errorf("rt: system %q record %d: minted kind %v, spawn kind %v: %w",
					b.name, i, got, rec.kind, ecd.ErrKind))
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
		return Result{}, dropped(bufs, err)
	}

	out := make([]Outcome, len(deeds))
	seq, err := r.committer.Commit(deeds, out)
	if err != nil {
		return Result{}, dropped(bufs, fmt.Errorf("rt: commit: %w", err))
	}

	res := Result{Seq: seq, Deeds: make([]eid.ID, len(deeds)), Outcomes: out, spawns: sets}
	committed := make([]ecd.Deed, 0, len(deeds))
	for i := range deeds {
		res.Deeds[i] = deeds[i].ID
		if out[i] == Committed {
			committed = append(committed, deeds[i])
		}
	}
	if len(committed) == 0 {
		return res, nil
	}
	res.Committed = committed
	err = r.engine.Apply(seq, committed)
	return res, err
}

// dropped wraps cause with the records that a refused flush drops: for each stage that holds a record, in stage
// order, the stage and the number of its records. bufs is the list that the flush collected, in flush order.
func dropped(bufs []*Buffer, cause error) error {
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
	return fmt.Errorf("rt: flush refused: dropped %s: %w", list, cause)
}
