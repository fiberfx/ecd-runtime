package llm

import (
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestStoreRead holds story 49's typed read on a host that ecr.Open opened over a new owner store: ReadCnv and ReadArc
// of the Store answer, at the seq of the last flush, the whole entities that were flushed, each optional component as
// its Has field, and what GetCnv and GetArc answer on the engine; a cnv with no usage, a destroyed cnv and an eid never
// minted are absent. After a reopen the engine holds the Touched kind ses Cold, and GetSes answers ErrMiss, while
// ReadSes and ReadSesOne read it from the store. An arc among the ids of ReadCnv answers ErrKind. ecr.StoreReader is
// ecd.StoreReader, and the Store of a Host is one.
func TestStoreRead(t *testing.T) {
	if reflect.TypeFor[ecr.StoreReader]() != reflect.TypeFor[ecd.StoreReader]() {
		t.Fatal("ecr.StoreReader is not ecd.StoreReader")
	}
	o := ecr.Options{Path: filepath.Join(t.TempDir(), "llm.db"), Create: true, Catalog: Catalog(),
		Minter: &countMinter{}, DeedKind: ecr.MustCode("ded")}
	h, err := ecr.Open(o)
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
	res, err := h.Flush()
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
	if res, err = h.Flush(); err != nil || res.Seq == 0 {
		t.Fatalf("Flush of the destroy: seq %d, %v", res.Seq, err)
	}
	never, err := ecr.FromParts(System, CodeCnv, startMs, 1, 997)
	if err != nil {
		t.Fatal(err)
	}

	ids := append(slices.Clone(cids), pid, never)
	at, got, err := ReadCnv(h.Store, ids)
	if err != nil || at != res.Seq {
		t.Fatalf("ReadCnv: seq %d, %v; want %d, nil", at, err, res.Seq)
	}
	want := map[ecr.ID]CnvEntity{}
	for i, id := range cids {
		if i != 1 {
			want[id] = cnvs[i]
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("ReadCnv answers %+v; want the five whole cnv that were flushed, %+v", got, want)
	}
	for _, id := range ids {
		v, ok, err := GetCnv(h.Engine, id)
		g, gok := got[id]
		if err != nil || ok != gok || v != g {
			t.Errorf("GetCnv(%v) on the engine: %+v, %v, %v; ReadCnv of the store answers %+v, %v", id, v, ok, err, g, gok)
		}
	}
	at, gotArc, err := ReadArc(h.Store, aids)
	if err != nil || at != res.Seq || len(gotArc) != len(arcs) {
		t.Fatalf("ReadArc: seq %d, %d entities, %v; want %d, %d, nil", at, len(gotArc), err, res.Seq, len(arcs))
	}
	for i, id := range aids {
		if gotArc[id] != arcs[i] {
			t.Errorf("ReadArc answers %+v for %v; want %+v", gotArc[id], id, arcs[i])
		}
		if at, v, ok, err := ReadArcOne(h.Store, id); err != nil || !ok || at != res.Seq || v != arcs[i] {
			t.Errorf("ReadArcOne(%v): seq %d, %+v, %v, %v; want %d, %+v, true, nil", id, at, v, ok, err, res.Seq, arcs[i])
		}
	}
	if _, _, ok, err := ReadCnvOne(h.Store, pid); ok || err != nil {
		t.Errorf("ReadCnvOne of the cnv with no usage: %v, %v; want false and nil", ok, err)
	}
	if _, m, err := ReadCnv(h.Store, []ecr.ID{cids[0], aids[0]}); !errors.Is(err, ecr.ErrKind) || m != nil {
		t.Errorf("ReadCnv with an arc: %v, %v; want nil and ErrKind", m, err)
	}

	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	o.Create = false
	if h, err = ecr.Open(o); err != nil {
		t.Fatalf("Open of the store: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	if _, ok, err := GetSes(h.Engine, sid); ok || !errors.Is(err, ecr.ErrMiss) {
		t.Fatalf("GetSes after the reopen: %v, %v; want ErrMiss from the engine", ok, err)
	}
	at, ses, err := ReadSes(h.Store, []ecr.ID{sid})
	if err != nil || at != res.Seq || !maps.Equal(ses, map[ecr.ID]SesEntity{sid: {Session: model}}) {
		t.Errorf("ReadSes after the reopen: seq %d, %+v, %v; want %d and the session", at, ses, err, res.Seq)
	}
	if at, v, ok, err := ReadSesOne(h.Store, sid); err != nil || !ok || at != res.Seq || v.Session != model {
		t.Errorf("ReadSesOne after the reopen: seq %d, %+v, %v, %v; want %d, the session, true, nil", at, v, ok, err, res.Seq)
	}
}

// TestScanAtHost holds story 49's seq of a scan on a host over a new owner store: Turn.ScanAt of the Store returns the
// seq of the last flush and yields every cnv with its Turn; a Flush from its f commits, at the next seq, and the scan
// still yields the values and returns the seq that it read at; the next ScanAt returns the new seq with the new values.
// Turn.Scan, whose callback is unchanged, yields the same entities.
func TestScanAtHost(t *testing.T) {
	h, err := ecr.Open(ecr.Options{Path: filepath.Join(t.TempDir(), "llm.db"), Create: true, Catalog: Catalog(),
		Minter: &countMinter{}, DeedKind: ecr.MustCode("ded")})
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
	res, err := h.Flush()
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
	)
	at, err := Turn.ScanAt(h.Store, KindCnv, ecr.ID{}, func(id ecr.ID, v TurnValue) error {
		seen, seqs = append(seen, id), append(seqs, v.Seq)
		if len(seen) > 1 {
			return nil
		}
		for _, x := range ids {
			Turn.Set(b, ecr.Of(x), TurnValue{Seq: 100})
		}
		var err error
		moved, err = h.Flush()
		return err
	})
	if err != nil || at != res.Seq {
		t.Fatalf("Turn.ScanAt with a Flush from f: seq %d, %v; want %d, nil", at, err, res.Seq)
	}
	if moved.Seq != res.Seq+1 {
		t.Errorf("the Flush from f committed at seq %d; want %d", moved.Seq, res.Seq+1)
	}
	if !slices.Equal(seen, ids) || !slices.Equal(seqs, []uint32{10, 11, 12}) {
		t.Errorf("Turn.ScanAt yields %v with %v; want %v with the values at seq %d, [10 11 12]", seen, seqs, ids, at)
	}
	seen, seqs = nil, nil
	at, err = Turn.ScanAt(h.Store, KindCnv, ecr.ID{}, func(id ecr.ID, v TurnValue) error {
		seen, seqs = append(seen, id), append(seqs, v.Seq)
		return nil
	})
	if err != nil || at != moved.Seq || !slices.Equal(seen, ids) || !slices.Equal(seqs, []uint32{100, 100, 100}) {
		t.Errorf("Turn.ScanAt after the Flush: seq %d, %v, %v with %v; want %d, nil, %v with [100 100 100]", at, err, seen,
			seqs, moved.Seq, ids)
	}
	seen = nil
	if err := Turn.Scan(h.Store, KindCnv, ecr.ID{}, func(id ecr.ID, _ TurnValue) error {
		seen = append(seen, id)
		return nil
	}); err != nil || !slices.Equal(seen, ids) {
		t.Errorf("Turn.Scan yields %v, %v; want %v", seen, err, ids)
	}
}
