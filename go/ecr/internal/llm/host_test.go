package llm

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// readsAsStore fails the test unless the engine of h is at the store's seq and Engine.Get of each component of the
// catalog, for every eid of ids, of kind k, gives the bytes that Rows in a view of the store reads, or ErrAbsent where
// the store holds no value.
func readsAsStore(t *testing.T, h *ecr.Host, k ecr.Kind, ids []ecr.ID) {
	t.Helper()
	held := map[ecr.ID]map[ecr.CID][]byte{}
	var at uint64
	err := h.Store().View(bg, func(v *ecr.View) error {
		at = v.Seq()
		return v.Rows(k, ids, func(src ecr.RowSource) error {
			var r ecr.Row
			for {
				more, err := src.Next(&r)
				if err != nil || !more {
					return err
				}
				if held[r.Entity] == nil {
					held[r.Entity] = map[ecr.CID][]byte{}
				}
				held[r.Entity][r.CID] = slices.Clone(r.Value)
			}
		})
	})
	if err != nil {
		t.Fatalf("Rows(%v): %v", k, err)
	}
	if at != h.Engine().At() {
		t.Fatalf("the store's seq %d; the engine's At %d", at, h.Engine().At())
	}
	for _, id := range ids {
		for c := CIDTurn; c <= CIDPinned; c++ {
			got, err := h.Engine().Get(id, c, nil)
			want, ok := held[id][c]
			switch {
			case ok && (err != nil || !bytes.Equal(got, want)):
				t.Fatalf("Engine.Get(%v, %d): %x, %v; the store holds %x", id, c, got, err, want)
			case !ok && !errors.Is(err, ecr.ErrAbsent):
				t.Fatalf("Engine.Get(%v, %d): %x, %v; the store holds no value: want ErrAbsent", id, c, got, err)
			}
		}
	}
}

// TestReadHost holds criterion A2 of story 42 (row AD-02) on a host: after ecr.Open reopens an owner store, the
// generated handles and ecd.Engine read every entity of the All kinds cnv and arc from the engine, not ErrCold, and
// each read equals the store at At(). GetCnv and GetArc give the entities that were flushed, an optional component
// unset after the spawn reads as absent, Pinned.Has gives the tag, a destroyed entity reads as absent, and Engine.Get
// of each component gives the bytes that Rows in a view of the store reads, or ErrAbsent where the store holds none.
// After a further flush, applied to the Warm kinds, the reads equal the store again. The violating half: Open does not
// hydrate the Touched kind ses, so Session.Get of its entity answers ErrMiss.
func TestReadHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm.db")
	ownerStore, err := ecr.CreateStore(bg, path, Catalog())
	if err != nil {
		t.Fatalf("CreateStore: %v", err)
	}
	o := ecr.Options{Store: ownerStore, Catalog: Catalog(), Minter: &countMinter{}, DeedKind: ecr.MustCode("ded")}
	h, err := ecr.Open(bg, o)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	label, err := NewText16("billed")
	if err != nil {
		t.Fatal(err)
	}
	model, err := NewText32("model-a")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := ecr.FromParts(System, CodeSes, startMs, 1, 999)
	if err != nil {
		t.Fatal(err)
	}
	cnvs := make([]CnvEntity, 40)
	for i := range cnvs {
		cnvs[i] = CnvEntity{
			Turn: TurnValue{Seq: uint32(i), Role: uint8(i % 3), Tokens: uint16(7 * i), Started: int64(1000 + i),
				Open: i%2 == 0},
			Usage: UsageValue{Input: uint64(i), Output: uint64(2 * i), Cost: float64(i) / 4, LatencyMs: int32(i),
				Drift: int16(-i), Sign: int8(i%2*2 - 1), Label: label},
		}
		if i%3 == 0 {
			cnvs[i].Parent, cnvs[i].HasParent = ParentValue(parent), true
		}
	}
	arcs := make([]ArcEntity, 20)
	for i := range arcs {
		arcs[i] = ArcEntity{Turn: TurnValue{Seq: uint32(100 + i)}}
		if i%2 == 0 {
			arcs[i].Digest, arcs[i].HasDigest = DigestValue{byte(i)}, true
		}
		if i%3 != 0 {
			arcs[i].Score, arcs[i].HasScore = ScoreValue(float32(i)/2), true
		}
	}
	b, err := h.Register(0, "llm")
	if err != nil {
		t.Fatal(err)
	}
	var cr, ar []ecr.Ref
	for _, v := range cnvs {
		cr = append(cr, SpawnCnv(b, v))
	}
	for _, v := range arcs {
		ar = append(ar, SpawnArc(b, v))
	}
	sr := SpawnSes(b, SesEntity{Session: model})
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	spawned := func(rs []ecr.Ref) []ecr.ID {
		ids := make([]ecr.ID, len(rs))
		for i, r := range rs {
			if ids[i], err = res.Spawned(r); err != nil {
				t.Fatalf("Spawned: %v", err)
			}
		}
		return ids
	}
	cids, aids, sid := spawned(cr), spawned(ar), spawned([]ecr.Ref{sr})[0]
	pinned := map[ecr.ID]bool{}
	for i, id := range cids {
		if i%5 == 0 {
			Pinned.Add(b, ecr.Of(id))
			pinned[id] = true
		}
	}
	b.Destroy(ecr.Of(cids[1]))
	Parent.Unset(b, ecr.Of(cids[3]))
	cnvs[3].Parent, cnvs[3].HasParent = ParentValue{}, false
	Score.Unset(b, ecr.Of(aids[1]))
	arcs[1].Score, arcs[1].HasScore = 0, false
	if _, err := h.Flush(bg); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if o.Store, err = ecr.OpenStore(bg, path); err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	h, err = ecr.Open(bg, o)
	if err != nil {
		t.Fatalf("Open of the store: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	if h.Cold() != nil || h.Engine().State(KindCnv) != ecr.Warm || h.Engine().State(KindArc) != ecr.Warm {
		t.Fatalf("after Open: Cold %v, State(cnv) %v, State(arc) %v; want nil, Warm and Warm", h.Cold(),
			h.Engine().State(KindCnv), h.Engine().State(KindArc))
	}
	check := func() {
		t.Helper()
		for i, id := range cids {
			got, ok, err := GetCnv(h.Engine(), id)
			if i == 1 {
				if ok || err != nil {
					t.Fatalf("GetCnv of the destroyed cnv: %v, %v; want false and nil", ok, err)
				}
				continue
			}
			if err != nil || !ok || got != cnvs[i] {
				t.Fatalf("GetCnv(%v): %+v, %v, %v; want %+v from the engine", id, got, ok, err, cnvs[i])
			}
			if p, err := Pinned.Has(h.Engine(), id); err != nil || p != pinned[id] {
				t.Fatalf("Pinned.Has(%v): %v, %v; want %v", id, p, err, pinned[id])
			}
		}
		for i, id := range aids {
			got, ok, err := GetArc(h.Engine(), id)
			if err != nil || !ok || got != arcs[i] {
				t.Fatalf("GetArc(%v): %+v, %v, %v; want %+v from the engine", id, got, ok, err, arcs[i])
			}
		}
		readsAsStore(t, h, KindCnv, cids)
		readsAsStore(t, h, KindArc, aids)
	}
	check()
	if _, ok, err := Session.Get(h.Engine(), sid); ok || !errors.Is(err, ecr.ErrMiss) {
		t.Errorf("Session.Get of the ses entity after Open: %v, %v; want ErrMiss", ok, err)
	}

	b, err = h.Register(0, "more")
	if err != nil {
		t.Fatal(err)
	}
	cnvs = append(cnvs, CnvEntity{Turn: TurnValue{Seq: 77}, Usage: UsageValue{Label: label}})
	nr := SpawnCnv(b, cnvs[len(cnvs)-1])
	arcs[0].Turn = TurnValue{Seq: 200, Open: true}
	Turn.Set(b, ecr.Of(aids[0]), arcs[0].Turn)
	b.Destroy(ecr.Of(aids[2]))
	res, err = h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	nid, err := res.Spawned(nr)
	if err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	cids = append(cids, nid)
	if _, ok, err := GetArc(h.Engine(), aids[2]); ok || err != nil {
		t.Fatalf("GetArc of the destroyed arc: %v, %v; want false and nil", ok, err)
	}
	aids = slices.Delete(aids, 2, 3)
	arcs = slices.Delete(arcs, 2, 3)
	check()
}
