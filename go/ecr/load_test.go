package ecr_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// The tests of this file are the rows of rung 31's car D on the Host (audit items B3 and B4): Host.Engine returns the
// read side of the engine, and Load and Evict read Touched entities through and drop them. They run on loadCatalog:
// hostCatalog with a second Touched kind, eee.
var kindLoad = ecr.Kind{System: sysTst, Kind: ecr.MustCode("eee")}

// loadCatalog is hostCatalog with the second Touched kind eee.
func loadCatalog() *ecr.Catalog {
	cat := hostCatalog()
	cat.Kinds = append(cat.Kinds, ecr.KindDef{Kind: kindLoad, Residency: ecr.Touched, Budget: 1 << 20})
	return cat
}

// spawnEach commits through b of h one entity of each kind of ks, entity i holding component 1 with value(cidOne, i),
// and returns their eids in the order of ks.
func spawnEach(t *testing.T, h *ecr.Host, b *ecr.Buffer, ks ...ecr.Kind) []ecr.ID {
	t.Helper()
	refs := make([]ecr.Ref, len(ks))
	for i, k := range ks {
		refs[i] = b.Spawn(k)
		b.Set(refs[i], cidOne, value(cidOne, i))
	}
	res := flushOK(t, h)
	ids := make([]ecr.ID, len(ks))
	for i, r := range refs {
		id, err := res.Spawned(r)
		if err != nil {
			t.Fatalf("Spawned: %v", err)
		}
		ids[i] = id
	}
	return ids
}

// wantValues fails the test unless the engine of h answers component 1 of each eid of ids, entity i holding
// value(cidOne, i).
func wantValues(t *testing.T, what string, h *ecr.Host, ids []ecr.ID) {
	t.Helper()
	for i, id := range ids {
		if v, err := h.Engine().Get(id, cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, i)) {
			t.Errorf("%s: Get(%v): %x, %v; want %x", what, id, v, err, value(cidOne, i))
		}
	}
}

// wantMiss fails the test unless the engine of h answers ErrMiss for component 1 of each eid of ids.
func wantMiss(t *testing.T, what string, h *ecr.Host, ids []ecr.ID) {
	t.Helper()
	for _, id := range ids {
		if v, err := h.Engine().Get(id, cidOne, nil); !errors.Is(err, ecr.ErrMiss) {
			t.Errorf("%s: Get(%v): %x, %v; want ErrMiss", what, id, v, err)
		}
	}
}

// TestHostEngineReader holds row R31-12: Host.Engine returns an EngineReader, the read side of the engine, so a host
// cannot call Hydrate, Apply, Start or Evict through it.
func TestHostEngineReader(t *testing.T) {
	m, ok := reflect.TypeFor[*ecr.Host]().MethodByName("Engine")
	if !ok {
		t.Fatal("*Host has no method Engine")
	}
	if m.Type.NumOut() != 1 || m.Type.Out(0) != reflect.TypeFor[ecr.EngineReader]() {
		t.Errorf("(*Host).Engine is %v; want a func that returns EngineReader", m.Type)
	}
}

// TestHostLoad holds row R31-13. After a reopen, the entities of the Touched kinds bbb and eee miss; Load of them, in
// any order and with a repeat, makes each resident at the store's seq, and Get answers its stored value; an id that
// the store does not hold stays a miss. The violating cases: Load naming an id of the All kind aaa among them answers
// ErrAllKind, and one naming an id of the undeclared kind ddd ErrKind, and neither makes any entity resident.
func TestHostLoad(t *testing.T) {
	o := hostOptions(t, loadCatalog())
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	ids := spawnEach(t, h, b, kindTouch, kindLoad, kindTouch, kindLoad, kindAll)
	touched, all := ids[:4], ids[4]
	ghost, err := ecr.FromParts(sysTst, kindLoad.Kind, startMs, 9, 1)
	if err != nil {
		t.Fatalf("FromParts: %v", err)
	}
	undeclared, err := ecr.FromParts(sysTst, ecr.MustCode("ddd"), startMs, 9, 1)
	if err != nil {
		t.Fatalf("FromParts: %v", err)
	}

	h = reopen(t, h, o)
	wantMiss(t, "after the reopen", h, touched)

	// The violating cases: nothing becomes resident.
	for _, c := range []struct {
		name string
		id   ecr.ID
		want error
	}{
		{"an id of the All kind aaa", all, ecr.ErrAllKind},
		{"an id of the undeclared kind ddd", undeclared, ecr.ErrKind},
	} {
		if err := h.Load(bg, append(slices.Clone(touched), c.id)...); !errors.Is(err, c.want) {
			t.Errorf("Load naming %s: %v; want an error that matches %v", c.name, err, c.want)
		}
		if n, m := entities(h, kindTouch), entities(h, kindLoad); n != 0 || m != 0 {
			t.Errorf("after the Load naming %s: bbb holds %d entities and eee %d; want none", c.name, n, m)
		}
		wantMiss(t, "after the Load naming "+c.name, h, touched)
	}

	// The good case.
	if err := h.Load(bg, touched[3], touched[0], ghost, touched[1], touched[2], touched[0]); err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantValues(t, "after Load", h, touched)
	wantMiss(t, "an id that the store does not hold, after Load", h, []ecr.ID{ghost})
	if n, m := entities(h, kindTouch), entities(h, kindLoad); n != 2 || m != 2 {
		t.Errorf("after Load: bbb holds %d entities and eee %d; want 2 and 2", n, m)
	}
	sameAsStore(t, h, kindTouch, []ecr.ID{touched[0], touched[2]})
	sameAsStore(t, h, kindLoad, []ecr.ID{touched[1], touched[3]})
	if err := h.Load(bg); err != nil {
		t.Errorf("Load of no id: %v; want nil", err)
	}
}

// TestHostEvict holds row R31-18. Evict of the resident Touched entities of bbb and eee, which their spawns made
// resident, makes the next Get of each answer ErrMiss, and Load makes them resident again. The violating case: Evict
// naming an id of the All kind aaa among them answers ErrAllKind and changes nothing: aaa keeps every entity and the
// Touched entities stay resident.
func TestHostEvict(t *testing.T) {
	o := hostOptions(t, loadCatalog())
	h := mustOpen(t, o)
	b, err := h.Register(0, "fill")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	all := fill(t, h, b, kindAll, 10, 10)
	touched := spawnEach(t, h, b, kindTouch, kindLoad, kindTouch, kindLoad)
	wantValues(t, "after the spawns", h, touched)

	// The violating case.
	if err := h.Evict(append(slices.Clone(touched), all[0])...); !errors.Is(err, ecr.ErrAllKind) {
		t.Errorf("Evict naming an id of the All kind aaa: %v; want an error that matches ErrAllKind", err)
	}
	if n := entities(h, kindAll); n != int64(len(all)) {
		t.Errorf("after the refused Evict: aaa holds %d entities; want %d", n, len(all))
	}
	sameAsStore(t, h, kindAll, all)
	wantValues(t, "after the refused Evict", h, touched)
	if err := h.Evict(touched[0], ecr.ID{}); !errors.Is(err, ecr.ErrKind) {
		t.Errorf("Evict naming the zero eid, of no declared kind: %v; want an error that matches ErrKind", err)
	}
	wantValues(t, "after the Evict naming the zero eid", h, touched)

	// The good case.
	if err := h.Evict(touched...); err != nil {
		t.Fatalf("Evict: %v", err)
	}
	wantMiss(t, "after Evict", h, touched)
	if n, m := entities(h, kindTouch), entities(h, kindLoad); n != 0 || m != 0 {
		t.Errorf("after Evict: bbb holds %d entities and eee %d; want none", n, m)
	}
	if err := h.Load(bg, touched...); err != nil {
		t.Fatalf("Load after Evict: %v", err)
	}
	wantValues(t, "after Load", h, touched)
}
