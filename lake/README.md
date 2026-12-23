# ecr-lake

The door of ecr_lake rung 1 (KAN home `specs/ecr_lake/rungs/ecr_lake.rung.1.md`): DuckDB 2.0.0 (`duckdb-go/v2 v2.20000.0`, cgo)
loads its baked `sqlite` extension, attaches a read-only copy of an ECR SQLite owner store `READ_ONLY` as `ecr`,
turns external access off, locks its configuration, and answers JSON behind bearer tokens. Two modules:

- `lake/` (`code.jonnify.com/ecd-runtime/lake`): package `lake` (engine, gate, access, routes) and
  `cmd/ecr-lake`. It never imports ECR.
- `lake/fixture/` (`code.jonnify.com/ecd-runtime/lake/fixture`): `go run . OUT_DIR` writes `store.db` with ECR's own
  `code.jonnify.com/ecd-runtime/sqlite` (schema 3), then switches it to `journal_mode=DELETE`, and writes
  `store.manifest.json` (store, lineage, seq, deeds, live, gone, components, sha256). It never imports DuckDB.

## Routes

| Route | Token scope | Answer |
|---|---|---|
| `GET /healthz`, `GET /v1/health` | none | 200 `{"ok":true,"duckdb":"v2.0.0"}` after a read of `ecr._store`, else 503 |
| `GET /v1/views/{name}` | `views` | `ecr_store`, `ecr_catalog`, `ecr_deeds_by_hour`; 404 for any other |
| `POST /v1/sql` `{"sql":"..."}` (64 KiB at most) | `sql` | one `SELECT`; anything else 400 `refused: not exactly one query` |

A result is `{"columns":[...],"rows":[[...]],"truncated":false}` with `Lake-Tokens: ecr:<store>=<seq>`. Over 10,000
rows is 413. No token or a bad one is 401; the wrong scope is 403. File reads (`read_csv`, `sqlite_scan` of another
path) answer 400 from the engine.

**Known limit (row K1):** `count(*)` and `count(1)` on `entity`, `state`, `deed` and `ecd_history` answer 400. DuckDB
2.0's sqlite extension scans them as `SELECT ROWID`, and ECR's `WITHOUT ROWID` tables have no ROWID. Use
`count(<column>)`, e.g. `SELECT count(seq) FROM ecr.deed`. Story 2 keeps the gap.

## Engine guards

Before prepare, the gate refuses with the same 400 any text that calls `sqlite_query`, `sqlite_attach`, `query` or
`json_execute_serialized_sql`, in any letter case, bare, double-quoted or qualified, with spaces or comments before the
`(`. This is defence in depth: no DuckDB 2.0 setting disables one function, and `DROP FUNCTION` refuses an internal
entry. `query` and `json_execute_serialized_sql` run SQL text they receive, so `'sqlite_' || 'query'` would get past a
check on the name alone. The check reads the text, not the parse, so it also refuses such a call inside a string
literal or a comment, and a column named `query` followed by `-` or `/`. DuckDB's `temp_directory` is a folder of
mode 0700 that the engine creates under `os.TempDir()` (`/tmp/ecr-lake-spill-*` in the image) and removes at Close. A
query over `memory_limit=128MB` spills there, never into the working directory's `.tmp`, and at most
`max_temp_directory_size=256MiB` of it: past that DuckDB answers an out-of-memory error (400) instead of filling the
disk. DuckDB 2.0 reads that setting back from the connector's values but enforces it only when it is SET, so Open
SETs it before the lock. A statement has 10 s (`QueryTimeout`) once it holds the engine; past that it is interrupted
and answers 400 `the statement ran over 10s`. `/healthz` never waits for a running statement: while one holds the
engine it answers the version read at Open. An answer over 8 MiB of row data (`MaxBytes`, counted before JSON) is 413,
like one over 10,000 rows. `lake/guard_test.go` and `rows/guard.rows.sh` (rows G-S1 to G-S4) check each of these.

**Known limit:** duckdb-go executes a pending, not a streaming, result, so DuckDB holds a whole result before the
door reads its first row, and `memory_limit` does not bound it. The byte budget bounds the Go heap and the JSON
(`SELECT repeat('x', 100000) FROM range(3000)` allocates about 9 MB of Go heap, not 305 MB), but not DuckDB's copy:
that statement still raised the 256 MB container to its limit (memory.peak 268439552), and in one run it killed the
door.

## API surface

The lake's part of the Fly application's "/api" (ruling EL-10) is `/api/v1` and nothing else under `/api`: the jonnify
application owns `/api/openapi.json`, `/api/docs` and the rest, and the lake answers 404 there. The routes above answer
again under `/api/v1` (`GET /api/v1/health`, `GET /api/v1/views/{name}`, `POST /api/v1/sql`) with the same handlers and
scopes, beside three documents that need no token:

| Route | Answer |
|---|---|
| `GET /api/v1/openapi.json` | the OpenAPI 3.1 document of every `/api/v1` route, `lake/openapi.json`, embedded |
| `GET /api/v1/docs` | the Swagger view: HTML rendered on the server from that document, no JavaScript, no external assets |
| `GET /api/v1/docs.md` | the same content as Markdown |

The pages are rendered once at startup from the embedded document, and `apiRoutes` in `lake/http.go` is the one list
the handler registers and `TestAPIDrift` compares with it both ways. Swagger UI's JavaScript application is out of
scope: a JavaScript dependency must be an mx module. `rows/api.rows.sh` holds rows A1 to A6 and plant A-P1, run as
`rows/rung1.rows.sh` is. The line for mx-team's llms.txt:

```markdown
- [ECR lake API](/api/v1/docs.md): the read-only DuckDB door over an ECR store copy; OpenAPI at /api/v1/openapi.json
```

## Run

```sh
ecr-lake serve                    # LAKE_HOST (empty), PORT (8080), LAKE_STORE (/srv/lake/store.db), LAKE_EXTENSIONS (/srv/lake/extensions)
ecr-lake install-extensions DIR   # at image build only: INSTALL and LOAD sqlite into DIR (needs the network)
```

`serve` listens on `LAKE_HOST:PORT`: every interface while `LAKE_HOST` is empty or unset, loopback only with
`LAKE_HOST=127.0.0.1`; a `LAKE_HOST` it cannot bind exits 2 and names it. In the jonnify image it runs as a Fibervisor
app with `LAKE_HOST=127.0.0.1 PORT=4830` (Deploy). It reads the access table
from at most one of `LAKE_ACCESS` (its text) or `LAKE_ACCESS_FILE` (its path). With neither set it starts without a
table, logs `lake: no access table: views and sql answer 401`, and admits no token: health and the documents answer,
views and sql answer 401. It exits 2 and names the variable, the line or the path when both are set, when the table
set is unreadable or malformed, or when `LAKE_STORE` is not a SQLite file of user_version 3. On SIGTERM it drains for
up to 10 s.

The access table is TSV, tab-separated. Its header is `name token_sha256 scopes not_after disabled`, followed by one line per
consumer: `scopes` from `views,sql`, `not_after` RFC 3339 or `-`, `disabled` 0 or 1. A token is base64url without
padding of 32 random bytes; the table holds the hex sha256 of those bytes:

```sh
head -c 32 /dev/urandom > t.bin
base64 < t.bin | tr '+/' '-_' | tr -d '=\n'; echo     # the token, given to the consumer
sha256sum t.bin | cut -d' ' -f1                       # its token_sha256, for the table
```

## Build and gate (the `heavy` lane on ecd-120; nothing builds on the devbox)

```sh
S=$(git rev-parse --short=12 HEAD)
git archive --format=tar HEAD:lake | ssh ecd-box "docker build -t ecr-lake:rung1-$S -f Dockerfile -"
ssh ecd-box "docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh ecr-lake:rung1-$S -s" < lake/rows/rung1.rows.sh
lake/rows/plant.sh            # P1 auth skipped → V1, P2 gate skipped → V4, P3 external access left on → V5
```

The build runs `go vet` and `go test` in both modules (`LAKE_TESTS=skip` leaves them out, for the plants only),
installs the extension and writes the copy (mode 0444). It needs the network. The rows run with none and print
`ROW <id> | expect | observed | PASS|FAIL|CNM` lines and an `END` line; exit 0 means every row passed.

## Deploy

The lake ships only as a Fibervisor app inside mx-team's jonnify image; the stage that builds it is mx-team's. It has
no `fly.toml` of its own: one that named the app `jonnify` would build the lake alone, and a `fly deploy` from `lake/`
would replace jonnify's whole image, edge included. `Dockerfile` stays for the box rows only. The stage, at a VERSION
published on code.jonnify.com (its Go proxy serves published versions, not git refs; from a checkout at a REF, build
`lake/cmd/ecr-lake` and run `lake/fixture` in place with `GOWORK=off`):

```sh
CGO_ENABLED=1 GOWORK=off go install code.jonnify.com/ecd-runtime/lake/cmd/ecr-lake@VERSION
ecr-lake install-extensions /srv/lake/extensions        # needs the network, at image build
GOWORK=off go run code.jonnify.com/ecd-runtime/lake/fixture@VERSION /srv/lake
chmod 0444 /srv/lake/store.db /srv/lake/store.manifest.json
```

Fibervisor runs `LAKE_HOST=127.0.0.1 PORT=4830 ecr-lake serve`, with the defaults `LAKE_STORE=/srv/lake/store.db` and
`LAKE_EXTENSIONS=/srv/lake/extensions`, and jonnify's edge forwards `/api/v1/*` to it. `LAKE_ACCESS` is a secret the
Operator sets; until then the door admits no token (Run). A deploy of jonnify is the Operator's explicit go.
