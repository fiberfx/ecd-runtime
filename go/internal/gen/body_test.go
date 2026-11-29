package gen_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// bbase is a catalog of one All kind, one component, one body with no cap and one body with a cap of 131,072 bytes.
const bbase = `{"format": 1, "package": "tst", "system": "tst", "kinds": [{"code": "aaa", "residency": "all", "budget": 0, "components": [{"name": "one"}]}], "components": [{"cid": 1, "name": "one", "form": "component", "type": "u64"}, {"cid": 2, "name": "text", "form": "body"}, {"cid": 3, "name": "figures", "form": "body", "cap": 131072}], "queries": [{"name": "ones", "all": ["one"]}]}`

// TestBodyGen holds criterion A1 of story 46 (row BD-01): a catalog that declares components of the form "body", one
// with no cap and one with a cap, is not refused, and Generate writes for each a handle whose Set takes a []byte and
// whose SetString takes a string, each of any length up to the cap, whose Get reads a view, the catalog entry of
// form ecd.Body with the cap as its Size, and the cap: MaxBody, 1 MiB, for the body that names none. The violating
// half: a body with a type, with fields or with a cap out of range, a cap on a component, a body that a kind lists and
// a body marked as a query are each refused, naming the path.
func TestBodyGen(t *testing.T) {
	out, err := gen.Generate([]byte(bbase), "tst.catalog.json", gen.ModeCore)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, want := range []string{
		fmt.Sprintf("\tCapText    = %d\n", gen.MaxBody),
		"\tCapFigures = 131072\n",
		"{CID: CIDText, Name: \"text\", Form: ecd.Body, Size: CapText},",
		"{CID: CIDFigures, Name: \"figures\", Form: ecd.Body, Size: CapFigures},",
		"func (TextHandle) Set(b *rt.Buffer, r rt.Ref, v []byte) error {",
		"\tif len(v) > CapText {\n\t\treturn errCap(\"text\", len(v), CapText)\n\t}\n\tb.Set(r, CIDText, v)\n",
		"func (h FiguresHandle) SetString(b *rt.Buffer, r rt.Ref, s string) error {",
		"func (FiguresHandle) Get(v *ecd.View, id eid.ID) (b []byte, ok bool, err error) {\n\treturn v.Body(id, CIDFigures, nil)\n}",
		"func (TextHandle) Has(e ecd.EngineReader, id eid.ID) (ok bool, err error) {\n\treturn has(e, id, CIDText)\n}",
	} {
		if !strings.Contains(string(out), want) {
			// the text is printed with its tabs and newlines as spaces, so that the row's one line holds it
			t.Errorf("the generated text does not hold %s", strings.Join(strings.Fields(want), " "))
		}
	}
	if strings.Contains(string(out), "SizeText") || strings.Contains(string(out), "TextValue") {
		t.Errorf("the generated text holds a Size or a value type of the body text")
	}

	for _, c := range []struct {
		name, old, new, want string
	}{
		{"type", `"form": "body"}`, `"form": "body", "type": "u8"}`,
			`$.components[1].type: a body is bytes of any length up to its cap: it has no type`},
		{"fields", `"form": "body"}`, `"form": "body", "fields": [{"name": "a", "type": "u8"}]}`,
			`$.components[1].fields: a body is bytes of any length up to its cap: it has no fields`},
		{"cap 0", `"cap": 131072`, `"cap": 0`, `$.components[2].cap: cap 0 is out of range 1 to 1048576`},
		{"cap over", `"cap": 131072`, `"cap": 1048577`, `$.components[2].cap: cap 1048577 is out of range 1 to 1048576`},
		{"cap on a component", `"type": "u64"}`, `"type": "u64", "cap": 8}`, `$.components[0].cap: only a body has a cap`},
		{"member", `"components": [{"name": "one"}]`, `"components": [{"name": "one"}, {"name": "text"}]`,
			`$.kinds[0].components[1].name: "text" is a body: a kind lists components that an engine holds`},
		{"mark", `"form": "body"}`, `"form": "body", "query": true}`,
			`$.components[1].query: a body is never resident, so it is no query`},
		{"form", `"form": "body"}`, `"form": "blob"}`, `$.components[1].form: form "blob": want "component", "tag" or "body"`},
	} {
		t.Run(c.name, func(t *testing.T) { wantRefused(t, rep(t, bbase, c.old, c.new), c.want) })
	}
}

// TestBodyQueryTerm holds the second bad input of story 46 (row BD-05): Generate refuses a declared query that names a
// body in its all, none or any terms, at the path of the term, with a reason that names the query and the body, since
// a body is never resident and no engine can match it. The good half: the same query over the component is accepted.
func TestBodyQueryTerm(t *testing.T) {
	if _, err := gen.Generate([]byte(bbase), "tst.catalog.json", gen.ModeCore); err != nil {
		t.Fatalf("Generate of a query over a component: %v", err)
	}
	for _, c := range []struct {
		name, query, path string
	}{
		{"all", `{"name": "ones", "all": ["one", "text"]}`, "$.queries[0].all[1]"},
		{"none", `{"name": "ones", "all": ["one"], "none": ["figures"]}`, "$.queries[0].none[0]"},
		{"any", `{"name": "ones", "any": ["one", "text"]}`, "$.queries[0].any[1]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := rep(t, bbase, `{"name": "ones", "all": ["one"]}`, c.query)
			body := "text"
			if c.name == "none" {
				body = "figures"
			}
			_, err := gen.Generate([]byte(src), "tst.catalog.json", gen.ModeCore)
			want := fmt.Sprintf("tst.catalog.json: %s: query \"ones\" names the body %q: a body is never resident, so it is no query term", c.path, body)
			if err == nil || err.Error() != want {
				t.Fatalf("Generate: %v\nwant %s", err, want)
			}
		})
	}
}
