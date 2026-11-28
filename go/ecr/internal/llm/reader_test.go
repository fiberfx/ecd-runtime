//go:build reader49

// This file is built with the tag reader49 until the reader of story 45 (sqlite.OpenReader, rung 24 car S) is in the
// tree; the integration of rung 24 deletes lines 1 to 5, and row TR-09 then runs TestReaderRead.

package llm

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// TestReaderRead holds criterion A3 of story 49: on a reader that sqlite.OpenReader opened beside the owner of a host,
// ReadCnv, ReadCnvOne, ReadSes, Turn.ScanAt and Turn.Scan answer what they answer on the host's Store, the same seq
// and the same entities; after a flush of the owner, the reader's reads answer the new seq and values.
func TestReaderRead(t *testing.T) {
	var _ ecr.StoreReader = (*sqlite.Reader)(nil)
	path := filepath.Join(t.TempDir(), "llm.db")
	h, err := ecr.Open(ecr.Options{Path: path, Create: true, Catalog: Catalog(), Minter: &countMinter{},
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
	res, err := h.Flush()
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
	r, err := sqlite.OpenReader(path)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	t.Cleanup(func() { r.Close() })

	same := func(when string) {
		t.Helper()
		oat, owner, err := ReadCnv(h.Store, cids)
		if err != nil {
			t.Fatalf("ReadCnv of the owner %s: %v", when, err)
		}
		rat, read, err := ReadCnv(r, cids)
		if err != nil || rat != oat || !maps.Equal(read, owner) || len(read) != len(cids) {
			t.Errorf("ReadCnv of the reader %s: seq %d, %+v, %v; the owner answers %d, %+v", when, rat, read, err, oat, owner)
		}
		for _, id := range cids {
			at, v, ok, err := ReadCnvOne(r, id)
			if err != nil || !ok || at != oat || v != owner[id] {
				t.Errorf("ReadCnvOne(%v) of the reader %s: seq %d, %+v, %v, %v; want %d, %+v", id, when, at, v, ok, err, oat,
					owner[id])
			}
		}
		_, oses, _ := ReadSes(h.Store, []ecr.ID{sid})
		if _, rses, err := ReadSes(r, []ecr.ID{sid}); err != nil || !maps.Equal(rses, oses) || len(rses) != 1 {
			t.Errorf("ReadSes of the reader %s: %+v, %v; the owner answers %+v", when, rses, err, oses)
		}
		scan := func(s ecr.Scanner) (uint64, []ecr.ID, []uint32) {
			var seen []ecr.ID
			var seqs []uint32
			at, err := Turn.ScanAt(s, KindCnv, ecr.ID{}, func(id ecr.ID, v TurnValue) error {
				seen, seqs = append(seen, id), append(seqs, v.Seq)
				return nil
			})
			if err != nil {
				t.Fatalf("Turn.ScanAt %s: %v", when, err)
			}
			return at, seen, seqs
		}
		oat2, oseen, oseqs := scan(h.Store)
		rat2, rseen, rseqs := scan(r)
		if rat2 != oat2 || oat2 != oat || !slices.Equal(rseen, oseen) || !slices.Equal(rseqs, oseqs) || len(rseen) != 4 {
			t.Errorf("Turn.ScanAt of the reader %s: seq %d, %v with %v; the owner answers %d, %v with %v", when, rat2, rseen,
				rseqs, oat2, oseen, oseqs)
		}
		var scanned []ecr.ID
		if err := Turn.Scan(r, KindCnv, ecr.ID{}, func(id ecr.ID, _ TurnValue) error {
			scanned = append(scanned, id)
			return nil
		}); err != nil || !slices.Equal(scanned, oseen) {
			t.Errorf("Turn.Scan of the reader %s: %v, %v; want %v", when, scanned, err, oseen)
		}
	}
	same("after the first flush")
	for _, id := range cids {
		Turn.Set(b, ecr.Of(id), TurnValue{Seq: 99})
	}
	moved, err := h.Flush()
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if at, _, err := ReadCnv(r, cids); err != nil || at != moved.Seq {
		t.Errorf("ReadCnv of the reader after a flush: seq %d, %v; want %d", at, err, moved.Seq)
	}
	same("after a second flush")
}
