package gen_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// generate returns what Generate makes of the catalog file path in mode m.
func generate(t *testing.T, path string, m gen.Mode) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := gen.Generate(src, "tst.catalog.json", m)
	if err != nil {
		t.Fatalf("Generate %s: %v", path, err)
	}
	return string(out)
}

// TestHandleNames is R31-09 (audit B5 and B4), beside TestGolden: in both modes the handles and the declared queries
// have exported types, All takes an EngineReader and keeps its error result, no handle or query has a CID or QID
// method, and a function of two or more results names them. The violating half: a component or a query whose name
// makes the type of another handle or query is refused.
func TestHandleNames(t *testing.T) {
	for _, c := range []struct {
		name string
		mode gen.Mode
		e, i string // the qualified EngineReader and ID of the mode
	}{
		{"core", gen.ModeCore, "ecd.EngineReader", "eid.ID"},
		{"ecr", gen.ModeECR, "ecr.EngineReader", "ecr.ID"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := generate(t, "testdata/lesson.catalog.json", c.mode)
			for _, want := range []string{
				"var Title TitleHandle\n",
				"// TitleHandle reads and writes the component title; its value is TitleValue.\ntype TitleHandle struct{}\n",
				"var LessonText LessonTextHandle\n",
				"var Titled TitledQuery\n",
				"// TitledQuery runs the query titled; its row is TitledRow.\ntype TitledQuery struct{}\n",
				"func (TitleHandle) Get(e " + c.e + ", id " + c.i + ") (v TitleValue, ok bool, err error) {\n",
				"func (TitleHandle) Has(e " + c.e + ", id " + c.i + ") (ok bool, err error) {\n",
				"func GetEch(e " + c.e + ", id " + c.i + ") (v EchEntity, ok bool, err error) {\n",
				"func (TitledQuery) All(e " + c.e + ") (seq iter.Seq2[" + c.i + ", TitledRow], err error) {\n",
				"func has(e " + c.e + ", id " + c.i + ", c ",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("the generated text does not hold %q", want)
				}
			}
			for _, not := range []string{") CID() ", ") QID() ", ") Iter(", " titleHandle", "(titleHandle)", " titledQuery", "(titledQuery)", "Engine,", "Engine)"} {
				if strings.Contains(out, not) {
					t.Errorf("the generated text holds %q", not)
				}
			}
			if m := regexp.MustCompile(`(?m)^func .*\) \([^)]*, error\) \{$`).FindString(out); m != "" {
				t.Errorf("a function of two or more results does not name them: %s", m)
			}
		})
	}
	src, err := os.ReadFile("testdata/lesson.catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("handle", func(t *testing.T) {
		wantRefused(t, rep(t, string(src), `{"cid": 4, "name": "done", "form": "tag", "doc": "read to the end"}`,
			`{"cid": 4, "name": "done", "form": "tag", "doc": "read to the end"}, {"cid": 5, "name": "title_handle", "form": "tag"}`),
			`$.components[4].name: name "title_handle" makes the identifier TitleHandle, which another declaration of the file holds`)
	})
	t.Run("query", func(t *testing.T) {
		wantRefused(t, rep(t, string(src), `{"cid": 4, "name": "done", "form": "tag", "doc": "read to the end"}`,
			`{"cid": 4, "name": "done", "form": "tag", "doc": "read to the end"}, {"cid": 5, "name": "titled_query", "form": "tag"}`),
			`$.queries[0].name: name "titled" makes the identifier TitledQuery, which another declaration of the file holds`)
	})
}

// TestCodeGen is R31-10's generator half (audit B5): System and each kind code are typed constants whose value is the
// code that eid.ParseCode makes of their name, with the name as their comment, in both modes and in a detached catalog.
func TestCodeGen(t *testing.T) {
	re := regexp.MustCompile(`(?m)^(?:const |\t)(System|Code[A-Z][a-z0-9]{2}) (eid|ecr)\.Code = (0x[0-9a-f]{4}) // "([a-z0-9]{3})"$`)
	for _, c := range []struct {
		name, path string
		mode       gen.Mode
		want       int // the constants of the file: System and one code per kind
	}{
		{"core", "testdata/lesson.catalog.json", gen.ModeCore, 3},
		{"ecr", "../llm/llm.catalog.json", gen.ModeECR, 4},
		{"detached", "testdata/detached.catalog.json", gen.ModeCore, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := generate(t, c.path, c.mode)
			ms := re.FindAllStringSubmatch(out, -1)
			if len(ms) != c.want {
				t.Fatalf("the generated text holds %d code constants, want %d", len(ms), c.want)
			}
			for _, m := range ms {
				if want := fmt.Sprintf("0x%04x", uint64(eid.MustCode(m[4]))); m[3] != want {
					t.Errorf("%s = %s // %q, want %s", m[1], m[3], m[4], want)
				}
				if m[1] != "System" && m[1] != "Code"+strings.ToUpper(m[4][:1])+m[4][1:] {
					t.Errorf("%s holds the code %q", m[1], m[4])
				}
			}
			if strings.Contains(out, "MustCode") {
				t.Errorf("the generated text calls MustCode")
			}
		})
	}
}

// TestSetRefGen is R31-11's generator half (audit S5): the handle of an eid-typed component, and only it, has SetRef,
// which records b.SetRef of its CID. The detached catalog has one eid component, ref, beside a u8, a text and a tag.
func TestSetRefGen(t *testing.T) {
	for _, c := range []struct {
		name string
		mode gen.Mode
		want string
	}{
		{"core", gen.ModeCore, "func (RefHandle) SetRef(b *rt.Buffer, r rt.Ref, target rt.Ref) {\n\tb.SetRef(r, CIDRef, target)\n}\n"},
		{"ecr", gen.ModeECR, "func (RefHandle) SetRef(b *ecr.Buffer, r ecr.Ref, target ecr.Ref) {\n\tb.SetRef(r, CIDRef, target)\n}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := generate(t, "testdata/detached.catalog.json", c.mode)
			if !strings.Contains(out, c.want) {
				t.Errorf("the generated text does not hold %q", c.want)
			}
			if n := strings.Count(out, ") SetRef("); n != 1 {
				t.Errorf("the generated text holds %d SetRef methods, want 1, the eid component's", n)
			}
		})
	}
}
