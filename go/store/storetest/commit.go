package storetest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// outcomesAndSeq is row ST-01: one outcome per deed, and a dense seq that advances only when a deed commits. A new
// store's view is at seq 0, and a Commit of no deed returns 0 and nil. Three committing Commits, of one deed, two
// deeds and one deed, return 1, 2 and 3 with every deed answered Committed. A Commit of two deeds that the state
// refuses, a set on a never-spawned eid and a spawn of a live one, answers both Refused and returns 0, and the next
// committing Commit returns 4, not 5. Violating case: the view is at seq 4 and Log(0) yields the seqs 1, 2, 2, 3 and
// 4, so no seq is missing or claimed by the refused Commit.
func outcomesAndSeq(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	if seq := seqOf(t, s); seq != 0 {
		t.Fatalf("the view of a new store: seq %d; want 0", seq)
	}
	if seq, err := s.Commit(bg, nil, nil); seq != 0 || err != nil {
		t.Fatalf("a Commit of no deed: seq %d, %v; want 0, nil", seq, err)
	}
	a, b, c, never := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindOther.Kind), m.mint(t, kindAll.Kind)
	commitWant(t, s, "spawn A", m.deeds(t, ops(spawnOp(a), setOp(a, cidOne, val(1, 1)))), outcomes(ecd.Committed), 1)
	commitWant(t, s, "spawn B and C", m.deeds(t, ops(spawnOp(b)), ops(spawnOp(c), setOp(c, cidTwo, val(1, 2)))),
		outcomes(ecd.Committed, ecd.Committed), 2)
	commitWant(t, s, "set A", m.deeds(t, ops(setOp(a, cidTwo, val(1, 3)))), outcomes(ecd.Committed), 3)
	commitWant(t, s, "two refused deeds", m.deeds(t, ops(setOp(never, cidOne, val(1, 4))), ops(spawnOp(a))),
		outcomes(ecd.Refused, ecd.Refused), 0)
	commitWant(t, s, "spawn the never-spawned eid", m.deeds(t, ops(spawnOp(never))), outcomes(ecd.Committed), 4)
	if seq := seqOf(t, s); seq != 4 {
		t.Fatalf("the view after four committing Commits: seq %d; want 4", seq)
	}
	var seqs []uint64
	for _, l := range readLog(t, s, 0) {
		seqs = append(seqs, l.seq)
	}
	if want := []uint64{1, 2, 2, 3, 4}; !slices.Equal(seqs, want) {
		t.Fatalf("Log(0) yields the seqs %v; want %v", seqs, want)
	}
}

// mixedOutcomes is row ST-02: a refused deed and a Conflict deed beside committed ones in one Commit, as
// TestRefusedAtomic holds it for SQLite. X is spawned and destroyed at seqs 1 and 2. One Commit holds five deeds of
// Ords 0 to 4: deed 0 spawns P and sets it; deed 1 spawns Q, sets it, then sets the destroyed X; deed 2 spawns R with
// no component; deed 3 carries the eid of X's spawn deed and spawns S with a value; deed 4 sets P's component 2. They
// answer Committed, Refused, Committed, Conflict and Committed, at seq 3. Log(2) yields deeds 0, 2 and 4 with their
// Ords, so the gaps at 1 and 3 are kept, byte for byte. Rows of P, Q, R, S and X yield P's two values and R's
// presence row (S4), CID 0 and no value.
// Violating case: the refused and the Conflict deed left nothing, not even the refused deed's eid: a deed with that
// eid that spawns Q, and a deed that spawns S, both commit at seq 4.
func mixedOutcomes(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	x, p, q, r, sp := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind),
		m.mint(t, kindAll.Kind)
	spawnX := m.deeds(t, ops(spawnOp(x), setOp(x, cidOne, val(2, 1))))
	commitWant(t, s, "spawn X", spawnX, outcomes(ecd.Committed), 1)
	commitWant(t, s, "destroy X", m.deeds(t, ops(destroyOp(x))), outcomes(ecd.Committed), 2)
	vp, vq, v2 := val(2, 2), val(2, 3), val(2, 4)
	group := m.deeds(t,
		ops(spawnOp(p), setOp(p, cidOne, vp)),
		ops(spawnOp(q), setOp(q, cidOne, vq), setOp(x, cidOne, val(2, 5))),
		ops(spawnOp(r)),
		ops(spawnOp(sp), setOp(sp, cidOne, val(2, 6))),
		ops(setOp(p, cidTwo, v2)))
	group[3].ID = spawnX[0].ID
	commitWant(t, s, "the mixed group", group,
		outcomes(ecd.Committed, ecd.Refused, ecd.Committed, ecd.Conflict, ecd.Committed), 3)
	sameLog(t, "Log(2)", readLog(t, s, 2), []logged{{seq: 3, deed: group[0]}, {seq: 3, deed: group[2]},
		{seq: 3, deed: group[4]}})
	want := []storedRow{{id: p, cid: cidOne, value: vp}, {id: p, cid: cidTwo, value: v2}, {id: r}}
	if got := rowsOf(t, s, kindAll, p, q, r, sp, x); !sameRows(got, want) {
		t.Fatalf("Rows of P, Q, R, S and X after the mixed group: %v; want %v", got, want)
	}
	retry := []ecd.Deed{
		{ID: group[1].ID, Ord: 0, Ops: ops(spawnOp(q), setOp(q, cidOne, vq))},
		{ID: m.mint(t, deedKind), Ord: 1, Ops: ops(spawnOp(sp))},
	}
	commitWant(t, s, "Q under the refused deed's eid, and S", retry, outcomes(ecd.Committed, ecd.Committed), 4)
}

// duplicates is row ST-03: a deed whose eid is committed answers Conflict and leaves nothing, as a retry after a lost
// reply finds it. Deeds A and B commit at seq 1. The same two deeds again, as a caller whose reply was lost resends
// them, answer Conflict, Conflict and Commit returns 0; a deed with A's eid and other ops, which spawn Y and set it,
// answers Conflict and Y holds no row. In one Commit, deed C, which spawns E, and a deed with C's eid, which spawns F,
// answer Committed and Conflict at seq 2: a set on F is then Refused, since F was never spawned. Violating case:
// Log(0) yields A and B at seq 1 and C at seq 2, once each.
func duplicates(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	a, b, y, e, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind),
		m.mint(t, kindAll.Kind)
	first := m.deeds(t, ops(spawnOp(a), setOp(a, cidOne, val(3, 1))), ops(spawnOp(b)))
	commitWant(t, s, "deeds A and B", first, outcomes(ecd.Committed, ecd.Committed), 1)
	commitWant(t, s, "deeds A and B again", copyDeeds(first), outcomes(ecd.Conflict, ecd.Conflict), 0)
	other := []ecd.Deed{{ID: first[0].ID, Ops: ops(spawnOp(y), setOp(y, cidOne, val(3, 2)))}}
	commitWant(t, s, "a deed with A's eid", other, outcomes(ecd.Conflict), 0)
	if got := rowsOf(t, s, kindAll, y); len(got) != 0 {
		t.Fatalf("Rows of Y, which the Conflict deed set: %v; want none", got)
	}
	c := m.deeds(t, ops(spawnOp(e)), ops(spawnOp(f)))
	c[1].ID = c[0].ID
	commitWant(t, s, "deed C and a deed with C's eid", c, outcomes(ecd.Committed, ecd.Conflict), 2)
	commitWant(t, s, "a set on F", m.deeds(t, ops(setOp(f, cidOne, val(3, 3)))), outcomes(ecd.Refused), 0)
	sameLog(t, "Log(0)", readLog(t, s, 0), []logged{{seq: 1, deed: first[0]}, {seq: 1, deed: first[1]},
		{seq: 2, deed: c[0]}})
}

// tombstones is row ST-04: a destroyed eid keeps its record, so it is never spawned again, and the store's state
// refuses an op it contradicts. A set and an unset on a never-spawned eid are Refused. X, with component 1 and the tag
// 3, and Y, with component 1, are spawned at seq 1; a spawn of the live X is Refused. X is destroyed at seq 2; then a
// spawn, a set, an unset and a destroy of X are each Refused with seq 0, and so is a deed that destroys the live Y and
// spawns it again. X yields no row through Rows or a Scan of 1 or 3, and Body answers no value of 1 or 3 of X.
// Violating case: Y, which the refused deed destroyed, is alive and holds its value, and a set on it commits at seq 3.
func tombstones(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	x, y, never := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	refused := outcomes(ecd.Refused)
	commitWant(t, s, "a set on a never-spawned eid", m.deeds(t, ops(setOp(never, cidOne, val(4, 1)))), refused, 0)
	commitWant(t, s, "an unset on a never-spawned eid", m.deeds(t, ops(unsetOp(never, cidOne))), refused, 0)
	vy := val(4, 2)
	commitWant(t, s, "spawn X and Y", m.deeds(t, ops(spawnOp(x), setOp(x, cidOne, val(4, 3)), setOp(x, cidMark, nil),
		spawnOp(y), setOp(y, cidOne, vy))), outcomes(ecd.Committed), 1)
	commitWant(t, s, "a spawn of the live X", m.deeds(t, ops(spawnOp(x))), refused, 0)
	commitWant(t, s, "destroy X", m.deeds(t, ops(destroyOp(x))), outcomes(ecd.Committed), 2)
	for _, c := range []struct {
		what string
		op   ecd.Op
	}{
		{"a spawn of the destroyed X", spawnOp(x)},
		{"a set on the destroyed X", setOp(x, cidOne, val(4, 4))},
		{"an unset on the destroyed X", unsetOp(x, cidOne)},
		{"a destroy of the destroyed X", destroyOp(x)},
	} {
		commitWant(t, s, c.what, m.deeds(t, ops(c.op)), refused, 0)
	}
	commitWant(t, s, "a destroy and a spawn of Y in one deed", m.deeds(t, ops(destroyOp(y), spawnOp(y))), refused, 0)
	want := []storedRow{{id: y, cid: cidOne, value: vy}}
	if got := rowsOf(t, s, kindAll, x, y); !sameRows(got, want) {
		t.Fatalf("Rows of X and Y: %v; want %v", got, want)
	}
	if got := scanOf(t, s, kindAll, cidOne); !sameRows(got, want) {
		t.Fatalf("Scan of 1: %v; want %v", got, want)
	}
	if got := scanOf(t, s, kindAll, cidMark); len(got) != 0 {
		t.Fatalf("Scan of 3: %v; want no row, X's tag gone with X", got)
	}
	for _, c := range []ecd.CID{cidOne, cidMark} {
		if b, ok := bodyOf(t, s, x, c, nil); ok {
			t.Fatalf("Body(X, %d) after the destroy: %x, true; want no value", c, b)
		}
	}
	commitWant(t, s, "a set on Y", m.deeds(t, ops(setOp(y, cidTwo, val(4, 5)))), outcomes(ecd.Committed), 3)
}

// commitAt is row ST-10: CommitAt commits at the seq it expects and with the commit time it is given, and refuses any
// other seq, and a replay through it keeps eids, seqs, times and the log, as TestCommitAt holds it for SQLite.
// CommitAt(1) on a new store with the time knownMs commits, and Log yields knownMs; on the store at seq 1, CommitAt of
// 0, 1, 3 and 9 each answers an error that matches store.ErrSeq and names both seqs, returns 0, answers the deed
// Unknown and commits nothing, and the error says "no transaction has seq 0" for 0, "seq 1 is already committed" for
// 1 and "seq 2 is missing" for 3 and 9, the same words in every store; CommitAt(7) of no deed returns 0 and nil;
// CommitAt(2) with the time 0 commits, and Log yields a time stamped within the call. After a Commit of mixed
// outcomes at seq 3, and the destroy of an entity at seq 4, a replay of Log(0) into a new store, one CommitAt per seq
// with the deeds and the time of that seq, answers every deed Committed at its seq, and the new store answers the
// same seq, log, times, Rows, Scans and Bodies.
// Violating case: a replay that misses seq 2 is refused at seq 3 with ErrSeq, and its log holds the deed of seq 1
// alone. Skipped for a store that is not a store.Importer.
func commitAt(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	im := importer(t, s)
	m := &minter{}
	a, b, c, d, e := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind), m.mint(t, kindOther.Kind),
		m.mint(t, kindAll.Kind)
	ids := []eid.ID{a, b, c, d, e}
	out := make([]ecd.Outcome, 1)
	first := m.deeds(t, ops(spawnOp(a), setOp(a, cidOne, val(10, 1))))
	if seq, err := im.CommitAt(bg, 1, knownMs, first, out); err != nil || seq != 1 || out[0] != ecd.Committed {
		t.Fatalf("CommitAt(1) on a new store: seq %d, %v, %v; want 1, Committed", seq, out, err)
	}
	if l := readLog(t, s, 0); len(l) != 1 || l[0].ms != knownMs {
		t.Fatalf("Log(0) after CommitAt(1) with the time %d: %d deeds, the first at %d; want one at %d", knownMs,
			len(l), firstMs(l), knownMs)
	}
	second := m.deeds(t, ops(spawnOp(b), setOp(b, cidText, text('b', 300))))
	says := map[uint64]string{0: "no transaction has seq 0", 1: "seq 1 is already committed", 3: "seq 2 is missing",
		9: "seq 2 is missing"} // what the refusal of each want says on the store at seq 1
	for _, want := range []uint64{0, 1, 3, 9} {
		out[0] = ecd.Committed
		seq, err := im.CommitAt(bg, want, knownMs, second, out)
		if !errors.Is(err, store.ErrSeq) || seq != 0 || out[0] != ecd.Unknown {
			t.Fatalf("CommitAt(%d) on a store at seq 1: seq %d, %v, %v; want 0, Unknown and an error that matches "+
				"ErrSeq", want, seq, out, err)
		}
		if msg := err.Error(); !strings.Contains(msg, strconv.FormatUint(want, 10)) || !strings.Contains(msg, "2") {
			t.Fatalf("CommitAt(%d) on a store at seq 1: %q; want an error that names %d and 2", want, msg, want)
		}
		if msg := err.Error(); !strings.Contains(msg, says[want]) {
			t.Fatalf("CommitAt(%d) on a store at seq 1: %q; want an error that says %q", want, msg, says[want])
		}
		if l := readLog(t, s, 1); len(l) != 0 {
			t.Fatalf("after CommitAt(%d) was refused, Log(1) yields %d deeds; want none", want, len(l))
		}
		if v, ok := bodyOf(t, s, b, cidText, nil); ok {
			t.Fatalf("after CommitAt(%d) was refused, Body(B, 9): %d bytes; want no value", want, len(v))
		}
	}
	if seq, err := im.CommitAt(bg, 7, knownMs, nil, nil); seq != 0 || err != nil {
		t.Fatalf("CommitAt(7) of no deed: seq %d, %v; want 0, nil", seq, err)
	}
	before := time.Now().UnixMilli()
	if seq, err := im.CommitAt(bg, 2, 0, second, out); err != nil || seq != 2 || out[0] != ecd.Committed {
		t.Fatalf("CommitAt(2) on a store at seq 1: seq %d, %v, %v; want 2, Committed", seq, out, err)
	}
	after := time.Now().UnixMilli()
	if l := readLog(t, s, 1); len(l) != 1 || l[0].ms < before || l[0].ms > after {
		t.Fatalf("Log(1) after CommitAt(2) with the time 0: %d deeds, the first at %d; want one stamped from %d to %d",
			len(l), firstMs(l), before, after)
	}
	commitWant(t, s, "a mixed group", m.deeds(t,
		ops(spawnOp(c)),
		ops(setOp(e, cidOne, val(10, 2))),
		ops(spawnOp(d), setOp(d, cidTwo, val(10, 3)), setOp(d, cidMark, nil)),
		ops(spawnOp(e), setOp(e, cidOne, val(10, 4)))),
		outcomes(ecd.Committed, ecd.Refused, ecd.Committed, ecd.Committed), 3)
	commitWant(t, s, "destroy E", m.deeds(t, ops(destroyOp(e))), outcomes(ecd.Committed), 4)
	source := capture(t, s, ids)

	var groups [][]logged
	for _, l := range source.log {
		if n := len(groups); n == 0 || groups[n-1][0].seq != l.seq {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], l)
	}
	if len(groups) != 4 {
		t.Fatalf("the source log holds %d seqs; want 4", len(groups))
	}
	deedsOf := func(g []logged) []ecd.Deed {
		ds := make([]ecd.Deed, len(g))
		for i, l := range g {
			ds[i] = copyDeed(l.deed)
		}
		return ds
	}
	replay := open(t, catalog())
	rim := importer(t, replay)
	for _, g := range groups {
		res := make([]ecd.Outcome, len(g))
		seq, err := rim.CommitAt(bg, g[0].seq, g[0].ms, deedsOf(g), res)
		if err != nil || seq != g[0].seq || slices.ContainsFunc(res, func(o ecd.Outcome) bool { return o != ecd.Committed }) {
			t.Fatalf("the replay's CommitAt(%d): seq %d, %v, %v; want %d, every deed Committed", g[0].seq, seq, res, err,
				g[0].seq)
		}
	}
	replayed := capture(t, replay, ids)
	if why := diff(replayed, source); why != "" {
		t.Fatalf("the replayed store against the source: %s", why)
	}
	if why := sameTimes(replayed.log, source.log); why != "" {
		t.Fatalf("the replayed store's times against the source's: %s", why)
	}

	gap := open(t, catalog())
	gim := importer(t, gap)
	res := make([]ecd.Outcome, len(groups[0]))
	if seq, err := gim.CommitAt(bg, 1, 0, deedsOf(groups[0]), res); err != nil || seq != 1 {
		t.Fatalf("the gap replay's CommitAt(1): seq %d, %v; want 1, nil", seq, err)
	}
	res = make([]ecd.Outcome, len(groups[2]))
	if seq, err := gim.CommitAt(bg, 3, 0, deedsOf(groups[2]), res); !errors.Is(err, store.ErrSeq) || seq != 0 {
		t.Fatalf("the gap replay's CommitAt(3) on a store at seq 1: seq %d, %v; want 0 and an error that matches ErrSeq",
			seq, err)
	}
	if l := readLog(t, gap, 0); len(l) != 1 || l[0].seq != 1 {
		t.Fatalf("the gap replay's log holds %d deeds; want the deed of seq 1 alone", len(l))
	}
}

// cancelled is row ST-11: a ctx cancelled before the work starts. Commit with a cancelled ctx answers every deed
// Unknown, returns 0 and an error that matches context.Canceled, and commits nothing: Log(0) yields no deed and Rows
// no row; CommitAt of an Importer likewise. Violating case: the same deeds with a live ctx commit at seq 1. Then a
// View with the cancelled ctx answers an error that matches context.Canceled without calling its callback, and a
// Hydrate one that leaves the model engine as it was: at seq 0 with aaa Cold.
func cancelled(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e, f := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	deeds := m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, val(11, 1))), ops(spawnOp(f)))
	ctx, cancel := context.WithCancel(bg)
	cancel()
	unknown := outcomes(ecd.Unknown, ecd.Unknown)
	out := outcomes(ecd.Committed, ecd.Committed)
	if seq, err := s.Commit(ctx, deeds, out); !errors.Is(err, context.Canceled) || seq != 0 ||
		!slices.Equal(out, unknown) {
		t.Fatalf("Commit with a cancelled ctx: seq %d, outcomes %v, %v; want 0, every deed Unknown and an error that "+
			"matches context.Canceled", seq, out, err)
	}
	if im, ok := s.(store.Importer); ok {
		out = outcomes(ecd.Committed, ecd.Committed)
		if seq, err := im.CommitAt(ctx, 1, 0, deeds, out); !errors.Is(err, context.Canceled) || seq != 0 ||
			!slices.Equal(out, unknown) {
			t.Fatalf("CommitAt with a cancelled ctx: seq %d, outcomes %v, %v; want 0, every deed Unknown and an error "+
				"that matches context.Canceled", seq, out, err)
		}
	}
	if l := readLog(t, s, 0); len(l) != 0 {
		t.Fatalf("Log(0) after the cancelled commits: %d deeds; want none", len(l))
	}
	if got := rowsOf(t, s, kindAll, e, f); len(got) != 0 {
		t.Fatalf("Rows after the cancelled commits: %v; want none", got)
	}
	commitWant(t, s, "the same deeds with a live ctx", deeds, outcomes(ecd.Committed, ecd.Committed), 1)

	called := false
	if err := s.View(ctx, func(*ecd.View) error {
		called = true
		return nil
	}); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("View with a cancelled ctx: %v, callback called %v; want an error that matches context.Canceled "+
			"and no call", err, called)
	}
	en := newModel(t, catalog())
	if _, err := s.Hydrate(ctx, en, catalog()); !errors.Is(err, context.Canceled) || en.At() != 0 ||
		en.State(kindAll) != ecd.Cold {
		t.Fatalf("Hydrate with a cancelled ctx: %v, At() %d, aaa %v; want an error that matches context.Canceled, "+
			"0 and Cold", err, en.At(), en.State(kindAll))
	}
}

// keepsNothing is row ST-14: Commit keeps neither its deeds nor any Op.Value after it returns. A Commit spawns E with
// component 1 and the body 9 at seq 1; then the caller overwrites every byte of both values, the ops' entity and the
// deed's eid and Ord in its own slices. Rows, Body and Log(0) still answer what was committed. Violating case: the
// overwritten values differ from the committed ones, so a store that kept the caller's slices answers the overwrite.
func keepsNothing(t *testing.T, open Factory, _ Options) {
	s := open(t, catalog())
	m := &minter{}
	e, other := m.mint(t, kindAll.Kind), m.mint(t, kindAll.Kind)
	v1, vt := val(14, 1), text('t', 500)
	deeds := m.deeds(t, ops(spawnOp(e), setOp(e, cidOne, v1), setOp(e, cidText, vt)))
	want := copyDeeds(deeds)
	commitWant(t, s, "spawn E", deeds, outcomes(ecd.Committed), 1)
	for i := range deeds[0].Ops {
		op := &deeds[0].Ops[i]
		for j := range op.Value {
			op.Value[j] = 0xee
		}
		op.Entity = other
	}
	deeds[0].ID, deeds[0].Ord = eid.ID{}, 99
	if bytes.Equal(v1, val(14, 1)) {
		t.Fatal("the overwrite left the caller's value as it was")
	}
	wantRows := []storedRow{{id: e, cid: cidOne, value: val(14, 1)}, {id: e, cid: cidText, value: text('t', 500)}}
	if got := rowsOf(t, s, kindAll, e); !sameRows(got, wantRows) {
		t.Fatalf("Rows of E after the caller's overwrite: %v; want %v", got, wantRows)
	}
	if b, ok := bodyOf(t, s, e, cidText, nil); !ok || !bytes.Equal(b, text('t', 500)) {
		t.Fatalf("Body(E, 9) after the caller's overwrite: %d bytes, %v; want the 500 committed bytes", len(b), ok)
	}
	sameLog(t, "Log(0) after the caller's overwrite", readLog(t, s, 0), []logged{{seq: 1, deed: want[0]}})
}
