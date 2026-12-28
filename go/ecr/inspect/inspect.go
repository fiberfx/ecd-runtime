// Package inspect finds an entity or a deed of an owner store by its eid, reads its state and lists the deeds that
// changed it, for an agent that diagnoses it: the calls of the command "ecr inspect", as functions.
//
// Inspect parses the eid, reads the catalog file, refuses an eid whose system or kind the catalog does not declare,
// then opens the store with sqlite.OpenReader, which takes no lock, so it reads beside a live owner and can never
// change the store. It reads in one View of the store, so every answer is that of one seq, and looks for an entity
// first, then for a deed of the deed log. The answer is a Report, whose JSON is the command's output with --json.
//
// For an entity, the Report holds its owner (the store, the catalog and the catalog's kind), its state (each
// component present, decoded by the catalog's field types, from one read transaction at one seq) and its history
// (every deed whose ops touched it, in seq and ord order, up to that seq, with each deed's commit time, trace id and
// span id). For a deed, it holds the deed's seq, ord, commit time, trace id and span id, its ops and the entities they
// touched. The log of the store holds committed deeds only: Commit rolls a refused or conflicting deed back to its
// savepoint, with its row and its body, so every deed the Report names has the outcome "committed".
//
// The read is reader-only and reads the store, never an engine: State.Source is "store". The history is read by a
// scan of the whole deed log, which has no index by entity.
//
// InspectSpans goes the other way, from calls to their deeds: it answers every deed whose span id is one of those
// asked, and the span ids that no deed carries, by the same scan in one View. Its answer is a SpanReport.
package inspect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	eid "code.jonnify.com/ecd-id"
	"code.jonnify.com/ecd-runtime/ecd"
	"code.jonnify.com/ecd-runtime/internal/gen"
	"code.jonnify.com/ecd-runtime/sqlite"
	"code.jonnify.com/ecd-runtime/store"
)

// The errors of Inspect and InspectSpans, each matched by errors.Is; ExitCode maps them to the command's exit codes.
var (
	ErrParse      = errors.New("inspect: eid does not parse")          // exit 2; wraps the eid refusal
	ErrCatalog    = errors.New("inspect: catalog")                     // exit 2: the file cannot be read or is refused
	ErrUndeclared = errors.New("inspect: not declared by the catalog") // exit 2: the eid's system or kind
	ErrSpan       = errors.New("inspect: span id refused")             // exit 2; wraps the refusal of ecd.ParseSpanID
	ErrNotFound   = errors.New("inspect: not found")                   // exit 1: no entity and no deed
	ErrStore      = errors.New("inspect: store")                       // exit 3: the store cannot be opened or read
)

// ExitCode is the exit code of the command for an error of Inspect or InspectSpans: 0 for nil, 1 for ErrNotFound, 2 for
// ErrParse, ErrCatalog, ErrUndeclared and ErrSpan, and 3 for every other error, ErrStore among them.
func ExitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrNotFound):
		return 1
	case errors.Is(err, ErrParse), errors.Is(err, ErrCatalog), errors.Is(err, ErrUndeclared),
		errors.Is(err, ErrSpan):
		return 2
	}
	return 3
}

// Options are the inputs of Inspect besides the eid, and of InspectSpans besides the span ids.
type Options struct {
	Store   string // the path of the owner store; it must exist, and no file is made
	Catalog string // the path of the catalog file, format 1
	Body    bool   // a body's bytes as well as its size and digest
}

// Catalog is a catalog file of format 1, parsed, with a decoder for each component.
type Catalog struct {
	path  string
	c     *gen.Catalog
	sys   eid.Code
	kinds map[eid.Code]*gen.Kind
	comps map[uint16]*component
}

// LoadCatalog reads and parses the catalog file at path. A file that cannot be read, or that Parse refuses, answers
// an error that matches ErrCatalog and names each refusal.
func LoadCatalog(path string) (*Catalog, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalog, err)
	}
	src, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalog, err)
	}
	c, err := gen.Parse(src, filepath.Base(abs))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalog, err)
	}
	cat := &Catalog{path: abs, c: c, kinds: map[eid.Code]*gen.Kind{}, comps: map[uint16]*component{}}
	if !c.Detached {
		sys, ok := eid.ParseCode(c.System)
		if !ok {
			return nil, fmt.Errorf("%w: %s: system %q is not a code", ErrCatalog, filepath.Base(abs), c.System)
		}
		cat.sys = sys
	}
	for i := range c.Kinds {
		k, ok := eid.ParseCode(c.Kinds[i].Code)
		if !ok {
			return nil, fmt.Errorf("%w: %s: kind %q is not a code", ErrCatalog, filepath.Base(abs), c.Kinds[i].Code)
		}
		cat.kinds[k] = &c.Kinds[i]
	}
	for _, comp := range c.Components {
		k, err := newComponent(comp)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrCatalog, filepath.Base(abs), err)
		}
		cat.comps[k.cid] = k
	}
	return cat, nil
}

// ParseEID parses the canonical text of an eid with eid.ParseString. A text it refuses answers an error that matches
// ErrParse and the eid refusal, and names the text.
func ParseEID(text string) (eid.ID, error) {
	id, err := eid.ParseString(text)
	if err != nil {
		return eid.ID{}, fmt.Errorf("%w: %q: %w", ErrParse, text, err)
	}
	return id, nil
}

// Owner names who owns the eid: the store, the catalog and the catalog's kind of the eid.
type Owner struct {
	Store      string   `json:"store,omitempty"` // the absolute path; empty from Read
	Catalog    string   `json:"catalog"`         // the absolute path of the catalog file
	Package    string   `json:"package"`         // the catalog's package
	System     string   `json:"system"`          // the eid's system
	Kind       string   `json:"kind"`            // the eid's kind
	Detached   bool     `json:"detached,omitempty"`
	Residency  string   `json:"residency"` // "all" or "touched", as the catalog declares the kind
	Budget     int64    `json:"budget"`
	Doc        string   `json:"doc,omitempty"`
	Components []Member `json:"components"` // the components the kind lists, in order
}

// Member is one component that a kind lists.
type Member struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional,omitempty"`
}

// Owner answers the owner of id by the catalog: its system must be the catalog's, unless the catalog is detached, and
// its kind one of the catalog's kinds. Any other eid answers an error that matches ErrUndeclared and names the system
// or the kind; nothing is guessed.
func (c *Catalog) Owner(id eid.ID) (Owner, error) {
	sys, kind := id.System(), id.Kind()
	if !c.c.Detached && sys != c.sys {
		return Owner{}, fmt.Errorf("%w: %v: system %q is not the system %q of catalog %s", ErrUndeclared, id, sys,
			c.c.System, filepath.Base(c.path))
	}
	k, ok := c.kinds[kind]
	if !ok {
		return Owner{}, fmt.Errorf("%w: %v: kind %q of system %q is not a kind of catalog %s", ErrUndeclared, id, kind,
			sys, filepath.Base(c.path))
	}
	o := Owner{Catalog: c.path, Package: c.c.Package, System: sys.String(), Kind: kind.String(),
		Detached: c.c.Detached, Residency: k.Residency, Budget: k.Budget, Doc: k.Doc, Components: []Member{}}
	for _, m := range k.Components {
		o.Components = append(o.Components, Member{Name: m.Name, Optional: m.Optional})
	}
	return o, nil
}

// Report is the answer of Inspect. Is is "entity" or "deed"; State and History are those of an entity, Deed that of a
// deed. Its JSON holds the fields of what it is.
type Report struct {
	Is      string
	EID     string
	Seq     uint64 // the store's seq of the read: the state is at it, and no deed above it is named
	Owner   Owner
	State   *State
	History []DeedRecord
	Deed    *DeedRecord
}

// State is the state of an entity at one seq.
type State struct {
	Source     string   `json:"source"` // "store": the read is the store's, never an engine's
	Seq        uint64   `json:"seq"`
	Alive      bool     `json:"alive"`
	Archetype  []string `json:"archetype"`  // the names of the components present, in CID order
	Components []Value  `json:"components"` // each component present, in CID order
}

// Value is one stored component of an entity, decoded by the catalog. A CID the catalog does not declare has the
// form "unknown" and its bytes in Hex.
type Value struct {
	CID    uint16  `json:"cid"`
	Name   string  `json:"name,omitempty"`
	Form   string  `json:"form"`             // "component", "tag", "body" or "unknown"
	Type   string  `json:"type,omitempty"`   // the type of a single-type component
	Size   int     `json:"size"`             // the stored bytes
	Value  any     `json:"value"`            // a decoded value; null for a tag, a body, the zero eid
	SHA256 string  `json:"sha256,omitempty"` // a body's digest, lowercase hex
	Text   *string `json:"text,omitempty"`   // a body's bytes with Body, when they are UTF-8
	Base64 *string `json:"base64,omitempty"` // a body's bytes with Body, otherwise
	Error  string  `json:"error,omitempty"`  // why the value does not decode
	Hex    string  `json:"hex,omitempty"`    // the bytes of a value that does not decode
}

// DeedRecord is one committed deed: an entry of an entity's history, whose Ops are those on the entity, or the deed of
// a deed's Report or a SpanReport, whose Ops are all its ops and Entities the entities they touched, in op order.
type DeedRecord struct {
	Seq      uint64     `json:"seq"`
	Ord      uint32     `json:"ord"`
	Deed     string     `json:"deed"`    // the deed's eid
	Outcome  string     `json:"outcome"` // "committed": the log holds no other deed
	Time     string     `json:"time"`    // the commit time, RFC 3339 in UTC with milliseconds
	TimeMs   int64      `json:"time_ms"` // the commit time in Unix milliseconds, as a View's Log yields it
	TraceID  *string    `json:"trace_id"`
	SpanID   *string    `json:"span_id"`
	Entities []string   `json:"entities,omitempty"`
	Ops      []OpRecord `json:"ops"`
}

// OpRecord is one op of a deed.
type OpRecord struct {
	Op        string `json:"op"`               // "spawn", "set", "unset" or "destroy"
	Entity    string `json:"entity,omitempty"` // in a deed's Report
	CID       uint16 `json:"cid,omitempty"`
	Component string `json:"component,omitempty"` // the name, when the entity's kind is the catalog's
}

// Inspect answers the entity or the deed of the eid text in the store o.Store, by the catalog o.Catalog. The eid
// is parsed (ErrParse), the catalog read (ErrCatalog) and the eid's owner found (ErrUndeclared) before the store is
// opened; a store that cannot be opened or read answers ErrStore, and an eid that names neither an entity nor a deed
// at the store's seq ErrNotFound. The store is opened with sqlite.OpenReader and closed before Inspect returns.
// Inspect is the whole of one command's read, so it opens and reads with context.Background(); a caller that bounds
// the read opens a Reader with its own ctx and calls Read.
func Inspect(text string, o Options) (*Report, error) {
	id, err := ParseEID(text)
	if err != nil {
		return nil, err
	}
	cat, err := LoadCatalog(o.Catalog)
	if err != nil {
		return nil, err
	}
	if _, err := cat.Owner(id); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(o.Store)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	ctx := context.Background()
	r, err := sqlite.OpenReader(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	defer r.Close()
	rep, err := Read(ctx, r, cat, id, o.Body)
	if rep != nil {
		rep.Owner.Store = path
	}
	if errors.Is(err, ErrNotFound) {
		err = fmt.Errorf("%w in store %s", err, path)
	}
	return rep, err
}

// Read answers the entity or the deed id from r, by cat, as Inspect does, on a store the caller holds, a Reader or an
// owner's Store: one View of r reads the state with Rows at the view's seq, then the deeds with Log up to that seq,
// which is the Report's Seq. ctx bounds the start of the view. A read error answers ErrStore. Owner.Store is left
// empty.
func Read(ctx context.Context, r store.Viewer, cat *Catalog, id eid.ID, body bool) (*Report, error) {
	owner, err := cat.Owner(id)
	if err != nil {
		return nil, err
	}
	type row struct {
		cid uint16
		v   []byte
	}
	var rows []row
	var history []DeedRecord
	var deed *DeedRecord
	var seq uint64
	alive := false
	err = r.View(ctx, func(v *ecd.View) error {
		seq = v.Seq()
		err := v.Rows(ecd.KindOf(id), []eid.ID{id}, func(src ecd.RowSource) error {
			var x ecd.Row
			for {
				ok, err := src.Next(&x)
				if err != nil || !ok {
					return err
				}
				rows = append(rows, row{uint16(x.CID), append([]byte(nil), x.Value...)}) // valid until the next row
			}
		})
		if err != nil {
			return fmt.Errorf("%w: rows of %v: %w", ErrStore, id, err)
		}
		err = v.Log(0, func(s uint64, ms int64, d ecd.Deed) error {
			if d.ID == id {
				rec := cat.whole(s, ms, &d)
				deed = &rec
			}
			var rec *DeedRecord
			for _, op := range d.Ops {
				if op.Entity != id {
					continue
				}
				switch op.Code {
				case ecd.OpSpawn:
					alive = true
				case ecd.OpDestroy:
					alive = false
				}
				if rec == nil {
					history = append(history, cat.record(s, ms, &d))
					rec = &history[len(history)-1]
				}
				rec.Ops = append(rec.Ops, cat.op(op, false))
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("%w: log: %w", ErrStore, err)
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, ErrStore) {
			err = fmt.Errorf("%w: view: %w", ErrStore, err)
		}
		return nil, err
	}
	rep := &Report{EID: id.String(), Seq: seq, Owner: owner}
	switch {
	case len(rows) > 0 || len(history) > 0:
		st := &State{Source: "store", Seq: seq, Alive: alive || len(rows) > 0, Archetype: []string{}, Components: []Value{}}
		for _, x := range rows {
			v := cat.value(x.cid, x.v, body)
			st.Components = append(st.Components, v)
			name := v.Name
			if name == "" {
				name = fmt.Sprintf("cid %d", v.CID)
			}
			st.Archetype = append(st.Archetype, name)
		}
		rep.Is, rep.State, rep.History = "entity", st, history
		if rep.History == nil {
			rep.History = []DeedRecord{}
		}
	case deed != nil:
		rep.Is, rep.Deed = "deed", deed
	default:
		return nil, fmt.Errorf("%w: %v is neither an entity nor a deed at seq %d", ErrNotFound, id, seq)
	}
	return rep, nil
}

// value decodes the stored bytes v of component cid, or keeps them in Hex when the catalog does not declare cid.
func (c *Catalog) value(cid uint16, v []byte, body bool) Value {
	k, ok := c.comps[cid]
	if !ok {
		return Value{CID: cid, Form: "unknown", Size: len(v), Error: "cid not declared by the catalog",
			Hex: fmt.Sprintf("%x", v)}
	}
	return k.value(v, body)
}

// record is the deed d at seq s, committed at ms, with no op.
func (c *Catalog) record(s uint64, ms int64, d *ecd.Deed) DeedRecord {
	rec := DeedRecord{Seq: s, Ord: d.Ord, Deed: d.ID.String(), Outcome: "committed", TimeMs: ms,
		Time: time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z07:00"), Ops: []OpRecord{}}
	if !d.TraceID.IsZero() {
		t := d.TraceID.String()
		rec.TraceID = &t
	}
	if !d.SpanID.IsZero() {
		p := d.SpanID.String()
		rec.SpanID = &p
	}
	return rec
}

// whole is record with every op of d and the entities they touched, once each, in op order.
func (c *Catalog) whole(s uint64, ms int64, d *ecd.Deed) DeedRecord {
	rec := c.record(s, ms, d)
	for _, op := range d.Ops {
		rec.Ops = append(rec.Ops, c.op(op, true))
		if e := op.Entity.String(); !slices.Contains(rec.Entities, e) {
			rec.Entities = append(rec.Entities, e)
		}
	}
	return rec
}

// op is one op of a deed, with its entity when entity is true, and its component's name when the entity's kind is
// the catalog's.
func (c *Catalog) op(op ecd.Op, entity bool) OpRecord {
	o := OpRecord{Op: opName(op.Code), CID: uint16(op.CID)}
	if entity {
		o.Entity = op.Entity.String()
	}
	if _, err := c.Owner(op.Entity); err == nil && op.CID != 0 {
		if k, ok := c.comps[uint16(op.CID)]; ok {
			o.Component = k.name
		}
	}
	return o
}

// opName is the name of an op code.
func opName(c ecd.OpCode) string {
	switch c {
	case ecd.OpSpawn:
		return "spawn"
	case ecd.OpSet:
		return "set"
	case ecd.OpUnset:
		return "unset"
	case ecd.OpDestroy:
		return "destroy"
	}
	return fmt.Sprintf("op %d", c)
}
