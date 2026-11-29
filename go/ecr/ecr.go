// Package ecr is the facade of Entity Component Runtime for a host: one import for the ids, the seam types, the
// Runtime, the owner store and the default engine.
//
// Every type of ecr is an alias of the type of the package that defines it: the ids of package eid
// (github.com/fiberfx/ecd-id/go), the seam package ecd, its View and Outcome among them, the Runtime of package rt
// and the Store of the module github.com/fiberfx/ecd-runtime/go/sqlite. A value of ecr is therefore a value of that
// package, with no conversion.
// The constants have the values of the constants they name, and each sentinel holds the error of its package, so
// errors.Is matches an error of either name; the sentinels of a store's lock, view and commit are those of package
// store. Each function calls the function of the same name, but ParseTraceparent, which is the facade's own: it parses
// a W3C traceparent header with ParseTraceID and ParseSpanID.
//
// Open builds a Host: the engine, Jacquard unless Options names another, with every All kind of the catalog hydrated
// from the owner store and the engine at the store's seq, and the Runtime that commits into the store. Close closes the
// engine and the store, and closes nothing while a buffer holds a record that no flush has taken (ErrPending). Open
// and OpenReader take a context that bounds the open; a host reads the store through Store.View or Reader.View, whose
// callback receives a View of one read transaction at one seq.
//
// The package imports the standard library, package eid and the packages ecd, store, rt, engine/jacquard and sqlite
// of Entity Component Runtime. No package of Entity Component Runtime imports ecr. The reference engine of tests is in
// package ecrtest of this module, which ecr does not import.
package ecr

import (
	"context"
	"errors"
	"fmt"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/rt"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// The ids of package eid.
type (
	ID   = eid.ID   // an Ecd ID: 16 bytes, big-endian
	Code = eid.Code // a 15-bit system code or kind
)

// The types of the seam package ecd.
type (
	TraceID      = ecd.TraceID // a W3C trace id
	SpanID       = ecd.SpanID  // a W3C span id
	Deed         = ecd.Deed
	Op           = ecd.Op
	OpCode       = ecd.OpCode
	Kind         = ecd.Kind  // the (system, kind) pair of an eid
	Range        = ecd.Range // a half-open byte range of eids, from KindRange and Window
	CID          = ecd.CID
	QID          = ecd.QID
	Catalog      = ecd.Catalog
	KindDef      = ecd.KindDef
	ComponentDef = ecd.ComponentDef
	Form         = ecd.Form
	QueryDef     = ecd.QueryDef
	Residency    = ecd.Residency
	State        = ecd.State
	Minter       = ecd.Minter
	Answer       = ecd.Answer
	Row          = ecd.Row
	RowSource    = ecd.RowSource
	Stats        = ecd.Stats
	KindStats    = ecd.KindStats
)

// View is ecd.View: one read transaction of a store at one seq, as the callback of Store.View or Reader.View receives
// it. Its Rows, Scan, Log and Body answer the values at its Seq, whatever commits while the callback runs, and each
// returns its callback's error unchanged. A View is valid only until that callback returns; a read after that answers
// ErrView. Generated code in ecr mode reads whole entities and bodies through it.
type View = ecd.View

// Outcome is ecd.Outcome: the answer of the store for one deed of a flush, Committed, Conflict, Refused or Unknown.
type Outcome = ecd.Outcome

// Engine is the seam of an engine. Hydrate of an All kind replaces every entity of that kind with the rows it is
// given, and the kind becomes Warm: an entity that the rows do not hold then answers ErrAbsent, as if it did not exist.
// Open hydrates every All kind whole, so after Open a host does not call Hydrate for an All kind, not even with the
// rows of some of its entities that a View's Rows reads; it reads a kind that Open left Cold through Store.View.
// Hydrate of a Touched kind adds the entities of its rows, after an ErrMiss.
type Engine = ecd.Engine

// The types of package rt.
type (
	Runtime   = rt.Runtime
	Buffer    = rt.Buffer
	Ref       = rt.Ref
	Result    = rt.Result
	Committer = rt.Committer
	Config    = rt.Config
)

// Store is the owner store of package sqlite.
type Store = sqlite.Store

// The constants of package ecd.
const (
	Touched = ecd.Touched // Residency
	All     = ecd.All     // Residency

	Cold  = ecd.Cold  // State
	Warm  = ecd.Warm  // State
	Stale = ecd.Stale // State

	Component = ecd.Component // Form
	Tag       = ecd.Tag       // Form
	Edge      = ecd.Edge      // Form

	OpSpawn   = ecd.OpSpawn   // OpCode
	OpSet     = ecd.OpSet     // OpCode
	OpUnset   = ecd.OpUnset   // OpCode
	OpDestroy = ecd.OpDestroy // OpCode
)

// The outcomes of package ecd.
const (
	Committed = ecd.Committed
	Conflict  = ecd.Conflict
	Refused   = ecd.Refused
	Unknown   = ecd.Unknown
)

// The sentinels of the packages ecd, rt and sqlite. Each holds the error of its package. The sentinels of package
// store are beside OpenReader.
var (
	ErrTraceID = ecd.ErrTraceID
	ErrSpanID  = ecd.ErrSpanID
	ErrGap     = ecd.ErrGap
	ErrStale   = ecd.ErrStale
	ErrCold    = ecd.ErrCold
	ErrMiss    = ecd.ErrMiss
	ErrAbsent  = ecd.ErrAbsent
	ErrKind    = ecd.ErrKind
	ErrOp      = ecd.ErrOp
	ErrBudget  = ecd.ErrBudget
	ErrQuery   = ecd.ErrQuery
	ErrOwner   = ecd.ErrOwner
	ErrValue   = ecd.ErrValue
	ErrView    = ecd.ErrView // a read of a View after the callback that received it returned

	ErrConfig  = rt.ErrConfig // also every refusal of Options by Open
	ErrRef     = rt.ErrRef
	ErrPending = rt.ErrPending // also Close while a buffer holds a record

	ErrSchema = sqlite.ErrSchema // Open and OpenReader of a file that is not an owner store of user version 2
)

// Parse is eid.Parse: the strict parse of the canonical text of an eid.
func Parse(t []byte) (ID, error) { return eid.Parse(t) }

// ParseString is eid.ParseString: Parse of the canonical text given as a string.
func ParseString(s string) (ID, error) { return eid.ParseString(s) }

// FromBytes is eid.FromBytes: an eid from exactly 16 bytes.
func FromBytes(b []byte) (ID, error) { return eid.FromBytes(b) }

// FromParts is eid.FromParts: an eid from its fields, each checked against the layout.
func FromParts(system, kind Code, time uint64, writer, count uint32) (ID, error) {
	return eid.FromParts(system, kind, time, writer, count)
}

// ParseCode is eid.ParseCode: a code from three alphabet characters.
func ParseCode(s string) (Code, bool) { return eid.ParseCode(s) }

// MustCode is eid.MustCode: ParseCode of a code known to be valid; it panics otherwise.
func MustCode(s string) Code { return eid.MustCode(s) }

// KindOf is ecd.KindOf: the Kind of an eid.
func KindOf(id ID) Kind { return ecd.KindOf(id) }

// KindRange is ecd.KindRange: the Range of every eid of k.
func KindRange(k Kind) Range { return ecd.KindRange(k) }

// Window is ecd.Window: the Range of the eids of k with fromMs <= Time() < toMs.
func Window(k Kind, fromMs, toMs uint64) (Range, error) { return ecd.Window(k, fromMs, toMs) }

// Day is ecd.Day: the UTC day of an eid.
func Day(id ID) uint64 { return ecd.Day(id) }

// ParseTraceID is ecd.ParseTraceID: a trace id from 32 lowercase hex characters that are not all zero.
func ParseTraceID(s string) (TraceID, error) { return ecd.ParseTraceID(s) }

// ParseSpanID is ecd.ParseSpanID: a span id from 16 lowercase hex characters that are not all zero.
func ParseSpanID(s string) (SpanID, error) { return ecd.ParseSpanID(s) }

// TraceIDFromBytes is ecd.TraceIDFromBytes: a trace id from exactly 16 bytes that are not all zero.
func TraceIDFromBytes(b []byte) (TraceID, error) { return ecd.TraceIDFromBytes(b) }

// SpanIDFromBytes is ecd.SpanIDFromBytes: a span id from exactly 8 bytes that are not all zero.
func SpanIDFromBytes(b []byte) (SpanID, error) { return ecd.SpanIDFromBytes(b) }

// Of is rt.Of: the Ref of an entity that exists, by its eid.
func Of(id ID) Ref { return rt.Of(id) }

// New is rt.New: a Runtime over cfg, every field of which is required. It refuses a nil Catalog, Engine, Minter or
// Committer and a DeedKind that is not a kind with an error that matches ErrConfig. Open builds the Runtime of a Host
// with it.
func New(cfg Config) (*Runtime, error) { return rt.New(cfg) }

// Options is what Open needs. Path, Catalog and Minter are required, and DeedKind must be a kind.
type Options struct {
	Path     string                         // the store file; required
	Create   bool                           // make the store file first; a path at which anything exists is refused
	Catalog  *Catalog                       // the catalog of the engine and of the Runtime
	Minter   Minter                         // the host's one Minter for its lease
	DeedKind Code                           // the kind of the host system's deeds
	Engine   func(*Catalog) (Engine, error) // builds the engine from Catalog; nil builds Jacquard
}

// Host is an open Runtime with its owner store and its engine. The methods of the Runtime, Register, Flush and Pending,
// are methods of the Host. A Host is used on the owner goroutine only.
type Host struct {
	*Runtime
	Store *Store
	// Engine holds every All kind of the catalog that Open did not leave Cold, whole. Its Hydrate of an All kind
	// replaces every entity of that kind, so the host does not call it for an All kind (see the type Engine).
	Engine Engine
	// Cold holds each All kind that Open left Cold, with the refusal of its hydration: an error that matches ErrBudget
	// when its rows exceed its Budget, or one that matches ErrCold and names the entity when it holds an entity alive
	// with no component value, which no hydrated row can name. The engine answers ErrCold for such a kind, and the host
	// reads it through Store.View. Cold is nil when every All kind is Warm.
	Cold map[Kind]error
}

// Open builds the engine, opens the owner store at o.Path, hydrates every All kind of the catalog into the engine,
// brings the engine to the seq of the store and returns the Host whose Runtime commits into the store. It takes these
// steps in this order:
//
//  1. Refuse an empty Path, a nil Catalog, a nil Minter and a DeedKind that is not a kind, with an error that matches
//     ErrConfig; then refuse a ctx that is already done, with an error that matches ctx.Err(), before the engine is
//     built.
//  2. Build the engine from the catalog with o.Engine, or with Jacquard when o.Engine is nil. An engine func that
//     returns no engine and no error is refused with ErrConfig.
//  3. With o.Create, make the store file and open it owned (sqlite.Create), which refuses a path at which anything
//     exists with an error that matches ErrExist and takes the store's lock with no window in which another owner
//     could open it; step 4 is then skipped.
//  4. Without o.Create, open the store (sqlite.Open), which takes the store's lock (another owner answers ErrHeld),
//     never makes a file, and refuses a file that is not an owner store of user version 2 with an error that matches
//     ErrSchema. Open never migrates: a store of user version 1 is refused too.
//  5. Hydrate each All kind of the catalog, in catalog order, with Store.Hydrate given a catalog of that kind alone,
//     so that each kind is read whole from one read transaction of the store at the store's seq; then call
//     Store.Hydrate with the catalog without its All kinds, which brings the engine to the seq through Start when no
//     kind was hydrated. Every All kind is then Warm, and its reads and declared queries answer from the engine. An
//     All kind whose rows exceed its Budget is refused with an error that matches ErrBudget, and an All kind that
//     holds an entity alive in the store with no component value, which no hydrated row can name (decision 21), with
//     an error that matches ErrCold and names the entity; either kind stays Cold, with no change to the engine: Open
//     records the refusal in Host.Cold and goes on, and the host reads that kind from the store. Any other error of a
//     hydration fails Open, among them an error that matches ErrStale when the engine's Hydrate panicked and the
//     engine became Stale. The engine of an Engine func is hydrated as Jacquard is, so it serves the All kinds as the
//     seam states.
//  6. Build the Runtime over the catalog, the engine, the Minter, the store as its Committer and the DeedKind.
//
// ctx bounds Open up to the Runtime: steps 3 to 5 take it, so a ctx done while the store opens or before a kind
// hydrates fails Open with an error that matches ctx.Err(). The Host keeps no ctx. A refusal in step 1 or 2 makes no
// file. An error of a step closes what the earlier steps opened, the engine first, then the store, so no owner of the
// store is left open, and is returned wrapped with "ecr: open: "; it matches what its cause matches. A store file
// that step 3 made stays at o.Path when a later step fails. After a failed Open, a new Open builds a new engine and
// hydrates it again.
func Open(ctx context.Context, o Options) (*Host, error) {
	if o.Path == "" {
		return nil, fmt.Errorf("ecr: open: options have no Path: %w", ErrConfig)
	}
	if o.Catalog == nil {
		return nil, fmt.Errorf("ecr: open: options have no Catalog: %w", ErrConfig)
	}
	if o.Minter == nil {
		return nil, fmt.Errorf("ecr: open: options have no Minter: %w", ErrConfig)
	}
	if !o.DeedKind.IsKind() {
		return nil, fmt.Errorf("ecr: open: options DeedKind %v is not a kind: %w", o.DeedKind, ErrConfig)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("ecr: open: %w", err)
	}
	build := o.Engine
	if build == nil {
		build = jacquard.New
	}
	e, err := build(o.Catalog)
	if err != nil {
		return nil, fmt.Errorf("ecr: open: engine: %w", err)
	}
	if e == nil {
		return nil, fmt.Errorf("ecr: open: the Engine func returned no engine: %w", ErrConfig)
	}
	var s *Store
	if o.Create {
		s, err = sqlite.Create(ctx, o.Path)
	} else {
		s, err = sqlite.Open(ctx, o.Path)
	}
	if err != nil {
		return nil, fail(err, e, nil)
	}
	cold, err := hydrate(ctx, s, e, o.Catalog)
	if err != nil {
		return nil, fail(err, e, s)
	}
	r, err := rt.New(rt.Config{Catalog: o.Catalog, Engine: e, Minter: o.Minter, Committer: s, DeedKind: o.DeedKind})
	if err != nil {
		return nil, fail(err, e, s)
	}
	return &Host{Runtime: r, Store: s, Engine: e, Cold: cold}, nil
}

// hydrate is step 5 of Open: it hydrates each All kind of cat into e from one read transaction of s, then brings e to
// the seq of s; each Store.Hydrate checks ctx before it begins. It returns the refusal of each All kind that stays
// Cold, an error that matches ErrBudget or ErrCold, by kind, or nil when there is none; any other error, one that
// matches ctx.Err() among them, stops it and is returned.
func hydrate(ctx context.Context, s *Store, e Engine, cat *Catalog) (map[Kind]error, error) {
	var cold map[Kind]error
	for _, k := range cat.Kinds {
		if k.Residency != All {
			continue
		}
		one := *cat
		one.Kinds = []KindDef{k}
		_, err := s.Hydrate(ctx, e, &one)
		switch {
		case errors.Is(err, ErrBudget), errors.Is(err, ErrCold):
			if cold == nil {
				cold = map[Kind]error{}
			}
			cold[k.Kind] = err
		case err != nil:
			return nil, err
		}
	}
	if _, err := s.Hydrate(ctx, e, withoutAll(cat)); err != nil {
		return nil, err
	}
	return cold, nil
}

// fail closes the engine e, then the store s when it is not nil, and returns err wrapped with "ecr: open: ", joined
// with the errors of the closes.
func fail(err error, e Engine, s *Store) error {
	h := &Host{Store: s, Engine: e}
	return fmt.Errorf("ecr: open: %w", errors.Join(err, h.Close()))
}

// withoutAll returns a copy of cat that holds only the kinds of cat whose residency is not All, for the Store.Hydrate
// that brings the engine to the seq of the store.
func withoutAll(cat *Catalog) *Catalog {
	c := *cat
	c.Kinds = nil
	for _, k := range cat.Kinds {
		if k.Residency != All {
			c.Kinds = append(c.Kinds, k)
		}
	}
	return &c
}

// Close closes the engine, then the store, and returns errors.Join of their errors, nil when both close. The store is
// closed whatever the engine answers. A nil Engine or Store is skipped. Jacquard and the store answer a second Close
// with nil, so a second Close of a Host from Open with the default engine returns nil.
//
// While a buffer of the Runtime holds a record that no flush has taken, Close closes nothing and returns the error of
// Pending, wrapped with "ecr: close: ", which matches ErrPending and names each such system with its number of
// records. Flush the records with Flush(ctx), or Discard each such buffer, and Close then closes the engine and the
// store. A Flush refused by a done ctx before its commit keeps its records, so Close refuses until a later Flush
// commits them.
func (h *Host) Close() error {
	if h.Runtime != nil {
		if err := h.Pending(); err != nil {
			return fmt.Errorf("ecr: close: %w", err)
		}
	}
	var ee, se error
	if h.Engine != nil {
		ee = h.Engine.Close()
	}
	if h.Store != nil {
		se = h.Store.Close()
	}
	return errors.Join(ee, se)
}
