package inspect_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/ecr/inspect"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// bg is the context of the tests' calls that no test cancels.
var bg = context.Background()

// fixture is an owner store of the catalog testdata/inspect.catalog.json, built by commits, and the owner that holds
// it for the whole test. Its seqs:
//
//	1  d1 (t1, s1): spawn x, set x title "first", stats s0, note, pinned
//	2  d2 ord 0 (t2, s2): set x title "changed"; d3 ord 1 (no trace): spawn y, set y title "draft", parent x
//	3  d4 (t3, s3): unset x pinned, set x score 1.25
//	4  d5 (t1, s4): destroy y, set x score 2.5
//	5  d6 ord 0, refused: set x title "ghost", spawn x (x is alive); d7 ord 1 (t2, s5): set x stats s1
//	6  d8 (no trace): spawn w, set w cid 9, set w title of length 40, set w note of bytes that are not UTF-8
type fixture struct {
	store, catalog string
	owner          *sqlite.Store
	x, y, w, z     eid.ID // z is never spawned
	d              [9]eid.ID
	t              [4]ecd.TraceID
	s              [6]ecd.SpanID
	note           []byte
	refused        []ecd.Outcome // the outcomes of seq 5
	before, after  int64         // Unix ms around the commits
}

var (
	sysApp  = eid.MustCode("app")
	kindEch = eid.MustCode("ech")
	kindDrf = eid.MustCode("drf")
	t0      = uint64(1_764_340_000_000)
)

func mint(t *testing.T, sys, kind eid.Code, n uint32) eid.ID {
	t.Helper()
	id, err := eid.FromParts(sys, kind, t0+uint64(n), 1, n)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func trace(t *testing.T, s string) ecd.TraceID {
	t.Helper()
	id, err := ecd.ParseTraceID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func span(t *testing.T, s string) ecd.SpanID {
	t.Helper()
	id, err := ecd.ParseSpanID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// text is the codec bytes of text[n]: the length byte, the text, then zero bytes.
func text(s string, n int) []byte {
	b := make([]byte, 1+n)
	b[0] = byte(len(s))
	copy(b[1:], s)
	return b
}

// stats is the codec bytes of the component stats, encoded here by SQ-37 and not by the package under test.
func stats(a uint8, bb uint16, c uint32, d uint64, e int8, f int16, g int32, h int64, i float32, j float64, k bool,
	l [4]byte, m string, n eid.ID) []byte {
	var b []byte
	b = append(b, a)
	b = binary.BigEndian.AppendUint16(b, bb)
	b = binary.BigEndian.AppendUint32(b, c)
	b = binary.BigEndian.AppendUint64(b, d)
	b = append(b, uint8(e))
	b = binary.BigEndian.AppendUint16(b, uint16(f))
	b = binary.BigEndian.AppendUint32(b, uint32(g))
	b = binary.BigEndian.AppendUint64(b, uint64(h))
	b = binary.BigEndian.AppendUint32(b, math.Float32bits(i))
	b = binary.BigEndian.AppendUint64(b, math.Float64bits(j))
	if k {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}
	b = append(b, l[:]...)
	b = append(b, text(m, 8)...)
	return append(b, n[:]...)
}

func f32(v float32) []byte { return binary.BigEndian.AppendUint32(nil, math.Float32bits(v)) }

// fixtureCatalog is the catalog of testdata/inspect.catalog.json as the store records it: each component's CID, name,
// form and codec size, the size of a body its cap, 1 MiB when the file names none. Inspect reads the store with a
// Reader and compares no record.
func fixtureCatalog() *ecd.Catalog {
	return &ecd.Catalog{Components: []ecd.ComponentDef{
		{CID: 1, Name: "title", Form: ecd.Component, Size: 33},
		{CID: 2, Name: "stats", Form: ecd.Component, Size: 72},
		{CID: 3, Name: "parent", Form: ecd.Component, Size: 16},
		{CID: 4, Name: "note", Form: ecd.Body, Size: 1 << 20},
		{CID: 5, Name: "pinned", Form: ecd.Tag},
		{CID: 6, Name: "score", Form: ecd.Component, Size: 4},
	}}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{store: filepath.Join(dir, "app.db"), catalog: filepath.Join("testdata", "inspect.catalog.json")}
	owner, err := sqlite.Create(bg, f.store, fixtureCatalog())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Close() })
	f.owner = owner
	f.x, f.y, f.w, f.z = mint(t, sysApp, kindEch, 1), mint(t, sysApp, kindDrf, 2), mint(t, sysApp, kindEch, 3),
		mint(t, sysApp, kindEch, 4)
	for i := range f.d {
		f.d[i] = mint(t, sysApp, kindEch, uint32(100+i)) // the deeds are of the entities' kind, as mx-team mints them
	}
	f.t = [4]ecd.TraceID{{}, trace(t, "0af7651916cd43dd8448eb211c80319c"), trace(t, "4bf92f3577b34da6a3ce929d0e0e4736"),
		trace(t, "11111111111111111111111111111111")}
	f.s = [6]ecd.SpanID{{}, span(t, "b7ad6b7169203331"), span(t, "00f067aa0ba902b7"), span(t, "2222222222222222"),
		span(t, "3333333333333333"), span(t, "4444444444444444")}
	f.note = []byte("# Lesson\nline two\n")
	s0 := stats(1, 0, 0, 0, 0, 0, 0, 0, 0, 0, false, [4]byte{}, "", eid.ID{})
	s1 := stats(200, 65000, 4_000_000_000, math.MaxUint64, -5, -300, -70000, -9007199254740993, 1.5, -0.25, true,
		[4]byte{0xde, 0xad, 0xbe, 0xef}, "hi", f.y)
	set := func(id eid.ID, c ecd.CID, v []byte) ecd.Op {
		return ecd.Op{Code: ecd.OpSet, Entity: id, CID: c, Value: v}
	}
	op := func(code ecd.OpCode, id eid.ID, c ecd.CID) ecd.Op { return ecd.Op{Code: code, Entity: id, CID: c} }
	commit := func(want uint64, deeds ...ecd.Deed) []ecd.Outcome {
		t.Helper()
		out := make([]ecd.Outcome, len(deeds))
		seq, err := owner.Commit(bg, deeds, out)
		if err != nil || seq != want {
			t.Fatalf("commit: seq %d, %v; want seq %d", seq, err, want)
		}
		return out
	}
	f.before = time.Now().UnixMilli()
	commit(1, ecd.Deed{ID: f.d[1], TraceID: f.t[1], SpanID: f.s[1], Ops: []ecd.Op{op(ecd.OpSpawn, f.x, 0),
		set(f.x, 1, text("first", 32)), set(f.x, 2, s0), set(f.x, 4, f.note), set(f.x, 5, nil)}})
	commit(2, ecd.Deed{ID: f.d[2], TraceID: f.t[2], SpanID: f.s[2], Ops: []ecd.Op{set(f.x, 1, text("changed", 32))}},
		ecd.Deed{ID: f.d[3], Ord: 1, Ops: []ecd.Op{op(ecd.OpSpawn, f.y, 0), set(f.y, 1, text("draft", 32)),
			set(f.y, 3, f.x[:])}})
	commit(3, ecd.Deed{ID: f.d[4], TraceID: f.t[3], SpanID: f.s[3], Ops: []ecd.Op{op(ecd.OpUnset, f.x, 5),
		set(f.x, 6, f32(1.25))}})
	commit(4, ecd.Deed{ID: f.d[5], TraceID: f.t[1], SpanID: f.s[4], Ops: []ecd.Op{op(ecd.OpDestroy, f.y, 0),
		set(f.x, 6, f32(2.5))}})
	f.refused = commit(5, ecd.Deed{ID: f.d[6], Ops: []ecd.Op{set(f.x, 1, text("ghost", 32)), op(ecd.OpSpawn, f.x, 0)}},
		ecd.Deed{ID: f.d[7], Ord: 1, TraceID: f.t[2], SpanID: f.s[5], Ops: []ecd.Op{set(f.x, 2, s1)}})
	bad := text("", 32)
	bad[0] = 40
	commit(6, ecd.Deed{ID: f.d[8], Ops: []ecd.Op{op(ecd.OpSpawn, f.w, 0), set(f.w, 1, bad), set(f.w, 4, []byte{0xff, 0, 1}),
		set(f.w, 9, []byte("zz"))}})
	f.after = time.Now().UnixMilli()
	return f
}

func (f *fixture) inspect(t *testing.T, id eid.ID, body bool) *inspect.Report {
	t.Helper()
	rep, err := inspect.Inspect(id.String(), inspect.Options{Store: f.store, Catalog: f.catalog, Body: body})
	if err != nil {
		t.Fatalf("inspect %v: %v", id, err)
	}
	return rep
}

// object marshals the report and decodes its JSON with numbers kept as their text.
func object(t *testing.T, rep *inspect.Report) (map[string]any, string) {
	t.Helper()
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m, string(b)
}

// TestFind: an eid of the catalog's system and kind answers the store and the catalog that own it, and the catalog's
// kind with its residency, budget and components (criterion A1).
func TestFind(t *testing.T) {
	f := newFixture(t)
	abs, _ := filepath.Abs(f.store)
	cat, _ := filepath.Abs(f.catalog)
	rep := f.inspect(t, f.x, false)
	o := rep.Owner
	if rep.Is != "entity" || rep.EID != f.x.String() || o.Store != abs || o.Catalog != cat || o.Package != "inspecttest" ||
		o.System != "app" || o.Kind != "ech" || o.Residency != "all" || o.Budget != 0 {
		t.Fatalf("x: %+v", rep)
	}
	if len(o.Components) != 2 || o.Components[0] != (inspect.Member{Name: "title"}) ||
		o.Components[1] != (inspect.Member{Name: "stats", Optional: true}) {
		t.Fatalf("x components: %+v", o.Components)
	}
	rep = f.inspect(t, f.y, false)
	o = rep.Owner
	if rep.Is != "entity" || o.Kind != "drf" || o.Residency != "touched" || o.Budget != 4096 || len(o.Components) != 2 ||
		o.Components[1].Name != "parent" {
		t.Fatalf("y: %+v", rep)
	}
	m, _ := object(t, rep)
	jo := m["owner"].(map[string]any)
	if m["is"] != "entity" || jo["residency"] != "touched" || jo["budget"] != json.Number("4096") || jo["store"] != abs ||
		jo["system"] != "app" || jo["kind"] != "drf" {
		t.Fatalf("y JSON: %v", m)
	}
}

// TestState: an entity answers each component present, decoded by the catalog's field types at the store's seq, the
// names of the components present as its archetype, and that it is read from the store (criterion A2).
func TestState(t *testing.T) {
	f := newFixture(t)
	rep := f.inspect(t, f.x, false)
	s := rep.State
	if rep.Seq != 6 || s.Seq != 6 || s.Source != "store" || !s.Alive {
		t.Fatalf("x state: seq %d %+v", rep.Seq, s)
	}
	if got := strings.Join(s.Archetype, " "); got != "title stats note score" {
		t.Fatalf("x archetype %q", got)
	}
	m, raw := object(t, rep)
	cs := m["state"].(map[string]any)["components"].([]any)
	title := cs[0].(map[string]any)
	if title["value"] != "changed" || title["cid"] != json.Number("1") || title["type"] != "text[32]" ||
		title["size"] != json.Number("33") {
		t.Fatalf("title: %q", title)
	}
	want := `"value":{"a":200,"b":65000,"c":4000000000,"d":18446744073709551615,"e":-5,"f":-300,"g":-70000,` +
		`"h":-9007199254740993,"i":1.5,"j":-0.25,"k":true,"l":"deadbeef","m":"hi","n":"` + f.y.String() + `"}`
	if !strings.Contains(raw, want) {
		t.Fatalf("stats: want %s in\n%s", want, raw)
	}
	if score := cs[3].(map[string]any); score["value"] != json.Number("2.5") || score["name"] != "score" {
		t.Fatalf("score: %v", score)
	}
	// a value that does not decode, and a CID the catalog does not declare, keep their bytes
	rep = f.inspect(t, f.w, false)
	if len(rep.State.Components) != 3 {
		t.Fatalf("w: %+v", rep.State)
	}
	if v := rep.State.Components[0]; v.Name != "title" || v.Value != nil || v.Error != "text length 40, at most 32" ||
		!strings.HasPrefix(v.Hex, "28") {
		t.Fatalf("w title: %+v", v)
	}
	if v := rep.State.Components[2]; v.CID != 9 || v.Form != "unknown" || v.Hex != "7a7a" {
		t.Fatalf("w cid 9: %+v", v)
	}
}

// TestBody: a body is its size and sha256 digest; its bytes are shown only with Body, as text when they are UTF-8 and
// as base64 otherwise (criterion A2).
func TestBody(t *testing.T) {
	f := newFixture(t)
	sum := sha256.Sum256(f.note)
	v := f.inspect(t, f.x, false).State.Components[2]
	if v.Name != "note" || v.Form != "body" || v.Size != len(f.note) || v.SHA256 != hex.EncodeToString(sum[:]) ||
		v.Text != nil || v.Base64 != nil {
		t.Fatalf("note without Body: %+v", v)
	}
	_, raw := object(t, f.inspect(t, f.x, false))
	if strings.Contains(raw, "line two") {
		t.Fatalf("the body's bytes are in the JSON without Body: %s", raw)
	}
	v = f.inspect(t, f.x, true).State.Components[2]
	if v.Text == nil || *v.Text != string(f.note) || v.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("note with Body: %+v", v)
	}
	v = f.inspect(t, f.w, true).State.Components[1]
	if v.Base64 == nil || *v.Base64 != "/wAB" || v.Text != nil || v.Size != 3 {
		t.Fatalf("w note with Body: %+v", v)
	}
}

// TestHistory: an entity lists the deeds that touched it, in seq and ord order, each with its ops on the entity, its
// outcome, commit time, trace id and span id; a destroyed entity is gone with no component (criterion A3).
func TestHistory(t *testing.T) {
	f := newFixture(t)
	rep := f.inspect(t, f.x, false)
	h := rep.History
	type want struct {
		seq   uint64
		ord   uint32
		deed  eid.ID
		trace ecd.TraceID
		span  ecd.SpanID
		ops   string
	}
	wants := []want{
		{1, 0, f.d[1], f.t[1], f.s[1], "spawn set:title set:stats set:note set:pinned"},
		{2, 0, f.d[2], f.t[2], f.s[2], "set:title"},
		{3, 0, f.d[4], f.t[3], f.s[3], "unset:pinned set:score"},
		{4, 0, f.d[5], f.t[1], f.s[4], "set:score"},
		{5, 1, f.d[7], f.t[2], f.s[5], "set:stats"},
	}
	if len(h) != len(wants) {
		t.Fatalf("x history: %d deeds, want %d: %+v", len(h), len(wants), h)
	}
	for i, w := range wants {
		d := h[i]
		var ops []string
		for _, op := range d.Ops {
			s := op.Op
			if op.Component != "" {
				s += ":" + op.Component
			}
			ops = append(ops, s)
		}
		if d.Seq != w.seq || d.Ord != w.ord || d.Deed != w.deed.String() || d.Outcome != "committed" ||
			d.TraceID == nil || *d.TraceID != w.trace.String() || d.SpanID == nil || *d.SpanID != w.span.String() ||
			strings.Join(ops, " ") != w.ops {
			t.Fatalf("x history %d: %+v ops %v, want %+v", i, d, ops, w)
		}
		if d.TimeMs < f.before || d.TimeMs > f.after || d.Time != time.UnixMilli(d.TimeMs).UTC().Format("2006-01-02T15:04:05.000Z") {
			t.Fatalf("x history %d: time %s %d, want within %d to %d", i, d.Time, d.TimeMs, f.before, f.after)
		}
	}
	m, _ := object(t, rep)
	jh := m["history"].([]any)
	if first := jh[0].(map[string]any); first["trace_id"] != f.t[1].String() || first["span_id"] != f.s[1].String() ||
		first["outcome"] != "committed" || first["seq"] != json.Number("1") {
		t.Fatalf("x history JSON: %v", first)
	}
	rep = f.inspect(t, f.y, false)
	if rep.Is != "entity" || rep.State.Alive || len(rep.State.Components) != 0 || len(rep.History) != 2 ||
		rep.History[0].Deed != f.d[3].String() || rep.History[0].TraceID != nil || rep.History[0].SpanID != nil ||
		rep.History[1].Seq != 4 || rep.History[1].Ops[0].Op != "destroy" {
		t.Fatalf("y: %+v", rep)
	}
	m, _ = object(t, rep)
	if first := m["history"].([]any)[0].(map[string]any); first["trace_id"] != nil {
		t.Fatalf("y history JSON: a deed with no trace has trace_id %v, want null", first["trace_id"])
	}
}

// TestDeed: the eid of a deed answers its seq, ord, commit time, trace id and span id, its ops and the entities they
// touched, in op order.
func TestDeed(t *testing.T) {
	f := newFixture(t)
	rep := f.inspect(t, f.d[5], false)
	d := rep.Deed
	if rep.Is != "deed" || rep.State != nil || d == nil || d.Seq != 4 || d.Ord != 0 || d.Deed != f.d[5].String() ||
		*d.TraceID != f.t[1].String() || *d.SpanID != f.s[4].String() || d.Outcome != "committed" ||
		d.TimeMs < f.before || d.TimeMs > f.after {
		t.Fatalf("d5: %+v", rep)
	}
	if strings.Join(d.Entities, " ") != f.y.String()+" "+f.x.String() || len(d.Ops) != 2 || d.Ops[0].Op != "destroy" ||
		d.Ops[0].Entity != f.y.String() || d.Ops[1].Component != "score" || d.Ops[1].Entity != f.x.String() {
		t.Fatalf("d5 ops: %+v", d)
	}
	m, _ := object(t, rep)
	jd := m["deed"].(map[string]any)
	if m["is"] != "deed" || m["state"] != nil || jd["seq"] != json.Number("4") || jd["trace_id"] != f.t[1].String() ||
		len(jd["entities"].([]any)) != 2 {
		t.Fatalf("d5 JSON: %v", m)
	}
	if d1 := f.inspect(t, f.d[1], false).Deed; len(d1.Ops) != 5 || strings.Join(d1.Entities, " ") != f.x.String() {
		t.Fatalf("d1: five ops on x name x once: %+v", d1)
	}
	rep = f.inspect(t, f.d[3], false)
	if rep.Deed.Seq != 2 || rep.Deed.Ord != 1 || rep.Deed.TraceID != nil || len(rep.Deed.Entities) != 1 {
		t.Fatalf("d3: %+v", rep.Deed)
	}
}

// TestOutcome: the log holds committed deeds only. A deed that Commit refused leaves no deed, so its eid is not found,
// and no history names it; every deed named has the outcome "committed".
func TestOutcome(t *testing.T) {
	f := newFixture(t)
	if len(f.refused) != 2 || f.refused[0] != ecd.Refused || f.refused[1] != ecd.Committed {
		t.Fatalf("outcomes of seq 5: %v", f.refused)
	}
	_, err := inspect.Inspect(f.d[6].String(), inspect.Options{Store: f.store, Catalog: f.catalog})
	if !errors.Is(err, inspect.ErrNotFound) || inspect.ExitCode(err) != 1 {
		t.Fatalf("refused deed d6: %v", err)
	}
	rep := f.inspect(t, f.x, false)
	if v := rep.State.Components[0].Value; v != "changed" {
		t.Fatalf("x title %v: the refused deed changed it", v)
	}
	for _, d := range rep.History {
		if d.Deed == f.d[6].String() || d.Outcome != "committed" {
			t.Fatalf("x history: %+v", d)
		}
	}
}

// TestParse: an eid that does not parse answers the eid refusal, exit 2, before any store is opened (bad input).
func TestParse(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		text string
		want error
	}{{"app_ech_", eid.ErrLength}, {"APP_ech_23obzcbapvupu2272222", eid.ErrAlphabet}, {"app-ech_23obzcbapvupu2272222", eid.ErrSeparator}} {
		_, err := inspect.Inspect(c.text, inspect.Options{Store: filepath.Join(dir, "none.db"), Catalog: "testdata/inspect.catalog.json"})
		if !errors.Is(err, inspect.ErrParse) || !errors.Is(err, c.want) || inspect.ExitCode(err) != 2 ||
			!strings.Contains(err.Error(), c.text) {
			t.Fatalf("%q: %v, want ErrParse and %v", c.text, err, c.want)
		}
	}
}

// TestUndeclared: an eid whose system or kind the catalog does not declare answers a refusal that names it, exit 2,
// before the store is opened (bad input).
func TestUndeclared(t *testing.T) {
	f := newFixture(t)
	missing := filepath.Join(t.TempDir(), "none.db")
	for _, c := range []struct {
		id   eid.ID
		name string
	}{{mint(t, eid.MustCode("zzz"), kindEch, 7), `system "zzz"`}, {mint(t, sysApp, eid.MustCode("xyz"), 8), `kind "xyz"`}} {
		for _, store := range []string{f.store, missing} {
			_, err := inspect.Inspect(c.id.String(), inspect.Options{Store: store, Catalog: f.catalog})
			if !errors.Is(err, inspect.ErrUndeclared) || inspect.ExitCode(err) != 2 || !strings.Contains(err.Error(), c.name) {
				t.Fatalf("%v in %s: %v, want ErrUndeclared naming %s", c.id, store, err, c.name)
			}
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the refusal made %s: %v", missing, err)
	}
}

// TestNotFound: an eid of a declared kind that names neither an entity nor a deed answers ErrNotFound, exit 1, and a
// store that is not a store answers ErrStore, exit 3: the two are distinct (bad input).
func TestNotFound(t *testing.T) {
	f := newFixture(t)
	_, err := inspect.Inspect(f.z.String(), inspect.Options{Store: f.store, Catalog: f.catalog})
	if !errors.Is(err, inspect.ErrNotFound) || errors.Is(err, inspect.ErrStore) || inspect.ExitCode(err) != 1 ||
		!strings.Contains(err.Error(), f.z.String()) {
		t.Fatalf("z: %v, want ErrNotFound", err)
	}
	junk := filepath.Join(t.TempDir(), "junk.db")
	if err := os.WriteFile(junk, []byte("not a store"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = inspect.Inspect(f.z.String(), inspect.Options{Store: junk, Catalog: f.catalog})
	if !errors.Is(err, inspect.ErrStore) || errors.Is(err, inspect.ErrNotFound) || inspect.ExitCode(err) != 3 {
		t.Fatalf("junk store: %v, want ErrStore", err)
	}
}

// TestMissingStore: a store path that does not exist is refused with ErrStore, exit 3, and no file is made (bad input).
func TestMissingStore(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.db")
	x := mint(t, sysApp, kindEch, 1)
	_, err := inspect.Inspect(x.String(), inspect.Options{Store: missing, Catalog: "testdata/inspect.catalog.json"})
	if !errors.Is(err, inspect.ErrStore) || inspect.ExitCode(err) != 3 {
		t.Fatalf("missing store: %v, want ErrStore", err)
	}
	for _, p := range []string{missing, missing + "-wal", missing + "-shm"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inspect made %s: %v", p, err)
		}
	}
}

// TestBesideOwner: inspect reads while an owner holds the store, takes no lock, and sees each commit of the owner.
func TestBesideOwner(t *testing.T) {
	f := newFixture(t)
	if s, err := sqlite.Open(bg, f.store); !errors.Is(err, store.ErrHeld) {
		if s != nil {
			s.Close()
		}
		t.Fatalf("a second owner: %v, want ErrHeld: the fixture's owner does not hold the store", err)
	}
	if rep := f.inspect(t, f.x, false); rep.Seq != 6 {
		t.Fatalf("x at seq %d, want 6", rep.Seq)
	}
	out := make([]ecd.Outcome, 1)
	if seq, err := f.owner.Commit(bg, []ecd.Deed{{ID: mint(t, sysApp, kindEch, 200), TraceID: f.t[3], Ops: []ecd.Op{{
		Code: ecd.OpSet, Entity: f.x, CID: 1, Value: text("live", 32)}}}}, out); err != nil || seq != 7 {
		t.Fatalf("owner commit beside inspect: seq %d, %v", seq, err)
	}
	rep := f.inspect(t, f.x, false)
	if rep.Seq != 7 || rep.State.Components[0].Value != "live" || rep.History[len(rep.History)-1].Seq != 7 {
		t.Fatalf("x after the owner's commit: %+v", rep)
	}
}

// TestText: without JSON the report is three sections, find, state and diagnose.
func TestText(t *testing.T) {
	f := newFixture(t)
	var b strings.Builder
	if err := inspect.WriteText(&b, f.inspect(t, f.x, false)); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, w := range []struct{ name, s string }{{"the find section", "find\n"},
		{"the state section", "\nstate (read from the store at seq 6, alive)\n"}, {"the diagnose section", "\ndiagnose\n"},
		{"the title line", "  1 title  \"changed\"\n"}, {"the trace of d1", "trace " + f.t[1].String() + " span " + f.s[1].String()}} {
		if !strings.Contains(out, w.s) {
			t.Fatalf("text: %s is missing from\n%s", w.name, out)
		}
	}
	b.Reset()
	if err := inspect.WriteText(&b, f.inspect(t, f.d[5], false)); err != nil {
		t.Fatal(err)
	}
	if out := b.String(); strings.Contains(out, "\nstate") || !strings.Contains(out, "entities "+f.y.String()) {
		t.Fatalf("deed text:\n%s", out)
	}
}
