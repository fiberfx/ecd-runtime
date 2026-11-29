package llm_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
	"github.com/fiberfx/ecd-runtime/go/internal/llm"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// readMap runs read, a generated ReadK, over ids in one view of s and returns the view's seq with what read returns.
func readMap[V any](s *scanStore, read func(*ecd.View, []eid.ID) (map[eid.ID]V, error), ids []eid.ID) (uint64, map[eid.ID]V, error) {
	var at uint64
	var m map[eid.ID]V
	err := s.view(func(v *ecd.View) error {
		at = v.Seq()
		var err error
		m, err = read(v, ids)
		return err
	})
	return at, m, err
}

// readWorld is what readSpawn flushed: the eids of each kind in spawn order, and the entity that was destroyed.
type readWorld struct {
	cnv, arc, ses []eid.ID
	destroyed     eid.ID
}

// readSpawn flushes, one spawn a commit: four cnv, of which the first and the fourth with a parent, the second pinned,
// the third with no usage, and the fourth destroyed by a later commit; three arc, with a digest, with a score, and with
// neither; and two ses, one with its session and one with a turn and no session.
func readSpawn(t *testing.T, h *harness) readWorld {
	t.Helper()
	v := handleMake(t)
	var w readWorld
	flush := func() eid.ID {
		handleFlush(t, h)
		return spawned(t, h)
	}
	for i := range 4 {
		turn := v.turn
		turn.Seq = uint32(20 + i)
		r := h.buf.Spawn(llm.KindCnv)
		llm.Turn.Set(h.buf, r, turn)
		if i != 2 {
			llm.Usage.Set(h.buf, r, v.usage)
		}
		if i == 0 || i == 3 {
			llm.Parent.Set(h.buf, r, v.parent)
		}
		if i == 1 {
			llm.Pinned.Add(h.buf, r)
		}
		w.cnv = append(w.cnv, flush())
	}
	llm.SpawnArc(h.buf, llm.ArcEntity{Turn: v.turn, Digest: v.digest, HasDigest: true})
	w.arc = append(w.arc, flush())
	llm.SpawnArc(h.buf, llm.ArcEntity{Turn: v.turn, Score: v.score, HasScore: true})
	w.arc = append(w.arc, flush())
	llm.SpawnArc(h.buf, llm.ArcEntity{Turn: v.turn})
	w.arc = append(w.arc, flush())
	llm.SpawnSes(h.buf, llm.SesEntity{Session: v.session})
	w.ses = append(w.ses, flush())
	r := h.buf.Spawn(llm.KindSes)
	llm.Turn.Set(h.buf, r, v.turn)
	w.ses = append(w.ses, flush())
	w.destroyed = w.cnv[3]
	h.buf.Destroy(rt.Of(w.destroyed))
	handleFlush(t, h)
	return w
}

// readKind checks that read, a generated ReadK over a view of s, answers the store's seq and, for ids, each entity
// that get, the GetK of the same kind, answers true for on the engine of h, with the same value, and no other; and that
// readOne, the ReadKOne, answers the same for each id.
func readKind[V comparable](t *testing.T, name string, h *harness, s *scanStore, ids []eid.ID,
	read func(*ecd.View, []eid.ID) (map[eid.ID]V, error),
	readOne func(*ecd.View, eid.ID) (V, bool, error),
	get func(ecd.EngineReader, eid.ID) (V, bool, error)) {
	t.Helper()
	at, m, err := readMap(s, read, ids)
	if err != nil || at != s.at {
		t.Fatalf("Read%s: seq %d, %v; want %d, nil", name, at, err, s.at)
	}
	want := map[eid.ID]V{}
	err = s.view(func(v *ecd.View) error {
		for _, id := range ids {
			val, ok, err := get(h.eng, id)
			if err != nil {
				t.Fatalf("Get%s(%v): %v", name, id, err)
			}
			if ok {
				want[id] = val
			}
			one, ok1, err := readOne(v, id)
			if err != nil || v.Seq() != s.at || ok1 != ok || one != val {
				t.Errorf("Read%sOne(%v) answers seq %d, %+v, %v, %v; want %d, %+v, %v, nil", name, id, v.Seq(), one, ok1,
					err, s.at, val, ok)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if !maps.Equal(m, want) {
		t.Errorf("Read%s answers %+v; want what Get%s answers on the engine, %+v", name, m, name, want)
	}
}

// readWhole is the subtest whole: ReadCnv, ReadArc and ReadSes of the store answer what GetCnv, GetArc and GetSes
// answer on the engine that the same flushes reached, an optional component as its Has field, with the store's seq;
// the cnv with no usage, the destroyed cnv, the ses with no session and an eid never minted are absent. ids in another
// order, repeated, answer the same.
func readWhole(t *testing.T, open func(*ecd.Catalog) (ecd.Engine, error)) {
	h := newHarness(t, open)
	w := readSpawn(t, h)
	s := scanReplay(h.store)
	never, err := eid.FromParts(llm.System, llm.CodeCnv, 1795271400000, 9, 999)
	if err != nil {
		t.Fatal(err)
	}
	cnv := append(slices.Clone(w.cnv), never)
	readKind(t, "Cnv", h, s, cnv, llm.ReadCnv, llm.ReadCnvOne, llm.GetCnv)
	readKind(t, "Arc", h, s, w.arc, llm.ReadArc, llm.ReadArcOne, llm.GetArc)
	readKind(t, "Ses", h, s, w.ses, llm.ReadSes, llm.ReadSesOne, llm.GetSes)

	_, m, err := readMap(s, llm.ReadCnv, cnv)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || !m[w.cnv[0]].HasParent || m[w.cnv[1]].HasParent || m[w.cnv[1]].Usage != handleMake(t).usage {
		t.Errorf("ReadCnv answers %+v; want the first cnv with its parent and the second without one", m)
	}
	if _, ok := m[w.destroyed]; ok {
		t.Errorf("ReadCnv answers the destroyed %v", w.destroyed)
	}
	_, a, err := readMap(s, llm.ReadArc, w.arc)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 3 || !a[w.arc[0]].HasDigest || a[w.arc[0]].HasScore || !a[w.arc[1]].HasScore || a[w.arc[1]].HasDigest ||
		a[w.arc[2]].HasDigest || a[w.arc[2]].HasScore {
		t.Errorf("ReadArc answers %+v; want each arc with its own optional components", a)
	}
	again := []eid.ID{w.cnv[1], never, w.cnv[0], w.cnv[1], w.cnv[2], w.cnv[0]}
	if _, m2, err := readMap(s, llm.ReadCnv, again); err != nil || !maps.Equal(m2, map[eid.ID]llm.CnvEntity{w.cnv[0]: m[w.cnv[0]], w.cnv[1]: m[w.cnv[1]]}) {
		t.Errorf("ReadCnv of %v answers %+v, %v; want the two whole cnv", again, m2, err)
	}
	if at, m3, err := readMap(s, llm.ReadCnv, nil); err != nil || at != s.at || len(m3) != 0 {
		t.Errorf("ReadCnv of no id answers %d, %v, %v; want the seq %d and no entity", at, m3, err, s.at)
	}
}

// readKindRefused is the subtest kind: an id of another kind, or of the kind cnv of another system, among the ids of
// ReadCnv answers an error that matches ecd.ErrKind and names it, before any read of the store; so does ReadCnvOne.
func readKindRefused(t *testing.T) {
	h := newHarness(t, model.New)
	w := readSpawn(t, h)
	s := scanReplay(h.store)
	other, err := eid.FromParts(eid.MustCode("oth"), llm.CodeCnv, 1795271400000, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []eid.ID{w.arc[0], other} {
		_, m, err := readMap(s, llm.ReadCnv, []eid.ID{w.cnv[0], bad})
		if !errors.Is(err, ecd.ErrKind) || !strings.Contains(err.Error(), bad.String()) || m != nil {
			t.Errorf("ReadCnv with %v answers %v, %v; want nil and ecd.ErrKind naming it", bad, m, err)
		}
		var ok bool
		err = s.view(func(v *ecd.View) error {
			var err error
			_, ok, err = llm.ReadCnvOne(v, bad)
			return err
		})
		if ok || !errors.Is(err, ecd.ErrKind) {
			t.Errorf("ReadCnvOne(%v) answers %v, %v; want false and ecd.ErrKind", bad, ok, err)
		}
	}
	if s.rows != 0 {
		t.Errorf("the refused reads called Rows %d times; want none", s.rows)
	}
}

// readLength is the subtest length: a stored value of the wrong length stops ReadCnv with an error that matches
// ecd.ErrValue and names the entity and the component; a value of a component that the kind does not list is not read.
func readLength(t *testing.T) {
	h := newHarness(t, model.New)
	w := readSpawn(t, h)
	s := scanReplay(h.store)
	s.state[w.cnv[0]][llm.CIDDigest] = []byte{1} // no member of cnv: not decoded
	if _, m, err := readMap(s, llm.ReadCnv, w.cnv); err != nil || len(m) != 2 {
		t.Fatalf("ReadCnv with a digest on a cnv answers %v, %v; want the two whole cnv", m, err)
	}
	bad := w.cnv[1]
	s.state[bad][llm.CIDUsage] = s.state[bad][llm.CIDUsage][:llm.SizeUsage-1]
	_, m, err := readMap(s, llm.ReadCnv, w.cnv)
	if !errors.Is(err, ecd.ErrValue) || !strings.Contains(err.Error(), bad.String()) ||
		!strings.Contains(err.Error(), "component usage") || m != nil {
		t.Errorf("ReadCnv over a short usage answers %v, %v; want nil and ecd.ErrValue naming %v and the usage", m, err,
			bad)
	}
}

// TestRead runs the generated ReadK and ReadKOne over a view of the stored values: they answer the whole
// entities that GetK answers on a hydrated engine, model and jacquard, at the store's seq; an id of another kind is
// refused with ecd.ErrKind before any read; a value of the wrong length answers ecd.ErrValue, naming the entity and
// the component.
func TestRead(t *testing.T) {
	t.Run("model", func(t *testing.T) { readWhole(t, model.New) })
	t.Run("jacquard", func(t *testing.T) { readWhole(t, jacquard.New) })
	t.Run("kind", readKindRefused)
	t.Run("length", readLength)
	t.Run("V26-08", readView)
}
