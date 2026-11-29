package llm

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestStoreRead holds story 49's typed read on a host that ecr.Open opened over a new owner store: ReadCnv and ReadArc
// of the Store answer, at the seq of the last flush, the whole entities that were flushed, each optional component as
// its Has field, and what GetCnv and GetArc answer on the engine; a cnv with no usage, a destroyed cnv and an eid never
// minted are absent. After a reopen the engine holds the Touched kind ses Cold, and GetSes answers ErrMiss, while
// ReadSes and ReadSesOne read it from the store. An arc among the ids of ReadCnv answers ErrKind. The reads of the
// Store are the reads of a view of it, all at the view's seq.
func TestStoreRead(t *testing.T) {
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
	label, err := NewText16("store")
	if err != nil {
		t.Fatal(err)
	}
	model, err := NewText32("model-b")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := ecr.FromParts(System, CodeSes, startMs, 1, 998)
	if err != nil {
		t.Fatal(err)
	}
	cnvs := make([]CnvEntity, 6)
	for i := range cnvs {
		cnvs[i] = CnvEntity{Turn: TurnValue{Seq: uint32(i), Tokens: uint16(3 * i), Open: i%2 == 1},
			Usage: UsageValue{Input: uint64(i), Cost: float64(i) / 8, Label: label}}
		if i%2 == 0 {
			cnvs[i].Parent, cnvs[i].HasParent = ParentValue(parent), true
		}
	}
	arcs := []ArcEntity{
		{Turn: TurnValue{Seq: 100}, Digest: DigestValue{1, 2}, HasDigest: true},
		{Turn: TurnValue{Seq: 101}, Score: 0.25, HasScore: true},
		{Turn: TurnValue{Seq: 102}},
	}
	b, err := h.Register(0, "llm")
	if err != nil {
		t.Fatal(err)
	}
	var cr, ar []ecr.Ref
	for _, v := range cnvs {
		cr = append(cr, SpawnCnv(b, v))
	}
	part := b.Spawn(KindCnv) // a turn and no usage: not a whole cnv
	Turn.Set(b, part, TurnValue{Seq: 50})
	for _, v := range arcs {
		ar = append(ar, SpawnArc(b, v))
	}
	sr := SpawnSes(b, SesEntity{Session: model})
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	spawned := func(rs ...ecr.Ref) []ecr.ID {
		ids := make([]ecr.ID, len(rs))
		for i, r := range rs {
			if ids[i], err = res.Spawned(r); err != nil {
				t.Fatalf("Spawned: %v", err)
			}
		}
		return ids
	}
	cids, aids, pid, sid := spawned(cr...), spawned(ar...), spawned(part)[0], spawned(sr)[0]
	b.Destroy(ecr.Of(cids[1]))
	if res, err = h.Flush(bg); err != nil || res.Seq == 0 {
		t.Fatalf("Flush of the destroy: seq %d, %v", res.Seq, err)
	}
	never, err := ecr.FromParts(System, CodeCnv, startMs, 1, 997)
	if err != nil {
		t.Fatal(err)
	}

	ids := append(slices.Clone(cids), pid, never)
	want := map[ecr.ID]CnvEntity{}
	for i, id := range cids {
		if i != 1 {
			want[id] = cnvs[i]
		}
	}
	var got map[ecr.ID]CnvEntity
	err = h.Store().View(bg, func(v *ecr.View) error {
		if v.Seq() != res.Seq {
			t.Errorf("the view's seq is %d; want %d", v.Seq(), res.Seq)
		}
		var err error
		if got, err = ReadCnv(v, ids); err != nil {
			t.Errorf("ReadCnv: %v; want nil", err)
		}
		gotArc, err := ReadArc(v, aids)
		if err != nil || len(gotArc) != len(arcs) {
			t.Fatalf("ReadArc: %d entities, %v; want %d, nil", len(gotArc), err, len(arcs))
		}
		for i, id := range aids {
			if gotArc[id] != arcs[i] {
				t.Errorf("ReadArc answers %+v for %v; want %+v", gotArc[id], id, arcs[i])
			}
			if v1, ok, err := ReadArcOne(v, id); err != nil || !ok || v1 != arcs[i] {
				t.Errorf("ReadArcOne(%v): %+v, %v, %v; want %+v, true, nil", id, v1, ok, err, arcs[i])
			}
		}
		if _, ok, err := ReadCnvOne(v, pid); ok || err != nil {
			t.Errorf("ReadCnvOne of the cnv with no usage: %v, %v; want false and nil", ok, err)
		}
		if m, err := ReadCnv(v, []ecr.ID{cids[0], aids[0]}); !errors.Is(err, ecr.ErrKind) || m != nil {
			t.Errorf("ReadCnv with an arc: %v, %v; want nil and ErrKind", m, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("ReadCnv answers %+v; want the five whole cnv that were flushed, %+v", got, want)
	}
	for _, id := range ids {
		v, ok, err := GetCnv(h.Engine(), id)
		g, gok := got[id]
		if err != nil || ok != gok || v != g {
			t.Errorf("GetCnv(%v) on the engine: %+v, %v, %v; ReadCnv of the store answers %+v, %v", id, v, ok, err, g, gok)
		}
	}

	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if o.Store, err = ecr.OpenStore(bg, path); err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if h, err = ecr.Open(bg, o); err != nil {
		t.Fatalf("Open of the store: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	if _, ok, err := GetSes(h.Engine(), sid); ok || !errors.Is(err, ecr.ErrMiss) {
		t.Fatalf("GetSes after the reopen: %v, %v; want ErrMiss from the engine", ok, err)
	}
	err = h.Store().View(bg, func(v *ecr.View) error {
		ses, err := ReadSes(v, []ecr.ID{sid})
		if err != nil || v.Seq() != res.Seq || !maps.Equal(ses, map[ecr.ID]SesEntity{sid: {Session: model}}) {
			t.Errorf("ReadSes after the reopen: seq %d, %+v, %v; want %d and the session", v.Seq(), ses, err, res.Seq)
		}
		if one, ok, err := ReadSesOne(v, sid); err != nil || !ok || one.Session != model {
			t.Errorf("ReadSesOne after the reopen: %+v, %v, %v; want the session, true, nil", one, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View after the reopen: %v", err)
	}
}

// TestScanSeqHost holds story 49's seq of a scan on a host over a new owner store: Turn.Scan in a view of the Store
// reads at the seq of the last flush, v.Seq(), and yields every cnv with its Turn; a Flush from its f commits, at the
// next seq, and the scan still yields the values and the view still reads at the seq that it began at; the next view
// reads the new seq with the new values.
func TestScanSeqHost(t *testing.T) {
	ownerStore, err := ecr.CreateStore(bg, filepath.Join(t.TempDir(), "llm.db"), Catalog())
	if err != nil {
		t.Fatalf("CreateStore: %v", err)
	}
	h, err := ecr.Open(bg, ecr.Options{Store: ownerStore, Catalog: Catalog(), Minter: &countMinter{},
		DeedKind: ecr.MustCode("ded")})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	b, err := h.Register(0, "llm")
	if err != nil {
		t.Fatal(err)
	}
	var refs []ecr.Ref
	for i := range 3 {
		refs = append(refs, SpawnCnv(b, CnvEntity{Turn: TurnValue{Seq: uint32(10 + i)}}))
	}
	res, err := h.Flush(bg)
	if err != nil || res.Seq == 0 {
		t.Fatalf("Flush: seq %d, %v", res.Seq, err)
	}
	var ids []ecr.ID
	for _, r := range refs {
		id, err := res.Spawned(r)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	slices.SortFunc(ids, ecr.ID.Compare)

	var (
		seen  []ecr.ID
		seqs  []uint32
		moved ecr.Result
		at    uint64
	)
	err = h.Store().View(bg, func(v *ecr.View) error {
		err := Turn.Scan(v, KindCnv, ecr.ID{}, func(id ecr.ID, tv TurnValue) error {
			seen, seqs = append(seen, id), append(seqs, tv.Seq)
			if len(seen) > 1 {
				return nil
			}
			for _, x := range ids {
				Turn.Set(b, ecr.Of(x), TurnValue{Seq: 100})
			}
			var err error
			moved, err = h.Flush(bg)
			return err
		})
		at = v.Seq()
		return err
	})
	if err != nil || at != res.Seq {
		t.Fatalf("Turn.Scan with a Flush from f: seq %d, %v; want %d, nil", at, err, res.Seq)
	}
	if moved.Seq != res.Seq+1 {
		t.Errorf("the Flush from f committed at seq %d; want %d", moved.Seq, res.Seq+1)
	}
	if !slices.Equal(seen, ids) || !slices.Equal(seqs, []uint32{10, 11, 12}) {
		t.Errorf("Turn.Scan yields %v with %v; want %v with the values at seq %d, [10 11 12]", seen, seqs, ids, at)
	}
	seen, seqs = nil, nil
	err = h.Store().View(bg, func(v *ecr.View) error {
		at = v.Seq()
		return Turn.Scan(v, KindCnv, ecr.ID{}, func(id ecr.ID, tv TurnValue) error {
			seen, seqs = append(seen, id), append(seqs, tv.Seq)
			return nil
		})
	})
	if err != nil || at != moved.Seq || !slices.Equal(seen, ids) || !slices.Equal(seqs, []uint32{100, 100, 100}) {
		t.Errorf("Turn.Scan after the Flush: seq %d, %v, %v with %v; want %d, nil, %v with [100 100 100]", at, err, seen,
			seqs, moved.Seq, ids)
	}
}
