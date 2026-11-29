package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// bg is the context of the tests' calls that no test cancels.
var bg = context.Background()

const catalog = "../../inspect/testdata/inspect.catalog.json"

func mint(t *testing.T, kind string, n uint32) eid.ID {
	t.Helper()
	id, err := eid.FromParts(eid.MustCode("app"), eid.MustCode(kind), 1_764_340_000_000+uint64(n), 1, n)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// record is the catalog of the catalog file as the store records it: each component's CID, name, form and codec size,
// the size of a body its cap. The command reads with a Reader and compares no record.
func record() *ecd.Catalog {
	return &ecd.Catalog{Components: []ecd.ComponentDef{
		{CID: 1, Name: "title", Form: ecd.Component, Size: 33},
		{CID: 2, Name: "stats", Form: ecd.Component, Size: 72},
		{CID: 3, Name: "parent", Form: ecd.Component, Size: 16},
		{CID: 4, Name: "note", Form: ecd.Body, Size: 1 << 20},
		{CID: 5, Name: "pinned", Form: ecd.Tag},
		{CID: 6, Name: "score", Form: ecd.Component, Size: 4},
	}}
}

// store makes an owner store, held by its owner for the test, with one deed d that spawns x with a title and a note.
func store(t *testing.T) (path string, x, d eid.ID) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "app.db")
	owner, err := sqlite.Create(bg, path, record())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Close() })
	x, d = mint(t, "ech", 1), mint(t, "ech", 2)
	title := make([]byte, 33)
	title[0] = 5
	copy(title[1:], "hello")
	tr, _ := ecd.ParseTraceID("0af7651916cd43dd8448eb211c80319c")
	sp, _ := ecd.ParseSpanID("b7ad6b7169203331")
	out := make([]ecd.Outcome, 1)
	if _, err := owner.Commit(bg, []ecd.Deed{{ID: d, TraceID: tr, SpanID: sp, Ops: []ecd.Op{{Code: ecd.OpSpawn, Entity: x},
		{Code: ecd.OpSet, Entity: x, CID: 1, Value: title}, {Code: ecd.OpSet, Entity: x, CID: 4, Value: []byte("a note")}}}},
		out); err != nil {
		t.Fatal(err)
	}
	return path, x, d
}

func call(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	code := run(args, &o, &e)
	return code, o.String(), e.String()
}

// TestCommand: ecr inspect answers an entity and a deed as JSON with --json, flags before or after the eid, a body's
// bytes only with --body, three sections without --json, and the exit codes 1, 2 and 3 of the bad inputs.
func TestCommand(t *testing.T) {
	path, x, d := store(t)
	code, out, errs := call("inspect", x.String(), "--store", path, "--catalog", catalog, "--json")
	if code != 0 || errs != "" {
		t.Fatalf("entity: exit %d, stderr %q", code, errs)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("entity JSON: %v\n%s", err, out)
	}
	st := m["state"].(map[string]any)
	h := m["history"].([]any)
	note := st["components"].([]any)[1].(map[string]any)
	if m["is"] != "entity" || m["eid"] != x.String() || st["components"].([]any)[0].(map[string]any)["value"] != "hello" ||
		len(h) != 1 || h[0].(map[string]any)["trace_id"] != "0af7651916cd43dd8448eb211c80319c" || note["sha256"] == nil ||
		note["text"] != nil {
		t.Fatalf("entity JSON: %s", out)
	}
	code, out, _ = call("inspect", "--json", "--body", "--store", path, "--catalog", catalog, x.String())
	if code != 0 || !strings.Contains(out, `"text": "a note"`) {
		t.Fatalf("entity with --body, flags first: exit %d\n%s", code, out)
	}
	code, out, _ = call("inspect", d.String(), "--store", path, "--catalog", catalog, "--json")
	if code != 0 || !strings.Contains(out, `"is": "deed"`) || !strings.Contains(out, `"entities": [`+"\n      \""+x.String()) {
		t.Fatalf("deed: exit %d\n%s", code, out)
	}
	code, out, _ = call("inspect", x.String(), "--store", path, "--catalog", catalog)
	if code != 0 || !strings.HasPrefix(out, "find\n") || !strings.Contains(out, "\nstate (") ||
		!strings.Contains(out, "\ndiagnose\n") {
		t.Fatalf("text: exit %d\n%s", code, out)
	}
	missing := filepath.Join(t.TempDir(), "none.db")
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"inspect", mint(t, "ech", 3).String(), "--store", path, "--catalog", catalog}, 1, "not found"},
		{[]string{"inspect", "app_ech_x", "--store", path, "--catalog", catalog}, 2, "length"},
		{[]string{"inspect", mint(t, "xyz", 4).String(), "--store", path, "--catalog", catalog}, 2, `kind "xyz"`},
		{[]string{"inspect", x.String(), "--store", missing, "--catalog", catalog}, 3, "no such file"},
		{[]string{"inspect", x.String(), "--catalog", catalog}, 2, "usage"},
		{[]string{"inspect", x.String(), "--store", path, "--catalog", "none.catalog.json"}, 2, "catalog"},
		{[]string{"look", x.String()}, 2, "usage"},
	} {
		code, out, errs := call(c.args...)
		if code != c.code || out != "" || !strings.Contains(errs, c.msg) {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q; want exit %d naming %q", c.args, code, out, errs, c.code, c.msg)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("the command made %s", missing)
	}
}
