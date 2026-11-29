package ecr_test

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestAliasDocs holds row R31-17 (audit item B8): go/doc of package ecr gives every exported name a doc of its own.
// The doc of each type begins with its name, as `// X is ecd.X: <one line>` does, rather than borrowing the doc of its
// group, which go/doc hands a type that has none; each function and method has a doc; and each exported const and var
// of a group carries a doc comment or a line comment of its own, which go doc prints with the group, and one outside a
// group a doc.
func TestAliasDocs(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read the package directory: %v", err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", n, err)
		}
		files = append(files, f)
	}
	p, err := doc.NewFromFiles(fset, files, "github.com/fiberfx/ecd-runtime/go/ecr")
	if err != nil {
		t.Fatalf("go/doc of package ecr: %v", err)
	}
	if len(p.Types) == 0 || len(p.Funcs) == 0 {
		t.Fatalf("go/doc of package ecr: %d types and %d functions; want the package's", len(p.Types), len(p.Funcs))
	}
	funcs := append([]*doc.Func(nil), p.Funcs...)
	values := append(append([]*doc.Value(nil), p.Consts...), p.Vars...)
	for _, ty := range p.Types {
		if !strings.HasPrefix(ty.Doc, ty.Name+" is ") {
			t.Errorf("the doc of type %s does not begin %q: %q", ty.Name, ty.Name+" is ", ty.Doc)
		}
		funcs = append(funcs, ty.Funcs...)
		funcs = append(funcs, ty.Methods...)
		values = append(values, ty.Consts...)
		values = append(values, ty.Vars...)
	}
	for _, f := range funcs {
		if strings.TrimSpace(f.Doc) == "" {
			t.Errorf("func %s has no doc", f.Name)
		}
	}
	for _, v := range values {
		for _, sp := range v.Decl.Specs {
			vs := sp.(*ast.ValueSpec)
			own := vs.Doc != nil || vs.Comment != nil
			if !v.Decl.Lparen.IsValid() {
				own = strings.TrimSpace(v.Doc) != ""
			}
			for _, n := range vs.Names {
				if n.IsExported() && !own {
					t.Errorf("%s %s has no doc of its own", v.Decl.Tok, n.Name)
				}
			}
		}
	}
}
