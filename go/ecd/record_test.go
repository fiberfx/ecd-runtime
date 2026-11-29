package ecd_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// The components of the tests of the record: score in its declared shape and changed in one field each.
var (
	recScore      = ecd.ComponentDef{CID: 3, Name: "score", Form: ecd.Component, Size: 8}
	recScoreSized = ecd.ComponentDef{CID: 3, Name: "score", Form: ecd.Component, Size: 16}
	recScoreBody  = ecd.ComponentDef{CID: 3, Name: "score", Form: ecd.Body, Size: 8}
	recPoints     = ecd.ComponentDef{CID: 3, Name: "points", Form: ecd.Component, Size: 8}
	recScorePtr   = ecd.ComponentDef{CID: 3, Name: "score", Form: ecd.Component, Size: 8, Pointers: true}
	recMark       = ecd.ComponentDef{CID: 1, Name: "mark", Form: ecd.Tag}
	recNote       = ecd.ComponentDef{CID: 7, Name: "note", Form: ecd.Body, Size: 1 << 16}
	recRef        = ecd.ComponentDef{CID: 513, Name: "ref", Form: ecd.Edge, Size: 16, Pointers: true}
)

// rec returns a record of the components cs, in the order given.
func rec(cs ...ecd.ComponentDef) ecd.CatalogRecord { return ecd.CatalogRecord{Components: cs} }

// diffWant fails the test unless Diff(stored, declared) answers exactly want, and each difference's String is the
// text of the same index of texts.
func diffWant(t *testing.T, stored, declared ecd.CatalogRecord, want []ecd.Difference, texts ...string) {
	t.Helper()
	got := ecd.Diff(stored, declared)
	if !slices.Equal(got, want) {
		t.Fatalf("Diff: %+v; want %+v", got, want)
	}
	if len(texts) != len(got) {
		t.Fatalf("the test names %d texts for %d differences", len(texts), len(got))
	}
	for i, d := range got {
		if s := d.String(); s != texts[i] {
			t.Errorf("difference %d: %q; want %q", i, s, texts[i])
		}
	}
}

// TestDiff holds row R28-01: Diff reports a component added, dropped, resized, reformed, renamed and repointered, one
// Difference per changed field in CID order and then in the order of Change, and nothing for equal records whatever
// their order; each Difference and each Change names itself.
func TestDiff(t *testing.T) {
	t.Run("R28-01", func(t *testing.T) {
		t.Run("equal", func(t *testing.T) {
			diffWant(t, rec(recMark, recScore, recNote), rec(recNote, recMark, recScore), nil)
			diffWant(t, rec(), rec(), nil)
		})
		t.Run("added", func(t *testing.T) {
			diffWant(t, rec(recScore), rec(recScore, recNote),
				[]ecd.Difference{{CID: 7, Change: ecd.Added, Declared: recNote}}, `component 7 "note" added`)
		})
		t.Run("dropped", func(t *testing.T) {
			diffWant(t, rec(recScore, recNote), rec(recScore),
				[]ecd.Difference{{CID: 7, Change: ecd.Dropped, Stored: recNote}}, `component 7 "note" dropped`)
		})
		t.Run("resized", func(t *testing.T) {
			diffWant(t, rec(recScore), rec(recScoreSized),
				[]ecd.Difference{{CID: 3, Change: ecd.Resized, Stored: recScore, Declared: recScoreSized}},
				`component 3 "score" resized 8 to 16`)
		})
		t.Run("reformed", func(t *testing.T) {
			diffWant(t, rec(recScore), rec(recScoreBody),
				[]ecd.Difference{{CID: 3, Change: ecd.Reformed, Stored: recScore, Declared: recScoreBody}},
				`component 3 "score" reformed component to body`)
		})
		t.Run("renamed", func(t *testing.T) {
			diffWant(t, rec(recScore), rec(recPoints),
				[]ecd.Difference{{CID: 3, Change: ecd.Renamed, Stored: recScore, Declared: recPoints}},
				`component 3 renamed "score" to "points"`)
		})
		t.Run("repointered", func(t *testing.T) {
			diffWant(t, rec(recScore), rec(recScorePtr),
				[]ecd.Difference{{CID: 3, Change: ecd.Repointered, Stored: recScore, Declared: recScorePtr}},
				`component 3 "score" repointered false to true`)
		})
		t.Run("every field of one CID", func(t *testing.T) {
			all := ecd.ComponentDef{CID: 3, Name: "points", Form: ecd.Body, Size: 16, Pointers: true}
			diffWant(t, rec(recScore), rec(all), []ecd.Difference{
				{CID: 3, Change: ecd.Resized, Stored: recScore, Declared: all},
				{CID: 3, Change: ecd.Reformed, Stored: recScore, Declared: all},
				{CID: 3, Change: ecd.Renamed, Stored: recScore, Declared: all},
				{CID: 3, Change: ecd.Repointered, Stored: recScore, Declared: all},
			}, `component 3 "points" resized 8 to 16`, `component 3 "points" reformed component to body`,
				`component 3 renamed "score" to "points"`, `component 3 "points" repointered false to true`)
		})
		t.Run("CID order", func(t *testing.T) {
			diffWant(t, rec(recRef, recScore, recMark), rec(recScoreSized, recNote, recRef), []ecd.Difference{
				{CID: 1, Change: ecd.Dropped, Stored: recMark},
				{CID: 3, Change: ecd.Resized, Stored: recScore, Declared: recScoreSized},
				{CID: 7, Change: ecd.Added, Declared: recNote},
			}, `component 1 "mark" dropped`, `component 3 "score" resized 8 to 16`, `component 7 "note" added`)
		})
		t.Run("names", func(t *testing.T) {
			for c, want := range []string{"change(0)", "added", "dropped", "resized", "reformed", "renamed",
				"repointered", "change(7)"} {
				if got := ecd.Change(c).String(); got != want {
					t.Errorf("Change(%d).String() = %q; want %q", c, got, want)
				}
			}
			for f, want := range []string{"form(0)", "component", "tag", "edge", "body", "form(5)"} {
				if got := ecd.Form(f).String(); got != want {
					t.Errorf("Form(%d).String() = %q; want %q", f, got, want)
				}
			}
		})
	})
}

// The tag that begins every canonical encoding, and the vector file.
const (
	recTag     = "ecd.catalog/1\n"
	recVectors = "testdata/catalog_digest.tsv"
)

// recCatalogs returns the catalogs of the vectors by name, each declared out of CID order where it has two
// components or more, with kinds that the record leaves out.
func recCatalogs() map[string]*ecd.Catalog {
	cats := map[string]*ecd.Catalog{}
	cats["empty"] = &ecd.Catalog{}
	cats["one"] = &ecd.Catalog{Components: []ecd.ComponentDef{recScore}}
	cats["four"] = &ecd.Catalog{
		Components: []ecd.ComponentDef{recRef, recScore, recNote, recMark},
		Kinds:      []ecd.KindDef{{Kind: ecd.Kind{}, Residency: ecd.All, Budget: 1 << 20}},
	}
	cats["bytes"] = &ecd.Catalog{Components: []ecd.ComponentDef{{CID: 2, Name: "n\u00e4me", Form: ecd.Tag}}}
	return cats
}

// recHand returns the canonical encodings of the vectors' catalogs assembled by hand, byte by byte, as decision 4
// states them: the tag, then per component in CID order the CID (2 bytes), the form (1), the pointers flag (1), the
// size (8), the name's length (2) and the name. An encoder that is wrong disagrees with them.
func recHand() map[string][]byte {
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	tag := []byte(recTag)
	mark := join([]byte{0x00, 0x01, 0x02, 0x00, 0, 0, 0, 0, 0, 0, 0, 0x00, 0x00, 0x04}, []byte("mark"))
	score := join([]byte{0x00, 0x03, 0x01, 0x00, 0, 0, 0, 0, 0, 0, 0, 0x08, 0x00, 0x05}, []byte("score"))
	note := join([]byte{0x00, 0x07, 0x04, 0x00, 0, 0, 0, 0, 0, 0x01, 0x00, 0x00, 0x00, 0x04}, []byte("note"))
	ref := join([]byte{0x02, 0x01, 0x03, 0x01, 0, 0, 0, 0, 0, 0, 0, 0x10, 0x00, 0x03}, []byte("ref"))
	name := join([]byte{0x00, 0x02, 0x02, 0x00, 0, 0, 0, 0, 0, 0, 0, 0x00, 0x00, 0x05}, []byte("n\u00e4me"))
	hand := map[string][]byte{}
	hand["empty"] = tag
	hand["one"] = join(tag, score)
	hand["four"] = join(tag, mark, score, note, ref)
	hand["bytes"] = join(tag, name)
	return hand
}

// recVector is one line of the vector file: a catalog's name, its encoding and its digest, both in hex.
type recVector struct{ name, encoding, digest string }

// readVectors reads the vector file, skipping blank lines and lines that begin with #.
func readVectors(t *testing.T) []recVector {
	t.Helper()
	f, err := os.Open(recVectors)
	if err != nil {
		t.Fatalf("open %s: %v", recVectors, err)
	}
	defer f.Close()
	var vs []recVector
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fs := strings.Split(line, "\t")
		if len(fs) != 3 {
			t.Fatalf("%s: %q has %d fields; want 3", recVectors, line, len(fs))
		}
		vs = append(vs, recVector{name: fs[0], encoding: fs[1], digest: fs[2]})
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read %s: %v", recVectors, err)
	}
	return vs
}

// TestDigest holds row R28-02: the digest equals the vectors of testdata/catalog_digest.tsv, whose encodings equal
// the bytes assembled by hand and whose digests are the sha256 of them; it does not depend on the order in which a
// catalog declares its components, nor on the order of a record's components, nor on the kinds; and a change of any
// recorded field changes it.
func TestDigest(t *testing.T) {
	t.Run("R28-02", func(t *testing.T) {
		cats, hand := recCatalogs(), recHand()
		vs := readVectors(t)
		if len(vs) != len(cats) {
			t.Fatalf("%s holds %d vectors; want %d, one per catalog of the test", recVectors, len(vs), len(cats))
		}
		for _, v := range vs {
			t.Run(v.name, func(t *testing.T) {
				cat, b := cats[v.name], hand[v.name]
				if cat == nil || b == nil {
					t.Fatalf("no catalog of the test is named %q", v.name)
				}
				if got := hex.EncodeToString(b); got != v.encoding {
					t.Fatalf("the hand bytes: %s; the vector's encoding %s", got, v.encoding)
				}
				sum := sha256.Sum256(b)
				if got := hex.EncodeToString(sum[:]); got != v.digest {
					t.Fatalf("sha256 of the hand bytes: %s; the vector's digest %s", got, v.digest)
				}
				if got := ecd.Digest(cat); got != sum {
					t.Fatalf("Digest: %x; want %s", got, v.digest)
				}
				if got := ecd.Record(cat).Digest(); got != sum {
					t.Fatalf("Record(cat).Digest(): %x; want %s", got, v.digest)
				}
				if got := rec(cat.Components...).Digest(); got != sum {
					t.Fatalf("the digest of a record in declaration order: %x; want %s", got, v.digest)
				}
				reversed := slices.Clone(cat.Components)
				slices.Reverse(reversed)
				if got := ecd.Digest(&ecd.Catalog{Components: reversed}); got != sum {
					t.Fatalf("Digest of the catalog declared in reverse: %x; want %s", got, v.digest)
				}
			})
		}
		t.Run("every field counts", func(t *testing.T) {
			base := ecd.Digest(cats["one"])
			for _, c := range []ecd.ComponentDef{recScoreSized, recScoreBody, recPoints, recScorePtr,
				{CID: 4, Name: "score", Form: ecd.Component, Size: 8}} {
				if ecd.Digest(&ecd.Catalog{Components: []ecd.ComponentDef{c}}) == base {
					t.Errorf("the digest of %+v equals the digest of %+v", c, recScore)
				}
			}
		})
	})
}

// TestRecord holds row R28-03: Record copies a catalog's components sorted by CID, keeps no kind, and is the
// caller's, so a later change of the catalog leaves it as it was; a nil catalog and an empty one record no component
// and digest as the empty vector.
func TestRecord(t *testing.T) {
	t.Run("R28-03", func(t *testing.T) {
		cat := recCatalogs()["four"]
		r := ecd.Record(cat)
		want := []ecd.ComponentDef{recMark, recScore, recNote, recRef}
		if !slices.Equal(r.Components, want) {
			t.Fatalf("Record: %+v; want %+v, in CID order", r.Components, want)
		}
		cat.Components[0].Size = 99
		if !slices.Equal(r.Components, want) {
			t.Fatalf("Record after a change of the catalog: %+v; want %+v", r.Components, want)
		}
		empty := sha256.Sum256([]byte(recTag))
		for _, c := range []*ecd.Catalog{nil, {}} {
			if r := ecd.Record(c); len(r.Components) != 0 || r.Digest() != empty {
				t.Fatalf("Record(%v): %+v, digest %x; want no component and %x", c, r, r.Digest(), empty)
			}
		}
	})
}
