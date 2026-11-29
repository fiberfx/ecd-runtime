package llm

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestScanHost holds, on a host that ecr.Open opened over a new owner store, that Turn.Scan of the store yields every
// cnv that holds a Turn, in eid order, with the value that was flushed, and no arc, while Turn.Iter answers from the
// engine, which serves the All kinds cnv and arc: every cnv and arc that holds a Turn, with its flushed value.
func TestScanHost(t *testing.T) {
	ownerStore, err := ecr.CreateStore(bg, filepath.Join(t.TempDir(), "llm.db"), Catalog())
	if err != nil {
		t.Fatalf("CreateStore: %v", err)
	}
	h, err := ecr.Open(bg, ecr.Options{
		Store:    ownerStore,
		Catalog:  Catalog(),
		Minter:   &countMinter{},
		DeedKind: ecr.MustCode("ded"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	b, err := h.Register(0, "llm")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	var refs []ecr.Ref
	for i, k := range []ecr.Kind{KindCnv, KindArc, KindCnv} {
		r := b.Spawn(k)
		Turn.Set(b, r, TurnValue{Seq: uint32(10 + i)})
		refs = append(refs, r)
	}
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	seq, err := Turn.Iter(h.Engine())
	if err != nil {
		t.Fatalf("Turn.Iter on the host's engine: %v, want the engine's answer", err)
	}
	var iterated []ecr.ID
	for id, v := range seq {
		iterated = append(iterated, id)
		if v.Seq < 10 || v.Seq > 12 || (ecr.KindOf(id) == KindArc) != (v.Seq == 11) {
			t.Errorf("Turn.Iter yields %v of kind %v with Seq %d, want 10 or 12 for a cnv and 11 for the arc", id,
				ecr.KindOf(id).Kind, v.Seq)
		}
	}
	var want, all []ecr.ID
	for i := range refs {
		id, err := res.Spawned(refs[i])
		if err != nil {
			t.Fatalf("Spawned: %v", err)
		}
		all = append(all, id)
		if i != 1 {
			want = append(want, id)
		}
	}
	slices.SortFunc(want, ecr.ID.Compare)
	slices.SortFunc(all, ecr.ID.Compare)
	slices.SortFunc(iterated, ecr.ID.Compare)
	if !slices.Equal(iterated, all) {
		t.Errorf("Turn.Iter on the host's engine yields %v, want %v", iterated, all)
	}
	var got []ecr.ID
	if err := h.Store().View(bg, func(v *ecr.View) error {
		return Turn.Scan(v, KindCnv, ecr.ID{}, func(id ecr.ID, tv TurnValue) error {
			got = append(got, id)
			if tv.Seq != 10 && tv.Seq != 12 {
				t.Errorf("Turn.Scan yields %v with Seq %d, want 10 or 12", id, tv.Seq)
			}
			return nil
		})
	}); err != nil {
		t.Fatalf("Turn.Scan: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Turn.Scan(cnv) yields %v, want %v", got, want)
	}
}
