// Package ecr is the facade of Entity Component Runtime for a host: one import for the ids, the seam types, the
// Runtime, the owner store and the default engine.
//
// Every type of ecr is an alias of the type of the package that defines it: the ids of package eid
// (github.com/fiberfx/ecd-id/go), the seam package ecd, its View and Outcome among them, the Runtime of package rt
// and the Store of the module github.com/fiberfx/ecd-runtime/go/sqlite. A value of ecr is therefore a value of that
// package, with no conversion.
// The constants have the values of the constants they name, and each sentinel holds the error of its package, so
// errors.Is matches an error of either name; the sentinels of a store's lock, view and commit are those of package
// store. ErrAllKind is the facade's own sentinel, of Host.Load and Host.Evict. Each function calls the function of the
// same name, but ParseTraceparent, which is the facade's own: it parses a W3C traceparent header with ParseTraceID and
// ParseSpanID; and CreateStore and OpenStore, which call Create and Open of package sqlite.
//
// A host opens its owner store first, any store of package store: CreateStore makes a new SQLite store for a catalog
// and OpenStore opens an existing one, each opened and owned, and mem.New of package store/mem makes a store in memory
// for a catalog. Each store records the components of the catalog it was created with. Open takes that store in
// Options.Store and builds a Host: the engine, Jacquard unless Options names another, with every All kind of the
// catalog hydrated from the store and the engine at the store's seq, and the Runtime that commits into the store. Open
// first compares the catalog with the store's record and refuses one whose components differ with an error that
// matches ErrCatalog and names each. Open opens and makes no file. The Host owns the store once Open returns it: Close
// closes the engine and the store, and closes nothing while a buffer holds a record that no flush has taken
// (ErrPending). An Open that fails leaves the store open, the caller's to close. Open, CreateStore, OpenStore and
// OpenReader take a context that bounds the open; a host reads the store through Host.Store().View or Reader.View,
// whose callback receives a View of one read transaction at one seq.
//
// The package imports the standard library, package eid and the packages ecd, store, rt, engine/jacquard and sqlite
// of Entity Component Runtime, and not store/mem: a host that keeps its store in memory imports it. No package of
// Entity Component Runtime imports ecr. The reference engine of tests is in package ecrtest of this module, which ecr
// does not import.
//
// Deprecated: use code.jonnify.com/ecd-runtime/ecr. This path, github.com/fiberfx/ecd-runtime/go/ecr, takes no new versions.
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
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The ids of package eid.
type (
	// ID is eid.ID: an Ecd ID, 16 bytes, big-endian.
	ID = eid.ID

	// Code is eid.Code: a 15-bit system code or kind, three characters of the eid alphabet.
	Code = eid.Code
)

// The types of the seam package ecd.
type (
	// TraceID is ecd.TraceID: a W3C trace id, 16 bytes that are not all zero.
	TraceID = ecd.TraceID

	// SpanID is ecd.SpanID: a W3C span id, 8 bytes that are not all zero.
	SpanID = ecd.SpanID

	// Deed is ecd.Deed: one committed deed as an engine applies it, its ops with its trace id and span id.
	Deed = ecd.Deed

	// Op is ecd.Op: one op of a deed: its OpCode, its entity, and the CID and value of a Set or an Unset.
	Op = ecd.Op

	// OpCode is ecd.OpCode: the code of an op, OpSpawn, OpSet, OpUnset or OpDestroy.
	OpCode = ecd.OpCode

	// Kind is ecd.Kind: the (system, kind) pair of an eid.
	Kind = ecd.Kind

	// Range is ecd.Range: a half-open byte range of eids, from KindRange and Window.
	Range = ecd.Range

	// CID is ecd.CID: the id of a component of the catalog, from 1.
	CID = ecd.CID

	// QID is ecd.QID: the index of a declared query of the catalog, from 0.
	QID = ecd.QID

	// Catalog is ecd.Catalog: the components, kinds and declared queries that the generator emits and Open takes.
	Catalog = ecd.Catalog

	// KindDef is ecd.KindDef: one kind of a Catalog with its Residency and its Budget.
	KindDef = ecd.KindDef

	// ComponentDef is ecd.ComponentDef: one component of a Catalog: its CID, name, Form, Size and Pointers flag.
	ComponentDef = ecd.ComponentDef

	// Form is ecd.Form: the form of a component, Component, Tag, Edge or Body.
	Form = ecd.Form

	// QueryDef is ecd.QueryDef: one declared query of a Catalog, its kinds and its All, Any and None CIDs.
	QueryDef = ecd.QueryDef

	// Residency is ecd.Residency: how an engine holds a kind, Touched or All.
	Residency = ecd.Residency

	// State is ecd.State: the state of a kind in an engine, Cold, Warm or Stale.
	State = ecd.State

	// Minter is ecd.Minter: the minter of the eids of new entities and deeds, one for the host's lease.
	Minter = ecd.Minter

	// Answer is ecd.Answer: the result of a query, in slices the caller owns.
	Answer = ecd.Answer

	// Row is ecd.Row: one stored component value of an entity, as a hydration or a View's Rows reads it.
	Row = ecd.Row

	// RowSource is ecd.RowSource: the rows of a hydration or a read, one Row at each call of Next.
	RowSource = ecd.RowSource

	// Stats is ecd.Stats: the numbers of an engine, a KindStats for each kind.
	Stats = ecd.Stats

	// KindStats is ecd.KindStats: the numbers of one kind in an engine: its state, entities and bytes.
	KindStats = ecd.KindStats
)

// View is ecd.View: one read transaction of a store at one seq, as the callback of Store.View or Reader.View receives
// it. Its Rows, Scan, Log and Body answer the values at its Seq, whatever commits while the callback runs, and each
// returns its callback's error unchanged. A View is valid only until that callback returns; a read after that answers
// ErrView. Generated code in ecr mode reads whole entities and bodies through it.
type View = ecd.View

// Outcome is ecd.Outcome: the answer of the store for one deed of a flush, Committed, Conflict, Refused or Unknown.
type Outcome = ecd.Outcome

// Engine is ecd.Engine: the seam of an engine, its EngineReader with Name, Apply, Hydrate, Start, Evict and Close. Open
// builds and hydrates it, and the Runtime applies each committed flush to it; a host reads it through Host.Engine, an
// EngineReader, and makes Touched entities resident or drops them with Host.Load and Host.Evict.
type Engine = ecd.Engine

// EngineReader is ecd.EngineReader: the read side of an Engine (At, State, Get, Query, Stats), the calls that may run in
// parallel with one another and never with Apply, Hydrate, Start, Evict or Close.
type EngineReader = ecd.EngineReader

// The types of package rt.
type (
	// Runtime is rt.Runtime: the buffers of the registered systems, which Flush commits and applies to the engine.
	Runtime = rt.Runtime

	// Buffer is rt.Buffer: the command buffer of one system, its records since the last flush.
	Buffer = rt.Buffer

	// Ref is rt.Ref: the entity of a record, an eid or a placeholder of a Spawn of the same buffer.
	Ref = rt.Ref

	// Result is rt.Result: the answer of a flush that reached the store: its seq, deeds, outcomes and spawned eids.
	Result = rt.Result

	// Committer is rt.Committer: the owner store as the flush sees it, the Commit of one flush's deeds.
	Committer = rt.Committer

	// Config is rt.Config: what New needs: the catalog, the engine, the Minter, the Committer and the DeedKind.
	Config = rt.Config
)

// Held is rt.Held: one buffer that holds records that no flush has taken, as Pending lists it, with the name of its
// system and its number of records.
type Held = rt.Held

// Store is the owner store of package sqlite, which CreateStore and OpenStore return. It is a store.Store, so a host
// passes it as Options.Store.
type Store = sqlite.Store

// The constants of package ecd.
const (
	Touched = ecd.Touched // Residency: an entity is resident after a read or a write, evicted under a budget
	All     = ecd.All     // Residency: every entity of the kind is resident, hydrated whole by Open

	Cold  = ecd.Cold  // State: not loaded; a read answers ErrCold
	Warm  = ecd.Warm  // State: loaded; reads answer from the engine
	Stale = ecd.Stale // State: a panic or a failed check; every read answers ErrStale

	Component = ecd.Component // Form: a value of exactly Size bytes
	Tag       = ecd.Tag       // Form: a presence with no value
	Edge      = ecd.Edge      // Form: an edge, never resident in v1; routed to the store

	OpSpawn   = ecd.OpSpawn   // OpCode: the spawn of an entity
	OpSet     = ecd.OpSet     // OpCode: the set of a component
	OpUnset   = ecd.OpUnset   // OpCode: the unset of a component
	OpDestroy = ecd.OpDestroy // OpCode: the destroy of an entity
)

// The outcomes of package ecd.
const (
	Committed = ecd.Committed // the store committed the deed; only such a deed reaches the engine
	Conflict  = ecd.Conflict  // the store answers a conflict; the deed is not committed
	Refused   = ecd.Refused   // the store refuses the deed; it is not committed
	Unknown   = ecd.Unknown   // the store's answer is unknown, as when ctx ends the commit
)

// The sentinels of the packages ecd, rt and sqlite. Each holds the error of its package. The sentinels of package
// store are beside OpenReader.
var (
	ErrTraceID = ecd.ErrTraceID // a trace id that is not 32 lowercase hex characters, or is all zero
	ErrSpanID  = ecd.ErrSpanID  // a span id that is not 16 lowercase hex characters, or is all zero
	ErrGap     = ecd.ErrGap     // an apply or a hydration out of seq order, or a Load whose view is at another seq
	ErrStale   = ecd.ErrStale   // a read or an apply of a Stale engine
	ErrCold    = ecd.ErrCold    // a read of a Cold kind
	ErrMiss    = ecd.ErrMiss    // a read of a Touched entity that is not resident; Load reads it through
	ErrAbsent  = ecd.ErrAbsent  // a read of a component that a resident entity does not hold
	ErrKind    = ecd.ErrKind    // an eid of a kind that the catalog does not declare
	ErrOp      = ecd.ErrOp      // an op or a row that the catalog refuses
	ErrBudget  = ecd.ErrBudget  // an All kind whose rows exceed its Budget at hydration
	ErrQuery   = ecd.ErrQuery   // a query that is not declared, or names a Touched kind
	ErrOwner   = ecd.ErrOwner   // a call from a goroutine other than the owner, in a build with the tag ecrdebug
	ErrValue   = ecd.ErrValue   // a component value that the codec refuses
	ErrView    = ecd.ErrView    // a read of a View after the callback that received it returned

	ErrConfig  = rt.ErrConfig  // also every refusal of Options by Open
	ErrRef     = rt.ErrRef     // a flush refused for a record's Ref
	ErrPending = rt.ErrPending // Close while a buffer holds a record, each of which Pending lists

	ErrSchema = sqlite.ErrSchema // OpenStore of a file not an owner store of user version 3; OpenReader reads 2 too
)

// ErrCatalog is store.ErrCatalog: Open answers an error that matches it when the components of Options.Catalog differ
// from the record of the catalog that the store was created with, an added component included. The error is a
// *CatalogError, which names each difference.
var ErrCatalog = store.ErrCatalog

// ErrAllKind is the facade's own sentinel: Host.Load and Host.Evict answer an error that matches it, and change
// nothing, when an id they are given is of an All kind, which Open holds whole.
var ErrAllKind = errors.New("ecr: an All kind is held whole")

// CatalogError is store.CatalogError, the error of Open when the components of Options.Catalog differ from the store's
// record: Diffs holds every difference, as ecd.Diff answers them, in CID order, and Error names each component, as in
// `component 3 "score" resized 8 to 16`. It matches ErrCatalog. A change of the kinds, their residency or budgets, or
// the queries is no difference.
type CatalogError = store.CatalogError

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

// CreateStore is sqlite.Create: it makes a new owner store at path for the catalog cat, which it records, and returns
// it opened and owned, with no window in which another owner could open it, for Options.Store. An Open over the store
// then takes a catalog whose components are those of cat (see Open, step 2). It refuses a nil catalog, and a catalog
// whose record the store cannot hold, before it makes any file; a path at which anything exists, or at whose -wal or
// -shm file anything is, with an error that matches ErrExist; and a store that another owner holds with one that
// matches ErrHeld. ctx bounds the create. The caller closes the store until an Open returns a Host over it.
func CreateStore(ctx context.Context, path string, cat *Catalog) (*Store, error) {
	return sqlite.Create(ctx, path, cat)
}

// OpenStore is sqlite.Open: it opens the existing owner store at path, owned, for Options.Store. It takes the store's
// lock, so a store that another owner holds answers an error that matches ErrHeld, and never makes the store file: a
// missing path is an error. A file that is not an owner store of user version 3 is refused with an error that matches
// ErrSchema; OpenStore never migrates, so a store of user version 2 or 1 is refused too: a store of user version 2 is
// moved forward by UpgradeStore, and OpenReader still reads it. ctx bounds the open. The caller closes the store until
// an Open returns a Host over it.
func OpenStore(ctx context.Context, path string) (*Store, error) { return sqlite.Open(ctx, path) }

// Upgraded is sqlite.Upgraded: what UpgradeStore did. From is the user version it found, 3 (opened as it was) or 2
// (rebuilt); Seq is the last seq rebuilt and Backup the path the file of version 2 now has, 0 and "" when nothing was
// rebuilt.
type Upgraded = sqlite.Upgraded

// UpgradeStore is sqlite.Upgrade: a host calls it in place of OpenStore when the store at path may be of user version
// 2, as go/v0.10.x wrote it. It opens the store owned, for Options.Store, and moves a store of user version 2 to user
// version 3 first, under one hold of the store's lock from the read of the old file to the return of the owned store,
// so a second owner, in this process or another, answers ErrHeld at every step. The lock keeps out owners, not readers:
// no OpenReader of the path may run during UpgradeStore, and a -wal or -shm file that one makes at the path's names
// during the move is refused. A store of user version 3 opens as it is. A store of user version 2 is rebuilt with the
// catalog cat, as Rebuild does from one view's Log of OpenReader, the deeds of its -wal file included, keeping each
// deed's eid, seq, ord, trace and span ids and commit time and skipping the values of the components in drops; the old
// file and its -wal and -shm files are kept whole at "<path>.v2.bak", "<path>.v2.bak-wal" and "<path>.v2.bak-shm",
// which OpenReader reads together, and the new store takes the path. The store id changes once, at that move: a store
// of version 2 keeps none, so the new store draws a new store id and lineage. It refuses, renaming nothing, any one of
// the backup's three files already there (ErrExist, naming each) and a file that is not a store of either version, a
// SQLite file or not (ErrSchema). A rename's error reverses the renames done; a move that a crash stopped after the old
// file's rename is finished by the next UpgradeStore, and any other mix of files is refused with an error that names
// them. ctx bounds the rebuild and the open. The caller closes the store until an Open returns a Host over it.
func UpgradeStore(ctx context.Context, path string, cat *Catalog, drops []CID) (*Store, Upgraded, error) {
	return sqlite.Upgrade(ctx, path, cat, drops)
}

// DeedSource is store.DeedSource: a deed log read from the seq after on, in seq then ord order, with each deed's
// commit time in Unix milliseconds (0 when unknown), as the Log of a view reads it. Rebuild replays one.
type DeedSource = store.DeedSource

// Identity is store.Identity: a store's id and its lineage, 16 bytes each.
type Identity = store.Identity

// Rebuild is sqlite.Rebuild: it builds a new SQLite store at path, with the catalog cat, from the deeds of src in seq
// order, keeping each deed's eid, seq, ord, trace and span ids and known commit time, and skipping the values of the
// components in drops. It keeps from's store id and draws a new lineage, recorded in the store's history with from's
// lineage as its parent; a zero from, as a store of user version 2 has, draws a new store id. It takes the lock of
// path first (ErrHeld), refuses a path at which anything exists (ErrExist), and leaves no store at path unless it
// finished. A hole in the seqs of src answers an error that matches ErrSeq and says `seq N is missing`, and a deed
// that the new store answers other than Committed one that matches ErrReplay and names the seq, the deed and the
// outcome; either stops the rebuild, which then leaves no store at path. A store of user version 2 moves forward in
// place, under its lock, with UpgradeStore.
func Rebuild(ctx context.Context, path string, cat *Catalog, src DeedSource, from Identity,
	drops []CID) (uint64, error) {
	return sqlite.Rebuild(ctx, path, cat, src, from, drops)
}

// Options is what Open needs. Store, Catalog and Minter are required, and DeedKind must be a kind.
//
// Store replaces the Path and Create of go/v0.10 (RUL-0434 item 1), with no form kept beside it (RUL-0425, RUL-0427):
// Open opens and makes no store. Store takes a store that the host has already opened and owns (RUL-0435 item 4), from
// CreateStore, OpenStore, mem.New or the open of any other store, so a host can read the store before it chooses the
// catalog; each store keeps its open and its create as separate calls.
type Options struct {
	// Store is the owner store: required, opened and owned by the caller. Open hydrates the engine from it, and the
	// Runtime commits into it. The Host that Open returns owns it, and Host.Close closes it; an Open that fails leaves
	// it open, the caller's to close.
	Store    store.Store
	Catalog  *Catalog                       // the catalog of the engine and of the Runtime
	Minter   Minter                         // the host's one Minter for its lease
	DeedKind Code                           // the kind of the host system's deeds
	Engine   func(*Catalog) (Engine, error) // builds the engine from Catalog; nil builds Jacquard
}

// Host is an open Runtime with its owner store and its engine. The methods of the Runtime, Register, Flush and Pending,
// are methods of the Host. A Host is used on the owner goroutine only. Its store, its engine and the refusals of the
// kinds that Open left Cold are read through Store, Engine and Cold, and no field of them is exported (rung 29, audit
// item B3), so a host cannot replace the store or the engine under the Runtime that commits into the one and applies
// to the other.
type Host struct {
	*Runtime
	store  store.Store
	engine Engine
	cold   map[Kind]error
	kinds  map[Kind]Residency // the residency of each kind of the catalog, for Load and Evict
}

// Store returns the read view of the host's owner store, the store of Options.Store: a host reads the store through
// its View, which calls f once with a View of one read transaction at one seq. It is a store.Viewer, with no Commit and
// no Close: the Runtime commits into the store, and Close closes it.
func (h *Host) Store() store.Viewer { return h.store }

// Engine returns the read side of the host's engine, which holds every All kind of the catalog that Open did not leave
// Cold, whole, and the resident entities of its Touched kinds. It is an EngineReader, with no Apply, Hydrate, Start or
// Evict: the Runtime applies each flush to the engine, Open hydrates its All kinds, and the host makes Touched entities
// resident with Load and drops them with Evict, so it cannot hydrate an All kind with the rows of some of its entities
// (go/v0.11.0, audit items B3 and B4).
func (h *Host) Engine() EngineReader { return h.engine }

// Load reads the entities ids of Touched kinds through into the engine, as a host does after a Get that answered
// ErrMiss. It groups ids by kind with KindOf and checks every kind first: an id of an All kind answers an error that
// matches ErrAllKind, and one of a kind the catalog does not declare an error that matches ErrKind, and nothing
// changes. Then, in one View of the store at the engine's seq, it reads the rows of each kind's entities with the
// View's Rows and hydrates them with the engine's Hydrate, kind by kind in the order of each kind's first id. An id
// that the store does not hold, or holds destroyed, changes nothing and stays a miss. A view whose seq is not the
// engine's answers ErrGap, which cannot happen while the Runtime is the only writer. Hydrate is all or nothing per
// kind, so an error in a later kind leaves the earlier kinds' entities resident, which has no store meaning. ctx bounds
// the view. Every error is wrapped with "ecr: load: ". Load of no id changes nothing and answers nil.
func (h *Host) Load(ctx context.Context, ids ...ID) error {
	kinds, byKind, err := h.group("load", ids)
	if err != nil || len(kinds) == 0 {
		return err
	}
	at := h.engine.At()
	err = h.store.View(ctx, func(v *View) error {
		if v.Seq() != at {
			return fmt.Errorf("the store is at seq %d and the engine at seq %d: %w", v.Seq(), at, ErrGap)
		}
		for _, k := range kinds {
			err := v.Rows(k, byKind[k], func(src RowSource) error { return h.engine.Hydrate(k, at, src) })
			if err != nil {
				return fmt.Errorf("kind %v: %w", k, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ecr: load: %w", err)
	}
	return nil
}

// Evict drops the resident entities ids of Touched kinds from the engine, which has no store meaning: a later Get of
// one answers ErrMiss until Load reads it again. It groups ids by kind as Load does and refuses, before any change, an
// id of an All kind with an error that matches ErrAllKind and one of an undeclared kind with an error that matches
// ErrKind; then it calls the engine's Evict for each kind. An id that is not resident changes nothing. Every error is
// wrapped with "ecr: evict: ".
func (h *Host) Evict(ids ...ID) error {
	kinds, byKind, err := h.group("evict", ids)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		if err := h.engine.Evict(k, byKind[k]); err != nil {
			return fmt.Errorf("ecr: evict: kind %v: %w", k, err)
		}
	}
	return nil
}

// group groups ids by kind, in the order of each kind's first id, once every kind is a Touched kind of the catalog: an
// id of an All kind answers an error that matches ErrAllKind, and an id of a kind that the catalog does not declare
// one that matches ErrKind, each wrapped with "ecr: " and op.
func (h *Host) group(op string, ids []ID) ([]Kind, map[Kind][]ID, error) {
	var kinds []Kind
	byKind := map[Kind][]ID{}
	for _, id := range ids {
		k := KindOf(id)
		if _, ok := byKind[k]; !ok {
			r, ok := h.kinds[k]
			if !ok {
				return nil, nil, fmt.Errorf("ecr: %s: %v is of kind %v, which the catalog does not declare: %w", op, id,
					k, ErrKind)
			}
			if r == All {
				return nil, nil, fmt.Errorf("ecr: %s: %v is of the All kind %v, which Open holds whole: %w", op, id, k,
					ErrAllKind)
			}
			kinds = append(kinds, k)
		}
		byKind[k] = append(byKind[k], id)
	}
	return kinds, byKind, nil
}

// Cold returns each All kind that Open left Cold, with the refusal of its hydration: an error that matches ErrBudget
// when its rows exceed its Budget. The engine answers ErrCold for such a kind, and the host reads it through
// Store().View. An entity alive with no component value leaves no kind Cold: it hydrates as a presence row (S4). Cold
// is nil when every All kind is Warm. It returns the map that Open left, not a copy: the caller must not change it.
func (h *Host) Cold() map[Kind]error { return h.cold }

// Open builds the engine, hydrates every All kind of the catalog into it from the owner store o.Store, brings the
// engine to the seq of the store and returns the Host whose Runtime commits into the store, once the catalog's
// components are those of the store's record. Open opens, makes and migrates no store: the caller opened o.Store,
// with CreateStore, OpenStore or the open of another store, and the store's open made its refusals, ErrExist, ErrHeld
// and ErrSchema among them. It takes these steps in this order:
//
//  1. Refuse a nil Store, a nil Catalog, a nil Minter and a DeedKind that is not a kind, with an error that matches
//     ErrConfig; then refuse a ctx that is already done, with an error that matches ctx.Err(), before the engine is
//     built.
//  2. Compare o.Catalog with the store's record, with store.Compare(o.Store, o.Catalog), whatever the store: a catalog
//     whose components differ from those the store was created with, one added, dropped, resized, renamed, of another
//     form or another pointers flag, is refused with a *CatalogError, which matches ErrCatalog and names each changed
//     component, and no engine is built. A change of the kinds alone, their residency or their budgets, or of the
//     queries, is admitted.
//  3. Build the engine from the catalog with o.Engine, or with Jacquard when o.Engine is nil. An engine func that
//     returns no engine and no error is refused with ErrConfig.
//  4. Hydrate each All kind of the catalog, in catalog order, with o.Store.Hydrate given a catalog of that kind alone,
//     so that each kind is read whole from one read transaction of the store at the store's seq; then call
//     o.Store.Hydrate with the catalog without its All kinds, which brings the engine to the seq through Start when no
//     kind was hydrated. Every All kind is then Warm, and its reads and declared queries answer from the engine. An
//     All kind whose rows exceed its Budget is refused with an error that matches ErrBudget and stays Cold, with no
//     change to the engine: Open records the refusal in Host.Cold and goes on, and the host reads that kind from the
//     store. An entity alive in the store with no component value hydrates as a presence row, CID 0 and no value
//     (decision 21 amended, S4), so its kind is Warm and a Get of the entity answers ErrAbsent. Any other error of a
//     hydration fails Open, among them an error that matches ErrStale when the engine's Hydrate panicked and the
//     engine became Stale. The engine of an Engine func is hydrated as Jacquard is, so it serves the All kinds as the
//     seam states.
//  5. Build the Runtime over the catalog, the engine, the Minter, o.Store as its Committer and the DeedKind.
//
// ctx bounds Open up to the Runtime: step 4 takes it, so a ctx done before a kind hydrates fails Open with an error
// that matches ctx.Err(). The Host keeps no ctx. The Host owns o.Store only once Open returns it. An error of a step
// closes the engine that step 3 built, leaves o.Store open, the caller's to close or to pass to a new Open, and is
// returned wrapped with "ecr: open: "; it matches what its cause matches. After a failed Open, a new Open builds a new
// engine and hydrates it again.
func Open(ctx context.Context, o Options) (*Host, error) {
	if o.Store == nil {
		return nil, fmt.Errorf("ecr: open: options have no Store: %w", ErrConfig)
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
	if diff := store.Compare(o.Store, o.Catalog); diff != nil {
		return nil, fmt.Errorf("ecr: open: %w", diff)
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
	cold, err := hydrate(ctx, o.Store, e, o.Catalog)
	if err != nil {
		return nil, fail(err, e)
	}
	cfg := rt.Config{Catalog: o.Catalog, Engine: e, Minter: o.Minter, Committer: o.Store, DeedKind: o.DeedKind}
	r, err := rt.New(cfg)
	if err != nil {
		return nil, fail(err, e)
	}
	kinds := make(map[Kind]Residency, len(o.Catalog.Kinds))
	for _, k := range o.Catalog.Kinds {
		kinds[k.Kind] = k.Residency
	}
	return &Host{Runtime: r, store: o.Store, engine: e, cold: cold, kinds: kinds}, nil
}

// hydrate is step 4 of Open: it hydrates each All kind of cat into e from one read transaction of s, then brings e to
// the seq of s; each Store.Hydrate checks ctx before it begins. It returns the refusal of each All kind that stays
// Cold, an error that matches ErrBudget or ErrCold, by kind, or nil when there is none; any other error, one that
// matches ctx.Err() among them, stops it and is returned.
func hydrate(ctx context.Context, s store.Store, e Engine, cat *Catalog) (map[Kind]error, error) {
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

// fail closes the engine e that Open built, through the Close of a Host that holds e alone, and returns err wrapped
// with "ecr: open: ", joined with the error of the close. It leaves the store open: the caller owns it until Open
// returns a Host.
func fail(err error, e Engine) error {
	h := &Host{engine: e}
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
// closed whatever the engine answers: the Host owns the store of Options.Store from the moment Open returns it. A nil
// engine or store is skipped. Jacquard and the stores of the packages sqlite and store/mem answer a second Close with
// nil, so a second Close of a Host from Open with the default engine and one of those stores returns nil.
//
// While a buffer of the Runtime holds a record that no flush has taken, Close closes nothing and returns an error that
// matches ErrPending and names, in flush order, each buffer that Pending lists, with its system and its number of
// records: `ecr: close: system "a" records 2, system "b" records 1: rt: records pending`. Flush the records with
// Flush(ctx), or Discard each such buffer, and Close then closes the engine and the store. A Flush refused by a done
// ctx before its commit keeps its records, so Close refuses until a later Flush commits them.
func (h *Host) Close() error {
	if h.Runtime != nil && len(h.Pending()) > 0 {
		return pendingError(h.Pending())
	}
	var ee, se error
	if h.engine != nil {
		ee = h.engine.Close()
	}
	if h.store != nil {
		se = h.store.Close()
	}
	return errors.Join(ee, se)
}

// pendingError is the error of Close while the buffers of held hold records: it names each buffer's system with its
// number of records, in the order of held, and matches ErrPending.
func pendingError(held []Held) error {
	var list []byte
	for i, p := range held {
		if i > 0 {
			list = append(list, ", "...)
		}
		list = fmt.Appendf(list, "system %q records %d", p.System, p.Records)
	}
	return fmt.Errorf("ecr: close: %s: %w", list, ErrPending)
}
