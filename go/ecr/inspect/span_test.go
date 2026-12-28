package inspect_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"code.jonnify.com/ecd-runtime/ecd"
	"code.jonnify.com/ecd-runtime/ecr/inspect"
	"code.jonnify.com/ecd-runtime/sqlite"
	"code.jonnify.com/ecd-runtime/store"
)

// The fixture's deeds by span id: s1 d1, s2 d2, s3 d4, s4 d5 and s5 d7, where d1 and d5 share the trace t1 and d2 and
// d7 the trace t2; d3 and d8 carry no span.

// none is a well-formed span id that no deed of the fixture carries.
const none = "5555555555555555"

func (f *fixture) spans(t *testing.T, texts ...string) *inspect.SpanReport {
	t.Helper()
	rep, err := inspect.InspectSpans(texts, inspect.Options{Store: f.store, Catalog: f.catalog})
	if err != nil {
		t.Fatalf("spans %v: %v", texts, err)
	}
	return rep
}

// TestSpans: the span ids of a flow's calls answer the deeds they made, in seq order whatever the order asked, each with
// its entities and trace id, and the ids that made none apart, once each (criteria A1, A2 and A3).
func TestSpans(t *testing.T) {
	f := newFixture(t)
	abs, _ := filepath.Abs(f.store)
	rep := f.spans(t, f.s[4].String(), none, f.s[1].String(), none, f.s[4].String())
	if rep.Is != "spans" || rep.Seq != 6 || rep.Store != abs || !slices.Equal(rep.Without, []string{none}) {
		t.Fatalf("report: %+v", rep)
	}
	if len(rep.Deeds) != 2 || rep.Deeds[0].Deed != f.d[1].String() || rep.Deeds[1].Deed != f.d[5].String() {
		t.Fatalf("deeds: %+v, want d1 then d5", rep.Deeds)
	}
	d := rep.Deeds[1]
	if d.Seq != 4 || d.TimeMs < f.before || d.TimeMs > f.after || *d.TraceID != f.t[1].String() ||
		*d.SpanID != f.s[4].String() || len(d.Ops) != 2 ||
		!slices.Equal(d.Entities, []string{f.y.String(), f.x.String()}) {
		t.Fatalf("d5: %+v", d)
	}
}

// TestSpansOther: a span id answers its own deed alone and not those of its trace, which under Fibervisor is the whole
// run's, and a call that made no deed answers ErrNotFound, exit 1 (bad input).
func TestSpansOther(t *testing.T) {
	f := newFixture(t)
	if rep := f.spans(t, f.s[2].String()); len(rep.Deeds) != 1 || rep.Deeds[0].Deed != f.d[2].String() {
		t.Fatalf("s2: %+v, want d2 alone", rep.Deeds)
	}
	rep, err := inspect.InspectSpans([]string{none}, inspect.Options{Store: f.store, Catalog: f.catalog})
	if rep != nil || !errors.Is(err, inspect.ErrNotFound) || inspect.ExitCode(err) != 1 {
		t.Fatalf("another call: %+v, %v, want ErrNotFound", rep, err)
	}
}

// TestSpansBad: a text that is no span id, among good ones too, and no text at all answer ErrSpan, exit 2, before the
// store is opened (bad input).
func TestSpansBad(t *testing.T) {
	good := "b7ad6b7169203331"
	missing := filepath.Join(t.TempDir(), "none.db")
	for _, texts := range [][]string{{}, {good[1:]}, {good + "0"}, {"B7AD6B7169203331"}, {""}, {good, "null"},
		{"0000000000000000"}} {
		_, err := inspect.InspectSpans(texts, inspect.Options{Store: missing, Catalog: "testdata/inspect.catalog.json"})
		if !errors.Is(err, inspect.ErrSpan) || inspect.ExitCode(err) != 2 {
			t.Fatalf("%q: %v, want ErrSpan", texts, err)
		}
		if len(texts) > 0 && !errors.Is(err, ecd.ErrSpanID) {
			t.Fatalf("%q: %v does not wrap the refusal of the span id", texts, err)
		}
	}
}

// TestSpansZero: the zero span id is refused, and does not answer the deeds that carry no span (bad input).
func TestSpansZero(t *testing.T) {
	f := newFixture(t)
	cat, err := inspect.LoadCatalog(f.catalog)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := inspect.ReadSpans(bg, f.owner, cat, []ecd.SpanID{f.s[1], {}})
	if rep != nil || !errors.Is(err, inspect.ErrSpan) {
		t.Fatalf("the zero span: %+v, %v, want ErrSpan", rep, err)
	}
}

// busy is the store of an owner that commits one more deed with the span s each time a view of it opens.
type busy struct {
	store.Viewer
	commit func()
}

func (b busy) View(ctx context.Context, f func(*ecd.View) error) error {
	return b.Viewer.View(ctx, func(v *ecd.View) error {
		b.commit()
		return f(v)
	})
}

// TestSpansBesideOwner: beside a live owner the answer names no deed above its seq, whatever the owner commits during
// the read, and it is the same after the owner has closed the store.
func TestSpansBesideOwner(t *testing.T) {
	f := newFixture(t)
	cat, err := inspect.LoadCatalog(f.catalog)
	if err != nil {
		t.Fatal(err)
	}
	r, err := sqlite.OpenReader(bg, f.store)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	n := uint32(200)
	commit := func() {
		n++
		out := make([]ecd.Outcome, 1)
		if _, err := f.owner.Commit(bg, []ecd.Deed{{ID: mint(t, sysApp, kindEch, n), TraceID: f.t[1], SpanID: f.s[1],
			Ops: []ecd.Op{{Code: ecd.OpSet, Entity: f.x, CID: 1, Value: text("live", 32)}}}}, out); err != nil ||
			out[0] != ecd.Committed {
			t.Fatalf("the owner's commit: %v, %v", out, err)
		}
	}
	rep, err := inspect.ReadSpans(bg, busy{r, commit}, cat, []ecd.SpanID{f.s[1]})
	if err != nil || rep.Seq != 6 || len(rep.Deeds) != 1 || rep.Deeds[0].Deed != f.d[1].String() {
		t.Fatalf("during a commit: %+v, %v, want d1 alone at seq 6", rep, err)
	}
	live := f.spans(t, f.s[1].String(), none)
	if live.Seq != 7 || len(live.Deeds) != 2 || live.Deeds[1].Seq != 7 {
		t.Fatalf("after the commit: %+v, want 2 deeds at seq 7", live)
	}
	if err := f.owner.Close(); err != nil {
		t.Fatal(err)
	}
	if closed := f.spans(t, f.s[1].String(), none); !reflect.DeepEqual(closed, live) {
		t.Fatalf("after the owner's close: %+v, want %+v", closed, live)
	}
}
