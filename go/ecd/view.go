package ecd

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

	eid "github.com/fiberfx/ecd-id/go"
)

// ErrView is answered by a read of a View after the callback of RunView that received it returned.
var ErrView = errors.New("ecd: view used after its callback returned")

// Snapshot is one read transaction of a store at one seq: what a View wraps. A store implements it over its own read
// transaction and hands it to RunView; a caller reads it only through the View. A commit that lands while the
// snapshot is open changes nothing it answers: every read answers the values at Seq. Each read reads the store, never
// an engine, so it answers a kind that an engine holds Cold, and a body. A read callback's error is returned
// unchanged, never wrapped, and stops the read. A source that a read hands to its callback is valid only until the
// callback returns.
type Snapshot interface {
	// Seq returns the store's seq at which the snapshot reads.
	Seq() uint64
	// Rows calls f once with a RowSource of the stored values of the entities ids of kind k, in eid order, then CID
	// order. The View hands it ids sorted in byte order, with no repeat, all of kind k, in a slice of its own. An
	// entity that is not alive yields no row, and one alive with no component value its presence row (see Row).
	Rows(k Kind, ids []eid.ID, f func(src RowSource) error) error
	// Scan calls f once with a RowSource of the stored values of component c of the entities of kind k whose eid is
	// above after, in eid order: one row for each entity that holds c. The View hands it the zero after, which starts
	// at the first eid of k, or an after of kind k. A destroyed entity holds no value and yields no row. A kind or
	// component of which the store holds no value yields no row and answers nil.
	Scan(k Kind, c CID, after eid.ID, f func(src RowSource) error) error
	// Log calls f with each committed deed whose seq is in (after, Seq()], in seq order, then ord order, with the
	// deed's commit time in Unix milliseconds, 0 when the store does not know it; every deed of one seq has the same
	// time. A deed whose body is malformed is an error that matches ErrDeed.
	Log(after uint64, f func(seq uint64, ms int64, d Deed) error) error
	// Body appends the stored value of component c of entity id to dst and returns the extended slice and true. An
	// entity that holds no value of c, which includes an entity that is not alive, answers dst and false. A value of
	// length 0, as a tag's, appends nothing and answers true.
	Body(id eid.ID, c CID, dst []byte) ([]byte, bool, error)
}

// View is one read transaction of a store at one seq, as the callback of a store's View receives it: Rows, Scan, Log
// and Body answer the values at Seq, whatever commits while the view is open. A View is valid only until the
// callback that received it returns; a read after that answers ErrView. Every read returns its callback's error
// unchanged, never wrapped. Generated code reads entities and bodies through a View with no import of a store.
type View struct {
	s    Snapshot
	seq  uint64
	done atomic.Bool // set when the callback of RunView has returned
}

// RunView calls f with a View over s and returns f's error unchanged, never wrapped. A store calls it inside its
// read transaction and ends the transaction after RunView returns. When f returns, or panics, the view is marked
// done, so a read of it that f kept answers ErrView and never reaches s.
func RunView(s Snapshot, f func(v *View) error) error {
	v := &View{s: s, seq: s.Seq()}
	defer v.done.Store(true)
	return f(v)
}

// Seq returns the store's seq at which the view reads. It answers the same seq after the view's callback returned.
func (v *View) Seq() uint64 { return v.seq }

// Rows calls f once with a RowSource of the stored values of the entities ids of kind k, in eid order, then CID
// order. ids may be in any order and may repeat, and Rows does not change them. An eid of another kind than k is an
// error before f is called. An entity that is not alive in the store yields no row, and one alive with no component
// value its presence row (see Row). The source is valid only until f returns. An error of f is returned unchanged.
func (v *View) Rows(k Kind, ids []eid.ID, f func(src RowSource) error) error {
	if v.done.Load() {
		return ErrView
	}
	for _, id := range ids {
		if KindOf(id) != k {
			return fmt.Errorf("ecd: view rows: eid %v is of kind %v, not %v", id, KindOf(id), k)
		}
	}
	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b eid.ID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	return v.s.Rows(k, ids, f)
}

// Scan calls f once with a RowSource of the stored values of component c of the entities of kind k whose eid is above
// after, in eid order: one row for each entity that holds c. The zero after starts at the first eid of k; an after
// of another kind is an error before f is called. A destroyed entity holds no value and yields no row. Scan reads no
// catalog: a kind or component of which the store holds no value yields no row and answers nil. A commit lands, and
// the scan still yields the values at the view's seq. The source is valid only until f returns. An error of f is
// returned unchanged.
func (v *View) Scan(k Kind, c CID, after eid.ID, f func(src RowSource) error) error {
	if v.done.Load() {
		return ErrView
	}
	if after != (eid.ID{}) && KindOf(after) != k {
		return fmt.Errorf("ecd: view scan: eid %v is of kind %v, not %v", after, KindOf(after), k)
	}
	return v.s.Scan(k, c, after, f)
}

// Log calls f with each committed deed whose seq is above after and at most the view's seq, in seq order, then ord
// order, with the deed's commit time in Unix milliseconds (ms), 0 when the store does not know it; every deed of one
// seq has the same time. A deed committed while the view is open is not yielded. An error of f stops and is
// returned unchanged; a malformed deed body is an error that matches ErrDeed.
func (v *View) Log(after uint64, f func(seq uint64, ms int64, d Deed) error) error {
	if v.done.Load() {
		return ErrView
	}
	return v.s.Log(after, f)
}

// Body appends the stored value of component c of entity id to dst and returns the extended slice and true. An
// entity that holds no value of c, which includes an entity that is not alive, answers dst and false. A value of
// length 0, as a tag's, appends nothing and answers true. Body reads no catalog: it answers the value of any
// component, and it is how a host reads a body, the value of any length that the store holds whole and no engine
// holds.
func (v *View) Body(id eid.ID, c CID, dst []byte) ([]byte, bool, error) {
	if v.done.Load() {
		return dst, false, ErrView
	}
	return v.s.Body(id, c, dst)
}
