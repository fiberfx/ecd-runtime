package gen_test

import (
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// TestReadGen holds the text of story 49's typed store reads: for each kind that lists components, Generate writes
// ReadK over an ecd.StoreReader, ecr.StoreReader in the mode ecr, that refuses an id of another kind before it reads,
// passes the number of required components to readEntities, and answers the seq and a map; ReadKOne of one id through
// ReadK; and memberK, which sets the Has field of an optional component. A detached catalog's reads take the system.
// A marked handle's Scan keeps its callback and calls ScanAt, which returns the seq. A kind with no component writes
// no read. The violating half: a component whose name makes ReadK or ReadKOne is refused at the kind.
func TestReadGen(t *testing.T) {
	marked := strings.Replace(kbase, `"type": "u64"}`, `"type": "u64", "query": true}`, 1)
	cases := []struct {
		name, src string
		mode      gen.Mode
		want      []string
	}{
		{"core", marked, gen.ModeCore, []string{
			"func ReadAaa(s ecd.StoreReader, ids []eid.ID) (uint64, map[eid.ID]AaaEntity, error) {",
			"\t\tif id.System() != System || id.Kind() != CodeAaa {\n\t\t\treturn 0, nil, fmt.Errorf(\"tst: ReadAaa: %v is not of the kind aaa: %w\", id, ecd.ErrKind)\n",
			"\tat, err := readEntities(s, KindAaa, ids, 1, memberAaa, m)\n",
			"func ReadAaaOne(s ecd.StoreReader, id eid.ID) (uint64, AaaEntity, bool, error) {\n\tat, m, err := ReadAaa(s, []eid.ID{id})\n",
			"\tcase CIDOne:\n\t\treturn true, true, decodeMember(&v.One, r.Value, \"one\")\n",
			"func readEntities[T any](s ecd.StoreReader, k ecd.Kind, ids []eid.ID, required int, member func(v *T, r *ecd.Row) (bool, bool, error), m map[eid.ID]T) (uint64, error) {",
			"func (h oneHandle) Scan(s ecd.Scanner, k ecd.Kind, after eid.ID, f func(id eid.ID, v OneValue) error) error {\n\t_, err := h.ScanAt(s, k, after, f)\n\treturn err\n}",
			"func (oneHandle) ScanAt(s ecd.Scanner, k ecd.Kind, after eid.ID, f func(id eid.ID, v OneValue) error) (uint64, error) {",
		}},
		{"optional", rep(t, kbase, `"components": [{"name": "one"}]`, `"components": [{"name": "one", "optional": true}]`),
			gen.ModeCore, []string{
				"\tat, err := readEntities(s, KindAaa, ids, 0, memberAaa, m)\n",
				"\tcase CIDOne:\n\t\tv.HasOne = true\n\t\treturn true, false, decodeMember(&v.One, r.Value, \"one\")\n",
			}},
		{"ecr", kbase, gen.ModeECR, []string{
			"func ReadAaa(s ecr.StoreReader, ids []ecr.ID) (uint64, map[ecr.ID]AaaEntity, error) {",
			"func ReadAaaOne(s ecr.StoreReader, id ecr.ID) (uint64, AaaEntity, bool, error) {",
			"func memberAaa(v *AaaEntity, r *ecr.Row) (bool, bool, error) {",
		}},
		{"detached", strings.Replace(kbase, `"system": "tst"`, `"detached": true`, 1), gen.ModeCore, []string{
			"func ReadAaa(s ecd.StoreReader, sys eid.Code, ids []eid.ID) (uint64, map[eid.ID]AaaEntity, error) {",
			"\t\tif id.System() != sys || id.Kind() != CodeAaa {\n",
			"\tat, err := readEntities(s, KindAaa(sys), ids, 1, memberAaa, m)\n",
			"func ReadAaaOne(s ecd.StoreReader, sys eid.Code, id eid.ID) (uint64, AaaEntity, bool, error) {\n\tat, m, err := ReadAaa(s, sys, []eid.ID{id})\n",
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
	t.Run("clash", func(t *testing.T) {
		for _, name := range []string{"read_aaa", "read_aaa_one"} {
			wantRefused(t, rep(t, kbase, `"name": "mark"`, `"name": "`+name+`"`),
				`$.kinds[0].components: kind "aaa" makes the identifier `+gen.GoName(name)+`, which another declaration of the file holds`)
		}
	})
}
