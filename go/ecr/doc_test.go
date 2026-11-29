package ecr_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// The two statements of criterion A2 of story 47, as the doc of the type Engine and the README state them, with the
// README's backticks removed and its lines joined.
const (
	hydrateReplaces = "Hydrate of an All kind replaces every entity of that kind"
	hydrateNotAfter = "after Open a host does not call Hydrate for an All kind"
)

// flat joins the lines of s with single spaces and removes its backticks.
func flat(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), " ") }

// TestHydrateDoc holds criterion A2 of story 47: the doc of the facade's type Engine and the README's "Reading after a
// restart" state that Hydrate of an All kind replaces every entity of that kind and that after Open a host does not
// call it; and the behaviour they name holds on the engine of Open: a Hydrate of the rows of one entity that a view's Rows
// read leaves the other entity of the Warm All kind answering ErrAbsent, a false 404 (bad case).
func TestHydrateDoc(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "ecr.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse ecr.go: %v", err)
	}
	var doc string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE {
			continue
		}
		for _, sp := range g.Specs {
			if ts := sp.(*ast.TypeSpec); ts.Name.Name == "Engine" {
				doc = g.Doc.Text() + ts.Doc.Text()
			}
		}
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("read the README: %v", err)
	}
	_, section, ok := strings.Cut(string(readme), "### Reading after a restart")
	if !ok {
		t.Fatal("the README has no section \"Reading after a restart\"")
	}
	section, _, _ = strings.Cut(section, "\n### ")
	for _, c := range []struct{ where, text string }{{"the doc of ecr.Engine", flat(doc)}, {"the README", flat(section)}} {
		for _, want := range []string{hydrateReplaces, hydrateNotAfter} {
			if !strings.Contains(c.text, want) {
				t.Errorf("%s does not state %q", c.where, want)
			}
		}
	}

	// The behaviour the doc names.
	h := mustOpen(t, options(t))
	buf, err := h.Register(0, "a")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	x, y := buf.Spawn(kindAll), buf.Spawn(kindAll)
	buf.Set(x, cidOne, []byte("xxxxxxxx"))
	buf.Set(y, cidOne, []byte("yyyyyyyy"))
	res := flushOK(t, h)
	xid, _ := res.Spawned(x)
	yid, _ := res.Spawned(y)
	if _, err := h.Engine().Get(yid, cidOne, nil); err != nil {
		t.Fatalf("before the read-through: Get(y) %v; want its value", err)
	}
	err = h.Store().View(bg, func(v *ecr.View) error {
		return v.Rows(kindAll, []ecr.ID{xid}, func(src ecr.RowSource) error {
			return h.Engine().Hydrate(kindAll, v.Seq(), src)
		})
	})
	if err != nil {
		t.Fatalf("the read-through of x: %v", err)
	}
	if _, err := h.Engine().Get(xid, cidOne, nil); err != nil {
		t.Errorf("after the read-through: Get(x) %v; want its value", err)
	}
	if _, err := h.Engine().Get(yid, cidOne, nil); !errors.Is(err, ecr.ErrAbsent) {
		t.Errorf("after the read-through of x: Get(y) %v; want ErrAbsent, the replacement that the doc names", err)
	}
}
