package jacquard

import (
	"errors"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard/model"
)

// TestBody holds the engines' half of story 46 on Jacquard and the reference model: a body is held as a tag. Apply takes
// a set of the body with a value of any length, 100,000 bytes here, and keeps none of it: the entity holds the body,
// Get appends no byte, and the kind's Bytes are those of the same entities with the tag in its place. An entity that
// holds only the body is alive. Hydrate takes a row of the body with a value of any length, and with none, as the
// body's presence. The violating half: a set of the tag with a value is still refused with ErrOp.
func TestBody(t *testing.T) {
	sys := eid.MustCode("tst")
	k := ecd.Kind{System: sys, Kind: eid.MustCode("aaa")}
	cat := &ecd.Catalog{
		Components: []ecd.ComponentDef{
			{CID: 1, Name: "word", Form: ecd.Component, Size: 8},
			{CID: 2, Name: "mark", Form: ecd.Tag},
			{CID: 3, Name: "text", Form: ecd.Body, Size: 1 << 20},
		},
		Kinds: []ecd.KindDef{{Kind: k, Residency: ecd.All}},
	}
	id := func(n uint32) eid.ID {
		v, err := eid.FromParts(sys, k.Kind, 1795271400000, 1, n)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x, y := id(1), id(2)
	text := make([]byte, 100_000)
	bytesOf := func(en ecd.Engine) int64 { return en.Stats().Kinds[0].Bytes }
	for _, open := range []func(*ecd.Catalog) (ecd.Engine, error){New, model.New} {
		apply := func(c ecd.CID, v []byte) ecd.Engine {
			en, err := open(cat)
			if err != nil {
				t.Fatal(err)
			}
			if err := en.Hydrate(k, 0, j5hRows()); err != nil {
				t.Fatal(err)
			}
			d := ecd.Deed{Ops: []ecd.Op{
				{Code: ecd.OpSpawn, Entity: x}, {Code: ecd.OpSet, Entity: x, CID: 1, Value: make([]byte, 8)},
				{Code: ecd.OpSet, Entity: x, CID: c, Value: v},
				{Code: ecd.OpSpawn, Entity: y}, {Code: ecd.OpSet, Entity: y, CID: c, Value: v},
			}}
			if err := en.Apply(1, []ecd.Deed{d}); err != nil {
				t.Fatalf("%s: Apply of a set of CID %d with %d bytes: %v", en.Name(), c, len(v), err)
			}
			return en
		}
		body, tag := apply(3, text), apply(2, nil)
		name := body.Name()
		if bytesOf(body) != bytesOf(tag) {
			t.Fatalf("%s: the kind holds %d bytes with the body, %d with the tag; want them equal", name, bytesOf(body), bytesOf(tag))
		}
		for _, e := range []eid.ID{x, y} {
			if got, err := body.Get(e, 3, nil); err != nil || len(got) != 0 {
				t.Fatalf("%s: Get(%v, 3): %d bytes, %v; want no byte and nil", name, e, len(got), err)
			}
		}
		if _, err := body.Get(y, 1, nil); !errors.Is(err, ecd.ErrAbsent) {
			t.Fatalf("%s: Get(y, 1): %v; want ErrAbsent", name, err)
		}
		err := body.Apply(2, []ecd.Deed{{Ops: []ecd.Op{{Code: ecd.OpSet, Entity: x, CID: 2, Value: []byte{1}}}}})
		if !errors.Is(err, ecd.ErrOp) || body.At() != 1 {
			t.Fatalf("%s: Apply of a tag with a value: %v, At %d; want ErrOp and 1", name, err, body.At())
		}

		en, err := open(cat)
		if err != nil {
			t.Fatal(err)
		}
		rows := j5hRows(ecd.Row{Entity: x, CID: 1, Value: make([]byte, 8)}, ecd.Row{Entity: x, CID: 3, Value: text},
			ecd.Row{Entity: y, CID: 3})
		if err := en.Hydrate(k, 1, rows); err != nil {
			t.Fatalf("%s: Hydrate with rows of the body: %v", name, err)
		}
		if bytesOf(en) != bytesOf(tag) {
			t.Fatalf("%s: the hydrated kind holds %d bytes, %d with the tag; want them equal", name, bytesOf(en), bytesOf(tag))
		}
		for _, e := range []eid.ID{x, y} {
			if got, err := en.Get(e, 3, nil); err != nil || len(got) != 0 {
				t.Fatalf("%s: after Hydrate, Get(%v, 3): %d bytes, %v; want no byte and nil", name, e, len(got), err)
			}
		}
	}
}
