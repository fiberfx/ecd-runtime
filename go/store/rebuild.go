package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// Rebuild replays the deeds of src into dst, a new store that is an Importer, and returns the seq of the last
// transaction it committed, 0 when src yields no deed. It reads src(0, f) and copies each deed that src yields, its
// ops and their values, since a source may reuse its slices. It commits the deeds of one seq in one
// CommitAt(ctx, seq, ms, group, out) of dst, when the seq changes and after the last deed, so each deed keeps its
// eid, its seq, its Ord, its trace id and its span id, and each seq its commit time ms, which Rebuild passes through
// and CommitAt reads as now when it is 0.
//
// drops names the components to drop: every Set and Unset op of a CID in drops is skipped. A deed left with no op is
// kept, with its eid, its Ord and its trace, since dropping it could empty a seq. An entity left with no component
// value stays alive with no value, which a Hydrate of its kind refuses; Rebuild never destroys it to hide it.
//
// Before any commit, Rebuild refuses a dst that is not an Importer, a drop of CID 0 and a drop of a CID that
// dst.Catalog() declares. During the replay it refuses a Set or an Unset of a CID that dst.Catalog() does not declare
// and drops does not name, with an error that matches ErrCatalog and names the seq, the deed and the CID; a deed whose
// commit time differs from the time of the deeds before it of the same seq; and a deed that CommitAt answers other
// than ecd.Committed, with an error that matches ErrReplay and names the seq, the deed and the outcome. A refusal
// stops src. A gap in the seqs of src answers an error of CommitAt that matches ErrSeq and names the missing seq, a
// dst that is not empty one that matches ErrSeq and says the seq is already committed, and an error of src is
// returned wrapped. On an error the seq is that of the last transaction committed before it, 0 when none was, and
// dst keeps what was committed, so the caller discards dst.
func Rebuild(ctx context.Context, src DeedSource, dst Store, drops []ecd.CID) (seq uint64, err error) {
	im, ok := dst.(Importer)
	if !ok {
		return 0, fmt.Errorf("store: rebuild: the destination, a %T, is not a store.Importer", dst)
	}
	r := &replay{ctx: ctx, im: im, declared: map[ecd.CID]bool{}, dropped: map[ecd.CID]bool{}}
	for _, c := range dst.Catalog().Components {
		r.declared[c.CID] = true
	}
	for _, c := range drops {
		if c == 0 {
			return 0, errors.New("store: rebuild: a drop of component 0, which no catalog declares")
		}
		if r.declared[c] {
			return 0, fmt.Errorf("store: rebuild: a drop of component %d, which the destination's catalog declares", c)
		}
		r.dropped[c] = true
	}
	if err := src(0, r.add); err != nil {
		if r.err != nil {
			return r.last, r.err
		}
		return r.last, fmt.Errorf("store: rebuild: the source: %w", err)
	}
	if r.err != nil {
		return r.last, r.err
	}
	if err := r.flush(); err != nil {
		return r.last, err
	}
	return r.last, nil
}

// replay is the state of one Rebuild: the destination, the components its catalog declares and those dropped, the
// group of deeds of the seq being read with its commit time, the seq of the last transaction committed, and the
// refusal that stopped the source.
type replay struct {
	ctx      context.Context
	im       Importer
	declared map[ecd.CID]bool
	dropped  map[ecd.CID]bool
	seq      uint64
	ms       int64
	group    []ecd.Deed
	last     uint64
	err      error
}

// add takes one deed of the source: it commits the group before it when the deed's seq is another, then adds a copy
// of the deed, without the ops of a dropped component, to the group. It records a refusal in r.err.
func (r *replay) add(seq uint64, ms int64, d ecd.Deed) error {
	if r.err != nil {
		return r.err
	}
	if len(r.group) > 0 && seq != r.seq {
		if err := r.flush(); err != nil {
			return err
		}
	}
	if len(r.group) > 0 && ms != r.ms {
		return r.refuse(fmt.Errorf("store: rebuild: seq %d, deed %v: the commit time %d differs from %d, the time of "+
			"the deeds before it of the seq", seq, d.ID, ms, r.ms))
	}
	ops := make([]ecd.Op, 0, len(d.Ops))
	for _, op := range d.Ops {
		if op.Code == ecd.OpSet || op.Code == ecd.OpUnset {
			if r.dropped[op.CID] {
				continue
			}
			if !r.declared[op.CID] {
				return r.refuse(fmt.Errorf("store: rebuild: seq %d, deed %v: component %d is neither declared by the "+
					"destination's catalog nor dropped: %w", seq, d.ID, op.CID, ErrCatalog))
			}
		}
		op.Value = bytes.Clone(op.Value)
		ops = append(ops, op)
	}
	d.Ops = ops
	r.seq, r.ms = seq, ms
	r.group = append(r.group, d)
	return nil
}

// flush commits the group at its seq with its commit time and empties it. A group of which CommitAt answers a deed
// other than ecd.Committed is refused; a transaction it committed counts as the last, refused or not.
func (r *replay) flush() error {
	if len(r.group) == 0 {
		return nil
	}
	out := make([]ecd.Outcome, len(r.group))
	seq, err := r.im.CommitAt(r.ctx, r.seq, r.ms, r.group, out)
	if seq != 0 {
		r.last = seq
	}
	if err != nil {
		return r.refuse(fmt.Errorf("store: rebuild: seq %d: %w", r.seq, err))
	}
	for i, o := range out {
		if o != ecd.Committed {
			return r.refuse(fmt.Errorf("store: rebuild: seq %d, deed %v: answered %v, not Committed: %w", r.seq,
				r.group[i].ID, o, ErrReplay))
		}
	}
	r.group = r.group[:0]
	return nil
}

// refuse records err as the refusal that stops the replay and returns it.
func (r *replay) refuse(err error) error {
	r.err = err
	return err
}
