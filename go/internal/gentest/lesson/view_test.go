package lesson_test

import (
	"bytes"
	"errors"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/internal/gentest/lesson"
)

// bodySnapshot is an ecd.Snapshot of the bodies of one seq, for TestGet: Body answers from bodies, a copy that the
// snapshot took when it opened; Rows, Scan and Log answer no row.
type bodySnapshot struct {
	seq    uint64
	bodies map[eid.ID]map[ecd.CID][]byte
}

var _ ecd.Snapshot = (*bodySnapshot)(nil)

func (s *bodySnapshot) Seq() uint64 { return s.seq }

func (s *bodySnapshot) Rows(ecd.Kind, []eid.ID, func(src ecd.RowSource) error) error { return nil }

func (s *bodySnapshot) Scan(ecd.Kind, ecd.CID, eid.ID, func(src ecd.RowSource) error) error {
	return nil
}

func (s *bodySnapshot) Log(uint64, func(seq uint64, ms int64, d ecd.Deed) error) error { return nil }

func (s *bodySnapshot) Body(id eid.ID, c ecd.CID, dst []byte) ([]byte, bool, error) {
	b, ok := s.bodies[id][c]
	if !ok {
		return dst, false, nil
	}
	return append(dst, b...), true, nil
}

// TestGet holds the generated Get of the bodies lesson_text and figures over an *ecd.View.
func TestGet(t *testing.T) {
	t.Run("V26-08", getView)
}

// getView is the subtest V26-08: LessonText.Get and Figures.Get take an *ecd.View and answer the body at v.Seq(),
// though a commit that changes the figures lands while the view is open; a body that the entity does not hold answers
// nil, false and nil, and a read of the view after its callback returned answers ecd.ErrView.
func getView(t *testing.T) {
	id, err := eid.FromParts(lesson.System, lesson.CodeEch, 1795271400000, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	store := map[eid.ID]map[ecd.CID][]byte{id: {lesson.CIDFigures: []byte(`{"n":1}`)}} // the store at seq 4
	snap := &bodySnapshot{seq: 4, bodies: map[eid.ID]map[ecd.CID][]byte{id: {lesson.CIDFigures: bytes.Clone(store[id][lesson.CIDFigures])}}}
	var kept *ecd.View
	err = ecd.RunView(snap, func(v *ecd.View) error {
		kept = v
		store[id][lesson.CIDFigures] = []byte(`{"n":2}`) // the commit of seq 5, which the snapshot does not see
		got, ok, err := lesson.Figures.Get(v, id)
		if err != nil || !ok || string(got) != `{"n":1}` || v.Seq() != 4 {
			t.Errorf("Figures.Get in the view answers %q, %v, %v at seq %d; want the figures at seq 4, {\"n\":1}", got, ok, err,
				v.Seq())
		}
		if got, ok, err := lesson.LessonText.Get(v, id); err != nil || ok || got != nil {
			t.Errorf("LessonText.Get of an entity with no text answers %q, %v, %v; want nil, false and nil", got, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RunView: %v", err)
	}
	if got, ok, err := lesson.Figures.Get(kept, id); !errors.Is(err, ecd.ErrView) || ok || got != nil {
		t.Errorf("Figures.Get of a view after its callback answers %q, %v, %v; want nil, false and ecd.ErrView", got, ok, err)
	}
}
