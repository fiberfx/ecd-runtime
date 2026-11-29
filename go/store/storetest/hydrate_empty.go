package storetest

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// hydrateEmpty is row ST-21, the presence row (S4): an entity alive with no component value is named by a row of
// CID 0 and no value, in its eid order. Of kind aaa, P holds component 1, X is spawned with no set, Z held component 1
// and is destroyed, and Y held component 1 until its unset; of the Touched kind bbb, W is spawned with no set and N is
// never spawned. Rows of aaa yield P's value and the presence rows of X and Y, in eid order; Hydrate of the reference
// model makes aaa Warm with P, X and Y, a Get of any component of X or Y answers ErrAbsent, and the query of aaa with
// no All and None [2] lists P, X and Y. Rows of W and N yield W's presence row, which makes W resident: a Get of it
// answers ErrAbsent, not ErrMiss. Violating case: the destroyed Z yields no row, is not among the entities and is not
// listed, and N yields no row and stays not resident, a Get of it ErrMiss.
func hydrateEmpty(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	p, x, z, y := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	w, n := m.mint(t, kindTouch.Kind), m.mint(t, kindTouch.Kind)
	vp := val(21, 1)
	commitWant(t, s, "spawn P, X, Z, Y and W", m.deeds(t,
		ops(spawnOp(p), setOp(p, cidOne, vp), spawnOp(x), spawnOp(z), setOp(z, cidOne, val(21, 2))),
		ops(spawnOp(y), setOp(y, cidOne, val(21, 3)), spawnOp(w))),
		outcomes(ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "destroy Z and unset Y", m.deeds(t, ops(destroyOp(z), unsetOp(y, cidOne))),
		outcomes(ecd.Committed), 2)

	want := []storedRow{{id: p, cid: cidOne, value: vp}, {id: x}, {id: y}}
	if got := rowsOf(t, s, kindAll, y, z, x, p); !sameRows(got, want) {
		t.Fatalf("Rows of P, X, Z and Y: %v; want P's value and the presence rows of X and Y", got)
	}
	cat := catalog()
	cat.Queries = []ecd.QueryDef{{QID: 0, Name: "aaa not two", Kinds: []ecd.Kind{kindAll}, None: []ecd.CID{cidTwo}}}
	en := newModel(t, cat)
	if seq, err := s.Hydrate(bg, en, cat); err != nil || seq != 2 || en.State(kindAll) != ecd.Warm ||
		entities(en, kindAll) != 3 {
		t.Fatalf("Hydrate: seq %d, State(aaa) %v, %d entities of aaa, %v; want 2, Warm, P, X and Y", seq,
			en.State(kindAll), entities(en, kindAll), err)
	}
	if v, err := en.Get(p, cidOne, nil); err != nil || !bytes.Equal(v, vp) {
		t.Fatalf("Get(P, 1): %x, %v; want %x", v, err, vp)
	}
	for _, id := range []eid.ID{x, y, z} {
		for _, c := range []ecd.CID{cidOne, cidTwo, cidMark, cidText} {
			if v, err := en.Get(id, c, nil); !errors.Is(err, ecd.ErrAbsent) {
				t.Fatalf("Get(%v, %d): %x, %v; want an error that matches ErrAbsent", id, c, v, err)
			}
		}
	}
	var a ecd.Answer
	err := en.Query(0, nil, &a)
	slices.SortFunc(a.IDs, eid.ID.Compare)
	if err != nil || !slices.Equal(a.IDs, []eid.ID{p, x, y}) {
		t.Fatalf("the query of aaa with no All and None [2]: %v, %v; want P, X and Y, not the destroyed Z", a.IDs, err)
	}

	if got, want := rowsOf(t, s, kindTouch, n, w), []storedRow{{id: w}}; !sameRows(got, want) {
		t.Fatalf("Rows of W and N: %v; want the presence row of W alone", got)
	}
	err = s.View(bg, func(v *ecd.View) error {
		return v.Rows(kindTouch, []eid.ID{w, n}, func(src ecd.RowSource) error {
			return en.Hydrate(kindTouch, v.Seq(), src)
		})
	})
	if err != nil {
		t.Fatalf("Hydrate of W and N from a view's Rows: %v", err)
	}
	if v, err := en.Get(w, cidOne, nil); !errors.Is(err, ecd.ErrAbsent) {
		t.Fatalf("Get(W, 1) after its presence row: %x, %v; want an error that matches ErrAbsent", v, err)
	}
	if v, err := en.Get(n, cidOne, nil); !errors.Is(err, ecd.ErrMiss) {
		t.Fatalf("Get(N, 1), an eid the store never held: %x, %v; want an error that matches ErrMiss", v, err)
	}
}
