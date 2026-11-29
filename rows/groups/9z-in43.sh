# Group in43 of Entity Component Runtime: story 43, rung 1, "ecr inspect <eid>": an agent finds an entity or a deed of
# an owner store by its eid, reads its state and lists the deeds that changed it, with each deed's trace id and span id,
# from a reader-only open beside the owner. The command is go/ecr/cmd/ecr, its calls package go/ecr/inspect. Every test
# row builds a real store in the test, by commits of spawns, sets, a body, a tag, an unset, a destroy, a refused deed
# and deeds with and without trace ids, held by its owner for the whole test. The name 9z sorts after 99-tr49.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   IN-00     go vet ./inspect ./cmd/ecr in go/ecr
#   IN-00b    go build ./cmd/ecr in go/ecr, to /dev/null
#   IN-01     TestFind (go/ecr/inspect): an eid answers the store and the catalog that own it, the system, the kind and
#             the catalog's kind, its residency, budget and listed components, for an All and a Touched kind, in the
#             report and its JSON (criterion A1)
#   IN-01p    plant: every kind is reported "all" (inspect.go; TestFind)
#   IN-02     TestState (go/ecr/inspect): an entity answers each component present at the store's seq, decoded by the
#             catalog's field types, every type of format 1 among them, u64 and i64 beyond 2^53 exact, fields in declared
#             order; its archetype; source "store"; a value that does not decode and an undeclared CID keep their bytes
#             (criterion A2)
#   IN-02p    plant: an i16 decodes as unsigned (decode.go; TestState)
#   IN-02q    plant: a text[N] keeps its padding (decode.go; TestState)
#   IN-03     TestBody (go/ecr/inspect): a body is its size and sha256 digest, and its bytes only with Body, as text when
#             UTF-8 and base64 otherwise (criterion A2)
#   IN-03p    plant: the digest is that of no bytes (decode.go; TestBody)
#   IN-03q    plant: a body's bytes are shown without Body (decode.go; TestBody)
#   IN-04     TestHistory (go/ecr/inspect): an entity lists the deeds that touched it in seq and ord order, each with its
#             ops on the entity, outcome, commit time, trace id and span id, null with no trace; a destroyed entity is
#             gone with no component (criterion A3)
#   IN-04p    plant: no trace id is reported (inspect.go; TestHistory)
#   IN-04q    plant: a deed's ops on other entities are listed in the history (inspect.go; TestHistory)
#   IN-04r    plant: a destroy leaves the entity alive (inspect.go; TestHistory)
#   IN-05     TestDeed (go/ecr/inspect): a deed's eid answers "is" "deed", its seq, ord, commit time, trace id, span id,
#             ops and the entities they touched, once each, in op order
#   IN-05p    plant: an entity is named once per op (inspect.go; TestDeed)
#   IN-05q    plant: no deed is found by its eid (inspect.go; TestDeed)
#   IN-06     TestOutcome (go/ecr/inspect): the deed that Commit refused is not in the log, so its eid is not found and no
#             history names it; every deed named is "committed", which is what outcome can show
#   IN-06p    plant: Commit keeps a refused deed (sqlite/commit.go; TestOutcome)
#   IN-07     TestParse (go/ecr/inspect): an eid that does not parse answers ErrParse with the eid refusal, exit 2, before
#             any store is opened (bad input)
#   IN-07p    plant: ErrParse maps to exit 3 (inspect.go; TestParse)
#   IN-07q    plant: the eid refusal is not wrapped (inspect.go; TestParse)
#   IN-08     TestUndeclared (go/ecr/inspect): an eid of a system or kind the catalog does not declare answers ErrUndeclared
#             naming it, exit 2, also with a store path that does not exist, and no file is made (bad input)
#   IN-08p    plant: the system is not checked (inspect.go; TestUndeclared)
#   IN-08q    plant: the store is opened before the refusal (inspect.go; TestUndeclared)
#   IN-09     TestNotFound (go/ecr/inspect): an eid that names neither an entity nor a deed answers ErrNotFound, exit 1,
#             distinct from a store that is not a store, ErrStore, exit 3 (bad input)
#   IN-09p    plant: not found answers ErrStore (inspect.go; TestNotFound)
#   IN-10     TestMissingStore (go/ecr/inspect): a store path that does not exist answers ErrStore, exit 3, and no file,
#             -wal or -shm is made (bad input)
#   IN-10p    plant: inspect creates the store it opens (inspect.go; TestMissingStore)
#   IN-11     TestBesideOwner (go/ecr/inspect): while the owner holds the store (a second Open answers ErrHeld), inspect
#             reads it and sees the owner's next commit
#   IN-11p    plant: inspect opens the store as an owner (inspect.go; TestBesideOwner)
#   IN-12     TestText (go/ecr/inspect): without JSON the report is three sections, find, state and diagnose
#   IN-12p    plant: the diagnose section is renamed (report.go; TestText)
#   IN-13     TestCommand (go/ecr/cmd/ecr): ecr inspect prints the JSON of an entity and of a deed with --json, flags
#             before or after the eid, a body's bytes only with --body, three sections without --json, and exits 1, 2 and
#             3 for the bad inputs, with no file made
#   IN-13p    plant: --json is ignored (cmd/ecr/main.go; TestCommand)
#   IN-13q    plant: every error exits 1 (cmd/ecr/main.go; TestCommand)
#   IN-14     the README has the section "Inspecting an entity", which names the command line and this group
#   IN-14p    plant: the section's heading is removed (README.md)
#
# in43_plant id expect mod pkg test file sedexpr: copies /w/go to a temporary directory, applies the one-line sed to
# go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy, as ad42_plant
# does. KILLED: the test failed, and the observed text names its first failing line. SURVIVED: it passed. CNM: the sed
# did not change exactly one line, the file or a module was missing, the test panicked, or the test did not run, which
# includes a mutant that does not compile.
in43_plant() {
  in43_id=$1 in43_ex=$2 in43_mod=$3 in43_pkg=$4 in43_test=$5 in43_file=$6 in43_sed=$7
  sel "$in43_id" in43 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$in43_id" "$in43_ex" "go not on PATH" CNM; return 0; fi
  in43_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$in43_pd/go"
  in43_f=$in43_pd/go/$in43_file
  if [ ! -f "$in43_f" ]; then
    say "$in43_id" "$in43_ex" "go/$in43_file is absent" CNM
    rm -rf "$in43_pd"
    return 0
  fi
  cp "$in43_f" "$in43_pd/orig.go"
  sed -i "$in43_sed" "$in43_f"
  in43_n=$(diff "$in43_pd/orig.go" "$in43_f" | grep -c '^>')
  if [ "$in43_n" -ne 1 ]; then
    say "$in43_id" "$in43_ex" "the sed changed $in43_n lines of go/$in43_file, want 1" CNM
  else
    in43_log=/tmp/rows/$in43_id.log
    (cd "$in43_pd/go/$in43_mod" && go test -count=1 -v -timeout 900s -run "^$in43_test\$" "$in43_pkg" >"$in43_log" 2>&1)
    in43_rc=$?
    if offline "$in43_log"; then say "$in43_id" "$in43_ex" "module not found" CNM
    elif grep -q '^panic:' "$in43_log"; then
      say "$in43_id" "$in43_ex" "rc=$in43_rc, $in43_test panicked: $(why_of "$in43_log")" CNM
    elif grep -q "^--- FAIL: $in43_test " "$in43_log"; then
      say "$in43_id" "$in43_ex" "rc=$in43_rc, $in43_test FAIL: $(why_of "$in43_log")" KILLED
    elif [ $in43_rc -eq 0 ] && grep -q "^--- PASS: $in43_test " "$in43_log"; then
      say "$in43_id" "$in43_ex" "rc=0, $in43_test PASS" SURVIVED
    else say "$in43_id" "$in43_ex" "rc=$in43_rc, the test did not run" CNM; head_of "$in43_log" 8; fi
  fi
  rm -rf "$in43_pd"
}

# in43_readme id expect sedexpr: the README holds the heading "## Inspecting an entity", the command line and the name
# of this group; with a sed, the check runs on a copy changed by it, which must change exactly 1 line, and a plant that
# turns the check red is KILLED.
in43_readme() {
  in43_id=$1 in43_ex=$2 in43_sed=${3:-}
  sel "$in43_id" in43 || return 0
  if [ ! -f /w/README.md ]; then say "$in43_id" "$in43_ex" "README.md is absent" CNM; return 0; fi
  in43_r=$(mktemp /tmp/rows/readme.XXXXXX)
  cp /w/README.md "$in43_r"
  if [ -n "$in43_sed" ]; then
    sed -i "$in43_sed" "$in43_r"
    in43_n=$(diff /w/README.md "$in43_r" | grep -c '^<')
    if [ "$in43_n" -ne 1 ]; then
      say "$in43_id" "$in43_ex" "the sed changed $in43_n lines of README.md, want 1" CNM
      rm -f "$in43_r"
      return 0
    fi
  fi
  in43_h=$(grep -c '^## Inspecting an entity$' "$in43_r")
  in43_c=$(grep -c 'ecr inspect <eid> --store <path> --catalog <file> \[--json\] \[--body\]' "$in43_r")
  in43_g=$(grep -c 'rows/groups/9z-in43.sh' "$in43_r")
  rm -f "$in43_r"
  if [ "$in43_h" -eq 1 ] && [ "$in43_c" -ge 1 ] && [ "$in43_g" -ge 1 ]; then in43_ok=1; else in43_ok=0; fi
  in43_obs="heading $in43_h, command line $in43_c, group $in43_g"
  if [ -z "$in43_sed" ]; then
    if [ $in43_ok -eq 1 ]; then say "$in43_id" "$in43_ex" "$in43_obs" PASS; else say "$in43_id" "$in43_ex" "$in43_obs" FAIL; fi
  elif [ $in43_ok -eq 1 ]; then say "$in43_id" "$in43_ex" "$in43_obs" SURVIVED
  else say "$in43_id" "$in43_ex" "$in43_obs" KILLED; fi
}

in43_test() { # id test pkg: one test row of module go/ecr
  go_row "$1" in43 "$2 rc=0" /w/go/ecr test -run "^$2\$" "$3"
}
in43_i='./inspect/'

go_row IN-00 in43 "go vet rc=0" /w/go/ecr vet ./inspect/ ./cmd/ecr/
go_row IN-00b in43 "go build ./cmd/ecr rc=0" /w/go/ecr build -o /dev/null ./cmd/ecr/
in43_test IN-01 TestFind "$in43_i"
in43_plant IN-01p "TestFind fails on the plant" ecr "$in43_i" TestFind ecr/inspect/inspect.go \
  's/Residency: k\.Residency,/Residency: "all",/'
in43_test IN-02 TestState "$in43_i"
in43_plant IN-02p "TestState fails on the plant" ecr "$in43_i" TestState ecr/inspect/decode.go \
  's/^\(\t*\)return int16(binary\.BigEndian\.Uint16(b)), nil$/\1return binary.BigEndian.Uint16(b), nil/'
in43_plant IN-02q "TestState fails on the plant" ecr "$in43_i" TestState ecr/inspect/decode.go \
  's/^\(\t*\)return string(b\[1 : 1+n\]), nil$/\1return string(b[1:]), nil/'
in43_test IN-03 TestBody "$in43_i"
in43_plant IN-03p "TestBody fails on the plant" ecr "$in43_i" TestBody ecr/inspect/decode.go \
  's/^\(\t*\)sum := sha256\.Sum256(v)$/\1sum := sha256.Sum256(nil)/'
in43_plant IN-03q "TestBody fails on the plant" ecr "$in43_i" TestBody ecr/inspect/decode.go \
  's/^\(\t*\)if body {$/\1if true {/'
in43_test IN-04 TestHistory "$in43_i"
in43_plant IN-04p "TestHistory fails on the plant" ecr "$in43_i" TestHistory ecr/inspect/inspect.go \
  's/^\(\t*\)if !d\.TraceID\.IsZero() {$/\1if false {/'
in43_plant IN-04q "TestHistory fails on the plant" ecr "$in43_i" TestHistory ecr/inspect/inspect.go \
  's/^\(\t*\)if op\.Entity != id {$/\1if false {/'
in43_plant IN-04r "TestHistory fails on the plant" ecr "$in43_i" TestHistory ecr/inspect/inspect.go \
  's/^\(\t*\)alive = false$/\1alive = true/'
in43_test IN-05 TestDeed "$in43_i"
in43_plant IN-05p "TestDeed fails on the plant" ecr "$in43_i" TestDeed ecr/inspect/inspect.go \
  's/if e := op\.Entity\.String(); !slices\.Contains(rec\.Entities, e) {$/if e := op.Entity.String(); !slices.Contains(rec.Entities[:0], e) {/'
in43_plant IN-05q "TestDeed fails on the plant" ecr "$in43_i" TestDeed ecr/inspect/inspect.go \
  's/^\(\t*\)if d\.ID == id {$/\1if d.ID == id \&\& false {/'
in43_test IN-06 TestOutcome "$in43_i"
in43_plant IN-06p "TestOutcome fails on the plant" ecr "$in43_i" TestOutcome sqlite/commit.go \
  's/^\(\t*\)if o == ecd\.Committed {$/\1if o != ecd.Unknown {/'
in43_test IN-07 TestParse "$in43_i"
in43_plant IN-07p "TestParse fails on the plant" ecr "$in43_i" TestParse ecr/inspect/inspect.go \
  's/^\(\t*\)case errors\.Is(err, ErrParse), /\1case /'
in43_plant IN-07q "TestParse fails on the plant" ecr "$in43_i" TestParse ecr/inspect/inspect.go \
  's/fmt\.Errorf("%w: %q: %w", ErrParse, text, err)$/fmt.Errorf("%w: %q: %v", ErrParse, text, err)/'
in43_test IN-08 TestUndeclared "$in43_i"
in43_plant IN-08p "TestUndeclared fails on the plant" ecr "$in43_i" TestUndeclared ecr/inspect/inspect.go \
  's/^\(\t*\)if !c\.c\.Detached && sys != c\.sys {$/\1if false {/'
in43_plant IN-08q "TestUndeclared fails on the plant" ecr "$in43_i" TestUndeclared ecr/inspect/inspect.go \
  's/^\(\t*\)if _, err := cat\.Owner(id); err != nil {$/\1if _, err := cat.Owner(id); err != nil \&\& false {/'
in43_test IN-09 TestNotFound "$in43_i"
in43_plant IN-09p "TestNotFound fails on the plant" ecr "$in43_i" TestNotFound ecr/inspect/inspect.go \
  's/", ErrNotFound, id, seq)$/", ErrStore, id, seq)/'
in43_test IN-10 TestMissingStore "$in43_i"
in43_plant IN-10p "TestMissingStore fails on the plant" ecr "$in43_i" TestMissingStore ecr/inspect/inspect.go \
  's/^\(\t*\)r, err := sqlite\.OpenReader(ctx, path)$/\1_, _ = sqlite.Create(ctx, path, \&ecd.Catalog{}); r, err := sqlite.OpenReader(ctx, path)/'
in43_test IN-11 TestBesideOwner "$in43_i"
in43_plant IN-11p "TestBesideOwner fails on the plant" ecr "$in43_i" TestBesideOwner ecr/inspect/inspect.go \
  's/^\(\t*\)r, err := sqlite\.OpenReader(ctx, path)$/\1if s, err := sqlite.Open(ctx, path); err != nil { return nil, fmt.Errorf("%w: %w", ErrStore, err) } else { s.Close() }; r, err := sqlite.OpenReader(ctx, path)/'
in43_test IN-12 TestText "$in43_i"
in43_plant IN-12p "TestText fails on the plant" ecr "$in43_i" TestText ecr/inspect/report.go \
  's/^\(\t*\)b\.WriteString("diagnose\\n")$/\1b.WriteString("history\\n")/'
in43_test IN-13 TestCommand ./cmd/ecr/
in43_plant IN-13p "TestCommand fails on the plant" ecr ./cmd/ecr/ TestCommand ecr/cmd/ecr/main.go \
  's/^\(\t*\)if \*asJSON {$/\1if *asJSON \&\& false {/'
in43_plant IN-13q "TestCommand fails on the plant" ecr ./cmd/ecr/ TestCommand ecr/cmd/ecr/main.go \
  's/^\(\t*\)return inspect\.ExitCode(err)$/\1return 1/'
in43_readme IN-14 "the README section names ecr inspect and group in43"
in43_readme IN-14p "the check fails on the plant" '/^## Inspecting an entity$/d'
