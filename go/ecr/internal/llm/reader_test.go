package llm

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// TestReaderRead holds criterion A3 of story 49: on a reader that sqlite.OpenReader opened beside the owner of a host,
// ReadCnv, ReadCnvOne, ReadSes and Turn.Scan in one view answer what they answer in a view of the host's Store, the
// same seq and the same entities; after a flush of the owner, the reader's next view answers the new seq and values.
func TestReaderRead(t *testing.T) {
	var _ store.Viewer = (*sqlite.Reader)(nil)
	path := filepath.Join(t.TempDir(), "llm.db")
	ownerStore, err := ecr.CreateStore(bg, path, Catalog())
	if err != nil {
		t.Fatalf("CreateStore: %v", err)
	}
	h, err := ecr.Open(bg, ecr.Options{Store: ownerStore, Catalog: Catalog(), Minter: &countMinter{},
		DeedKind: ecr.MustCode("ded")})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	model, err := NewText32("model-r")
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Register(0, "llm")
	if err != nil {
		t.Fatal(err)
	}
	var refs []ecr.Ref
	for i := range 4 {
		v := CnvEntity{Turn: TurnValue{Seq: uint32(i)}, Usage: UsageValue{Input: uint64(i)}}
		if i == 0 {
			v.HasParent = true
		}
		refs = append(refs, SpawnCnv(b, v))
	}
	sr := SpawnSes(b, SesEntity{Session: model})
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	var ids []ecr.ID
	for _, r := range append(refs, sr) {
		id, err := res.Spawned(r)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	cids, sid := ids[:4], ids[4]
	r, err := sqlite.OpenReader(bg, path)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	t.Cleanup(func() { r.Close() })

	// answers is what the reads of one view of a store give.
	type answers struct {
		at    uint64
		cnv   map[ecr.ID]CnvEntity
		one   map[ecr.ID]CnvEntity
		ses   map[ecr.ID]SesEntity
		seen  []ecr.ID
		turns []uint32
	}
	read := func(t *testing.T, s store.Viewer) answers {
		t.Helper()
		a := answers{one: map[ecr.ID]CnvEntity{}}
		err := s.View(bg, func(v *ecr.View) error {
			a.at = v.Seq()
			var err error
			if a.cnv, err = ReadCnv(v, cids); err != nil {
				return err
			}
			for _, id := range cids {
				one, ok, err := ReadCnvOne(v, id)
				if err != nil {
					return err
				}
				if ok {
					a.one[id] = one
				}
			}
			if a.ses, err = ReadSes(v, []ecr.ID{sid}); err != nil {
				return err
			}
			return Turn.Scan(v, KindCnv, ecr.ID{}, func(id ecr.ID, tv TurnValue) error {
				a.seen, a.turns = append(a.seen, id), append(a.turns, tv.Seq)
				return nil
			})
		})
		if err != nil {
			t.Fatalf("the reads of a view: %v", err)
		}
		return a
	}
	same := func(when string) {
		t.Helper()
		owner, reader := read(t, h.Store()), read(t, r)
		if reader.at != owner.at || !maps.Equal(reader.cnv, owner.cnv) || len(reader.cnv) != len(cids) {
			t.Errorf("ReadCnv of the reader %s: seq %d, %+v; the owner answers %d, %+v", when, reader.at, reader.cnv,
				owner.at, owner.cnv)
		}
		if !maps.Equal(reader.one, owner.cnv) {
			t.Errorf("ReadCnvOne of the reader %s: %+v; the owner's ReadCnv answers %+v", when, reader.one, owner.cnv)
		}
		if !maps.Equal(reader.ses, owner.ses) || len(reader.ses) != 1 {
			t.Errorf("ReadSes of the reader %s: %+v; the owner answers %+v", when, reader.ses, owner.ses)
		}
		if !slices.Equal(reader.seen, owner.seen) || !slices.Equal(reader.turns, owner.turns) || len(reader.seen) != 4 {
			t.Errorf("Turn.Scan of the reader %s: %v with %v; the owner answers %v with %v", when, reader.seen,
				reader.turns, owner.seen, owner.turns)
		}
	}
	same("after the first flush")
	for _, id := range cids {
		Turn.Set(b, ecr.Of(id), TurnValue{Seq: 99})
	}
	moved, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if a := read(t, r); a.at != moved.Seq {
		t.Errorf("the reader's view after a flush: seq %d; want %d", a.at, moved.Seq)
	}
	same("after a second flush")
}
