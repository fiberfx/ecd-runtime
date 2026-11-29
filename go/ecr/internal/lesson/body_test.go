package lesson

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
)

// bg is the context of the tests' calls that no test cancels.
var bg = context.Background()

// startMs is the time of the first eid that countMinter mints.
const startMs = 1_750_000_000_000

// countMinter mints eids of the system lsn in sequence, 1000 per millisecond.
type countMinter struct{ calls int }

func (m *countMinter) Mint(kind ecr.Code) (ecr.ID, error) {
	ms := uint64(startMs) + uint64(m.calls/1000)
	n := uint32(m.calls % 1000)
	m.calls++
	return ecr.FromParts(System, kind, ms, 1, n)
}

// spyEngine is Jacquard with the largest value that a hydration gave it for a body: its Hydrate wraps the source and
// records, for every row of a body of the catalog, the length of its Value.
type spyEngine struct {
	ecr.Engine
	bodies  map[ecr.CID]bool
	maxBody int // the longest Value of a body's row given to Hydrate
	rows    int // the rows of a body given to Hydrate
}

// spyRows is the source that spyEngine gives the engine's Hydrate.
type spyRows struct {
	src ecr.RowSource
	e   *spyEngine
}

func (s spyRows) Next(r *ecr.Row) (bool, error) {
	more, err := s.src.Next(r)
	if more && s.e.bodies[r.CID] {
		s.e.rows++
		s.e.maxBody = max(s.e.maxBody, len(r.Value))
	}
	return more, err
}

func (e *spyEngine) Hydrate(k ecr.Kind, at uint64, src ecr.RowSource) error {
	return e.Engine.Hydrate(k, at, spyRows{src, e})
}

// open opens the store at path with Jacquard behind a spyEngine, and returns the Host and the spy.
func open(t *testing.T, path string, create bool) (*ecr.Host, *spyEngine) {
	t.Helper()
	var spy *spyEngine
	var st *ecr.Store
	var err error
	if create {
		st, err = ecr.CreateStore(bg, path, Catalog())
	} else {
		st, err = ecr.OpenStore(bg, path)
	}
	if err != nil {
		t.Fatalf("open the store (create %v): %v", create, err)
	}
	o := ecr.Options{Store: st, Catalog: Catalog(), Minter: &countMinter{calls: 1000 * nextMs(path)},
		DeedKind: ecr.MustCode("ded"), Engine: func(c *ecr.Catalog) (ecr.Engine, error) {
			e, err := jacquard.New(c)
			if err != nil {
				return nil, err
			}
			spy = &spyEngine{Engine: e, bodies: map[ecr.CID]bool{CIDLessonText: true, CIDFigures: true}}
			return spy, nil
		}}
	h, err := ecr.Open(bg, o)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return h, spy
}

// opens counts the Opens of each path, so that each Open of a path mints its eids in a millisecond of its own.
var opens = map[string]int{}

func nextMs(path string) int {
	opens[path]++
	return opens[path]
}

// text returns n bytes of a text that differs at every position, from the seed s.
func text(n int, s byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a' + byte((i+int(s))%26)
	}
	return b
}

// view calls f with one view of the store of h and fails the test when the view fails.
func view(t *testing.T, h *ecr.Host, f func(v *ecr.View)) {
	t.Helper()
	if err := h.Store().View(bg, func(v *ecr.View) error {
		f(v)
		return nil
	}); err != nil {
		t.Fatalf("View: %v", err)
	}
}

// stored returns the value of component c of id that Rows in the view v reads, and whether the store holds one.
func stored(t *testing.T, v *ecr.View, id ecr.ID, c ecr.CID) ([]byte, bool) {
	t.Helper()
	var val []byte
	var ok bool
	err := v.Rows(ecr.KindOf(id), []ecr.ID{id}, func(src ecr.RowSource) error {
		var r ecr.Row
		for {
			more, err := src.Next(&r)
			if err != nil || !more {
				return err
			}
			if r.CID == c {
				val, ok = slices.Clone(r.Value), true
			}
		}
	})
	if err != nil {
		t.Fatalf("Rows(%v): %v", id, err)
	}
	return val, ok
}

// kindBytes returns the KindStats.Bytes and the State of kind k in the engine of h.
func kindBytes(t *testing.T, h *ecr.Host, k ecr.Kind) (int64, ecr.State) {
	t.Helper()
	for _, ks := range h.Engine().Stats().Kinds {
		if ks.Kind == k {
			return ks.Bytes, ks.State
		}
	}
	t.Fatalf("Stats holds no kind %v", k)
	return 0, 0
}

// spawned returns the eids that res minted for the placeholders rs.
func spawned(t *testing.T, res ecr.Result, rs []ecr.Ref) []ecr.ID {
	t.Helper()
	ids := make([]ecr.ID, len(rs))
	for i, r := range rs {
		id, err := res.Spawned(r)
		if err != nil {
			t.Fatalf("Spawned %d: %v", i, err)
		}
		ids[i] = id
	}
	return ids
}

// TestBodyRoundTrip holds criterion A2 of story 46 (row BD-02): a body set through its generated handle with a value of
// length L, from 0 to the body's cap, is held by the store whole: Rows of a view and the handle's Get, which reads the
// store, answer the same L bytes after the flush and again after the host is reopened, and after a rewrite to a shorter
// value. The engine keeps only the body's presence: Has answers true from it, Engine.Get appends no byte, and the
// kind's KindStats.Bytes grow by less than the sum of the lengths, as before and after the reopen. The reopen hydrates
// the kind with no body value: every row of a body that the engine's Hydrate is given has a Value of length 0.
func TestBodyRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lesson.db")
	h, _ := open(t, path, true)
	lengths := []int{0, 1, SizeTitle, 4097, 27 * 1024, 98 * 1024, CapLessonText}
	figures := 98 * 1024
	before, _ := kindBytes(t, h, KindEch)
	b, err := h.Register(0, "lesson")
	if err != nil {
		t.Fatal(err)
	}
	var refs []ecr.Ref
	sum := 0
	for i, n := range lengths {
		title, err := NewText64(fmt.Sprintf("lesson %d", i))
		if err != nil {
			t.Fatal(err)
		}
		r := SpawnEch(b, EchEntity{Title: title})
		if err := LessonText.Set(b, r, text(n, byte(i))); err != nil {
			t.Fatalf("LessonText.Set of %d bytes: %v", n, err)
		}
		if err := Figures.SetString(b, r, string(text(figures, byte(i+1)))); err != nil {
			t.Fatalf("Figures.SetString of %d bytes: %v", figures, err)
		}
		refs = append(refs, r)
		sum += n + figures
	}
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	ids := spawned(t, res, refs)
	check := func(stage string, rewritten map[int][]byte) {
		t.Helper()
		for i, id := range ids {
			want := text(lengths[i], byte(i))
			if v, ok := rewritten[i]; ok {
				want = v
			}
			view(t, h, func(v *ecr.View) {
				got, ok := stored(t, v, id, CIDLessonText)
				if !ok || !bytes.Equal(got, want) {
					t.Fatalf("%s: Rows of the lesson_text of %v: %d bytes, held %v; want the %d bytes set", stage, id, len(got), ok,
						len(want))
				}
				got, ok, err := LessonText.Get(v, id)
				if err != nil || !ok || !bytes.Equal(got, want) {
					t.Fatalf("%s: LessonText.Get(%v): %d bytes, %v, %v; want the %d bytes set", stage, id, len(got), ok, err,
						len(want))
				}
				got, ok, err = Figures.Get(v, id)
				if err != nil || !ok || !bytes.Equal(got, text(figures, byte(i+1))) {
					t.Fatalf("%s: Figures.Get(%v): %d bytes, %v, %v; want the %d bytes set", stage, id, len(got), ok, err,
						figures)
				}
			})
			if has, err := LessonText.Has(h.Engine(), id); err != nil || !has {
				t.Fatalf("%s: LessonText.Has(%v) from the engine: %v, %v; want true", stage, id, has, err)
			}
			if got, err := h.Engine().Get(id, CIDLessonText, nil); err != nil || len(got) != 0 {
				t.Fatalf("%s: Engine.Get of the lesson_text of %v: %d bytes, %v; want no byte and nil", stage, id, len(got), err)
			}
			if e, ok, err := GetEch(h.Engine(), id); err != nil || !ok || e.Title.String() != fmt.Sprintf("lesson %d", i) {
				t.Fatalf("%s: GetEch(%v): %q, %v, %v", stage, id, e.Title.String(), ok, err)
			}
		}
		after, state := kindBytes(t, h, KindEch)
		if state != ecr.Warm || after-before >= int64(sum) {
			t.Fatalf("%s: the kind ech is %v and its Bytes grew by %d, the bodies hold %d: want Warm and less", stage, state,
				after-before, sum)
		}
	}
	check("flush", nil)

	h.Close()
	h, spy := open(t, path, false)
	if h.Cold() != nil {
		t.Fatalf("reopen: Cold %v; want nil", h.Cold())
	}
	if spy.rows != 2*len(ids) || spy.maxBody != 0 {
		t.Fatalf("reopen: the hydration gave the engine %d rows of a body, the longest of %d bytes; want %d rows of 0 bytes",
			spy.rows, spy.maxBody, 2*len(ids))
	}
	check("reopen", nil)

	b, err = h.Register(0, "lesson")
	if err != nil {
		t.Fatal(err)
	}
	short := text(10, 'q')
	if err := LessonText.Set(b, ecr.Of(ids[len(ids)-1]), short); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Flush(bg); err != nil {
		t.Fatalf("Flush of the rewrite: %v", err)
	}
	check("rewrite", map[int][]byte{len(ids) - 1: short})
}

// TestBodyOnly holds criterion A3 of story 46 (row BD-03): the All kind ech holds x, of the archetype with the title
// that the engine holds, and y, which holds only its two bodies. After a reopen, ecr.Open leaves no kind Cold: ech is
// Warm, both entities are alive in the engine, x reads its title, y holds both bodies and no title, the declared
// queries answer x and y apart, and y's bodies read from the store. Once ech also holds z, alive with no component
// value and no body, a reopen still leaves ech Warm and no kind Cold (S4 of rung 31: a presence row makes z resident
// in the empty archetype): GetEch of z answers false and nil, a Get of its title ErrAbsent, every Has false and nil,
// and the query untitled answers y and z.
func TestBodyOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lesson.db")
	h, _ := open(t, path, true)
	b, err := h.Register(0, "lesson")
	if err != nil {
		t.Fatal(err)
	}
	title, err := NewText64("go tour")
	if err != nil {
		t.Fatal(err)
	}
	rx := SpawnEch(b, EchEntity{Title: title})
	ry := b.Spawn(KindEch)
	lesson, figures := text(27*1024, 3), text(98*1024, 5)
	if err := LessonText.Set(b, ry, lesson); err != nil {
		t.Fatal(err)
	}
	if err := Figures.Set(b, ry, figures); err != nil {
		t.Fatal(err)
	}
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	x, y := spawned(t, res, []ecr.Ref{rx})[0], spawned(t, res, []ecr.Ref{ry})[0]

	h.Close()
	h, _ = open(t, path, false)
	if h.Cold() != nil {
		t.Fatalf("reopen: Cold %v; want nil, the kind ech Warm", h.Cold())
	}
	if st := h.Engine().State(KindEch); st != ecr.Warm {
		t.Fatalf("reopen: State(ech) %v; want Warm", st)
	}
	if e, ok, err := GetEch(h.Engine(), x); err != nil || !ok || e.Title.String() != "go tour" {
		t.Fatalf("GetEch(x): %q, %v, %v; want the title", e.Title.String(), ok, err)
	}
	for _, c := range []struct {
		name string
		has  func(ecr.EngineReader, ecr.ID) (bool, error)
		want bool
	}{{"LessonText", LessonText.Has, true}, {"Figures", Figures.Has, true}, {"Title", Title.Has, false}} {
		if got, err := c.has(h.Engine(), y); err != nil || got != c.want {
			t.Fatalf("%s.Has(y) from the engine: %v, %v; want %v and nil", c.name, got, err, c.want)
		}
	}
	for q, want := range map[ecr.QID][]ecr.ID{QIDTitled: {x}, QIDUntitled: {y}} {
		var ans ecr.Answer
		if err := h.Engine().Query(q, nil, &ans); err != nil || !slices.Equal(ans.IDs, want) {
			t.Fatalf("Query %d: %v, %v; want %v", q, ans.IDs, err, want)
		}
	}
	view(t, h, func(v *ecr.View) {
		if got, ok, err := LessonText.Get(v, y); err != nil || !ok || !bytes.Equal(got, lesson) {
			t.Fatalf("LessonText.Get(y): %d bytes, %v, %v; want the %d bytes set", len(got), ok, err, len(lesson))
		}
		if got, ok, err := Figures.Get(v, y); err != nil || !ok || !bytes.Equal(got, figures) {
			t.Fatalf("Figures.Get(y): %d bytes, %v, %v; want the %d bytes set", len(got), ok, err, len(figures))
		}
		if got, ok, err := LessonText.Get(v, x); err != nil || ok || got != nil {
			t.Fatalf("LessonText.Get(x): %d bytes, %v, %v; want nil, false and nil", len(got), ok, err)
		}
	})

	b, err = h.Register(0, "lesson")
	if err != nil {
		t.Fatal(err)
	}
	rz := b.Spawn(KindEch)
	res, err = h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush of z: %v", err)
	}
	z := spawned(t, res, []ecr.Ref{rz})[0]
	h.Close()
	h, _ = open(t, path, false)
	if h.Cold() != nil {
		t.Fatalf("reopen with z: Cold %v; want nil, z present with no value", h.Cold())
	}
	if st := h.Engine().State(KindEch); st != ecr.Warm {
		t.Fatalf("reopen with z: State(ech) %v; want Warm", st)
	}
	if e, ok, err := GetEch(h.Engine(), z); err != nil || ok {
		t.Fatalf("GetEch(z): %q, %v, %v; want false and nil", e.Title.String(), ok, err)
	}
	if _, err := h.Engine().Get(z, CIDTitle, nil); !errors.Is(err, ecr.ErrAbsent) {
		t.Fatalf("Get(z, title): %v; want an error that matches ErrAbsent", err)
	}
	for _, c := range []struct {
		name string
		has  func(ecr.EngineReader, ecr.ID) (bool, error)
	}{{"LessonText", LessonText.Has}, {"Figures", Figures.Has}, {"Title", Title.Has}, {"Done", Done.Has}} {
		if got, err := c.has(h.Engine(), z); err != nil || got {
			t.Fatalf("%s.Has(z) from the engine: %v, %v; want false and nil", c.name, got, err)
		}
	}
	var ans ecr.Answer
	if err := h.Engine().Query(QIDUntitled, nil, &ans); err != nil || len(ans.IDs) != 2 ||
		!slices.Contains(ans.IDs, y) || !slices.Contains(ans.IDs, z) {
		t.Fatalf("Query untitled with z: %v, %v; want y %v and z %v", ans.IDs, err, y, z)
	}
}

// TestBodyCap holds the first bad input of story 46 (row BD-04): a value over a body's cap is refused, naming the body,
// the value's length and the cap, and nothing commits. The handle's Set and SetString refuse it with an error that
// matches ErrValue and record nothing; a value of exactly the cap is recorded. A flush whose buffer holds a set of the
// body over its cap, recorded through Buffer.Set past the handle, is refused with an error that matches ErrOp, and
// neither the store nor the engine changes: the seq, At and the values stay as they were, for the deed of the other
// buffer too. The deed that holds a body and a component within bounds commits whole.
func TestBodyCap(t *testing.T) {
	h, _ := open(t, filepath.Join(t.TempDir(), "lesson.db"), true)
	b, err := h.Register(0, "lesson")
	if err != nil {
		t.Fatal(err)
	}
	over := text(CapFigures+1, 7)
	want := fmt.Sprintf("figures: %d bytes, at most %d", CapFigures+1, CapFigures)
	r := b.Spawn(KindEch)
	for _, c := range []struct {
		name string
		set  func() error
	}{
		{"Set", func() error { return Figures.Set(b, r, over) }},
		{"SetString", func() error { return Figures.SetString(b, r, string(over)) }},
	} {
		err := c.set()
		if !errors.Is(err, ecr.ErrValue) || !strings.Contains(err.Error(), want) {
			t.Fatalf("Figures.%s of %d bytes: %v; want an error that matches ErrValue and holds %q", c.name, len(over), err, want)
		}
		if b.Len() != 1 {
			t.Fatalf("Figures.%s of %d bytes recorded: the buffer holds %d records, want 1", c.name, len(over), b.Len())
		}
	}
	title, err := NewText64("whole")
	if err != nil {
		t.Fatal(err)
	}
	Title.Set(b, r, title)
	if err := Figures.Set(b, r, over[:CapFigures]); err != nil {
		t.Fatalf("Figures.Set of %d bytes, the cap: %v", CapFigures, err)
	}
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	id := spawned(t, res, []ecr.Ref{r})[0]
	view(t, h, func(v *ecr.View) {
		if got, ok, err := Figures.Get(v, id); err != nil || !ok || !bytes.Equal(got, over[:CapFigures]) {
			t.Fatalf("Figures.Get: %d bytes, %v, %v; want the %d bytes set", len(got), ok, err, CapFigures)
		}
	})
	if e, ok, err := GetEch(h.Engine(), id); err != nil || !ok || e.Title.String() != "whole" {
		t.Fatalf("GetEch: %q, %v, %v; the deed of a body and a component commits whole", e.Title.String(), ok, err)
	}

	seq, at := res.Seq, h.Engine().At()
	other, err := h.Register(1, "other")
	if err != nil {
		t.Fatal(err)
	}
	ro := other.Spawn(KindEch)
	Title.Set(other, ro, title)
	b.Set(ecr.Of(id), CIDFigures, over)
	Title.Set(b, ecr.Of(id), titleOf(t, "changed"))
	_, err = h.Flush(bg)
	want = fmt.Sprintf("body %d \"figures\" holds %d bytes, at most %d", CIDFigures, CapFigures+1, CapFigures)
	if !errors.Is(err, ecr.ErrOp) || !strings.Contains(err.Error(), want) {
		t.Fatalf("Flush of a body over its cap: %v; want an error that matches ErrOp and holds %q", err, want)
	}
	if h.Engine().At() != at {
		t.Fatalf("after the refused flush, At %d; want %d", h.Engine().At(), at)
	}
	var held []ecr.Row
	err = h.Store().View(bg, func(v *ecr.View) error {
		if v.Seq() != seq {
			return fmt.Errorf("the store's seq %d; want %d", v.Seq(), seq)
		}
		return v.Rows(KindEch, []ecr.ID{id}, func(src ecr.RowSource) error {
			var r ecr.Row
			for {
				more, err := src.Next(&r)
				if err != nil || !more {
					return err
				}
				held = append(held, ecr.Row{Entity: r.Entity, CID: r.CID, Value: slices.Clone(r.Value)})
			}
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range held {
		switch row.CID {
		case CIDFigures:
			if !bytes.Equal(row.Value, over[:CapFigures]) {
				t.Fatalf("after the refused flush, the store's figures hold %d bytes; want the %d bytes before", len(row.Value), CapFigures)
			}
		case CIDTitle:
			if !bytes.Equal(row.Value, title.Append(nil)) {
				t.Fatalf("after the refused flush, the store's title changed")
			}
		}
	}
	if e, ok, err := GetEch(h.Engine(), id); err != nil || !ok || e.Title.String() != "whole" {
		t.Fatalf("after the refused flush, GetEch: %q, %v, %v; want the title before", e.Title.String(), ok, err)
	}
	if b.Len() != 0 || other.Len() != 0 {
		t.Fatalf("after the refused flush, the buffers hold %d and %d records; want 0", b.Len(), other.Len())
	}
}

// titleOf returns s as a TitleValue, or fails the test.
func titleOf(t *testing.T, s string) TitleValue {
	t.Helper()
	v, err := NewText64(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
