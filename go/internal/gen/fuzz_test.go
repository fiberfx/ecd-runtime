package gen_test

import (
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// FuzzParse holds two properties of any source: Parse never panics, and refuses with a *gen.Refused and no catalog or
// accepts; a catalog that Parse accepts generates, in both modes, a file that go/parser accepts as the package of the
// catalog. The seeds are the catalogs of testdata, the llm catalog and minimal.
func FuzzParse(f *testing.F) {
	paths, err := filepath.Glob("testdata/*.catalog.json")
	if err != nil {
		f.Fatal(err)
	}
	for _, p := range append(paths, "../llm/llm.catalog.json") {
		src, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(src)
	}
	f.Add([]byte(minimal))
	f.Fuzz(func(t *testing.T, src []byte) {
		const name = "fuzz.catalog.json"
		c, err := gen.Parse(src, name)
		if err != nil {
			var r *gen.Refused
			if !errors.As(err, &r) || c != nil {
				t.Fatalf("Parse answers %v and %T %v, want no catalog and a *gen.Refused", c, err, err)
			}
			return
		}
		for _, mode := range []gen.Mode{gen.ModeCore, gen.ModeECR} {
			out, err := gen.Generate(src, name, mode)
			if err != nil {
				t.Fatalf("Parse accepts the catalog, and Generate in the mode %s refuses it: %v", mode, err)
			}
			file, err := parser.ParseFile(token.NewFileSet(), "fuzz_gen.go", out, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("the file that Generate writes in the mode %s does not parse: %v", mode, err)
			}
			if file.Name.Name != c.Package {
				t.Fatalf("the file that Generate writes in the mode %s is package %s, want %s", mode, file.Name.Name, c.Package)
			}
		}
	})
}
