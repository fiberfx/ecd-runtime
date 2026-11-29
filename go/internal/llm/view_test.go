package llm_test

import (
	"errors"
	"maps"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/internal/llm"
)

// viewStore is a store of the stored values at one seq, for the generated reads over an ecd.View: view opens a
// snapshot of the values at the current seq and commit moves to the next seq. A snapshot copies the values when it
// opens, so a commit while it is open changes nothing that it answers.
type viewStore struct {
	seq   uint64
	state map[eid.ID]map[ecd.CID][]byte
}

// view calls f with a View over a snapshot of s at its seq, built by ecd.RunView, and returns f's error.
func (s *viewStore) view(f func(v *ecd.View) error) error {
	snap := &viewSnapshot{seq: s.seq, state: make(map[eid.ID]map[ecd.CID][]byte, len(s.state))}
	for id, vals := range s.state {
		snap.state[id] = maps.Clone(vals)
	}
	return ecd.RunView(snap, f)
}

// commit sets the values of set, destroys the entities gone and moves s to the next seq.
func (s *viewStore) commit(set map[eid.ID]map[ecd.CID][]byte, gone ...eid.ID) {
	for id, vals := range set {
		if s.state[id] == nil {
			s.state[id] = map[ecd.CID][]byte{}
		}
		maps.Copy(s.state[id], vals)
	}
	for _, id := range gone {
		delete(s.state, id)
	}
	s.seq++
}

// viewSnapshot is the ecd.Snapshot of a viewStore at one seq.
type viewSnapshot struct {
	seq   uint64
	state map[eid.ID]map[ecd.CID][]byte
}

var _ ecd.Snapshot = (*viewSnapshot)(nil)

func (s *viewSnapshot) Seq() uint64 { return s.seq }

// Rows answers the values of each entity of ids, which the View hands sorted and with no repeat, in CID order.
func (s *viewSnapshot) Rows(k ecd.Kind, ids []eid.ID, f func(src ecd.RowSource) error) error {
	var rows []ecd.Row
	for _, id := range ids {
		for _, c := range slices.Sorted(maps.Keys(s.state[id])) {
			rows = append(rows, ecd.Row{Entity: id, CID: c, Value: s.state[id][c]})
		}
	}
	return f(&viewRows{rows: rows})
}

// Scan answers the values of c of the entities of k above after, in eid order.
func (s *viewSnapshot) Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(src ecd.RowSource) error) error {
	var rows []ecd.Row
	for _, id := range slices.SortedFunc(maps.Keys(s.state), eid.ID.Compare) {
		if b, ok := s.state[id][c]; ok && ecd.KindOf(id) == k && id.Compare(after) > 0 {
			rows = append(rows, ecd.Row{Entity: id, CID: c, Value: b})
		}
	}
	return f(&viewRows{rows: rows})
}

// Log answers no deed: the generated reads do not read the log.
func (s *viewSnapshot) Log(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	return nil
}

func (s *viewSnapshot) Body(id eid.ID, c ecd.CID, dst []byte) ([]byte, bool, error) {
	b, ok := s.state[id][c]
	if !ok {
		return dst, false, nil
	}
	return append(dst, b...), true, nil
}

// viewRows is the RowSource of a viewSnapshot.
type viewRows struct{ rows []ecd.Row }

func (s *viewRows) Next(r *ecd.Row) (bool, error) {
	if len(s.rows) == 0 {
		return false, nil
	}
	*r, s.rows = s.rows[0], s.rows[1:]
	return true, nil
}

// readView is the subtest V26-08: ReadCnv, ReadCnvOne and Turn.Scan take an *ecd.View and answer the values at
// v.Seq(), though a commit that changes a turn, destroys a cnv and spawns one lands while the view is open; the next
// view answers the commit. Scan starts above after, and an error of f comes back unchanged. A read of a view after its
// callback returned answers ecd.ErrView.
func readView(t *testing.T) {
	a, errA := eid.FromParts(llm.System, llm.CodeCnv, 1795271400000, 1, 1)
	b, errB := eid.FromParts(llm.System, llm.CodeCnv, 1795271400000, 1, 2)
	c, errC := eid.FromParts(llm.System, llm.CodeCnv, 1795271400000, 1, 3)
	if err := errors.Join(errA, errB, errC); err != nil {
		t.Fatal(err)
	}
	turn := func(n uint32) []byte { return llm.TurnValue{Seq: n, Role: 1}.Append(nil) }
	usage := llm.UsageValue{Input: 1}.Append(nil)
	s := &viewStore{seq: 7, state: map[eid.ID]map[ecd.CID][]byte{
		a: {llm.CIDTurn: turn(1), llm.CIDUsage: usage},
		b: {llm.CIDTurn: turn(2), llm.CIDUsage: usage},
	}}
	first, second := a, b // a and b in eid order
	if a.Compare(b) > 0 {
		first, second = b, a
	}

	var kept *ecd.View
	err := s.view(func(v *ecd.View) error {
		kept = v
		s.commit(map[eid.ID]map[ecd.CID][]byte{a: {llm.CIDTurn: turn(10)}, c: {llm.CIDTurn: turn(30), llm.CIDUsage: usage}}, b)
		if v.Seq() != 7 || s.seq != 8 {
			t.Fatalf("the view reads at seq %d and the store is at %d; want 7 and 8", v.Seq(), s.seq)
		}
		m, err := llm.ReadCnv(v, []eid.ID{a, b, c})
		if err != nil || len(m) != 2 || m[a].Turn.Seq != 1 || m[b].Turn.Seq != 2 {
			t.Errorf("ReadCnv in the view answers %+v, %v; want a with turn 1 and b with turn 2, the values at seq 7", m, err)
		}
		if one, ok, err := llm.ReadCnvOne(v, b); err != nil || !ok || one.Turn.Seq != 2 {
			t.Errorf("ReadCnvOne(b) in the view answers %+v, %v, %v; want b with turn 2", one, ok, err)
		}
		if _, ok, err := llm.ReadCnvOne(v, c); err != nil || ok {
			t.Errorf("ReadCnvOne(c) in the view answers %v, %v; want false: c is spawned after seq 7", ok, err)
		}
		seen := map[eid.ID]uint32{}
		if err := llm.Turn.Scan(v, llm.KindCnv, eid.ID{}, func(id eid.ID, val llm.TurnValue) error {
			seen[id] = val.Seq
			return nil
		}); err != nil || !maps.Equal(seen, map[eid.ID]uint32{a: 1, b: 2}) {
			t.Errorf("Turn.Scan in the view yields %v, %v; want a with 1 and b with 2", seen, err)
		}
		stop := errors.New("stop")
		var after []eid.ID
		if err := llm.Turn.Scan(v, llm.KindCnv, first, func(id eid.ID, _ llm.TurnValue) error {
			after = append(after, id)
			return stop
		}); err != stop || !slices.Equal(after, []eid.ID{second}) {
			t.Errorf("Turn.Scan above %v with f answering stop yields %v, %v; want %v and stop itself", first, after, err,
				second)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("view: %v", err)
	}

	if m, err := llm.ReadCnv(kept, []eid.ID{a}); !errors.Is(err, ecd.ErrView) || m != nil {
		t.Errorf("ReadCnv of a view after its callback answers %v, %v; want nil and ecd.ErrView", m, err)
	}
	if err := llm.Turn.Scan(kept, llm.KindCnv, eid.ID{}, func(eid.ID, llm.TurnValue) error { return nil }); !errors.Is(err, ecd.ErrView) {
		t.Errorf("Turn.Scan of a view after its callback answers %v; want ecd.ErrView", err)
	}

	err = s.view(func(v *ecd.View) error {
		m, err := llm.ReadCnv(v, []eid.ID{a, b, c})
		if v.Seq() != 8 || err != nil || len(m) != 2 || m[a].Turn.Seq != 10 || m[c].Turn.Seq != 30 {
			t.Errorf("ReadCnv in the next view answers seq %d, %+v, %v; want seq 8, a with turn 10 and c with turn 30",
				v.Seq(), m, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the next view: %v", err)
	}
}
