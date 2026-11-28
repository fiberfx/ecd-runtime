package sqlite

import (
	"encoding/binary"
	"path/filepath"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/rt"
)

// TestHydrateRowAllocs pins the read path of a hydration: on the connection of a Hydrate, a row that cRows.Next reads
// allocates nothing once its buffer has grown. Over a kind of 256 entities with one 8-byte value each, Next makes 0
// allocations per row (testing.AllocsPerRun), and the row it fills holds the stored eid, CID and value. Gate AD-06
// measures the hydration end to end; this test measures the store's part alone, in the default lane.
func TestHydrateRowAllocs(t *testing.T) {
	const n, runs = 256, 200
	path := filepath.Join(t.TempDir(), "owner.db")
	if err := Create(path); err != nil {
		t.Fatalf("Create: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	sys, kind := eid.MustCode("tst"), eid.MustCode("aaa")
	ids := make([]eid.ID, n)
	ops := make([]ecd.Op, 0, 2*n)
	for i := range ids {
		ids[i], err = eid.FromParts(sys, kind, 1795271400000, 1, uint32(i))
		if err != nil {
			t.Fatal(err)
		}
		ops = append(ops, ecd.Op{Code: ecd.OpSpawn, Entity: ids[i]},
			ecd.Op{Code: ecd.OpSet, Entity: ids[i], CID: 1, Value: binary.BigEndian.AppendUint64(nil, uint64(i)+1)})
	}
	d, err := eid.FromParts(sys, eid.MustCode("ded"), 1795271400000, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]rt.Outcome, 1)
	if seq, err := s.Commit([]ecd.Deed{{ID: d, Ops: ops}}, out); err != nil || out[0] != rt.Committed {
		t.Fatalf("Commit: seq %d, %v, %v", seq, out, err)
	}

	c, err := openC(s.path)
	if err != nil {
		t.Fatalf("openC: %v", err)
	}
	defer c.close()
	if err := c.exec("BEGIN"); err != nil {
		t.Fatal(err)
	}
	stmt, err := c.prepare(sqlRows)
	if err != nil {
		t.Fatal(err)
	}
	defer c.finalize(stmt)
	r := ecd.KindRange(ecd.Kind{System: sys, Kind: kind})
	if err := c.bind(stmt, 1, r.Lo[:]); err != nil {
		t.Fatal(err)
	}
	if err := c.bind(stmt, 2, r.Hi[:]); err != nil {
		t.Fatal(err)
	}
	src := &cRows{c: c, stmt: stmt}
	var row ecd.Row
	i := 0
	next := func() {
		ok, err := src.Next(&row)
		if !ok || err != nil {
			t.Fatalf("row %d: %v, %v; want a row", i, ok, err)
		}
		if row.Entity != ids[i] || row.CID != 1 || binary.BigEndian.Uint64(row.Value) != uint64(i)+1 {
			t.Fatalf("row %d: %v, CID %d, value %x; want %v, CID 1, value %d", i, row.Entity, row.CID, row.Value, ids[i], i+1)
		}
		i++
	}
	next() // grows the buffer
	if a := testing.AllocsPerRun(runs, next); a != 0 {
		t.Errorf("cRows.Next: %v allocations per row; want 0", a)
	}
	if i != runs+2 {
		t.Errorf("%d rows read; want %d", i, runs+2)
	}
}
