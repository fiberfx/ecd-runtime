# Entity Component Runtime

Entity Component Runtime (ECR) is an entity store and runtime for one owner process. Your code never changes state
directly: each system records its writes in a buffer, and a flush turns the buffers into deeds, commits them to an
SQLite file and then applies the committed ones to an in-memory engine, Jacquard, which answers reads. Each entity has
an eid (its id, which names its system and kind). After a restart `Open` loads every entity of the All kinds (the kinds
the engine holds whole) from the store and brings the engine to the store's seq (the number of the last committed
transaction); an entity of a Touched kind is loaded when the host reads it from the store (see "Reading after a restart"
below). It is for a Go service, the host, that owns its entities in one process; the contract it implements is the KAN
home's `specs/ecd_runtime/ecd_runtime.specs.md`.

Earlier records and journals call it Ecd Runtime, and before that Ecd Loom; the name changed on 26 Nov 2026.

## Install

```sh
go get github.com/fiberfx/ecd-runtime/go/ecr@v0.10.0
```

Go 1.27.4 or later. A host imports one package, `github.com/fiberfx/ecd-runtime/go/ecr`, and requires one module:

    require github.com/fiberfx/ecd-runtime/go/ecr v0.10.0

The facade brings in the main module, the SQLite store and the id package at the versions it was released with.

## Quick start

This program defines a catalog with one kind and one component, opens a new store, writes one entity through a
system's buffer, flushes, and reads the value back from the engine.

A few words it uses: a Minter mints eids for one lease (the system and writer number that one process mints for);
the 0 in `Register(0, "signup")` is the system's stage (stages flush in ascending order, and the systems of one stage
in registration order); a kind's `Budget` is the bytes its entities may hold in the engine.

```go
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// The names of the examples: system app, its kind usr (a user) and component handle, 8 bytes. Deeds are of kind ded.
var (
	appSys  = ecr.MustCode("app")
	user    = ecr.Kind{System: appSys, Kind: ecr.MustCode("usr")}
	appDeed = ecr.MustCode("ded")
)

const handle ecr.CID = 1

// appCatalog declares kind usr, whose entities the engine keeps resident once written, and component handle.
func appCatalog() *ecr.Catalog {
	return &ecr.Catalog{
		Components: []ecr.ComponentDef{{CID: handle, Name: "handle", Form: ecr.Component, Size: 8}},
		Kinds:      []ecr.KindDef{{Kind: user, Residency: ecr.Touched, Budget: 1 << 20}},
	}
}

// appMinter stands in for the host's Minter: it mints the eids of system app, writer 1, at one fixed time. A real
// host holds one *eid.Minter of its lease, from github.com/fiberfx/ecd-id/go, and passes it in.
type appMinter struct{ count uint32 }

func (m *appMinter) Mint(kind ecr.Code) (ecr.ID, error) {
	m.count++
	return ecr.FromParts(appSys, kind, 1795271400000, 1, m.count)
}

func main() {
	dir, err := os.MkdirTemp("", "ecr-quickstart") // a real host keeps its store at a fixed path
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)

	h, err := ecr.Open(ecr.Options{
		Path:     filepath.Join(dir, "app.db"),
		Create:   true, // make the file; a later start leaves Create false
		Catalog:  appCatalog(),
		Minter:   &appMinter{},
		DeedKind: appDeed,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer h.Close()

	// A system records its writes in its own buffer.
	signup, err := h.Register(0, "signup")
	if err != nil {
		log.Fatal(err)
	}
	u := signup.Spawn(user) // a placeholder for the new entity
	signup.Set(u, handle, []byte("ada-lace"))

	// Flush commits the buffers to the store, then applies what committed to the engine.
	res, err := h.Flush()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("seq", res.Seq, "committed", res.Outcomes[0] == ecr.Committed)

	// The flush answers the eid that it minted for the spawn of u. Read its value back from the engine.
	id, err := res.Spawned(u)
	if err != nil {
		log.Fatal(err)
	}
	v, err := h.Engine.Get(id, handle, nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s %s\n", ecr.KindOf(id).Kind, v)
}
```

It prints:

    seq 1 committed true
    usr ada-lace

What a real host does differently:

- **The Minter.** `appMinter` mints eids at one fixed time and is not safe across restarts. A real host holds one
  `*eid.Minter` for its lease, from `github.com/fiberfx/ecd-id/go` (`eid.NewMinter(lease, eid.SystemClock{},
  eid.ProcessPid{})`), and passes it in as `Options.Minter`. ecr does not build a Minter and reads no environment.
- **The path.** The store lives at a fixed path. `Create: true` makes the file and refuses a path at which anything
  exists, so pass it only on the first start (see "Upgrading a store" below for a start function that decides).
- **The goroutine.** A `Host` is used on the owner goroutine only. Call `Flush` at your sync points, with no system
  running.

Every Go block before `## Reference` is code from [`go/ecr/example_test.go`](go/ecr/example_test.go), so `go test ./...`
in `go/ecr` (row FC-01) runs it and checks its output. The quick start is `Example` with `main` renamed; the blocks
below, up to Reference, are the bodies of the Examples they name, one tab less, or a function of that file.

## Common tasks

### Upgrading a store from v0.5.x

A store written by `go/sqlite` v0.4.0 to v0.5.1 has user version 1, and `Open` refuses it with `ErrSchema`. Call
`Migrate` before `Open`. It leaves a current store unchanged and returns nil, so a host may call it on every start.
`Migrate` never creates a file, and no `Store` may be open on the path while it runs.

> **Warning: `Migrate` is one-way.** A migrated store cannot be opened by `go/sqlite` v0.5.x again, and there is no
> rollback. Copy the file first if you may need to go back.

```go
// start opens the store at path. The first run makes the file; every later run first calls Migrate, which brings a
// store written by go/sqlite v0.5.x or earlier to the current schema and leaves a current store as it is.
func start(path string, m ecr.Minter) (*ecr.Host, error) {
	_, err := os.Stat(path)
	create := errors.Is(err, fs.ErrNotExist)
	if !create {
		if err := ecr.Migrate(path); err != nil {
			return nil, err // matches ecr.ErrSchema when the file is not an owner store
		}
	}
	return ecr.Open(ecr.Options{Path: path, Create: create, Catalog: appCatalog(), Minter: m, DeedKind: appDeed})
}
```

`ExampleMigrate` runs `start` twice with one Minter: the first run makes the store and commits a deed, the second
calls `Migrate`, which leaves the current store (user version 2) as it is, and opens it with the engine at seq 1.
The example does not run the upgrade from user version 1 itself.

### Reading after a restart

`Open` of an existing store loads every All kind whole, each kind from one read transaction of the store, and brings
the engine to the store's seq. So after a restart a read or a declared query of an All kind answers from the engine,
as the store holds it. Touched kinds start empty, so the first read of their entity answers `ErrMiss`: read the entity
from the store with `h.Store.Rows(kind, ids, f)`. It calls `f` once with the store's seq and a source of the stored
rows of those eids, and `f` passes both to `h.Engine.Hydrate(kind, seq, src)`, after which `Get` answers from the
engine. `Hydrate` answers `ErrGap` when the store has committed a transaction that the engine has not applied.

Do not read an All kind through in the same way. `Hydrate` of an All kind replaces every entity of that kind with the
rows it is given, and the kind becomes Warm: after a `Hydrate` of the rows of some entities that `Rows` read, every
other entity of the kind answers `ErrAbsent`, as if it did not exist, a false 404. `Open` hydrates every All kind whole,
so after `Open` a host does not call `Hydrate` for an All kind; it reads a kind that `Open` left Cold from the store.

Three cases leave an All kind out of the engine:

- **Over budget.** An All kind whose stored rows exceed its `Budget` stays Cold: `Open` returns the host, and
  `h.Cold[kind]` holds the refusal, which matches `ErrBudget`. The engine answers `ErrCold` for that kind, so read it
  from the store with `Rows` or `Scan`. A `Budget` of 0 is no limit.
- **An entity with no component value.** An entity of an All kind that is alive with no component value (spawned with
  no `Set`, or with its last component unset) cannot be loaded, because a stored row names a component. Its kind stays
  Cold, as over budget: `h.Cold[kind]` holds the refusal, which matches `ErrCold` and names the entity, and the other
  kinds load. A later write to that entity commits, and the engine stays at the store's seq. Give such entities a
  component, such as a tag, and the next `Open` loads the kind.
- **A failed hydration.** If the engine panics while it loads a kind, it becomes Stale and `Open` fails with an error
  that matches `ErrStale`, after closing the engine and the store. Call `Open` again: it builds a new engine.

The rules are in Reference, under "Starting a host".

### Attaching trace and span ids

`Buffer.Span(trace, span)` sets the W3C ids that the buffer's next deed carries, and the store keeps them with the
deed. The zero values mean no trace and no span. The flush that empties the buffer resets them, but a buffer that
records nothing keeps them until its next deed, so a host that traces only some units of work calls `Span` with the
zero values for the others. `ecr.ParseTraceparent(header)` returns both ids from a W3C `traceparent` header,
`00-<trace id>-<span id>-<flags>`, and refuses a version `00` header with another field count, version `ff` or an id
that `ParseTraceID` or `ParseSpanID` refuses; a higher version reads its first four fields and accepts anything after
a dash that follows the flags, as W3C Trace Context's versioning asks. From `Example_span`:

```go
dir, err := os.MkdirTemp("", "ecr-span")
if err != nil {
	log.Fatal(err)
}
defer os.RemoveAll(dir)
h, err := ecr.Open(ecr.Options{Path: filepath.Join(dir, "app.db"), Create: true, Catalog: appCatalog(),
	Minter: &appMinter{}, DeedKind: appDeed})
if err != nil {
	log.Fatal(err)
}
defer h.Close()
signup, err := h.Register(0, "signup")
if err != nil {
	log.Fatal(err)
}

// The W3C ids of the request that caused the write, as in its traceparent header.
trace, err := ecr.ParseTraceID("4bf92f3577b34da6a3ce929d0e0e4736")
if err != nil {
	log.Fatal(err)
}
span, err := ecr.ParseSpanID("00f067aa0ba902b7")
if err != nil {
	log.Fatal(err)
}
signup.Span(trace, span) // the next deed of this buffer carries these ids
signup.Set(signup.Spawn(user), handle, []byte("ada-lace"))
if _, err := h.Flush(); err != nil {
	log.Fatal(err)
}

// The flush reset the ids, so this deed carries none.
signup.Set(signup.Spawn(user), handle, []byte("bob-byte"))
if _, err := h.Flush(); err != nil {
	log.Fatal(err)
}

// The store keeps each deed's ids with it; the zero values mean none.
err = h.Store.Log(0, func(seq uint64, d ecr.Deed) error {
	fmt.Println(seq, d.TraceID, d.SpanID)
	return nil
})
if err != nil {
	log.Fatal(err)
}
```

It prints:

    1 4bf92f3577b34da6a3ce929d0e0e4736 00f067aa0ba902b7
    2 00000000000000000000000000000000 0000000000000000

### Testing a host

Package `ecrtest` gives a host's tests the reference engine, the model: pass `ecrtest.NewModel` as `Options.Engine`. A
host never runs the model in production; `Open` builds Jacquard when `Options.Engine` is nil, and hydrates the All kinds
into the model as into Jacquard. In a test use `t.TempDir()` for the directory. From `Example_model`, which prints
`model at seq 1`:

```go
dir, err := os.MkdirTemp("", "ecr-model") // in a test, t.TempDir()
if err != nil {
	log.Fatal(err)
}
defer os.RemoveAll(dir)
h, err := ecr.Open(ecr.Options{Path: filepath.Join(dir, "app.db"), Create: true, Catalog: appCatalog(),
	Minter: &appMinter{}, DeedKind: appDeed, Engine: ecrtest.NewModel})
if err != nil {
	log.Fatal(err)
}
defer h.Close()
signup, err := h.Register(0, "signup")
if err != nil {
	log.Fatal(err)
}
signup.Set(signup.Spawn(user), handle, []byte("ada-lace"))
if _, err := h.Flush(); err != nil {
	log.Fatal(err)
}
fmt.Println(h.Engine.Name(), "at seq", h.Engine.At())
```

### Checking errors

Every sentinel of ecr holds the error of the package that defines it, so `errors.Is` matches either name.

| Error or outcome | When |
|---|---|
| `ErrConfig` | `Open` with no `Path`, `Catalog` or `Minter`, a `DeedKind` that is not a kind, or an `Engine` func that returns no engine; `Register` with an empty or repeated name. Nothing is made. |
| `ErrExist` | `Open` with `Create` at a path where anything exists, or where no file is but a `-wal` or `-shm` file, which `Create` never removes. |
| `ErrHeld` | `Open` of a store that another owner holds, through an `Open` in this process or another; the error names the store, and nothing is opened. The kernel drops the lock on `Close`, on exit and on a kill, so a standby retries `Open`. A lock file that cannot be opened for writing is another error, which names it and its cause. |
| `ErrSchema` | `Open` of a file that is not an owner store of the current schema (a v0.5.x store needs `Migrate`). |
| `ErrRef` | `Flush` of a record that names no entity of its buffer, or of a `SetRef` whose target is not an entity of its buffer (the zero `Ref`, a placeholder of another buffer or an earlier flush, an entity that the buffer destroys) or whose component is not eid-typed; the error names the record and the component. Every collected buffer's records are dropped. Also `Result.Spawned` of a `Ref` that is not the placeholder of a spawn that the flush committed. |
| `ErrKind` | `Flush` of an op on an entity whose kind the catalog does not declare, or a spawn eid of another kind than the spawn's. Nothing is committed, and every collected buffer's records are dropped. |
| `ErrOp` | `Flush` of an op the catalog does not allow: an unknown op code, an undeclared CID, a value of the wrong length (a component's value is exactly its `Size`, a tag's is empty), or ops out of order (an op before the spawn, after the destroy, or a spawn and destroy of one eid in one flush). Nothing is committed, and every collected buffer's records are dropped. The engine's `Hydrate` answers it for such a stored row. |
| `ErrMiss` | `Engine.Get` of an entity of a Touched kind that is not resident, as after a restart. Read it from the store (see "Reading after a restart"). |
| `ErrCold` | `Engine.Get` of an entity, or a query, of an All kind that is not hydrated: one that `Open` left Cold because its rows exceed its `Budget` or it holds an entity alive with no component value. Read the store. Also `h.Cold[kind]` after `Open` for the second case, naming the entity. |
| `ErrBudget` | `h.Cold[kind]` after `Open`: the stored rows of that All kind exceed its `Budget`, so it stays Cold. `Open` itself returns no error for it. |
| `ErrStale` | `Open` when the engine panicked while it loaded an All kind; the engine and the store are closed, and a new `Open` builds a new engine. Also every read, and the error of `Flush`, once the engine failed in `Apply`. |
| `ErrNested` | A read of the store, or of a `Reader` (`Hydrate`, `Rows`, `Scan`, `Log`, `LogTime`, `Body`), from the callback of its `Rows`, `Scan`, `Log` or `LogTime`, or from another goroutine while such a read runs: the reader is one connection, which the running read holds, so the call answers at once where it would wait forever. A `Commit` from a callback succeeds. |
| `ErrSeq` | `Store.CommitAt` at a seq other than the store's seq plus one; nothing is committed. |
| `ErrPending` | `Host.Close` while a buffer holds a record that no `Flush` has taken. The error names each such system with its number of records, and nothing is closed: `Flush`, or `Buffer.Discard` each such buffer, then `Close` again. |
| `ErrOwner` | In a build with the tag `ecrdebug` (`go test -tags ecrdebug`, `go build -tags ecrdebug`), `Flush` or `Register` from a goroutine other than the owner, the goroutine of the first `Flush`; the refused `Flush` leaves every buffer as it was. Without the tag no check runs. |
| `Refused`, `Conflict` | Not errors: `Flush` returns nil and `Result.Outcomes` names each deed's outcome. `Refused`: the store's state does not allow the deed. `Conflict`: the deed's eid is already committed (a retry). Only `Committed` deeds reach the engine. |
| An error of the store's transaction | `Flush` returns an error that wraps `rt: commit:` and the zero `Result`; every collected buffer's records are dropped and nothing reaches the engine. The outcome `Unknown` is answered only by a `Committer` that reports per deed; on the SQLite store a failed transaction is this error instead. |

From `Example_errors`:

```go
dir, err := os.MkdirTemp("", "ecr-errors")
if err != nil {
	log.Fatal(err)
}
defer os.RemoveAll(dir)
path := filepath.Join(dir, "app.db")
o := ecr.Options{Path: path, Create: true, Catalog: appCatalog(), Minter: &appMinter{}, DeedKind: appDeed}

// Options that miss a required field are refused before any file is made.
bad := o
bad.Minter = nil
_, err = ecr.Open(bad)
fmt.Println("no Minter:", errors.Is(err, ecr.ErrConfig))

h, err := ecr.Open(o)
if err != nil {
	log.Fatal(err)
}
defer h.Close()

// Create refuses a path at which anything exists.
_, err = ecr.Open(o)
fmt.Println("exists:", errors.Is(err, ecr.ErrExist))

// Open refuses a file that is not an owner store of the current schema.
empty := filepath.Join(dir, "empty.db")
if err := os.WriteFile(empty, nil, 0o600); err != nil {
	log.Fatal(err)
}
_, err = ecr.Open(ecr.Options{Path: empty, Catalog: appCatalog(), Minter: &appMinter{}, DeedKind: appDeed})
fmt.Println("not a store:", errors.Is(err, ecr.ErrSchema))

// A deed that the store does not allow is not an error: its Outcome says so, and nothing is committed.
rename, err := h.Register(0, "rename")
if err != nil {
	log.Fatal(err)
}
nobody, err := ecr.FromParts(appSys, user.Kind, 1795271400000, 2, 1) // an eid of no entity
if err != nil {
	log.Fatal(err)
}
rename.Set(ecr.Of(nobody), handle, []byte("nobody.."))
res, err := h.Flush()
fmt.Println("refused:", err == nil && res.Outcomes[0] == ecr.Refused, "seq", res.Seq)

// A record that names no entity refuses the whole flush.
rename.Set(ecr.Of(ecr.ID{}), handle, []byte("nobody.."))
_, err = h.Flush()
fmt.Println("no entity:", errors.Is(err, ecr.ErrRef))
```

It prints:

    no Minter: true
    exists: true
    not a store: true
    refused: true seq 0
    no entity: true

### Generating typed handles and queries

A host that does not want to write codes, sizes and byte offsets by hand declares its system in a catalog file and
generates a Go package from it: the kinds, a value type with a codec for each component, a handle for each component
and tag, and the `Catalog()` that `Open` takes. In a Go file of the host, write the `go:generate` line and run
`go generate`:

```go
//go:generate go run github.com/fiberfx/ecd-runtime/go/cmd/gen -import ecr -in X.catalog.json -out X_gen.go
```

`-import ecr` writes the package against package ecr alone, as a host imports it. The repository's own example is
`go/ecr/internal/llm`. A catalog may mark a component `"query": true` and may declare queries over kinds and
components. The generator refuses a query that an engine would refuse or that would not compile, with its path and
reason, and writes the same bytes on every run:

```json
{"cid": 2, "name": "turn", "form": "component", "query": true, "doc": "one turn of a conversation", "fields": [
  {"name": "seq", "type": "u32"}, {"name": "tokens", "type": "u16"}
]},
```

```json
"queries": [
  {"name": "billed", "kinds": ["cnv", "arc"], "all": ["turn", "usage"], "none": ["pinned"], "doc": "turns with their usage, not pinned"}
]
```

The marked handle gets `Turn.Iter(e)`, and each declared query a variable (`Billed`) with `Iter(e)` and a row type
(`BilledRow`) whose fields are copies of the components of `all` that hold a value. `Iter` runs the query before it
returns, so an error of the engine, `ErrCold` and `ErrQuery` among them, comes before any step. It returns an
`iter.Seq2` of each entity and its value or row, in the order of the engine's answer:

```go
seq, err := llm.Billed.Iter(h.Engine)
if err != nil {
	log.Fatal(err)
}
for id, v := range seq {
	fmt.Println(id, v.Turn.Seq, v.Usage.Cost)
}
```

A loop body must not write to the host: if the engine moves while the loop runs, or a read fails, the next step panics
with an `*IterError` that names the query and the seq at which the engine answered. Run the query again after a flush.

Through `ecr.Open`, every All kind is hydrated, so `Iter` over an All kind answers from the host's engine. It answers
`ErrCold` only for a kind that `Open` left Cold (`h.Cold`). `Iter` also runs on an engine that a test hydrates, such as
`ecrtest.NewModel` (see "Testing a host").

A host loops over the entities of a kind from the owner store with `Scan` of a marked handle. It reads the store and
no engine, so it works while the kind is Cold. It calls `f` with each entity of the kind that holds the component and a
copy of its value, in eid order, from one read transaction; `after` resumes a scan after an eid of the kind, and the
zero `ecr.ID{}` starts at the first. A stored value that does not decode (`ErrValue`), an error of the store and an
error of `f` stop the scan and are returned. `f` runs inside the store's read transaction, so it must not call the
store for a read (a nested read answers `ErrNested` at once; a commit lands, and the scan still yields the values at its seq):

```go
err := llm.Turn.Scan(h.Store, llm.KindCnv, ecr.ID{}, func(id ecr.ID, v llm.TurnValue) error {
	fmt.Println(id, v.Seq)
	return nil
})
if err != nil {
	log.Fatal(err)
}
```

`h.Store` is an `ecr.Scanner`, the interface that package ecd declares and that a test can implement. These blocks are
excerpts: `example_test.go` does not run them; `TestScanHost` of `go/ecr/internal/llm` runs a scan on a host.

`ScanAt` takes the same arguments and also returns the seq at which the scan read. Each value that `f` receives is the
value at that seq, so a host that builds an index from a scan knows the seq that the index holds, and a commit from `f`
does not change it. `Scan` keeps its callback, so a host's callers of `Scan` compile as they did:

```go
at, err := llm.Turn.ScanAt(h.Store, llm.KindCnv, ecr.ID{}, func(id ecr.ID, v llm.TurnValue) error {
	index[id] = v.Seq
	return nil
})
```

A kind may list its components in the catalog file, each required unless it carries `"optional": true`:

```json
{"code": "cnv", "residency": "all", "budget": 0, "components": [{"name": "turn"}, {"name": "usage"}, {"name": "parent", "optional": true}]}
```

The generator then writes `CnvEntity`, with a field per listed component and a `HasParent` field per optional one;
`SpawnCnv(b, v)`, which records the spawn and a set of each required component and of each optional one whose `Has`
field is true; and `GetCnv(e, id)`, which reads the whole entity: false and nil when a required component is absent, an
absent optional one as its zero value with its `Has` field false, and an error that matches `ErrKind` for an eid of
another kind. `Get<K>` reads the engine, which serves an All kind such as `cnv` after `Open`; for a kind that `Open`
left Cold it answers `ErrCold`, as `Iter` does, and `Scan` reads that kind from the store. A kind with no required
component answers false and nil when it holds none of them.

The generator also writes `ReadCnv(s, ids)` and `ReadCnvOne(s, id)`, which read whole entities from the store, not the
engine, through an `ecr.StoreReader`: a value with the store's `Rows`, `Scan` and `Body`, as `h.Store` has. They serve
a kind that the engine holds Cold, a Touched kind after a restart, and a reader of the store. `ReadCnv` answers, from
one read transaction, the store's seq and a map of each entity that is alive and whole, each optional component as its
`Has` field; an entity that is not alive, or that lacks a required component, is absent from the map. An eid of another
kind answers `ErrKind` before any read, and a stored value that does not decode answers `ErrValue`, naming the entity and
the component. `ReadCnvOne` answers the seq, the entity and true, or false. The reads of a detached catalog take the
system: `ReadMsg(s, sys, ids)`. A body is no member of a kind; its handle's `Get(s, id)` reads it from any `BodyReader`,
`h.Store` among them. `TestStoreRead` and `TestScanAtHost` of `go/ecr/internal/llm` run these reads on a host:

```go
at, cnvs, err := llm.ReadCnv(h.Store, ids)
if err != nil {
	log.Fatal(err)
}
for id, v := range cnvs {
	fmt.Println(id, v.Turn.Seq, v.HasParent, "at seq", at)
}
```

With `-registry DIR`, which holds `systems.tsv` and
`kinds.tsv` of the ecd-id registry, the generator refuses a catalog whose system is not a live system of the registry or
whose kinds are not live entity kinds of that system, and a detached catalog, with exit 1 and nothing written. The
module `github.com/fiberfx/ecd-id/go` ships no registry file, so `DIR` is the `registry/` folder of a checkout of
`github.com/fiberfx/ecd-id`.

### Body components

A component value has a fixed size of at most 4096 bytes. A text or a JSON document of any length is a body: a value of
any length up to its cap, which the owner store holds whole and no engine holds. Declare it with the form `"body"` and,
optionally, a cap in bytes from 1 to 1,048,576; a body that names no cap takes 1 MiB:

```json
{"cid": 2, "name": "lesson_text", "form": "body", "doc": "the text of a lesson"},
{"cid": 3, "name": "figures", "form": "body", "cap": 131072, "doc": "the figures of a lesson, as JSON"}
```

The generator writes the cap (`CapFigures`) and a handle whose `Set` takes a `[]byte` and whose `SetString` takes a
`string`, of any length up to the cap. A longer value is refused with an error that matches `ErrValue` and names the
body, the length and the cap, and nothing is recorded. `Get` reads the value from the store, which `h.Store` is
(`ecr.BodyReader`); `Has` reads the engine:

```go
b, err := h.Register(0, "lessons")
if err != nil {
	log.Fatal(err)
}
r := b.Spawn(lesson.KindEch)
if err := lesson.LessonText.SetString(b, r, text); err != nil {
	log.Fatal(err)
}
res, err := h.Flush()
if err != nil {
	log.Fatal(err)
}
id, _ := res.Spawned(r)
v, ok, err := lesson.LessonText.Get(h.Store, id) // the whole value, from the store
```

`h.Store.Body(id, c, dst)` reads the stored value of any component by entity and CID at the store's seq, as `Get` does.

- A deed that sets bodies and components commits whole, as any deed does. The Runtime refuses a flush whose buffer holds
  a body over its cap, set with `Buffer.Set` past the handle, with an error that matches `ErrOp`, and nothing commits.
- An engine keeps a body's presence as it keeps a tag's, never its value: `Has` answers from the engine, `Engine.Get`
  of a body appends no byte, and a body adds nothing to `KindStats.Bytes`. `Open` hydrates no body value.
- An entity of an All kind that holds only bodies loads, and its kind stays Warm. An entity that holds nothing at all,
  no component and no body, still leaves its kind Cold.
- A body is no query term and no member of a kind's `components`; the generator refuses either, and a `"query": true`
  on a body, with its path and reason.
- Each `Set` carries the whole value, so a rewrite adds the whole value to the store's deed log again. A range read, an
  append and compression are not offered.

The repository's example is `go/ecr/internal/lesson`, whose kind `ech` mixes entities with a title and entities with
bodies only. Rows BD-01 to BD-06, in `rows/groups/96-bd46.sh`, measure bodies.

## Modules and versions

| Module | Directory | What it is | Require it when |
|---|---|---|---|
| `github.com/fiberfx/ecd-runtime/go/ecr` | `go/ecr/` | The facade: ids, seam types, Runtime, store and engine behind one import, plus `ecrtest`. | You write a host. This is the one module you need. |
| `github.com/fiberfx/ecd-runtime/go` | `go/` | The seam package `ecd`, the runtime `rt` and the engine Jacquard. No SQLite driver. | You build a Runtime over your own `Committer`, or an engine, without the store. |
| `github.com/fiberfx/ecd-runtime/go/sqlite` | `go/sqlite/` | The owner store in one SQLite file (pure-Go driver `modernc.org/sqlite`). | You wire `rt` and the store yourself. |

The current release is v0.10.0 of all three (tags `go/v0.10.0`, `go/sqlite/v0.10.0`, `go/ecr/v0.10.0`). If you do not use
`ecr`, upgrade `go` and `go/sqlite` together: `go/sqlite` v0.10.0 requires `go` v0.10.0.

## Reference

The sections below are the detailed rules of each package, as before this README was reorganised.

Entity Component Runtime is the entity store and runtime of an owner process. Callers change state only through deeds,
which are committed through the `Committer` interface of package `rt`, and engines answer reads from memory. The owner
store is the nested module `go/sqlite`, an SQLite file that a host passes in through `rt.Config.Committer`. Jacquard is
the archetype engine.

The contract is the KAN home's `specs/ecd_runtime/ecd_runtime.specs.md`. This repository holds the implementation.

### Layout

| Path | Content |
|---|---|
| `go/` | The Go module `github.com/fiberfx/ecd-runtime/go`. |
| `go/engine/jacquard/` | Jacquard, the archetype engine. Its files that port Ark files name their source file in their header. |
| `go/rt/` | The package `rt`: a command buffer per system and the flush that commits and applies their deeds. |
| `go/sqlite/` | The nested Go module `github.com/fiberfx/ecd-runtime/go/sqlite`: the owner store in one SQLite file, an implementation of `rt.Committer` that also hydrates an engine. |
| `go/ecr/` | The nested Go module `github.com/fiberfx/ecd-runtime/go/ecr`: the facade package `ecr`, one import and one requirement for a host. |
| `go/enginecmp/gj/` | Benchmarks of Jacquard against Ark in module `go/enginecmp`; `rows/gj.bench.rows.sh` runs them. |
| `go/NOTICE.txt` | Every part taken from another project: the project, its source, commit, licence and copyright line, what is taken and the files that hold it, with the licence text that the project's licence requires, and the projects whose design Entity Component Runtime follows. |
| `rows/loom.rows.sh` | The rows script. |

`git diff --no-index` between a ported file in `go/engine/jacquard/` and its source file in a checkout of Ark at commit 723f2ac records the adaptation.

### Runtime

The package `rt`, import path `github.com/fiberfx/ecd-runtime/go/rt`, is the write side of the owner process. A system
records its writes in a buffer and does not touch an engine. The host registers the systems and calls `Flush`, which
turns the buffers into deeds, commits them in the owner store and applies the committed ones to the engine. The package
imports the standard library, `github.com/fiberfx/ecd-id/go` and `github.com/fiberfx/ecd-runtime/go/ecd` only.

#### What the package gives

- `New(Config)` returns the `Runtime`. `Config` holds `Catalog`, `Engine`, `Minter`, `Committer` and `DeedKind`, and
  every field is required. `New` refuses a nil `Catalog`, `Engine`, `Minter` or `Committer`, and a `DeedKind` for which
  `IsKind()` is false, with an error that matches `ErrConfig`. It reads no environment variable and builds no `Minter`:
  the host passes the one `Minter` of its lease.
- `Runtime.Register(stage, name)` returns the `Buffer` of a new system. It refuses an empty name and a name registered
  before, with an error that matches `ErrConfig`. A stage is any `int`; stages flush in ascending order.
- `Buffer.Spawn`, `Buffer.Set`, `Buffer.Unset` and `Buffer.Destroy` record a write, and `Buffer.Len` is the number of
  records. `Set` records a copy of its value. No record method returns an error, mints an eid or touches an engine.
- `Buffer.SetRef(e, c, target)` records a set of the eid-typed component `c` of `e` to the eid of `target`: an entity
  that exists, by `Of`, or the placeholder of a spawn of the same buffer since its last flush, whose eid the flush writes
  once it has minted it. So a course and the lessons that name it commit in one deed, all or nothing. A component is
  eid-typed when the catalog declares it a component or an edge of `Size` 16 with no pointers; the catalog keeps no field
  types, so 16 plain bytes pass as well. A target that is the zero `Ref`, a placeholder of another buffer or of an
  earlier flush, or an entity that a `Destroy` of the same buffer names, and a component that is not eid-typed, refuse
  the flush with `ErrRef`, naming the record and the component.
- `Buffer.Discard` drops the buffer's records as a flush that empties it does, and commits nothing: its placeholders
  are refused afterwards, and its trace id and span id reset. `Runtime.Pending` answers nil while no buffer holds a
  record, and otherwise an error that matches `ErrPending` and names each such system with its number of records.
- `Buffer.Span(t, s)` sets the trace id and span id that the buffer's next deed carries, and the flush that empties the
  buffer resets them; a buffer that records nothing keeps them until its next deed, so a host that traces only some
  units of work calls `Span` with the zero values for the others.
- `Ref` names the entity of a record. `Of(id)` is the `Ref` of an entity that exists, by its eid. `Spawn` returns a
  placeholder `Ref`, valid in the buffer that issued it until the next flush of that buffer.
- `Runtime.Flush` runs the flush and returns a `Result`: `Seq`, the seq of the committed transaction, or 0 when no deed
  was committed; `Deeds`, the eid of each deed in ord order; `Outcomes`, the `Outcome` of each deed in ord order; and
  `Committed`, the deeds answered `Committed` with their ord, ids and ops, which is what the SQLite store's `Log`
  returns for `Seq`, so a host needs no `Log` after a flush; it holds no other deed, and is nil when `Seq` is 0.
  `Result.Spawned(ref)` answers the eid that the flush minted for the spawn whose placeholder is `ref`, when its deed
  was answered `Committed`, and an error that matches `ErrRef` for every other `Ref`.
- `Committer` is the owner store as the flush sees it. `Commit(deeds, out)` commits the deeds of one flush in one store
  transaction, writes one `Outcome` per deed into `out` and returns the seq of the transaction. The outcomes are
  `Committed`, `Conflict`, `Refused` and `Unknown`; only a deed answered `Committed` reaches the engine.
- `ErrConfig` is matched by every error of `New` and `Register`. `ErrRef` is matched by a flush refused because a
  record names no entity of its buffer, and by `Result.Spawned` of a `Ref` that it does not answer.
- The owner check: in a build with the tag `ecrdebug`, the goroutine of the first `Flush` owns the `Runtime`, and a
  `Flush` or a `Register` from any other goroutine answers an error that matches `ecd.ErrOwner`, with every buffer as
  it was. Before the first `Flush` any goroutine registers. A host enables it with `-tags ecrdebug` on `go test` or `go
  build`; without the tag no check runs and it costs nothing. The record methods of a `Buffer` are not checked. The check
  tells goroutines apart, not overlapping calls: a `Runtime` handed on to another goroutine after its first `Flush`
  answers `ErrOwner` there, and so does a `Flush` in a subtest (`t.Run`) after its test flushed.

#### The order of a flush

`Flush` runs on the owner goroutine with no system running, and takes these steps in this order.

1. Collect the buffers that hold a record, in flush order: stage ascending, then registration order within a stage.
   With none, `Flush` returns an empty `Result` and a nil error, and mints, commits and applies nothing.
2. Resolve, before any mint or change: every record names an entity by a non-zero eid, or by a placeholder of its own
   buffer issued since that buffer's last flush. Any other `Ref` refuses the flush with `ErrRef`. So does a `SetRef`
   whose target is not such an entity, or names one that a `Destroy` of its buffer names, or whose component is not
   eid-typed.
3. Mint from the `Minter`, in flush order: for each buffer the eid of its deed, of `Config.DeedKind`, then one eid per
   spawn in record order. A spawn eid of another kind than the spawn's refuses the flush with `ecd.ErrKind`.
4. Build one `ecd.Deed` per buffer: its ord is the buffer's index among the collected buffers, and its ops follow
   record order. A spawn is one `OpSpawn`, and the `Set` records that name its placeholder follow as `OpSet` ops. The
   value of a `SetRef`'s `OpSet` is the eid of its target: the eid minted in step 3 for a placeholder, so no deed holds
   a placeholder.
5. Check the deeds against the catalog. A refusal matches `ecd.ErrKind` or `ecd.ErrOp`, and nothing is committed.
6. Commit the deeds in one call of `Committer.Commit`. An error of `Commit` is returned, and nothing is applied.
7. Apply the deeds answered `Committed`, with their ord unchanged, in one `Apply` of the engine at the seq of the
   transaction. With none committed there is no `Apply`.

Every buffer collected in step 1 is emptied before `Flush` returns, on every path, and the placeholders issued before
the flush are refused afterwards. A refusal in step 2, 3, 5 or 6 drops the records of every collected buffer; its error
names each stage that held a record with the number of records dropped, and matches what its cause matches. An error of
`Apply` is returned as the engine gives it, beside the `Result`, since its deeds are committed. A deed answered
`Conflict`, `Refused` or `Unknown` returns no error; `Result.Outcomes` names it by its ord.

A buffer with a record is one deed. A spawn and every record that names its placeholder are therefore in one deed and
share one outcome, and no deed names an entity spawned by another deed of the same flush. The order of a flush depends
only on the stages, the registration order and the record order.

#### Example

```go
// tick registers one system, records three writes and flushes them. cfg is built by the host. The component pos is
// declared in the catalog with Size 2, so every value that Set records for it holds exactly 2 bytes.
func tick(cfg rt.Config, mover ecd.Kind, pos ecd.CID, known eid.ID) (rt.Result, error) {
	r, err := rt.New(cfg)
	if err != nil {
		return rt.Result{}, err // matches rt.ErrConfig
	}
	buf, err := r.Register(0, "move")
	if err != nil {
		return rt.Result{}, err // matches rt.ErrConfig
	}
	e := buf.Spawn(mover)                    // a placeholder, valid in buf until the next flush
	buf.Set(e, pos, []byte{1, 2})            // in the same deed as its spawn
	buf.Set(rt.Of(known), pos, []byte{3, 4}) // an entity that exists, by its eid
	return r.Flush()                         // Result.Outcomes names each deed's Outcome, for example rt.Committed
}
```

#### Limits

- The store is the interface `Committer`. Package `rt` holds no owner store: the module `go/sqlite` implements
  `Committer`, and the tests of package `rt` use a fake.
- A record names an entity by its eid or by a placeholder of its own buffer. No hot handle for an entity exists.
- A `SetRef` names a placeholder of its own buffer only: a reference across buffers or flushes is refused, and the
  flush does not check that an existing eid it names is alive. A retried flush mints anew, so its references resolve to
  the new eids.
- The package runs no scheduler, no parallel stage and no observer. The host calls `Flush` at its sync points.
- After the flush, `Result.Spawned(ref)` returns the eid minted for the spawn whose placeholder is `ref` when its deed
  was answered `Committed`, and refuses any other `Ref` with `ErrRef`.
- The package does not rebuild a stale engine: `Flush` returns the engine's error.
- A deed answered `Conflict`, `Refused` or `Unknown` returns no error, and its records are not listed by stage;
  `Result.Outcomes` names the deed by its ord.

### SQLite store

The module `github.com/fiberfx/ecd-runtime/go/sqlite`, in `go/sqlite/`, package `sqlite`, is an owner store in one
SQLite file. A host passes it to the Runtime as `rt.Config.Committer`, and after a restart it brings a fresh engine to
the seq of the committed history. The module has its own tags, `go/sqlite/vX.Y.Z`; `go/sqlite/v0.4.0` is the first. It
requires `github.com/fiberfx/ecd-runtime/go` v0.10.0, `github.com/fiberfx/ecd-id/go` v0.11.0 and the pure-Go driver
`modernc.org/sqlite` v1.37.0. Inside this repository a `replace` directive points the requirement on the main module at
the parent directory. The main module `go/` does not require the driver.

#### What the store gives

- `Create(path)` makes the store file. It refuses a path at which anything exists, and a path with no file but a
  `-wal` or `-shm` file, with an error that matches `ErrExist` and names the file, and changes nothing. It then takes
  the store's lock (below), looks again under it, sets the page size to 4096 bytes and auto-vacuum to incremental
  before the first table, then the journal to WAL, then creates the schema, sets `user_version` to 2 and drops the
  lock. After a failure it removes the files it made; the lock file stays.
- `Open(path)` returns the `Store`. It never creates the store file: a missing path is an error that makes no file. It
  takes the store's lock: an exclusive `flock` on `<path>.lock`, beside the store's real path, which it makes, for an
  existing store, when it is absent. While another owner holds it, through `Open` or `Create` in this process or another, `Open` answers an
  error that names the store and matches `ErrHeld`, before it opens a connection; a lock file that cannot be opened
  for writing answers an error that names it and its cause. It refuses a file whose `user_version` is not 2 or whose
  journal mode is not WAL, with an error that matches `ErrSchema`. It opens one writer connection and one reader
  connection, and each holds a connection before `Open` returns. The lock is held until `Close`, and the kernel drops
  it when the process exits or is killed, so a standby's next `Open` succeeds with no file removed by hand.
- `OpenReader(path)` returns a `Reader`: the store opened to read only, beside the owner that holds it, for a standby
  server or an agent that diagnoses an entity. It takes no lock. Its one connection is opened in mode `ro` with
  `busy_timeout` of 2000 ms and `query_only` on, so the database refuses any write through it, and it never creates,
  repairs or migrates a file: a missing path is an error that makes no file, and a file that is not an owner store of
  user version 2 matches `ErrSchema` and is left as it is. Its methods are `Rows`, `Scan`, `Log`, `LogTime` and
  `Body`, the `Store`'s with the `Store`'s signatures, each from one read transaction, so that every row or deed it
  yields is that of one seq while the owner commits, and `Close`; it has no `Commit` and no `Hydrate`. `*Reader` is an
  `ecd.Scanner` and an `ecd.BodyReader`. A `Reader` is used by one goroutine at a time; a goroutine that reads
  concurrently opens its own.
- The writer opens an immediate transaction, with `busy_timeout` of 2000 ms, foreign keys on and `synchronous` FULL.
  The reader has `busy_timeout` of 2000 ms and `query_only` on.
- `Migrate(path)` brings the store at `path` to the user version that `Open` accepts, in one transaction of its own
  writer. A store of user version 1 gains the `trace_id` and `span_id` columns of `deed`, with the length checks of the
  schema and NULL in every committed row, which `Log` returns as the zero values; a store of user version 2 is left
  unchanged. `Migrate` never creates a file, so a missing path is an error. A file whose journal mode is not WAL, whose
  `user_version` is neither 1 nor 2, or that is of user version 1 without the `deed` table is refused with an error
  that matches `ErrSchema`, and nothing changes. No `Store` may be open on `path` while it runs.
- `Store.Commit(deeds, out)` is the `rt.Committer`. It commits the deeds of one flush in one SQLite transaction and
  writes one `rt.Outcome` per deed into `out`.
- `Store.CommitAt(seq, deeds, out)` commits as `Commit` does, only at the seq `seq` the caller expects: a store whose
  seq plus one is another refuses with an error that matches `ErrSeq` and names both seqs, commits nothing and answers
  every deed `Unknown`. A replay of `Log` into a new store, one `CommitAt` per seq, keeps every eid and seq, and a
  missing seq stops it instead of shifting every later deed. A replayed deed's commit time is not restored.
- `Store.Hydrate(e, cat)` loads every kind of residency `All` of the catalog into a fresh engine and returns the seq.
  When the catalog has no All kind and the seq is above 0, it calls the engine's `Start` with the seq.
- `Store.Rows(k, ids, f)` calls `f` once, inside one read transaction, with the seq of the store and a `RowSource` of
  the stored values of the entities `ids` of kind `k`, in eid order and then CID order. The ids may be in any order and
  may repeat; an eid of another kind is an error before `f` is called. An entity that is not alive, or alive with no
  component value, yields no row. The source is valid only until `f` returns, and an error of `f` is returned
  unchanged.
- `Store.Scan(k, c, after, f)` calls `f` once, inside one read transaction, with the seq of the store and the stored
  values of component `c` of the entities of kind `k` above `after`, in eid order; `*Store` is an `ecd.Scanner`.
- `Store.Log(after, f)` calls `f` with each committed deed of a seq above `after`, in seq order and then ord order,
  from one read transaction. An error of `f` stops the walk and is returned unchanged. A body that does not decode
  matches `ErrSchema`. `Store.LogTime(after, f)` is `Log` with each deed's commit time as well, the Unix milliseconds
  that `Commit` stored, which the deeds of one transaction share; `Log` is unchanged.
- The reader of a `Store` is one connection, which `Rows`, `Scan`, `Log` and `LogTime` hold while their callback runs.
  A call of `Hydrate`, `Rows`, `Scan`, `Log`, `LogTime` or `Body` from that callback answers, at once, an error that
  names the call and matches `ErrNested`, and the outer read returns it as the callback's error; a `Commit` from the
  callback runs on the writer and succeeds. The same holds for a `Reader`.
- `Store.Close` closes both connections, then drops the lock, and a second `Close` returns nil.
- `ErrExist` is matched by a `Create` that finds a file, a `-wal` or a `-shm` file at its path. `ErrHeld` is matched by
  an `Open` or a `Create` of a store that another owner holds. `ErrSchema` is matched by an `Open` or an `OpenReader`
  of a file that is not an owner store of user version 2, by a `Migrate` of a file that is not an owner store of user
  version 1 or 2 and by a `Log` that reads a malformed body, trace id or span id. `ErrNested` and `ErrSeq` are matched
  as above.

A `Store` is used on the owner goroutine only. The tables are `entity` (one row per entity, with the seq of its last
change and the seq of its destroy), `state` (one row per component value of an entity, whatever its kind), `deed` and
`deed_body` (the log). The seq of the store is the highest `seq` of `deed`, so only a transaction that commits a deed
advances it. The store is at user version 2, whose `deed` also holds each deed's trace id and span id, NULL for the
zero values; `Open` refuses a store of user version 1, written by `go/sqlite/v0.4.0` to `go/sqlite/v0.5.1`, and never
migrates; `Migrate` brings it to user version 2 in one transaction.

#### Starting a host

```go
// start opens the store at path, creating the file when it is absent and migrating a store of an earlier release,
// brings the fresh engine of cfg to the seq of the store and returns the Runtime that commits into it. cfg holds the
// Catalog, a fresh Engine, the Minter and the DeedKind of the host.
func start(path string, cfg rt.Config) (*rt.Runtime, *sqlite.Store, error) {
	if err := sqlite.Create(path); err != nil && !errors.Is(err, sqlite.ErrExist) {
		return nil, nil, err
	}
	if err := sqlite.Migrate(path); err != nil { // brings a store of an earlier release, user version 1, to 2
		return nil, nil, err
	}
	s, err := sqlite.Open(path) // matches sqlite.ErrSchema when the file is not an owner store
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.Hydrate(cfg.Engine, cfg.Catalog); err != nil { // every All kind, read at one seq
		s.Close()
		return nil, nil, err
	}
	cfg.Committer = s
	r, err := rt.New(cfg) // matches rt.ErrConfig
	if err != nil {
		s.Close()
		return nil, nil, err
	}
	return r, s, nil
}
```

`Migrate` leaves a store of user version 2 unchanged and returns nil, so the host may call it at every start. After
`Hydrate` the engine is at the seq of the store, and the next flush commits at that seq plus one.

Jacquard serves All kinds (rule E9 of the contract), so `start` passes `Hydrate` the whole catalog, which loads every
All kind from one read transaction and stops at the first refusal. `ecr.Open` instead calls `Hydrate` once per All
kind, with a catalog of that kind alone, so each kind is read from a read transaction of its own and a kind over its
`Budget` (`ErrBudget`), or holding an entity alive with no component value (`ErrCold`), stays Cold while the others
load; it then calls `Hydrate` with the catalog without its All kinds, which brings an engine that loaded no kind to
the seq through `Start`. A miss on a Touched entity is served with `Rows`: `f`
passes its seq and source to the engine's `Hydrate`, which answers `ErrGap` when the store has committed a transaction
that the engine has not applied.

#### The order of a commit

`Commit` runs on the owner goroutine and takes these steps in this order.

1. A `len(out)` that differs from `len(deeds)` is an error, and no transaction is begun. With no deed, `Commit` returns
   0 and a nil error, again with no transaction.
2. The writer begins an immediate transaction and reads the seq of the store. The seq of the transaction is that seq
   plus one.
3. Each deed is handled in slice order, inside a savepoint. The deed row takes the eid, the seq of the transaction, the
   ord and the commit time in Unix milliseconds. An eid that is already in the log answers `Conflict`. Then the body is
   written, and each op follows in list order:
   - `OpSpawn` inserts the entity. An eid that exists, alive or destroyed, answers `Refused`.
   - `OpSet` needs a live entity, else it answers `Refused`; it then writes the value of the component.
   - `OpUnset` needs a live entity, else it answers `Refused`; it then deletes the value of the component.
   - `OpDestroy` needs a live entity, else it answers `Refused`; it then marks the entity gone and deletes every value
     of the entity. The entity row stays as a tombstone, so a destroyed eid is never spawned again.
   - Any other op code answers `Refused`.
4. A deed whose ops all applied answers `Committed` and its savepoint is released. A deed answered `Conflict` or
   `Refused` is rolled back to its savepoint, so nothing of it stays.
5. With no committed deed the transaction is rolled back, and `Commit` returns 0 and a nil error.
6. Otherwise the transaction commits, and `Commit` returns its seq.

`CommitAt` adds one check to step 2: when the seq of the transaction is not the seq the caller expects, it rolls back
before any deed is written, writes `Unknown` into every outcome and returns 0 and an error that matches `ErrSeq`.

An SQL error in step 2 to 6 rolls the transaction back, writes `Unknown` into every outcome and returns 0 and the error
wrapped with the text `sqlite: commit: `. A value of length 0 is stored as NULL. `Commit` keeps no deed and no value
after it returns.

The outcomes are those of package `rt`. `Committed` is a deed written to the log. `Conflict` is a deed whose eid is
already committed, which is a retry. `Refused` is a deed that the state of the store does not allow. `Unknown` is a
deed whose transaction failed. Only a deed answered `Committed` reaches the engine.

#### Limits of the store

- The store holds no outbox, no intents, no `_feed` or `_store` tables, no lineage and no replication, and it projects
  nothing to a lake. `wal_autocheckpoint` keeps the default of SQLite.
- The state of a kind of residency `Touched` is written, and `Hydrate` loads none of it: it skips every Touched kind,
  and when the catalog has no All kind and the seq is above 0 it calls the engine's `Start`, which loads no kind.
  `Rows` reads that state back for the entities a host names, and `Scan` for every entity of a kind that holds a
  component; the store keeps no residency.
- An entity with no component value is alive in the store, and `Hydrate` cannot load it, since a `Row` of the hydration
  cannot name it. `Hydrate` refuses its All kind, before the engine changes, with an error that matches `ErrCold` and
  names the entity, and the kind stays Cold. A body's row names the entity with no value, so an entity that holds only
  bodies loads.
- `Hydrate` reads on a connection of its own, which it opens with the reader's settings and closes before it returns,
  through the C interface of SQLite that `modernc.org/sqlite` compiles to Go, so that a stored row allocates nothing
  and the engine's copy is the only allocation of a value (gate G6, row AD-06).
- One `state` table holds opaque values for every kind. The store has no typed tables, routes no query and keeps no
  index per declared query.
- `Conflict` is answered only for a deed whose eid is committed. With one writer there is no revision conflict, and an
  entity row carries no revision. The seq of the first commit of a retried deed is not returned.
- The lock is a `flock` of one machine: it does not hold across machines, and two hard links of one file, or a
  filesystem that emulates `flock`, are not measured. `Migrate` takes no lock, so no `Store` may be open while it runs.
  On Windows the lock is `LockFileEx` on the first byte of the lock file, which builds and is not measured.
- A `Reader` is one connection. On a store that no owner holds it makes the `-wal` and `-shm` files that a WAL reader
  needs when they are absent, and leaves them after `Close`; in a folder it cannot write, with no `-shm` file,
  `OpenReader` fails, so a read-only mount is not served.
- A value is stored in the row of its component whatever its size; a large value is not split into a separate table.
- The deed kind is provisional: the tests of the module use kind `ded` of system `tst`, a code registered nowhere.
- On macOS the writer also sets `fullfsync` and `checkpoint_fullfsync`. The rows run on Linux and do not measure them.

Rows SQ-01 to SQ-14, in `rows/groups/78-sq40.sh`, SQ-20 to SQ-22, in `rows/groups/79-sq50.sh`, SQ-30 with the
plants SQ-22q and SQ-22r, in `rows/groups/80-fx51.sh`, SP-03 to SP-06 with the plants SP-05p to SP-05s of `Migrate`,
in `rows/groups/86-sp60.sh`, L12-model, in `rows/groups/50-j0m.sh`, MQ-01, in `rows/groups/85-mq60.sh`, and LK-01 to
LK-05, RD-01 to RD-05, NG-01, LT-01 and CA-01, in `rows/groups/98-st44.sh` (the lock, `Create`'s stale files, the
reader, the nested-call guard, `LogTime` and `CommitAt`), measure the module. They load the driver and its modules from the offline module inputs.

### One import for a host

The module `github.com/fiberfx/ecd-runtime/go/ecr`, in `go/ecr/`, package `ecr`, is the facade of Entity Component
Runtime. A host imports this one package and requires this one module. Every type of `ecr` is an alias of the type of
the package that defines it: the ids of `github.com/fiberfx/ecd-id/go`, the seam types of package `ecd`, the `Runtime`,
`Buffer`, `Ref`, `Result`, `Outcome`, `Committer` and `Config` of package `rt`, and the `Store` of `go/sqlite`. The
constants have the values of the constants they name, every sentinel holds the error of its package, so `errors.Is`
matches an error of either name, and each function calls the function of the same name, but `ParseTraceparent`. No
package of Entity Component Runtime imports `ecr`.

- `Open(Options)` returns a `Host`. `Options` holds `Path`, `Create`, `Catalog`, `Minter`, `DeedKind` and `Engine`,
  a func that builds the engine from the catalog; a nil `Engine` builds Jacquard. `Path` is required, with or without
  `Create`. `Open` refuses an empty `Path`, a nil `Catalog`, a nil `Minter` and a `DeedKind` that is not a kind with an
  error that matches `ErrConfig`, before it builds an engine or makes a file. It then builds the engine, makes the
  store file when `Create` is set (a path at which anything exists matches `ErrExist`), opens the store, hydrates each
  All kind of the catalog from a read transaction of its own and brings the engine to the seq of the store, as
  "Starting a host" states, and builds the `Runtime` with the store as its `Committer`. An All kind whose rows exceed
  its `Budget`, or that holds an entity alive with no component value, stays Cold and is named in `Host.Cold`; any
  other error of a hydration, such as `ErrStale` after a panic of the engine, fails `Open`. The engine of an `Engine`
  func is hydrated as Jacquard is. An error closes what was opened, the engine first, and is wrapped with `ecr: open: `.
- `Host` embeds the `Runtime`, so `Register` and `Flush` are its methods, and holds the `Store`, the `Engine` and
  `Cold`, each All kind that `Open` left Cold with its refusal, which matches `ErrBudget` or, for an entity alive with
  no component value, `ErrCold`; `Cold` is nil when every All kind is Warm.
- `Host.Close` closes the engine, then the store, and returns `errors.Join` of their errors. The store is closed
  whatever the engine answers. While a buffer holds a record that no flush has taken, `Close` closes nothing and
  answers an error that matches `ErrPending`, naming each such system: flush the records, or `Discard` each such
  buffer, and `Close` again.
- `Host.Engine` holds every All kind whole after `Open`. `Hydrate` of an All kind replaces every entity of that kind,
  so after `Open` a host does not call `Hydrate` for an All kind (see "Reading after a restart").
- `ParseTraceparent(header)` is the facade's own: it returns the trace id and span id of a W3C `traceparent` header
  with `ParseTraceID` and `ParseSpanID`, and refuses a version `00` header of another field count, a higher version
  with no dash after the flags, version `ff`, flags that are not two lowercase hex characters and an id that those refuse, with the zero ids and an error that matches `ErrSpanID` for
  the span id and `ErrTraceID` otherwise.
- `OpenReader(path)` is `sqlite.OpenReader`, and `Reader` is `sqlite.Reader`: a standby or an agent reads the store of
  a `Host` that holds it, with `Rows`, `Scan`, `Log`, `LogTime` and `Body`, and cannot write. A second `Open` of a held
  store answers `ErrHeld`; `ErrNested` and `ErrSeq` are the store's (see "Checking errors").
- `New(Config)` is `rt.New`, for a host that builds its `Runtime` over an engine and a `Committer` of its own.
- `Migrate(path)` is `sqlite.Migrate`: it brings a store of user version 1 to user version 2, which `Open` accepts, and
  leaves a store of user version 2 as it is. A host calls it before `Open` on a store of an earlier release, which
  `Open` refuses with `ErrSchema`; no `Store` may be open on `path` while it runs. A file that is not an owner store of
  user version 1 or 2 is refused with `ErrSchema`, and a missing path with an error and no file.
- The package `ecrtest`, in `go/ecr/ecrtest/`, gives the tests of a host the reference engine: `NewModel(cat)`
  returns the model of `go/engine/jacquard/model`, which a host never runs, and `ecrtest` is the one package of the
  module that imports it.

```go
import "github.com/fiberfx/ecd-runtime/go/ecr"

// run opens the store at path, creating the file when create is set, records one spawn with its value under the
// span of the caller and flushes it. cat declares kind with component pos of Size 2.
func run(path string, create bool, cat *ecr.Catalog, m ecr.Minter, deedKind ecr.Code, kind ecr.Kind, pos ecr.CID,
	trace ecr.TraceID, span ecr.SpanID) (ecr.Result, error) {
	h, err := ecr.Open(ecr.Options{Path: path, Create: create, Catalog: cat, Minter: m, DeedKind: deedKind})
	if err != nil {
		return ecr.Result{}, err // matches ecr.ErrConfig, ecr.ErrExist or ecr.ErrSchema, among others
	}
	defer h.Close()
	buf, err := h.Register(0, "tx-0001")
	if err != nil {
		return ecr.Result{}, err // matches ecr.ErrConfig
	}
	e := buf.Spawn(kind)
	buf.Set(e, pos, []byte{1, 2})
	buf.Span(trace, span) // the ids of the buffer's next deed
	res, err := h.Flush()
	if errors.Is(err, ecr.ErrRef) {
		return res, fmt.Errorf("tx-0001 named no entity of its buffer: %w", err)
	}
	return res, err // Result.Outcomes names each deed's Outcome, for example ecr.Committed
}
```

A host requires the one module:

    require github.com/fiberfx/ecd-runtime/go/ecr v0.10.0

The module requires `github.com/fiberfx/ecd-id/go` v0.11.0, `github.com/fiberfx/ecd-runtime/go` v0.10.0 and
`github.com/fiberfx/ecd-runtime/go/sqlite` v0.10.0, and its build graph is that of `go/sqlite`. Inside this repository
`replace` directives point the requirements on the main module and on `go/sqlite` at their directories. The refusals
of package `eid` and its lease and minting types are not in `ecr`, which gives the parse and build functions of an eid
(`Parse`, `ParseString`, `FromBytes`, `FromParts`, `ParseCode` and `MustCode`), and a `Minter` is passed in.

Rows FC-01 to FC-03, in `rows/groups/87-fc60.sh`, measure the module: its tests, `go mod tidy` and the rule that it is
a leaf whose packages import only the standard library, `eid` and the packages `ecd`, `rt`, `engine/jacquard` and
`sqlite`, with the model for `ecrtest` alone. Its plants, FC-01p to FC-01zb and FC-03p to FC-03r, each change one line
of a copy; FC-01y to FC-01zb are the plants of `Migrate`, of the refusal of an empty `Path`, of the refusal of an
`Engine` func that returns no engine, and of the order in which `Close` closes the engine and the store.

Rows AD-01 to AD-05, L11-jacquard, L13-jacquard and L14-jacquard, in `rows/groups/95-ad42.sh`, measure how `Open`
serves the All kinds on Jacquard: each All kind Warm after one hydration, reads through generated handles and
`ecd.Engine` equal to the store, declared queries equal to their SQL twins, a kind over its `Budget` left Cold, and a
panic in a hydration that fails `Open`; and rows L11, L13 and L14 of the contract through `Open`.

Rows RF-01 to RF-09, in `rows/groups/97-rf48.sh`, measure `Buffer.SetRef` and its refusals, on the fake store and
through `Open` on the SQLite store; the doc of `Hydrate` of an All kind with the replacement it names; `ParseTraceparent`;
`Result.Committed` against the store's `Log`; the owner check with the tag `ecrdebug` and without it; and the
`ErrPending` of `Host.Close`, with `Buffer.Discard` and `Runtime.Pending`. Each has a plant that changes one line of a
copy.

### Rows

`rows/loom.rows.sh` is a POSIX shell script that runs the checks of the repository. Each check is a row with an id.
Rows sit in groups. The `ROWS` environment variable selects rows by a comma-separated list of row ids and group names.
The default is every row. The script runs from the root of the unpacked tree, offline, and prints one line per row:

    ROW id | expect X | observed Y | VERDICT

The verdicts are PASS, FAIL, KILLED, SURVIVED and CNM. A KILLED or SURVIVED verdict belongs to a plant, a deliberate
fault in a temporary copy: KILLED means the row turned red, SURVIVED means it stayed green. CNM means the row measured
nothing, and it is never a PASS. The exit status is 0 when every row is as expected, 1 when a row is FAIL or a plant
SURVIVED, and 3 when any row is CNM and none is FAIL. The header of the script lists every row and the command that runs
it.

### Attribution

Entity Component Runtime's own code is under the MIT License, in `LICENSE` and `go/LICENSE`. Code taken from other
projects is listed in `go/NOTICE.txt` with each project's licence text.

## Inspecting an entity

An agent such as Claude Code, or a developer, finds an entity or a deed by its eid and reads its state and its
history from the owner store, beside the owner that holds it:

    ecr inspect <eid> --store <path> --catalog <file> [--json] [--body]

The command is built in `go/ecr` with `go build -o DIR/ecr ./cmd/ecr`, or run there as `go run ./cmd/ecr inspect ...`.
The store is opened with `sqlite.OpenReader`, which takes no lock and never makes a file, so the command runs while a
host owns the store and can never change it. The eid's system must be the catalog's (any system for a detached
catalog) and its kind one of the catalog's kinds; the command looks for an entity first, then for a deed of the deed
log, so a product that mints its deeds of its entities' kind finds both. A product that knows an entity by a route
resolves the route to its eid first.

With `--json` the answer is one object whose `"is"` is `"entity"` or `"deed"`, and `"seq"` the store's seq of the read:

- an entity has `owner` (the store, the catalog, the system, the kind and the catalog's kind: its residency, budget and
  listed components), `state` (each component present, in CID order, decoded by the catalog's field types; their
  names form `archetype`; `source` is `"store"`, and `alive` is false once a deed destroyed it) and `history` (every
  deed whose ops touched it, in seq and ord order, up to the seq of the state: its eid, seq, ord, outcome, commit time,
  trace id, span id and its ops on the entity);
- a deed has `owner` and `deed`: its seq, ord, outcome, commit time, trace id and span id, its ops and the entities
  they touched, in op order.

A body is shown as its size and its sha256 digest; `--body` adds its bytes, as `text` when they are UTF-8 and as
`base64` otherwise. A trace id or span id that the deed does not carry is `null`. The outcome is always `"committed"`:
Commit rolls a refused or conflicting deed back with its row and its body, so the log holds no other deed. A stored
value that does not decode, or a CID the catalog does not declare, keeps its bytes in `hex` with the reason in
`error`. Without `--json` the same answer prints as three sections, `find`, `state` and `diagnose`.

Exit codes: 0 found; 1 not found, neither an entity nor a deed at the store's seq; 2 a usage error, an eid that does
not parse (with the eid refusal), a catalog that cannot be read or is refused, or an eid whose system or kind the
catalog does not declare (named in the refusal); 3 the store cannot be opened or read, a path that does not exist
among them, with no file made.

The same calls are functions of package `github.com/fiberfx/ecd-runtime/go/ecr/inspect`: `Inspect(eid, Options{Store,
Catalog, Body})` returns a `*Report`, whose JSON is the command's output, and an error that matches `ErrParse`,
`ErrCatalog`, `ErrUndeclared`, `ErrNotFound` or `ErrStore`; `ExitCode` maps the error to the command's exit code;
`LoadCatalog`, `ParseEID` and `Read`, on a `sqlite.Reader` the caller holds, are its steps; `WriteText` prints the
three sections. The history is read by one scan of the deed log, which has no index by entity. Naming the `llm` turn
behind a trace id is not done yet: the command prints the trace ids. The rows of group in43 (`rows/groups/9z-in43.sh`)
check it.
