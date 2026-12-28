# Reference applications of Entity Component Runtime

A host author copies a working shape from here: [chatlog](#chatlog), a command, and [chatd](#chatd), a server whose
deeds name the request that made them. Each application is a program written against the facade package
`ecr` and the code that `go/cmd/gen` generates from its catalog file, and nothing else of the repository. The module
`code.jonnify.com/ecd-runtime/apps` lies outside `go/`, so row FC-03, which greps `go/` for imports of `ecr`, does
not see it. It reaches the runtime through a `replace` of `../go`, `../go/ecr` and `../go/sqlite`, so it builds at
every commit of the repository; a host of its own writes the plain requirement `code.jonnify.com/ecd-runtime/ecr`
at a released version instead. Rows AP-01 to AP-08 (`rows/groups/93-ap70.sh`) run it.
A host outside the repository requires `code.jonnify.com/ecd-runtime/ecr` at a version published there and needs no
`replace`; the path took over from `github.com/fiberfx/ecd-runtime/go/ecr` after its v0.11.1. Before that path's
v0.11.0, whose `Open` takes a context and whose reads go through a `View`, chatlog does not build.

## chatlog

Rooms and the messages said in them, on a detached system: the host picks the system code at run time (`-sys`, 3cl
when left out) and mints its eids from a detached lease of ecd-id.

```sh
cd apps
go build -o /tmp/chatlog ./chatlog
C="/tmp/chatlog -store /tmp/chat.db"
$C open lobby                      # room 3cl_rom_… lobby
$C say 3cl_rom_… "hello world"     # msg 3cl_msg_… room 3cl_rom_… total 1 seq 2
$C show 3cl_rom_…                  # room 3cl_rom_… lobby total 1
$C pin 3cl_msg_…                   # pinned 3cl_msg_… seq 3
$C show 3cl_msg_…                  # msg 3cl_msg_… room 3cl_rom_… n 1 pinned true hello world
$C journal                         # one line per message, in eid order
$C replay                          # each room's total recounted from the committed deeds
```

| Part of the surface | Where chatlog uses it |
|---|---|
| The catalog file and the generated package | `chatlog/chat/chat.catalog.json`; `go generate ./chatlog/chat/` writes `chat_gen.go` |
| `ecr.CreateStore(ctx, path, cat)`, `ecr.OpenStore` and `ecr.Open(ctx, o)` with `o.Store` | `start`: the first command makes the store for `chat.Catalog(sys)` with `CreateStore`, every later one opens it as it is with `OpenStore`, and `Open` compares the catalog with the store's record (`ErrCatalog` names each changed component) and builds the Host over it |
| `h.Store().View` and the `View` it hands its callback | `journal`, `replay`, `room` and `show`: each read of the store is one view at one seq |
| Kinds as typed bundles (`SpawnRom`, `SpawnMsg`, `GetRom`, `GetMsg`) | `open`, `say`, `show` |
| One deed: a spawn, an eid link, a total | `say`: the message, its `room` component and the room's new `total`, in one flush |
| `Result.Spawned` | `open` and `say` print the eid minted for their spawn |
| A read through on `ErrMiss` | `room`: a room not resident is read with the view's `Rows` and made resident with `h.Engine().Hydrate` at `v.Seq()` |
| The typed store scan (`Line.Scan(v, k, after, f)`) | `journal` |
| The view's `Log` | `replay` |
| `Flush(ctx)` | `flush`, after each command that writes |
| Declared queries and `Iter` | `TestIter`, in the host and on the model of `ecrtest` |

## The All kind msg in the host

`ecr.Open` hydrates every All kind of the catalog from the store, so the host's engine holds every message. chatlog's
kind `msg` is an All kind, so in the host:

- `Line.Iter(h.Engine())` answers every message from the engine; `TestIter` compares its lines with those of `journal`.
  `journal` lists the messages with the typed store scan `Line.Scan` in one view, which reads the store, not the
  engine.
- `GetMsg` and `Pinned.Has` answer from the engine, so `show` of a message reads no store. If `msg` is Cold, because
  its rows exceed its `Budget` when `Open` hydrates it (the kind is then in `h.Cold()`), they answer `ecr.ErrCold`, and
  `show` reads the message from the store with a view's `Rows` and decodes each row with the generated `Decode`. A
  Touched kind has a read through (`room`); an All kind has none, because `Engine.Hydrate` of an All kind takes every
  row of the kind at once.
- A write to a message, such as `pin`, commits to the store and then reaches the engine through the flush.

The scan's callback runs inside the view's read transaction, so `journal` opens no other view from it: a `View` inside
a view answers `ecr.ErrNested`. Reads one after another in one view all answer at its seq.

## chatd

The rooms and messages of chatlog served over HTTP by the package `service` of mx-echo. It is a module of its own,
`code.jonnify.com/ecd-runtime/apps/chatd`, so that chatlog does not take mx-echo's dependencies. Its deeds answer the
question "which request changed this?": under Fibervisor the span id of a deed is Fibervisor's node of the request.

```sh
cd apps/chatd && go build -o /tmp/chatd .
(cd ../../go/ecr && go build -o /tmp/ecr ./cmd/ecr)
fv run --calls lines -- /tmp/chatd -store /tmp/chatd.db      # prints: lobby 3cl_rom_…, then 127.0.0.1:8080

# in a second shell; the traceparent and the correlation id are the caller's, and both may be left out
curl 127.0.0.1:8080/rooms/3cl_rom_…/messages -d '{"text":"hello"}' \
  -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' \
  -H 'X-Correlation-ID: 3cl_cor_2n2oahe7u2222kn2226o'      # {"id":"3cl_msg_…","seq":2}
/tmp/ecr inspect 3cl_msg_… --store /tmp/chatd.db --catalog ../chatlog/chat/chat.catalog.json --json
                                                           # history: the deed, with its trace_id and its span_id
fv show 6c7325ae66627eab                                   # that span_id: the request's route, status, cor and link

# and back: every deed of the flow, and its requests that made none
fv calls last --json | jq -r 'select(.call.cor == "3cl_cor_2n2oahe7u2222kn2226o") | .node' |
  /tmp/ecr inspect --span - --store /tmp/chatd.db --catalog ../chatlog/chat/chat.catalog.json
```

### Which ids a deed carries

| The deed is made | Trace id | Span id |
|---|---|---|
| Under Fibervisor, in a request with a valid `traceparent` | The caller's | Fibervisor's node of the request, whose line holds the caller's `traceparent` as its `link` |
| Under Fibervisor, in a request with none or a malformed one | The run's | Fibervisor's node of the request |
| Under Fibervisor, outside a request, as the lobby at the first start | The run's | Fibervisor's node of the attempt |
| Without Fibervisor | The caller's, or none | The caller's, or none |

`fv show SPAN_ID` answers a request's node only when the run was started with `--calls lines`, and while Fibervisor
keeps the run: after `fv gc`, set `FV_STATE` to the archive that it made.

### The recipe

Copy three functions of `chatd/main.go` into a host that serves requests:

- `span(sup, r)` is the table above. `sup` is what `fibervisor.Read()` answered once, at the start; `r` is the request,
  or nil for work that no request asked for.
- `commit(r, record)` is one unit of work on the owner's goroutine: `SetSpan(span(sup, r))`, then the records, then
  `Flush`. It is the only caller of `SetSpan`.
- `do(f)` hands a request's work to the owner's goroutine, since a `Host` is used on that goroutine only. In chatd it
  is the goroutine of `run`, while the service runs on another.

Four mistakes give no error, only a deed that names the wrong request, or one that nothing answers for:

- **The ids are set for some units of work only.** A request that records nothing, such as a second pin, leaves its ids
  in the buffer, and the next deed carries them. `commit` sets them every time (row CD-03).
- **The ids are set on the request's goroutine.** Another request then overwrites them before the flush. `commit` runs
  on the owner's goroutine (row CD-07).
- **The flush is bounded by the request's context.** When that client has gone, the flush is refused and keeps its
  records, and the next deed carries them under the next request's ids. `commit` flushes with `context.Background()`; a
  host that bounds the flush calls `Discard` when it fails.
- **`service.Config.Stderr` is set.** The requests' lines then go there and not to Fibervisor, so `fv calls` holds no
  request and `fv show` finds no node of a deed. chatd leaves it unset, which means the call channel under
  `fv run --calls lines` and standard error otherwise.

### What checks it

Rows CD-01 to CD-07 and CD-15 (`rows/groups/9q-cd.sh`), each with a plant. The tests start chatd under a real `fv`,
which the variable `FV` names or `PATH` holds; without one they are skipped, but for `TestAlone`, and their rows measure
nothing. Build `fv` from the mx repository. chatd listens on a loopback address only and asks nobody who they are, so it
is a shape to copy and not a service to publish.
