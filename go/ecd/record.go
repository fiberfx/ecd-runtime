package ecd

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
)

// catalogTag begins the canonical encoding of a catalog record: its name and version, then a newline.
const catalogTag = "ecd.catalog/1\n"

// String returns "component", "tag", "edge" or "body", the words of the form column of a store's ecd_component
// table, and "form(N)" for a value N that names no form.
func (f Form) String() string {
	switch f {
	case Component:
		return "component"
	case Tag:
		return "tag"
	case Edge:
		return "edge"
	case Body:
		return "body"
	}
	return "form(" + strconv.Itoa(int(f)) + ")"
}

// CatalogRecord is the record of a catalog that a store keeps from its create: the catalog's components, sorted by
// CID, each with the five fields of a ComponentDef, CID, Name, Form, Size and Pointers. Kinds, their residency and
// budgets, and queries are an engine's tuning and are not recorded, so a host may change them without a rebuild.
type CatalogRecord struct {
	Components []ComponentDef // sorted by CID
}

// Record returns the record of cat: a copy of its components sorted by CID, each copied field by field, so the
// record holds the five fields of the decision and no field a later ComponentDef may gain. Components that share a
// CID keep their declared order. A nil cat, or one with no component, records no component.
func Record(cat *Catalog) CatalogRecord {
	if cat == nil || len(cat.Components) == 0 {
		return CatalogRecord{}
	}
	cs := make([]ComponentDef, len(cat.Components))
	for i, c := range cat.Components {
		cs[i] = ComponentDef{CID: c.CID, Name: c.Name, Form: c.Form, Size: c.Size, Pointers: c.Pointers}
	}
	slices.SortStableFunc(cs, compareCID) // CID order; a shared CID keeps its declared order
	return CatalogRecord{Components: cs}
}

// Digest returns the sha256 of the canonical encoding of r, version 1: the 14 bytes "ecd.catalog/1\n", then each
// component in CID order, whatever its order in r: its CID as 2 bytes big-endian; its form as 1 byte, the value of
// Form (Component 1, Tag 2, Edge 3, Body 4); its pointers flag as 1 byte, 0 or 1; its size as 8 bytes big-endian; the
// length of its name in bytes as 2 bytes big-endian; and the bytes of its name. A size below 0, which no valid
// catalog has, encodes as its two's complement, and a name of more than 65,535 bytes, which no generated catalog
// has, encodes its length modulo 65,536. The vectors of go/ecd/testdata/catalog_digest.tsv hold the encoding and its
// digest for any language that computes them.
func (r CatalogRecord) Digest() [32]byte {
	return sha256.Sum256(appendRecord(nil, r.Components))
}

// Digest returns the digest of the record of cat: Record(cat).Digest(). It does not depend on the order in which
// cat declares its components.
func Digest(cat *Catalog) [32]byte { return Record(cat).Digest() }

// appendRecord appends the canonical encoding of the components cs, in CID order whatever their order in cs, to b.
func appendRecord(b []byte, cs []ComponentDef) []byte {
	cs = byCID(cs)
	b = append(b, catalogTag...)
	for _, c := range cs {
		b = binary.BigEndian.AppendUint16(b, uint16(c.CID))
		b = append(b, byte(c.Form))
		p := byte(0)
		if c.Pointers {
			p = 1
		}
		b = append(b, p)
		b = binary.BigEndian.AppendUint64(b, uint64(c.Size))
		b = binary.BigEndian.AppendUint16(b, uint16(len(c.Name)))
		b = append(b, c.Name...)
	}
	return b
}

// compareCID orders two components by CID.
func compareCID(a, b ComponentDef) int { return cmp.Compare(a.CID, b.CID) }

// byCID returns cs when it is sorted by CID, and otherwise a copy of it sorted by CID, in which components that share
// a CID keep their order.
func byCID(cs []ComponentDef) []ComponentDef {
	if slices.IsSortedFunc(cs, compareCID) {
		return cs
	}
	cs = slices.Clone(cs)
	slices.SortStableFunc(cs, compareCID)
	return cs
}

// Change is what differs of one component between a store's record and a declared catalog.
type Change uint8

// The changes, in the order Diff reports the changes of one CID. Added and Dropped are alone on their CID; a CID in
// both records may have several of the others, one Difference each.
const (
	Added       Change = iota + 1 // the declared catalog has the CID and the record has not
	Dropped                       // the record has the CID and the declared catalog has not
	Resized                       // the Size differs
	Reformed                      // the Form differs
	Renamed                       // the Name differs
	Repointered                   // the Pointers flag differs
)

// String returns "added", "dropped", "resized", "reformed", "renamed" or "repointered", and "change(N)" for a value
// N that names no change.
func (c Change) String() string {
	switch c {
	case Added:
		return "added"
	case Dropped:
		return "dropped"
	case Resized:
		return "resized"
	case Reformed:
		return "reformed"
	case Renamed:
		return "renamed"
	case Repointered:
		return "repointered"
	}
	return "change(" + strconv.Itoa(int(c)) + ")"
}

// Difference is one difference between a store's record and a declared catalog: the CID, the change, and the
// component as the record holds it (Stored, the zero ComponentDef for Added) and as the catalog declares it
// (Declared, the zero ComponentDef for Dropped).
type Difference struct {
	CID      CID
	Change   Change
	Stored   ComponentDef
	Declared ComponentDef
}

// String names the difference in one phrase: `component 7 "note" added` or `component 7 "note" dropped`, with the
// declared or the stored name; `component 3 "score" resized 8 to 16`, `component 3 "score" reformed component to
// body` and `component 3 "score" repointered false to true`, with the declared name, the stored value and the
// declared one; and `component 3 renamed "score" to "points"`.
func (d Difference) String() string {
	switch d.Change {
	case Added:
		return fmt.Sprintf("component %d %q added", d.CID, d.Declared.Name)
	case Dropped:
		return fmt.Sprintf("component %d %q dropped", d.CID, d.Stored.Name)
	case Resized:
		return fmt.Sprintf("component %d %q resized %d to %d", d.CID, d.Declared.Name, d.Stored.Size, d.Declared.Size)
	case Reformed:
		return fmt.Sprintf("component %d %q reformed %v to %v", d.CID, d.Declared.Name, d.Stored.Form, d.Declared.Form)
	case Renamed:
		return fmt.Sprintf("component %d renamed %q to %q", d.CID, d.Stored.Name, d.Declared.Name)
	case Repointered:
		return fmt.Sprintf("component %d %q repointered %t to %t", d.CID, d.Declared.Name, d.Stored.Pointers,
			d.Declared.Pointers)
	}
	return fmt.Sprintf("component %d %v", d.CID, d.Change)
}

// Diff returns every difference between stored, a store's record, and declared, the record of the catalog a host
// declares, in CID order, and for one CID in the order of Change: a CID only declared is Added, a CID only stored is
// Dropped, and a CID in both has one Difference for each field that differs, Resized, Reformed, Renamed and
// Repointered, so an error can name each. It answers nil when the two records hold the same components. Neither
// record need be sorted.
func Diff(stored, declared CatalogRecord) []Difference {
	s, d := byCID(stored.Components), byCID(declared.Components)
	var out []Difference
	i, j := 0, 0
	for i < len(s) || j < len(d) {
		switch {
		case j == len(d) || i < len(s) && s[i].CID < d[j].CID:
			out = append(out, Difference{CID: s[i].CID, Change: Dropped, Stored: s[i]})
			i++
		case i == len(s) || d[j].CID < s[i].CID:
			out = append(out, Difference{CID: d[j].CID, Change: Added, Declared: d[j]})
			j++
		default:
			out = appendChanges(out, s[i], d[j])
			i++
			j++
		}
	}
	return out
}

// appendChanges appends to out one Difference for each field of s and d, one component stored and declared, that
// differs, in the order of Change.
func appendChanges(out []Difference, s, d ComponentDef) []Difference {
	for _, c := range []struct {
		change  Change
		differs bool
	}{
		{Resized, s.Size != d.Size},
		{Reformed, s.Form != d.Form},
		{Renamed, s.Name != d.Name},
		{Repointered, s.Pointers != d.Pointers},
	} {
		if c.differs {
			out = append(out, Difference{CID: d.CID, Change: c.change, Stored: s, Declared: d})
		}
	}
	return out
}
