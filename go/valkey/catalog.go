package valkey

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// catalogHeader opens the encoding of a catalog record in the cat key, version 1.
const catalogHeader = "ecr-valkey.catalog/1\n"

// encodeCatalog is the value of the cat key for rec, whose components validRecord admits: catalogHeader; the number
// of components as 2 bytes; each component in CID order, as ecd's canonical encoding lays it out (its CID as 2 bytes,
// its form as 1 byte, its pointers flag as 1 byte, its size as 8 bytes, the length of its name as 2 bytes and the
// name's bytes); then the 32 bytes of rec.Digest(), so that decodeCatalog proves the record it read is the record
// written.
func encodeCatalog(rec ecd.CatalogRecord) string {
	cs := ecd.Record(&ecd.Catalog{Components: rec.Components}).Components // a copy, in CID order
	b := []byte(catalogHeader)
	b = binary.BigEndian.AppendUint16(b, uint16(len(cs)))
	for _, c := range cs {
		b = binary.BigEndian.AppendUint16(b, uint16(c.CID))
		b = append(b, byte(c.Form))
		if c.Pointers {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
		b = binary.BigEndian.AppendUint64(b, uint64(c.Size))
		b = binary.BigEndian.AppendUint16(b, uint16(len(c.Name)))
		b = append(b, c.Name...)
	}
	d := ecd.CatalogRecord{Components: cs}.Digest()
	return string(append(b, d[:]...))
}

// decodeCatalog reads a value that encodeCatalog wrote and answers the record, its components in CID order. A value
// it cannot read is an error that names the fault: another header, a short or long value, a component that
// validRecord refuses, components out of CID order, or a digest other than the record's.
func decodeCatalog(v string) (ecd.CatalogRecord, error) {
	var rec ecd.CatalogRecord
	b := []byte(v)
	if !bytes.HasPrefix(b, []byte(catalogHeader)) {
		return rec, fmt.Errorf("the catalog record does not begin %q", catalogHeader)
	}
	b = b[len(catalogHeader):]
	short := fmt.Errorf("the catalog record of %d bytes is short", len(v))
	if len(b) < 2 {
		return rec, short
	}
	n := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	cs := make([]ecd.ComponentDef, 0, n)
	for i := 0; i < n; i++ {
		if len(b) < 14 {
			return rec, short
		}
		cid := ecd.CID(binary.BigEndian.Uint16(b[0:2]))
		form, pointers := ecd.Form(b[2]), b[3]
		size := binary.BigEndian.Uint64(b[4:12])
		nl := int(binary.BigEndian.Uint16(b[12:14]))
		b = b[14:]
		if len(b) < nl {
			return rec, short
		}
		name := string(b[:nl])
		b = b[nl:]
		switch {
		case pointers > 1:
			return rec, fmt.Errorf("component %d has pointers flag %d", cid, pointers)
		case size > uint64(math.MaxInt):
			return rec, fmt.Errorf("component %d has size %d, beyond an int", cid, size)
		case i > 0 && cid <= cs[i-1].CID:
			return rec, fmt.Errorf("component %d follows component %d: not in CID order", cid, cs[i-1].CID)
		}
		cs = append(cs, ecd.ComponentDef{CID: cid, Name: name, Form: form, Size: int(size), Pointers: pointers == 1})
	}
	if len(b) != 32 {
		return rec, fmt.Errorf("the catalog record ends in %d bytes after its components, want the 32 of its digest",
			len(b))
	}
	if err := validRecord(cs); err != nil {
		return rec, err
	}
	rec.Components = cs
	if d := rec.Digest(); !bytes.Equal(d[:], b) {
		return ecd.CatalogRecord{}, fmt.Errorf("the catalog record's digest is not the digest of its components")
	}
	return rec, nil
}

// knownForm reports whether f is one of ecd's four forms, Component, Tag, Edge and Body.
func knownForm(f ecd.Form) bool { return f >= ecd.Component && f <= ecd.Body }

// validRecord answers nil when cs, in any order, is a catalog the store can record, and otherwise an error that names
// the first fault: a CID 0, a CID or a name declared twice, a form that is not one of ecd's four, a size below 0, or a
// name longer than 65,535 bytes.
func validRecord(cs []ecd.ComponentDef) error {
	cids := make(map[ecd.CID]bool, len(cs))
	names := make(map[string]bool, len(cs))
	if len(cs) > math.MaxUint16 {
		return fmt.Errorf("%d components, above %d", len(cs), math.MaxUint16)
	}
	for _, c := range cs {
		switch {
		case c.CID == 0:
			return fmt.Errorf("component %q has CID 0", c.Name)
		case cids[c.CID]:
			return fmt.Errorf("CID %d is declared twice", c.CID)
		case names[c.Name]:
			return fmt.Errorf("the name %q is declared twice", c.Name)
		case !knownForm(c.Form):
			return fmt.Errorf("component %d has %v, not a form of ecd", c.CID, c.Form)
		case c.Size < 0:
			return fmt.Errorf("component %d has size %d, below 0", c.CID, c.Size)
		case len(c.Name) > math.MaxUint16:
			return fmt.Errorf("component %d has a name of %d bytes, above %d", c.CID, len(c.Name), math.MaxUint16)
		}
		cids[c.CID], names[c.Name] = true, true
	}
	return nil
}
