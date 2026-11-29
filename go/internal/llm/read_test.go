package llm_test

import (
	"errors"
	"fmt"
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

// readStore is an ecd.StoreReader over the stored values of a scanStore: Rows as the owner store answers it, the
// Scan of the scanStore, and Body. rows counts the calls of Rows.
type readStore struct {
	*scanStore
	rows int
}

var _ ecd.StoreReader = (*readStore)(nil)

// Rows implements ecd.StoreReader as the owner store does: an eid of another kind is an error before f is called,
// and f receives the stored values of each alive entity of ids, once each, in eid order, then CID order.
func (s *readStore) Rows(k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	s.rows++
	for _, id := range ids {
		if ecd.KindOf(id) != k {
			return fmt.Errorf("readStore: rows: eid %v is of kind %v, not %v", id, ecd.KindOf(id), k)
		}
	}
	ids = slices.Clone(ids)
	slices.SortFunc(ids, eid.ID.Compare)
	var rows []ecd.Row
	for _, id := range slices.Compact(ids) {
		for _, c := range slices.Sorted(maps.Keys(s.state[id])) {
			rows = append(rows, ecd.Row{Entity: id, CID: c, Value: s.state[id][c]})
		}
	}
	return f(s.at, &scanRows{rows: rows})
}

// Body implements ecd.StoreReader: the stored value of c of id, appended to dst.
func (s *readStore) Body(id eid.ID, c ecd.CID, dst []byte) (uint64, []byte, bool, error) {
	v, ok := s.state[id][c]
	return s.at, append(dst, v...), ok, nil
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

// readKind checks that read, a generated ReadK over s, answers the store's seq and, for ids, each entity that get, the
// GetK of the same kind, answers true for on the engine of h, with the same value, and no other; and that readOne, the
// ReadKOne, answers the same for each id.
func readKind[V comparable](t *testing.T, name string, h *harness, s *readStore, ids []eid.ID,
	read func(ecd.StoreReader, []eid.ID) (uint64, map[eid.ID]V, error),
	readOne func(ecd.StoreReader, eid.ID) (uint64, V, bool, error),
	get func(ecd.Engine, eid.ID) (V, bool, error)) {
	t.Helper()
	at, m, err := read(s, ids)
	if err != nil || at != s.at {
		t.Fatalf("Read%s: seq %d, %v; want %d, nil", name, at, err, s.at)
	}
	want := map[eid.ID]V{}
	for _, id := range ids {
		v, ok, err := get(h.eng, id)
		if err != nil {
			t.Fatalf("Get%s(%v): %v", name, id, err)
		}
		if ok {
			want[id] = v
		}
		at, one, ok1, err := readOne(s, id)
		if err != nil || at != s.at || ok1 != ok || one != v {
			t.Errorf("Read%sOne(%v) answers seq %d, %+v, %v, %v; want %d, %+v, %v, nil", name, id, at, one, ok1, err,
				s.at, v, ok)
		}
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
	s := &readStore{scanStore: scanReplay(h.store)}
	never, err := eid.FromParts(llm.System, llm.CodeCnv, 1795271400000, 9, 999)
	if err != nil {
		t.Fatal(err)
	}
	cnv := append(slices.Clone(w.cnv), never)
	readKind(t, "Cnv", h, s, cnv, llm.ReadCnv, llm.ReadCnvOne, llm.GetCnv)
	readKind(t, "Arc", h, s, w.arc, llm.ReadArc, llm.ReadArcOne, llm.GetArc)
	readKind(t, "Ses", h, s, w.ses, llm.ReadSes, llm.ReadSesOne, llm.GetSes)

	_, m, err := llm.ReadCnv(s, cnv)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || !m[w.cnv[0]].HasParent || m[w.cnv[1]].HasParent || m[w.cnv[1]].Usage != handleMake(t).usage {
		t.Errorf("ReadCnv answers %+v; want the first cnv with its parent and the second without one", m)
	}
	if _, ok := m[w.destroyed]; ok {
		t.Errorf("ReadCnv answers the destroyed %v", w.destroyed)
	}
	_, a, err := llm.ReadArc(s, w.arc)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 3 || !a[w.arc[0]].HasDigest || a[w.arc[0]].HasScore || !a[w.arc[1]].HasScore || a[w.arc[1]].HasDigest ||
		a[w.arc[2]].HasDigest || a[w.arc[2]].HasScore {
		t.Errorf("ReadArc answers %+v; want each arc with its own optional components", a)
	}
	again := []eid.ID{w.cnv[1], never, w.cnv[0], w.cnv[1], w.cnv[2], w.cnv[0]}
	if _, m2, err := llm.ReadCnv(s, again); err != nil || !maps.Equal(m2, map[eid.ID]llm.CnvEntity{w.cnv[0]: m[w.cnv[0]], w.cnv[1]: m[w.cnv[1]]}) {
		t.Errorf("ReadCnv of %v answers %+v, %v; want the two whole cnv", again, m2, err)
	}
	if at, m3, err := llm.ReadCnv(s, nil); err != nil || at != s.at || len(m3) != 0 {
		t.Errorf("ReadCnv of no id answers %d, %v, %v; want the seq %d and no entity", at, m3, err, s.at)
	}
}

// readKindRefused is the subtest kind: an id of another kind, or of the kind cnv of another system, among the ids of
// ReadCnv answers an error that matches ecd.ErrKind and names it, before any read of the store; so does ReadCnvOne.
func readKindRefused(t *testing.T) {
	h := newHarness(t, model.New)
	w := readSpawn(t, h)
	s := &readStore{scanStore: scanReplay(h.store)}
	other, err := eid.FromParts(eid.MustCode("oth"), llm.CodeCnv, 1795271400000, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []eid.ID{w.arc[0], other} {
		at, m, err := llm.ReadCnv(s, []eid.ID{w.cnv[0], bad})
		if !errors.Is(err, ecd.ErrKind) || !strings.Contains(err.Error(), bad.String()) || at != 0 || m != nil {
			t.Errorf("ReadCnv with %v answers %d, %v, %v; want 0, nil and ecd.ErrKind naming it", bad, at, m, err)
		}
		if _, _, ok, err := llm.ReadCnvOne(s, bad); ok || !errors.Is(err, ecd.ErrKind) {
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
	s := &readStore{scanStore: scanReplay(h.store)}
	s.state[w.cnv[0]][llm.CIDDigest] = []byte{1} // no member of cnv: not decoded
	if _, m, err := llm.ReadCnv(s, w.cnv); err != nil || len(m) != 2 {
		t.Fatalf("ReadCnv with a digest on a cnv answers %v, %v; want the two whole cnv", m, err)
	}
	bad := w.cnv[1]
	s.state[bad][llm.CIDUsage] = s.state[bad][llm.CIDUsage][:llm.SizeUsage-1]
	at, m, err := llm.ReadCnv(s, w.cnv)
	if !errors.Is(err, ecd.ErrValue) || !strings.Contains(err.Error(), bad.String()) ||
		!strings.Contains(err.Error(), "component usage") || at != 0 || m != nil {
		t.Errorf("ReadCnv over a short usage answers %d, %v, %v; want 0, nil and ecd.ErrValue naming %v and the usage",
			at, m, err, bad)
	}
}

// TestRead runs the generated ReadK and ReadKOne over an ecd.StoreReader of the stored values: they answer the whole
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

// TestScanAt runs the generated Turn.ScanAt over a scanner of the stored values: it yields what Turn.Scan yields and
// returns the store's seq, also when an error of f stops it; an error of the store before the read answers 0.
func TestScanAt(t *testing.T) {
	h := newHarness(t, model.New)
	readSpawn(t, h)
	st := scanReplay(h.store)
	want, _ := scanTurns(t, st, llm.KindCnv, eid.ID{})
	var got []eid.ID
	at, err := llm.Turn.ScanAt(st, llm.KindCnv, eid.ID{}, func(id eid.ID, _ llm.TurnValue) error {
		got = append(got, id)
		return nil
	})
	if err != nil || at != st.at || at == 0 || !slices.Equal(got, want) {
		t.Errorf("Turn.ScanAt answers seq %d, %v and yields %v; want %d, nil and %v", at, err, got, st.at, want)
	}
	stop := errors.New("stop")
	at, err = llm.Turn.ScanAt(st, llm.KindCnv, eid.ID{}, func(eid.ID, llm.TurnValue) error { return stop })
	if err != stop || at != st.at {
		t.Errorf("Turn.ScanAt with f answering stop: seq %d, %v; want %d, stop", at, err, st.at)
	}
	failed := errors.New("store down")
	at, err = llm.Turn.ScanAt(failScanner{failed}, llm.KindCnv, eid.ID{}, func(eid.ID, llm.TurnValue) error { return nil })
	if err != failed || at != 0 {
		t.Errorf("Turn.ScanAt over a failing store: seq %d, %v; want 0, %v", at, err, failed)
	}
}

// failScanner is an ecd.Scanner that fails before it reads.
type failScanner struct{ err error }

func (s failScanner) Scan(ecd.Kind, ecd.CID, eid.ID, func(uint64, ecd.RowSource) error) error {
	return s.err
}
