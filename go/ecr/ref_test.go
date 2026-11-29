package ecr_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// The tests of this file are the rows of story 48 (rung 24) through Open and the SQLite store: a lesson's component
// course, eid-typed, names a course that the same buffer spawns. The All kinds crs and lsn, component 1 of 8 bytes and
// the eid-typed component 4 of 16.
var (
	kindCrs = ecr.Kind{System: sysTst, Kind: ecr.MustCode("crs")}
	kindLsn = ecr.Kind{System: sysTst, Kind: ecr.MustCode("lsn")}
)

const cidCourse ecr.CID = 4

// refCatalog is the catalog of this file's tests.
func refCatalog() *ecr.Catalog {
	return &ecr.Catalog{
		Components: []ecr.ComponentDef{
			{CID: cidOne, Name: "one", Form: ecr.Component, Size: 8},
			{CID: cidCourse, Name: "course", Form: ecr.Component, Size: 16},
		},
		Kinds: []ecr.KindDef{{Kind: kindCrs, Residency: ecr.All}, {Kind: kindLsn, Residency: ecr.All}},
	}
}

// logged returns the deeds that the store of h has committed above seq after, with their seqs.
func logged(t *testing.T, h *ecr.Host, after uint64) ([]uint64, []ecr.Deed) {
	t.Helper()
	var seqs []uint64
	var deeds []ecr.Deed
	err := h.Store().View(bg, func(v *ecr.View) error {
		return v.Log(after, func(seq uint64, _ int64, d ecr.Deed) error {
			seqs, deeds = append(seqs, seq), append(deeds, d)
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Log(%d): %v", after, err)
	}
	return seqs, deeds
}

// TestRefHost holds criterion A1 of story 48 on the SQLite store: a buffer that spawns a course and five lessons, each
// lesson's course set by SetRef to the course's placeholder, commits one deed; the store's Log shows that one deed, and its
// ops hold the eid minted for the course, which the engine answers before and after a reopen. A deed whose store
// refuses one op commits neither the course nor its lessons, and a SetRef to another buffer's placeholder refuses the
// flush with ErrRef naming the component, with nothing committed (bad input).
func TestRefHost(t *testing.T) {
	o := hostOptions(t, refCatalog())
	h := mustOpen(t, o)
	buf, err := h.Register(0, "import")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	crs := buf.Spawn(kindCrs)
	buf.Set(crs, cidOne, value(cidOne, 0))
	var lsns []ecr.Ref
	for j := range 5 {
		l := buf.Spawn(kindLsn)
		buf.SetRef(l, cidCourse, crs)
		buf.Set(l, cidOne, value(cidOne, j+1))
		lsns = append(lsns, l)
	}
	res := flushOK(t, h)
	crsID, err := res.Spawned(crs)
	if err != nil {
		t.Fatalf("Spawned(course): %v", err)
	}
	seqs, deeds := logged(t, h, 0)
	if len(deeds) != 1 || seqs[0] != res.Seq || deeds[0].ID != res.Deeds[0] {
		t.Fatalf("Log holds %d deeds at seqs %v; want the one deed %v of the flush at seq %d", len(deeds), seqs,
			res.Deeds, res.Seq)
	}
	links := 0
	for _, op := range deeds[0].Ops {
		if op.CID != cidCourse {
			continue
		}
		links++
		if !bytes.Equal(op.Value, crsID[:]) {
			t.Errorf("Log: the course of %v holds %x; want the eid minted for the course, %v", op.Entity, op.Value, crsID)
		}
	}
	if links != len(lsns) {
		t.Errorf("Log: the deed holds %d sets of the course; want %d", links, len(lsns))
	}
	ids := make([]ecr.ID, len(lsns))
	for j, l := range lsns {
		if ids[j], err = res.Spawned(l); err != nil {
			t.Fatalf("Spawned(lesson %d): %v", j, err)
		}
	}
	check := func(when string, h *ecr.Host) {
		t.Helper()
		for j, id := range ids {
			if got, err := h.Engine().Get(id, cidCourse, nil); err != nil || !bytes.Equal(got, crsID[:]) {
				t.Errorf("%s: lesson %d answers %x, %v for its course; want %v", when, j, got, err, crsID)
			}
		}
	}
	check("after the flush", h)
	h = reopen(t, h, o)
	check("after a reopen", h)

	// All or nothing: the store refuses a set on an entity it does not hold, so the deed leaves nothing.
	buf, err = h.Register(0, "import")
	if err != nil {
		t.Fatalf("Register after the reopen: %v", err)
	}
	crs2 := buf.Spawn(kindCrs)
	buf.Set(crs2, cidOne, value(cidOne, 7))
	l2 := buf.Spawn(kindLsn)
	buf.SetRef(l2, cidCourse, crs2)
	ghost, err := ecr.FromParts(sysTst, kindLsn.Kind, startMs, 9, 1)
	if err != nil {
		t.Fatal(err)
	}
	buf.SetRef(ecr.Of(ghost), cidCourse, crs2)
	res, err = h.Flush(bg)
	if err != nil || res.Seq != 0 || res.Outcomes[0] != ecr.Refused {
		t.Fatalf("a deed with a set the store refuses: Seq %d, outcomes %v, %v; want 0, Refused and nil", res.Seq,
			res.Outcomes, err)
	}
	if _, err := res.Spawned(crs2); !errors.Is(err, ecr.ErrRef) {
		t.Errorf("Spawned of the refused course: %v; want ErrRef", err)
	}
	if _, deeds := logged(t, h, 1); len(deeds) != 0 {
		t.Errorf("Log holds %d deeds after the refused one; want none", len(deeds))
	}

	// Bad input: a placeholder of another buffer.
	other, err := h.Register(1, "other")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	q := buf.Spawn(kindCrs)
	buf.Set(q, cidOne, value(cidOne, 8))
	other.SetRef(other.Spawn(kindLsn), cidCourse, q)
	_, err = h.Flush(bg)
	if !errors.Is(err, ecr.ErrRef) || !strings.Contains(err.Error(), `system "other" record 1: component 4: `) {
		t.Errorf("a SetRef to another buffer's placeholder: %v; want ErrRef naming the record and component 4", err)
	}
	if _, deeds := logged(t, h, 1); len(deeds) != 0 {
		t.Errorf("Log holds %d deeds after the refused flush; want none", len(deeds))
	}
}
