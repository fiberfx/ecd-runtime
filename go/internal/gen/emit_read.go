package gen

import "strconv"

// The typed store reads of a generated file: ReadK and ReadKOne of each kind that lists components, which decode whole
// entities from the rows of an ecd.View at its seq, and the helpers readEntities and decodeMember that they share.
// They decode with the value types' own Decode, so the store has no second decoder. A catalog whose kinds list no
// component writes none of it.

// readKind writes ReadK, ReadKOne and memberK of the kind k, after GetK. names are the GoNames of the components that
// k lists, in its order, and required is the number of them that are not optional.
func (p *printer) readKind(k Kind, names []string, required int) {
	var (
		K       = upperFirst(k.Code)
		ent     = K + "Entity"
		id      = p.q("eid", "ID")
		view    = "*" + p.q("ecd", "View")
		sysArg  = ""
		sysPass = ""
		kind    = "Kind" + K
		cond    = "id.System() != System || id.Kind() != Code" + K
	)
	if p.c.Detached {
		sysArg, sysPass = "sys "+p.q("eid", "Code")+", ", "sys, "
		kind += "(sys)"
		cond = "id.System() != sys || id.Kind() != Code" + K
	}
	whole := "is alive and holds every required component"
	if required == 0 {
		whole = "is alive and holds at least one of the listed components"
	}
	kindOf := "of the kind " + k.Code
	if p.c.Detached {
		kindOf += " of the system sys"
	}
	p.w("\n")
	p.wrap("Read" + K + " reads the whole entities ids " + kindOf + " from the view v and returns each entity that " +
		whole + ", by eid, at v.Seq(); an entity absent from the map is not alive, or not whole. ids may be in any order" +
		" and may repeat. An id of another kind answers an error that matches " + p.q("ecd", "ErrKind") + " before any" +
		" read; a stored value that does not decode answers an error that matches " + p.q("ecd", "ErrValue") + " and" +
		" names the entity and the component; every other error of v is returned.")
	p.w("func Read", K, "(v ", view, ", ", sysArg, "ids []", id, ") (m map[", id, "]", ent, ", err error) {\n",
		"\tfor _, id := range ids {\n",
		"\t\tif ", cond, " {\n",
		"\t\t\treturn nil, fmt.Errorf(\"", p.c.Package, ": Read", K, ": %v is not of the kind ", k.Code, ": %w\", id, ",
		p.q("ecd", "ErrKind"), ")\n",
		"\t\t}\n",
		"\t}\n",
		"\tm = make(map[", id, "]", ent, ", len(ids))\n",
		"\tif err := readEntities(v, ", kind, ", ids, ", strconv.Itoa(required), ", member", K, ", m); err != nil {\n",
		"\t\treturn nil, err\n",
		"\t}\n",
		"\treturn m, nil\n",
		"}\n\n")
	p.wrap("Read" + K + "One reads the whole entity id " + kindOf + " from the view v as Read" + K + " does, and returns" +
		" the entity and true; an entity that is not alive, or not whole, answers the zero " + ent + " and false.")
	p.w("func Read", K, "One(v ", view, ", ", sysArg, "id ", id, ") (x ", ent, ", ok bool, err error) {\n",
		"\tm, err := Read", K, "(v, ", sysPass, "[]", id, "{id})\n",
		"\tx, ok = m[id]\n",
		"\treturn x, ok, err\n",
		"}\n\n")
	p.wrap("member" + K + " decodes the row r into v when r holds a component that the kind " + k.Code + " lists, and" +
		" reports whether it does and whether that component is required.")
	p.w("func member", K, "(v *", ent, ", r *", p.q("ecd", "Row"), ") (listed, required bool, err error) {\n",
		"\tswitch r.CID {\n")
	for i, g := range names {
		m := k.Components[i]
		p.w("\tcase CID", g, ":\n")
		if m.Optional {
			p.w("\t\tv.Has", g, " = true\n")
		}
		p.w("\t\treturn true, ", strconv.FormatBool(!m.Optional), ", decodeMember(&v.", g, ", r.Value, ",
			strconv.Quote(m.Name), ")\n")
	}
	p.w("\t}\n",
		"\treturn false, false, nil\n",
		"}\n")
}

// readHelpers writes readEntities and decodeMember, when a kind lists components.
func (p *printer) readHelpers() {
	if !p.kindsList() {
		return
	}
	var (
		id  = p.q("eid", "ID")
		row = p.q("ecd", "Row")
	)
	p.w("\n")
	p.wrap("readEntities reads the stored values of the entities ids of kind k from the view v. member decodes each row" +
		" of an entity into the entity's T and reports whether the row holds a component that the kind lists and whether" +
		" that component is required; m receives each entity that holds the required components, of which there are" +
		" required, and at least one listed component. A value that does not decode stops the read with an error that" +
		" names the entity and the component; every other error of v is returned unchanged.")
	p.w("func readEntities[T any](v *", p.q("ecd", "View"), ", k ", p.q("ecd", "Kind"), ", ids []", id,
		", required int, member func(x *T, r *", row, ") (bool, bool, error), m map[", id, "]T) error {\n",
		"\treturn v.Rows(k, ids, func(src ", p.q("ecd", "RowSource"), ") error {\n",
		"\t\tvar (\n",
		"\t\t\tr ", row, "\n",
		"\t\t\tid ", id, "\n",
		"\t\t\tx T\n",
		"\t\t\tn, req int // the listed components of id read so far, and the required ones among them\n",
		"\t\t)\n",
		"\t\tfor {\n",
		"\t\t\tok, err := src.Next(&r)\n",
		"\t\t\tif err != nil {\n",
		"\t\t\t\treturn err\n",
		"\t\t\t}\n",
		"\t\t\tif !ok || r.Entity != id {\n",
		"\t\t\t\tif n > 0 && req == required {\n",
		"\t\t\t\t\tm[id] = x\n",
		"\t\t\t\t}\n",
		"\t\t\t\tif !ok {\n",
		"\t\t\t\t\treturn nil\n",
		"\t\t\t\t}\n",
		"\t\t\t\tid, x, n, req = r.Entity, *new(T), 0, 0\n",
		"\t\t\t}\n",
		"\t\t\tlisted, isRequired, err := member(&x, &r)\n",
		"\t\t\tif err != nil {\n",
		"\t\t\t\treturn fmt.Errorf(\"", p.c.Package, ": read of %v: %w\", r.Entity, err)\n",
		"\t\t\t}\n",
		"\t\t\tif listed {\n",
		"\t\t\t\tn++\n",
		"\t\t\t}\n",
		"\t\t\tif isRequired {\n",
		"\t\t\t\treq++\n",
		"\t\t\t}\n",
		"\t\t}\n",
		"\t})\n",
		"}\n\n")
	p.cm("decodeMember sets the value p from its codec bytes b. An error names the component name.")
	p.w("func decodeMember(p interface{ Decode(b []byte) error }, b []byte, name string) error {\n",
		"\tif err := p.Decode(b); err != nil {\n",
		"\t\treturn fmt.Errorf(\"component %s: %w\", name, err)\n",
		"\t}\n",
		"\treturn nil\n",
		"}\n")
}

// kindsList reports whether a kind of the catalog lists components.
func (p *printer) kindsList() bool {
	for _, k := range p.c.Kinds {
		if len(k.Components) > 0 {
			return true
		}
	}
	return false
}
