package gen

// The scan of a generated file: Scan and ScanAt of a marked handle, which read the owner store through ecd.Scanner,
// and the helper scanValues that they call. A catalog with no marked handle writes none of it.

// scanHandle writes Scan and ScanAt of the marked handle k, after its Iter and QID. Scan keeps the callback of the
// scans before ScanAt, so that a host's callers of Scan compile as they did; ScanAt adds the seq as a result.
func (p *printer) scanHandle(k *comp) {
	h := lowerFirst(k.g) + "Handle"
	v := k.g + "Value"
	id := p.q("eid", "ID")
	name := k.c.Name
	p.w("\n")
	p.iterComment("Scan calls f with each entity of kind k in s whose eid is above after and that holds the " + name +
		", and a copy of its " + name + ", in eid order, from one read transaction of the store; the zero after starts" +
		" at the first entity of k. It reads the store and no engine, so it answers a kind that an engine holds Cold." +
		" A stored value that does not decode (" + p.q("ecd", "ErrValue") + "), an error of s and an error of f stop" +
		" the scan and are returned; f must not call s. ScanAt also returns the seq at which the scan read.")
	p.w("func (h ", h, ") Scan(s ", p.q("ecd", "Scanner"), ", k ", p.q("ecd", "Kind"), ", after ", id,
		", f func(id ", id, ", v ", v, ") error) error {\n",
		"\t_, err := h.ScanAt(s, k, after, f)\n",
		"\treturn err\n",
		"}\n\n")
	p.iterComment("ScanAt is Scan that returns the store's seq at which it read: every value that f receives is the" +
		" value at that seq, and a Commit from f does not change it. The seq comes with every error that stops the" +
		" scan once the read has begun, a value that does not decode and an error of f among them; an error of s" +
		" before the read answers 0.")
	p.w("func (", h, ") ScanAt(s ", p.q("ecd", "Scanner"), ", k ", p.q("ecd", "Kind"), ", after ", id,
		", f func(id ", id, ", v ", v, ") error) (uint64, error) {\n",
		"\treturn scanValues[", v, "](s, k, CID", k.g, ", after, f)\n",
		"}\n")
}

// scanHelper writes scanValues, which ScanAt of every marked handle calls.
func (p *printer) scanHelper() {
	id := p.q("eid", "ID")
	p.w("\n")
	p.cm("scanValues calls f with each entity of kind k above after in s that holds component c, and a copy of its c, in",
		"eid order, and returns the store's seq at which it read. A value that does not decode stops the scan with an",
		"error that names the entity; an error of s or of f is returned unchanged.")
	p.w("func scanValues[T any, P decoder[T]](s ", p.q("ecd", "Scanner"), ", k ", p.q("ecd", "Kind"), ", c ",
		p.q("ecd", "CID"), ", after ", id, ", f func(id ", id, ", v T) error) (uint64, error) {\n",
		"\tvar at uint64\n",
		"\terr := s.Scan(k, c, after, func(seq uint64, src ", p.q("ecd", "RowSource"), ") error {\n",
		"\t\tat = seq\n",
		"\t\tvar r ", p.q("ecd", "Row"), "\n",
		"\t\tfor {\n",
		"\t\t\tok, err := src.Next(&r)\n",
		"\t\t\tif err != nil || !ok {\n",
		"\t\t\t\treturn err\n",
		"\t\t\t}\n",
		"\t\t\tvar v T\n",
		"\t\t\tif err := P(&v).Decode(r.Value); err != nil {\n",
		"\t\t\t\treturn fmt.Errorf(\"", p.c.Package, ": scan of %v: %w\", r.Entity, err)\n",
		"\t\t\t}\n",
		"\t\t\tif err := f(r.Entity, v); err != nil {\n",
		"\t\t\t\treturn err\n",
		"\t\t\t}\n",
		"\t\t}\n",
		"\t})\n",
		"\treturn at, err\n",
		"}\n")
}
