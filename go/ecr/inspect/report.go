package inspect

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// MarshalJSON writes the report as the command's output with --json: "is", "eid", "seq" and "owner", then "state" and
// "history" for an entity, or "deed" for a deed. An entity's history is a list even when it is empty.
func (r Report) MarshalJSON() ([]byte, error) {
	switch r.Is {
	case "entity":
		return json.Marshal(struct {
			Is      string       `json:"is"`
			EID     string       `json:"eid"`
			Seq     uint64       `json:"seq"`
			Owner   Owner        `json:"owner"`
			State   *State       `json:"state"`
			History []DeedRecord `json:"history"`
		}{r.Is, r.EID, r.Seq, r.Owner, r.State, r.History})
	case "deed":
		return json.Marshal(struct {
			Is    string      `json:"is"`
			EID   string      `json:"eid"`
			Seq   uint64      `json:"seq"`
			Owner Owner       `json:"owner"`
			Deed  *DeedRecord `json:"deed"`
		}{r.Is, r.EID, r.Seq, r.Owner, r.Deed})
	}
	return nil, fmt.Errorf("inspect: a report is an entity or a deed, not %q", r.Is)
}

// WriteText writes the report as three sections, find, state and diagnose: the output of the command without --json.
// A deed has no state section; its diagnose section is the deed.
func WriteText(w io.Writer, r *Report) error {
	var b strings.Builder
	o := r.Owner
	fmt.Fprintf(&b, "find\n  eid      %s\n  is       %s\n", r.EID, r.Is)
	if o.Store != "" {
		fmt.Fprintf(&b, "  store    %s\n", o.Store)
	}
	fmt.Fprintf(&b, "  catalog  %s (package %s)\n", o.Catalog, o.Package)
	fmt.Fprintf(&b, "  owner    system %s, kind %s: %s, budget %d", o.System, o.Kind, o.Residency, o.Budget)
	if len(o.Components) > 0 {
		names := make([]string, len(o.Components))
		for i, m := range o.Components {
			names[i] = m.Name
			if m.Optional {
				names[i] += "?"
			}
		}
		fmt.Fprintf(&b, ", lists %s", strings.Join(names, " "))
	}
	b.WriteString("\n")
	if r.State != nil {
		s := r.State
		life := "alive"
		if !s.Alive {
			life = "gone"
		}
		fmt.Fprintf(&b, "state (read from the %s at seq %d, %s)\n", s.Source, s.Seq, life)
		fmt.Fprintf(&b, "  archetype  %s\n", strings.Join(s.Archetype, " "))
		for _, v := range s.Components {
			fmt.Fprintf(&b, "  %d %s  %s\n", v.CID, nameOf(v), describe(v))
		}
	}
	b.WriteString("diagnose\n")
	if r.Deed != nil {
		writeDeed(&b, r.Deed)
	}
	for i := range r.History {
		writeDeed(&b, &r.History[i])
	}
	if r.Is == "entity" && len(r.History) == 0 {
		b.WriteString("  no deed in the log touched it\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// nameOf is the name of a value, or its form when the catalog does not declare its CID.
func nameOf(v Value) string {
	if v.Name != "" {
		return v.Name
	}
	return v.Form
}

// describe is one line for a stored value.
func describe(v Value) string {
	switch {
	case v.Error != "":
		return fmt.Sprintf("does not decode: %s; %d bytes %s", v.Error, v.Size, v.Hex)
	case v.Form == "tag":
		return "tag"
	case v.Form == "body":
		s := fmt.Sprintf("body, %d bytes, sha256 %s", v.Size, v.SHA256)
		if v.Text != nil {
			s += "\n" + indent(*v.Text)
		} else if v.Base64 != nil {
			s += "\n    base64 " + *v.Base64
		}
		return s
	}
	j, err := json.Marshal(v.Value)
	if err != nil {
		return fmt.Sprintf("%v", v.Value)
	}
	return string(j)
}

// indent prefixes each line of s with four spaces; a final newline adds no line.
func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n    ")
}

// writeDeed writes one deed as one line, then one line per op when its ops name entities.
func writeDeed(b *strings.Builder, d *DeedRecord) {
	trace, span := "-", "-"
	if d.TraceID != nil {
		trace = *d.TraceID
	}
	if d.SpanID != nil {
		span = *d.SpanID
	}
	ops := make([]string, len(d.Ops))
	for i, op := range d.Ops {
		ops[i] = op.Op
		switch {
		case op.Component != "":
			ops[i] += " " + op.Component
		case op.CID != 0:
			ops[i] += fmt.Sprintf(" cid %d", op.CID)
		}
		if op.Entity != "" {
			ops[i] += " " + op.Entity
		}
	}
	fmt.Fprintf(b, "  seq %d ord %d  %s  %s  %s  trace %s span %s\n", d.Seq, d.Ord, d.Time, d.Deed, d.Outcome, trace, span)
	if len(d.Entities) > 0 {
		fmt.Fprintf(b, "    entities %s\n", strings.Join(d.Entities, " "))
	}
	if d.Entities != nil {
		for _, op := range ops {
			fmt.Fprintf(b, "    %s\n", op)
		}
		return
	}
	fmt.Fprintf(b, "    %s\n", strings.Join(ops, ", "))
}
