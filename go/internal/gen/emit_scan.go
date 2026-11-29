package gen

// The scan of a generated file: Scan of a marked handle, which reads the store through an ecd.View, and the helper
// scanValues that it calls. A catalog with no marked handle writes none of it.

// scanHandle writes Scan of the marked handle k, after its Iter and QID. Scan returns no seq: v.Seq() is the seq at
// which every value that f receives was read.
func (p *printer) scanHandle(k *comp) {
	h := lowerFirst(k.g) + "Handle"
	typ := k.g + "Value"
	id := p.q("eid", "ID")
	name := k.c.Name
	p.w("\n")
	p.iterComment("Scan calls f with each entity of kind k in the view v whose eid is above after and that holds the " +
		name + ", and a copy of its " + name + ", in eid order, at v.Seq(); the zero after starts at the first entity of" +
		" k. It reads the store and no engine, so it answers a kind that an engine holds Cold, and a commit while the" +
		" view is open changes no value that f receives. A stored value that does not decode (" + p.q("ecd", "ErrValue") +
		") and an error of v stop the scan and are returned; an error of f stops it and is returned unchanged.")
	p.w("func (", h, ") Scan(v *", p.q("ecd", "View"), ", k ", p.q("ecd", "Kind"), ", after ", id,
		", f func(id ", id, ", val ", typ, ") error) error {\n",
		"\treturn scanValues[", typ, "](v, k, CID", k.g, ", after, f)\n",
		"}\n")
}

// scanHelper writes scanValues, which Scan of every marked handle calls.
func (p *printer) scanHelper() {
	id := p.q("eid", "ID")
	p.w("\n")
	p.cm("scanValues calls f with each entity of kind k above after in the view v that holds component c, and a copy of",
		"its c, in eid order. A value that does not decode stops the scan with an error that names the entity; an error",
		"of v or of f is returned unchanged.")
	p.w("func scanValues[T any, P decoder[T]](v *", p.q("ecd", "View"), ", k ", p.q("ecd", "Kind"), ", c ",
		p.q("ecd", "CID"), ", after ", id, ", f func(id ", id, ", val T) error) error {\n",
		"\treturn v.Scan(k, c, after, func(src ", p.q("ecd", "RowSource"), ") error {\n",
		"\t\tvar r ", p.q("ecd", "Row"), "\n",
		"\t\tfor {\n",
		"\t\t\tok, err := src.Next(&r)\n",
		"\t\t\tif err != nil || !ok {\n",
		"\t\t\t\treturn err\n",
		"\t\t\t}\n",
		"\t\t\tvar x T\n",
		"\t\t\tif err := P(&x).Decode(r.Value); err != nil {\n",
		"\t\t\t\treturn fmt.Errorf(\"", p.c.Package, ": scan of %v: %w\", r.Entity, err)\n",
		"\t\t\t}\n",
		"\t\t\tif err := f(r.Entity, x); err != nil {\n",
		"\t\t\t\treturn err\n",
		"\t\t\t}\n",
		"\t\t}\n",
		"\t})\n",
		"}\n")
}
