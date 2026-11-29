package sqlite_test

import (
	"bytes"
	"errors"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// cidText is the body of bodyCatalog.
const cidText ecd.CID = 9

// bodyCatalog is storeCatalog with the body 9, text, of a cap of 1 MiB.
func bodyCatalog() *ecd.Catalog {
	cat := storeCatalog()
	cat.Components = append(cat.Components, ecd.ComponentDef{CID: cidText, Name: "text", Form: ecd.Body, Size: 1 << 20})
	return cat
}

// bodyRows is a RowSource that records the longest Value it yields for a row of the body 9.
type bodyRows struct {
	src     ecd.RowSource
	rows    int
	longest int
}

func (s *bodyRows) Next(r *ecd.Row) (bool, error) {
	more, err := s.src.Next(r)
	if more && r.CID == cidText {
		s.rows++
		s.longest = max(s.longest, len(r.Value))
	}
	return more, err
}

// spyHydrate is an engine whose Hydrate reads its rows through a bodyRows.
type spyHydrate struct {
	ecd.Engine
	src *bodyRows
}

func (e *spyHydrate) Hydrate(k ecd.Kind, at uint64, src ecd.RowSource) error {
	e.src = &bodyRows{src: src}
	return e.Engine.Hydrate(k, at, e.src)
}

// TestHydrateBody holds the store's half of criteria A2 and A3 of story 46 (row BD-03s): with a catalog that declares
// the body 9, Store.Hydrate of the All kind aaa loads P, which holds component 1 and a body of 100 KB, and Y, which holds
// only a body of 50 KB: the kind is Warm with both entities, each holds the body as the engine keeps it, with no byte,
// and every row of the body given to the engine has a Value of length 0. Rows reads the body whole, and a Touched
// entity's rows from Rows, a body among them, make it resident with the body held. Once aaa also holds X, alive with
// no component value and no body, Store.Hydrate names X by its presence row (S4): aaa is Warm with P, Y and X, and X
// holds neither component 1 nor the body.
func TestHydrateBody(t *testing.T) {
	cat := bodyCatalog()
	one := *cat
	one.Kinds = []ecd.KindDef{{Kind: kindAll, Residency: ecd.All}}
	committed := []ecd.Outcome{ecd.Committed}
	_, s := newStoreOf(t, cat)
	m := &countMinter{}
	p, y, x, d := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind), m.must(t, kindAll.Kind), m.must(t, kindTouch.Kind)
	tp, ty := bytes.Repeat([]byte("p"), 100_000), bytes.Repeat([]byte("y"), 50_000)
	commitWant(t, s, "spawn P, Y and D", deedsOf(t, m, ops(spawnOp(p), setOp(p, cidOne, val(0, 0, 1)), setOp(p, cidText, tp),
		spawnOp(y), setOp(y, cidText, ty), spawnOp(d), setOp(d, cidText, ty))), committed, 1)
	for _, ec := range engineCases {
		en := &spyHydrate{Engine: openEngine(t, ec, cat)}
		if seq, err := s.Hydrate(bg, en, &one); err != nil || seq != 1 {
			t.Fatalf("%s: Hydrate of aaa: seq %d, %v; want 1 and nil", ec.name, seq, err)
		}
		if en.State(kindAll) != ecd.Warm || entities(en, kindAll) != 2 {
			t.Fatalf("%s: after Hydrate, aaa is %v with %d entities; want Warm with 2", ec.name, en.State(kindAll),
				entities(en, kindAll))
		}
		if en.src.rows != 2 || en.src.longest != 0 {
			t.Fatalf("%s: Hydrate gave the engine %d rows of the body, the longest of %d bytes; want 2 of 0", ec.name,
				en.src.rows, en.src.longest)
		}
		for _, id := range []eid.ID{p, y} {
			if got, err := en.Get(id, cidText, nil); err != nil || len(got) != 0 {
				t.Fatalf("%s: Get(%v, 9): %d bytes, %v; want no byte and nil", ec.name, id, len(got), err)
			}
		}
		if _, err := en.Get(y, cidOne, nil); !errors.Is(err, ecd.ErrAbsent) {
			t.Fatalf("%s: Get(Y, 1): %v; want ErrAbsent", ec.name, err)
		}
		err := rowsAt(s, kindTouch, []eid.ID{d}, func(at uint64, src ecd.RowSource) error {
			rs := &bodyRows{src: src}
			if err := en.Hydrate(kindTouch, at, rs); err != nil {
				return err
			}
			if rs.longest != len(ty) {
				t.Errorf("%s: Rows of D gave the body of %d bytes; want %d", ec.name, rs.longest, len(ty))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: Hydrate of D from Rows: %v", ec.name, err)
		}
		if got, err := en.Get(d, cidText, nil); err != nil || len(got) != 0 {
			t.Fatalf("%s: Get(D, 9): %d bytes, %v; want no byte and nil", ec.name, len(got), err)
		}
	}
	commitWant(t, s, "spawn X with no set", deedsOf(t, m, ops(spawnOp(x))), committed, 2)
	for _, ec := range engineCases {
		en := openEngine(t, ec, cat)
		if _, err := s.Hydrate(bg, en, &one); err != nil || en.State(kindAll) != ecd.Warm || entities(en, kindAll) != 3 {
			t.Fatalf("%s: Hydrate of aaa with X: %v, aaa %v with %d entities; want nil and Warm with P, Y and X", ec.name,
				err, en.State(kindAll), entities(en, kindAll))
		}
		for _, c := range []ecd.CID{cidOne, cidText} {
			if _, err := en.Get(x, c, nil); !errors.Is(err, ecd.ErrAbsent) {
				t.Fatalf("%s: Get(X, %d): %v; want ErrAbsent", ec.name, c, err)
			}
		}
	}
}

// TestStoreBody holds Store.Body, the host's read of a body (row BD-02s): it appends the stored value whole to dst and
// answers the store's seq and true; a value stored as NULL, a tag's, appends nothing and answers true; a component that
// the entity does not hold, an eid that the store has never seen and a destroyed entity answer the seq, dst and false.
func TestStoreBody(t *testing.T) {
	committed := []ecd.Outcome{ecd.Committed}
	_, s := newStoreOf(t, bodyCatalog())
	m := &countMinter{}
	p, q := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
	tp := bytes.Repeat([]byte("0123456789"), 10_000)
	commitWant(t, s, "spawn P", deedsOf(t, m, ops(spawnOp(p), setOp(p, cidText, tp), setOp(p, cidMark, nil))), committed, 1)
	at, got, ok, err := bodyAt(s, p, cidText, []byte("x"))
	if err != nil || !ok || at != 1 || !bytes.Equal(got, append([]byte("x"), tp...)) {
		t.Fatalf("Body(P, 9): seq %d, %d bytes, %v, %v; want 1, x and the %d bytes, true", at, len(got), ok, err, len(tp))
	}
	if at, got, ok, err := bodyAt(s, p, cidMark, nil); err != nil || !ok || at != 1 || len(got) != 0 {
		t.Fatalf("Body(P, 3), the tag: seq %d, %d bytes, %v, %v; want 1, no byte, true", at, len(got), ok, err)
	}
	for _, c := range []struct {
		what string
		id   eid.ID
		cid  ecd.CID
	}{{"a component P does not hold", p, cidOne}, {"an eid the store has not seen", q, cidText}} {
		if at, got, ok, err := bodyAt(s, c.id, c.cid, []byte("x")); err != nil || ok || at != 1 || string(got) != "x" {
			t.Fatalf("Body of %s: seq %d, %q, %v, %v; want 1, x, false", c.what, at, got, ok, err)
		}
	}
	commitWant(t, s, "destroy P", deedsOf(t, m, ops(destroyOp(p))), committed, 2)
	if at, got, ok, err := bodyAt(s, p, cidText, nil); err != nil || ok || at != 2 || got != nil {
		t.Fatalf("Body(P, 9) after the destroy: seq %d, %d bytes, %v, %v; want 2, nil, false", at, len(got), ok, err)
	}
}
