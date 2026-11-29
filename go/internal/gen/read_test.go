package gen_test

import (
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// TestReadGen holds the text of story 49's typed store reads, as rung 26 shapes them: for each kind that lists
// components, Generate writes ReadK over an *ecd.View, *ecr.View in the mode ecr, that refuses an id of another kind
// before it reads, passes the number of required components to readEntities, and answers a map and no seq, since
// v.Seq() is the one source of it; ReadKOne of one id through ReadK; and memberK, which sets the Has field of an
// optional component. A detached catalog's reads take the system. A marked handle's Scan takes the view and returns
// no seq, and no ScanAt is written. A kind with no component writes no read. The violating half: a component whose
// name makes ReadK or ReadKOne is refused at the kind.
func TestReadGen(t *testing.T) {
	marked := strings.Replace(kbase, `"type": "u64"}`, `"type": "u64", "query": true}`, 1)
	cases := []struct {
		name, src string
		mode      gen.Mode
		want      []string
	}{
		{"core", marked, gen.ModeCore, []string{
			"func ReadAaa(v *ecd.View, ids []eid.ID) (m map[eid.ID]AaaEntity, err error) {",
			"\t\tif id.System() != System || id.Kind() != CodeAaa {\n\t\t\treturn nil, fmt.Errorf(\"tst: ReadAaa: %v is not of the kind aaa: %w\", id, ecd.ErrKind)\n",
			"\tif err := readEntities(v, KindAaa, ids, 1, memberAaa, m); err != nil {\n\t\treturn nil, err\n\t}\n\treturn m, nil\n",
			"func ReadAaaOne(v *ecd.View, id eid.ID) (x AaaEntity, ok bool, err error) {\n\tm, err := ReadAaa(v, []eid.ID{id})\n\tx, ok = m[id]\n",
			"\tcase CIDOne:\n\t\treturn true, true, decodeMember(&v.One, r.Value, \"one\")\n",
			"func readEntities[T any](v *ecd.View, k ecd.Kind, ids []eid.ID, required int, member func(x *T, r *ecd.Row) (bool, bool, error), m map[eid.ID]T) error {\n\treturn v.Rows(k, ids, func(src ecd.RowSource) error {\n",
			"func (OneHandle) Scan(v *ecd.View, k ecd.Kind, after eid.ID, f func(id eid.ID, val OneValue) error) error {\n\treturn scanValues[OneValue](v, k, CIDOne, after, f)\n}",
			"func scanValues[T any, P decoder[T]](v *ecd.View, k ecd.Kind, c ecd.CID, after eid.ID, f func(id eid.ID, val T) error) error {\n\treturn v.Scan(k, c, after, func(src ecd.RowSource) error {\n",
		}},
		{"optional", rep(t, kbase, `"components": [{"name": "one"}]`, `"components": [{"name": "one", "optional": true}]`),
			gen.ModeCore, []string{
				"\tif err := readEntities(v, KindAaa, ids, 0, memberAaa, m); err != nil {\n",
				"\tcase CIDOne:\n\t\tv.HasOne = true\n\t\treturn true, false, decodeMember(&v.One, r.Value, \"one\")\n",
			}},
		{"ecr", kbase, gen.ModeECR, []string{
			"func ReadAaa(v *ecr.View, ids []ecr.ID) (m map[ecr.ID]AaaEntity, err error) {",
			"func ReadAaaOne(v *ecr.View, id ecr.ID) (x AaaEntity, ok bool, err error) {",
			"func readEntities[T any](v *ecr.View, k ecr.Kind, ids []ecr.ID, required int, member func(x *T, r *ecr.Row) (bool, bool, error), m map[ecr.ID]T) error {",
			"func memberAaa(v *AaaEntity, r *ecr.Row) (listed, required bool, err error) {",
		}},
		{"detached", strings.Replace(kbase, `"system": "tst"`, `"detached": true`, 1), gen.ModeCore, []string{
			"func ReadAaa(v *ecd.View, sys eid.Code, ids []eid.ID) (m map[eid.ID]AaaEntity, err error) {",
			"\t\tif id.System() != sys || id.Kind() != CodeAaa {\n",
			"\tif err := readEntities(v, KindAaa(sys), ids, 1, memberAaa, m); err != nil {\n",
			"func ReadAaaOne(v *ecd.View, sys eid.Code, id eid.ID) (x AaaEntity, ok bool, err error) {\n\tm, err := ReadAaa(v, sys, []eid.ID{id})\n",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := gen.Generate([]byte(c.src), "tst.catalog.json", c.mode)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			for _, want := range c.want {
				if !strings.Contains(string(out), want) {
					t.Errorf("the generated text does not hold %s", strings.Join(strings.Fields(want), " "))
				}
			}
		})
	}
	t.Run("none", func(t *testing.T) {
		out, err := gen.Generate([]byte(rep(t, kbase, `, "components": [{"name": "one"}]`, ``)), "tst.catalog.json", gen.ModeCore)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		for _, not := range []string{"func ReadAaa", "func readEntities", "func decodeMember"} {
			if strings.Contains(string(out), not) {
				t.Errorf("a kind with no component writes %q", not)
			}
		}
	})
	t.Run("no seq", func(t *testing.T) {
		out, err := gen.Generate([]byte(marked), "tst.catalog.json", gen.ModeCore)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		for _, not := range []string{"ScanAt", "StoreReader", "Scanner", "BodyReader", "seq uint64"} {
			if strings.Contains(string(out), not) {
				t.Errorf("the generated reads hold %q; the view is their one source of the seq", not)
			}
		}
	})
	t.Run("clash", func(t *testing.T) {
		for _, name := range []string{"read_aaa", "read_aaa_one"} {
			wantRefused(t, rep(t, kbase, `"name": "mark"`, `"name": "`+name+`"`),
				`$.kinds[0].components: kind "aaa" makes the identifier `+gen.GoName(name)+`, which another declaration of the file holds`)
		}
	})
}
