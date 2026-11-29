package gen

import "strconv"

// The handles of a generated file and the helpers they share: readBuf, readBufs, getValue and has.
//
// Get of each handle decodes into a value of its own type, not through a generic helper: a value decoded through a
// type parameter's method escapes to the heap. The engine copies the value into a readBuf from the pool readBufs, so
// a read allocates no copy of the bytes either, and the bytes never leave the handle's Get. has lends one as well,
// since an engine appends a component's value even when only its presence is asked.

// handleName returns the exported type of the handle of k: its GoName and "Handle".
func handleName(k *comp) string { return k.g + "Handle" }

// handle writes the handle of a component or tag: a var of an exported type whose methods read and write the
// component through an engine and a Buffer. Its CID is the constant CID of k; the handle has no method for it.
func (p *printer) handle(k *comp) {
	if k.body {
		p.bodyHandle(k)
		return
	}
	var (
		eng    = p.q("ecd", "EngineReader")
		id     = p.q("eid", "ID")
		buf    = "*" + p.q("rt", "Buffer")
		ref    = p.q("rt", "Ref")
		h      = handleName(k)
		cid    = "CID" + k.g
		kindOf = "component"
	)
	if k.tag {
		kindOf = "tag"
	}
	p.w("\n")
	p.doc(k.g+" is the handle of the "+kindOf+" "+k.c.Name, k.c.Doc)
	p.w("var ", k.g, " ", h, "\n\n")
	if k.tag {
		p.cm(h + " reads and writes the tag " + k.c.Name + ".")
	} else {
		p.cm(h + " reads and writes the component " + k.c.Name + "; its value is " + k.g + "Value.")
	}
	p.w("type ", h, " struct{}\n\n")

	if !k.tag {
		v := k.g + "Value"
		p.cm("Get returns a copy of the "+k.c.Name+" of id. An entity or component that e reports absent answers false and nil;",
			"every other error of e, "+p.q("ecd", "ErrMiss")+" and "+p.q("ecd", "ErrCold")+" among them, is returned with false.")
		p.w("func (", h, ") Get(e ", eng, ", id ", id, ") (v ", v, ", ok bool, err error) {\n",
			"\ta := readBufs.Get().(*readBuf)\n",
			"\tb, ok, err := getValue(e, id, ", cid, ", a)\n",
			"\tif ok {\n",
			"\t\terr = v.Decode(b)\n",
			"\t\tok = err == nil\n",
			"\t}\n",
			"\treadBufs.Put(a)\n",
			"\treturn v, ok, err\n",
			"}\n\n")
	}
	if k.tag {
		p.cm("Has reports whether id holds the tag " + k.c.Name + ". Absent answers false and nil; every other error of e is returned.")
	} else {
		p.cm("Has reports whether id holds the " + k.c.Name + ". Absent answers false and nil; every other error of e is returned.")
	}
	p.w("func (", h, ") Has(e ", eng, ", id ", id, ") (ok bool, err error) {\n",
		"\treturn has(e, id, ", cid, ")\n",
		"}\n\n")

	if k.tag {
		p.cm("Add records in b an add of the tag " + k.c.Name + " to r.")
		p.w("func (", h, ") Add(b ", buf, ", r ", ref, ") { b.Set(r, ", cid, ", nil) }\n\n")
		p.cm("Remove records in b a removal of the tag " + k.c.Name + " from r.")
		p.w("func (", h, ") Remove(b ", buf, ", r ", ref, ") { b.Unset(r, ", cid, ") }\n")
	} else {
		p.cm("Set records in b a set of the " + k.c.Name + " of r to v.")
		p.w("func (", h, ") Set(b ", buf, ", r ", ref, ", v ", k.g, "Value) {\n",
			"\tvar a [Size", k.g, "]byte\n",
			"\tb.Set(r, ", cid, ", v.Append(a[:0]))\n",
			"}\n\n")
		if k.single && k.ft.Base == "eid" {
			p.cm("SetRef records in b a set of the "+k.c.Name+" of r to the eid of the entity that target names: one that exists,",
				"or the entity of a placeholder that a Spawn of b returned, whose eid the flush writes once it has minted it.")
			p.w("func (", h, ") SetRef(b ", buf, ", r ", ref, ", target ", ref, ") {\n",
				"\tb.SetRef(r, ", cid, ", target)\n",
				"}\n\n")
		}
		p.cm("Unset records in b an unset of the " + k.c.Name + " of r.")
		p.w("func (", h, ") Unset(b ", buf, ", r ", ref, ") { b.Unset(r, ", cid, ") }\n")
	}
	if k.c.Query {
		p.iterHandle(k)
	}
}

// bodyHandle writes the handle of a body: a var of an exported type whose Get reads the value from a view, whose
// Has reads the presence that an engine keeps, and whose Set records a value of at most the body's cap in a Buffer.
func (p *printer) bodyHandle(k *comp) {
	var (
		eng = p.q("ecd", "EngineReader")
		id  = p.q("eid", "ID")
		buf = "*" + p.q("rt", "Buffer")
		ref = p.q("rt", "Ref")
		h   = handleName(k)
		cid = "CID" + k.g
		cp  = "Cap" + k.g
	)
	p.w("\n")
	p.doc(k.g+" is the handle of the body "+k.c.Name, k.c.Doc)
	p.w("var ", k.g, " ", h, "\n\n")
	p.wrap(h + " reads and writes the body " + k.c.Name + ": a value of at most " + cp + " bytes, which the store holds whole" +
		" and no engine holds.")
	p.w("type ", h, " struct{}\n\n")
	p.wrap("Get returns a copy of the " + k.c.Name + " of id, read from the view v at v.Seq(). An entity that holds no " +
		k.c.Name + " answers nil, false and nil; every other error of v is returned.")
	p.w("func (", h, ") Get(v *", p.q("ecd", "View"), ", id ", id, ") (b []byte, ok bool, err error) {\n",
		"\treturn v.Body(id, ", cid, ", nil)\n",
		"}\n\n")
	p.wrap("Has reports whether id holds the " + k.c.Name + ", from the presence that e keeps. Absent answers false and nil;" +
		" every other error of e is returned.")
	p.w("func (", h, ") Has(e ", eng, ", id ", id, ") (ok bool, err error) {\n",
		"\treturn has(e, id, ", cid, ")\n",
		"}\n\n")
	p.wrap("Set records in b a set of the " + k.c.Name + " of r to a copy of v. A v of more than " + cp + " bytes is refused" +
		" with an error that matches " + p.q("ecd", "ErrValue") + ", and nothing is recorded.")
	p.w("func (", h, ") Set(b ", buf, ", r ", ref, ", v []byte) error {\n",
		"\tif len(v) > ", cp, " {\n",
		"\t\treturn errCap(", strconv.Quote(k.c.Name), ", len(v), ", cp, ")\n",
		"\t}\n",
		"\tb.Set(r, ", cid, ", v)\n",
		"\treturn nil\n",
		"}\n\n")
	p.wrap("SetString records in b a set of the " + k.c.Name + " of r to the bytes of s, as Set does.")
	p.w("func (h ", h, ") SetString(b ", buf, ", r ", ref, ", s string) error { return h.Set(b, r, []byte(s)) }\n\n")
	p.cm("Unset records in b an unset of the " + k.c.Name + " of r.")
	p.w("func (", h, ") Unset(b ", buf, ", r ", ref, ") { b.Unset(r, ", cid, ") }\n")
}

// getters writes readBuf, readBufs and getValue, when a component has a value to read, and has.
func (p *printer) getters() {
	eng := p.q("ecd", "EngineReader")
	id := p.q("eid", "ID")
	cid := p.q("ecd", "CID")
	absent := p.q("ecd", "ErrAbsent")
	if p.need.component {
		// big is the component of the largest value, the first in CID order of equal ones.
		var big *comp
		for i := range p.comps {
			if k := &p.comps[i]; !k.tag && !k.body && (big == nil || k.size > big.size) {
				big = k
			}
		}
		p.w("\n")
		p.cm("readBuf holds the largest component value of the catalog, Size"+big.g+" bytes. A read lends one to the engine,",
			"which copies a component's value into it, so that the read allocates no copy of its own.")
		p.w("type readBuf [Size", big.g, "]byte\n\n")
		p.cm("readBufs holds the buffers that the reads lend to the engine. A read takes one and puts it back once it has",
			"decoded the value, so that no byte of the buffer leaves the read.")
		p.w("var readBufs = sync.Pool{New: func() any { return new(readBuf) }}\n\n")
		p.cm("getValue reads the value of component c of id from e into a and returns its codec bytes. An error that matches",
			absent+" answers nil, false and nil; every other error is returned with false.")
		p.w("func getValue(e ", eng, ", id ", id, ", c ", cid, ", a *readBuf) (b []byte, ok bool, err error) {\n",
			"\tb, err = e.Get(id, c, a[:0])\n",
			"\tif errors.Is(err, ", absent, ") {\n",
			"\t\treturn nil, false, nil\n",
			"\t}\n",
			"\tif err != nil {\n",
			"\t\treturn nil, false, err\n",
			"\t}\n",
			"\treturn b, true, nil\n",
			"}\n")
	}
	p.w("\n")
	if p.need.component {
		p.cm("has reports whether id holds component, tag or body c. An error that matches "+absent+" answers false and nil.",
			"The engine copies a component's value into a readBuf, which has lends and takes back.")
		p.w("func has(e ", eng, ", id ", id, ", c ", cid, ") (ok bool, err error) {\n",
			"\ta := readBufs.Get().(*readBuf)\n",
			"\t_, err = e.Get(id, c, a[:0])\n",
			"\treadBufs.Put(a)\n")
	} else {
		p.cm("has reports whether id holds tag or body c. An error that matches "+absent+" answers false and nil. An engine",
			"appends nothing for a tag or a body, so the read allocates nothing.")
		p.w("func has(e ", eng, ", id ", id, ", c ", cid, ") (ok bool, err error) {\n",
			"\t_, err = e.Get(id, c, nil)\n")
	}
	p.w("\tswitch {\n",
		"\tcase err == nil:\n",
		"\t\treturn true, nil\n",
		"\tcase errors.Is(err, ", absent, "):\n",
		"\t\treturn false, nil\n",
		"\t}\n",
		"\treturn false, err\n",
		"}\n")
}
