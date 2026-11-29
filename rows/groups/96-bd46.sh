# Group bd46 of Entity Component Runtime: story 46, a body component (rung 24, epic 10). A catalog declares a component
# of the form "body", a value of any length up to its cap, which the owner store holds whole and no engine holds: an
# engine keeps a body's presence as it keeps a tag's, the hydration names a body's row with no value, and a host reads
# the value from the store by entity and component (Store.Body, the generated handle's Get). An entity of an All kind
# that holds only bodies loads and leaves its kind Warm; one that holds nothing at all still leaves it Cold (row AD-07).
# The generator refuses a body as a query term, and the Runtime refuses a value over the cap before the commit. The
# number 96 is above every group file present.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   BD-01    TestBodyGen (go/internal/gen): a catalog with a body that names no cap and one that names a cap of 131,072
#            bytes is not refused; the handle of each has Set([]byte) and SetString(string) that take any length up to
#            the cap and a Get that reads the store, its catalog entry is of form ecd.Body with the cap as its Size, and
#            the body with no cap takes MaxBody, 1 MiB; a type, fields, a cap out of range, a cap on a component, a body
#            in a kind's components and a query mark on a body are each refused (criterion A1)
#   BD-01p   plant: the semantic check takes no form "body", so the catalog is refused (internal/gen/check.go;
#            TestBodyGen)
#   BD-01q   plant: the generated Set refuses a value of exactly the cap (internal/gen/emit_handle.go; TestBodyGen)
#   BD-02    TestBodyRoundTrip (go/ecr/internal/lesson): bodies of 0 B to the cap of 1 MiB, set through the handles and
#            flushed, read back whole from Store.Rows and the handles' Get, again after a reopen and after a rewrite;
#            the engine holds each body, Engine.Get appends no byte, KindStats.Bytes of the kind grow by less than the
#            bodies' bytes, and the reopen gives the engine no body value (criterion A2)
#   BD-02p   plant: Jacquard keeps a body as a column of its cap, so the flush's Apply refuses a body of another length
#            (engine/jacquard/seam.go; TestBodyRoundTrip)
#   BD-02q   plant: the hydration reads the value of every body for the engine (sqlite/read.go; TestBodyRoundTrip)
#   BD-02r   plant: Store.Body appends half of the stored value (sqlite/read.go; TestBodyRoundTrip)
#   BD-02s   TestStoreBody (go/sqlite): Store.Body appends the stored value whole with the store's seq and true, a NULL
#            value as no byte and true, and answers false for a component not held, an eid never seen and a destroyed
#            entity
#   BD-02sp  plant: Store.Body answers true for a component that the entity does not hold (sqlite/read.go;
#            TestStoreBody)
#   BD-03    TestBodyOnly (go/ecr/internal/lesson): after a reopen, the All kind ech, holding x with a title and y with
#            only two bodies, is Warm with Cold nil, both alive in the engine, the declared queries answer them apart,
#            and y's bodies read from the store; once ech also holds z, alive with no value and no body, a reopen
#            hydrates z as present (S4, rung 31): ech Warm, Cold nil, Get of z ErrAbsent
#   BD-03p   plant: the hydration leaves the rows of the bodies out of its join, so y reads as an entity with no value
#            and its bodies are not held (sqlite/read.go; TestBodyOnly)
#   BD-03s   TestHydrateBody (go/sqlite): Store.Hydrate, on the model and on Jacquard, loads P with a component and a
#            body and Y with only a body, each body's row with no value; Rows reads the body whole and makes a Touched
#            entity resident with it; with X, alive with nothing, the kind is Warm and Get of X answers ErrAbsent (S4)
#   BD-03sp  plant: the same plant as BD-03p, seen by the store (sqlite/read.go; TestHydrateBody)
#   BD-04    TestBodyCap (go/ecr/internal/lesson): a value over the cap is refused by the handle's Set and SetString
#            with ErrValue, naming the body, the length and the cap, and nothing is recorded; past the handle, the flush
#            is refused with ErrOp, naming the same, and neither the store nor the engine changes; the deed of a body
#            and a component within bounds commits whole (bad input)
#   BD-04p   plant: the Runtime's check takes one byte over the cap (rt/check.go; TestBodyCap)
#   BD-04q   plant: the generated Set of figures takes one byte over its cap (ecr/internal/lesson/lesson_gen.go;
#            TestBodyCap)
#   BD-04s   TestCheckBody (go/rt): check takes a body of 0 to Size bytes and refuses Size+1 with ErrOp, naming the
#            CID, the name, the length and the cap
#   BD-04sp  plant: the same plant as BD-04p (rt/check.go; TestCheckBody)
#   BD-05    TestBodyQueryTerm (go/internal/gen): a declared query that names a body in all, none or any is refused at
#            the term's path, naming the query and the body (bad input)
#   BD-05p   plant: the check of a query's terms takes a body (internal/gen/check.go; TestBodyQueryTerm)
#   BD-06    TestBody (go/engine/jacquard): Jacquard and the model hold a body as a tag: a set of 100,000 bytes and a
#            row of any length keep no byte, the kind's Bytes equal those with a tag, and a tag with a value is still
#            refused
#   BD-06p   plant: Jacquard's check pass refuses a body's value as a tag's (engine/jacquard/engine.go; TestBody)
#   BD-06q   plant: the model's check pass refuses a body's value of another length than its cap
#            (engine/jacquard/model/model.go; TestBody)
#
# The rows load the driver and its modules from the module inputs, as the rows of group sq40 do.
#
# bd46_plant id expect mod pkg test file sedexpr: copies /w/go to a temporary directory, applies the one-line sed to
# go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy. The copy is
# the whole of /w/go, since go/ecr replaces the main module and go/sqlite by directories of the copy. KILLED: the test
# failed, and the observed text names its first failing line. SURVIVED: it passed. CNM: the sed did not change exactly
# one line, the file or a module was missing, the test panicked, or the test did not run, which includes a mutant that
# does not compile.
bd46_plant() {
  bd46_id=$1 bd46_ex=$2 bd46_mod=$3 bd46_pkg=$4 bd46_test=$5 bd46_file=$6 bd46_sed=$7
  sel "$bd46_id" bd46 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$bd46_id" "$bd46_ex" "go not on PATH" CNM; return 0; fi
  bd46_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$bd46_pd/go"
  bd46_f=$bd46_pd/go/$bd46_file
  if [ ! -f "$bd46_f" ]; then
    say "$bd46_id" "$bd46_ex" "go/$bd46_file is absent" CNM
    rm -rf "$bd46_pd"
    return 0
  fi
  cp "$bd46_f" "$bd46_pd/orig.go"
  sed -i "$bd46_sed" "$bd46_f"
  bd46_n=$(diff "$bd46_pd/orig.go" "$bd46_f" | grep -c '^>')
  if [ "$bd46_n" -ne 1 ]; then
    say "$bd46_id" "$bd46_ex" "the sed changed $bd46_n lines of go/$bd46_file, want 1" CNM
  else
    bd46_log=/tmp/rows/$bd46_id.log
    (cd "$bd46_pd/go/$bd46_mod" && go test -count=1 -v -timeout 900s -run "^$bd46_test\$" "$bd46_pkg" >"$bd46_log" 2>&1)
    bd46_rc=$?
    if offline "$bd46_log"; then say "$bd46_id" "$bd46_ex" "module not found" CNM
    elif grep -q '^panic:' "$bd46_log"; then
      say "$bd46_id" "$bd46_ex" "rc=$bd46_rc, $bd46_test panicked: $(why_of "$bd46_log")" CNM
    elif grep -q "^--- FAIL: $bd46_test " "$bd46_log"; then
      say "$bd46_id" "$bd46_ex" "rc=$bd46_rc, $bd46_test FAIL: $(why_of "$bd46_log")" KILLED
    elif [ $bd46_rc -eq 0 ] && grep -q "^--- PASS: $bd46_test " "$bd46_log"; then
      say "$bd46_id" "$bd46_ex" "rc=0, $bd46_test PASS" SURVIVED
    else say "$bd46_id" "$bd46_ex" "rc=$bd46_rc, the test did not run" CNM; head_of "$bd46_log" 8; fi
  fi
  rm -rf "$bd46_pd"
}

# The query of the hydration for a catalog with bodies: sqlRows with each body's value read as NULL.
bd46_case='"s\.value", "CASE WHEN s\.cid IN ("+strings\.Join(list, ", ")+") THEN NULL ELSE s\.value END", 1)$'
bd46_join="s/$bd46_case/\"s.id = e.id\", \"s.id = e.id AND s.cid NOT IN (\"+strings.Join(list, \", \")+\")\", 1)/"
# The Runtime's refusal of a body over its cap.
bd46_cap='s/case def\.Form == ecd\.Body && len(op\.Value) > def\.Size:$/case def.Form == ecd.Body \&\& len(op.Value) > def.Size+1:/'

go_row BD-01 bd46 "TestBodyGen rc=0" /w/go test -run '^TestBodyGen$' ./internal/gen/
bd46_plant BD-01p "TestBodyGen fails on the plant" . ./internal/gen/ TestBodyGen internal/gen/check.go \
  's/comp\.Form == "component", comp\.Form == "body"$/comp.Form == "component", comp.Form == "bodies"/'
bd46_plant BD-01q "TestBodyGen fails on the plant" . ./internal/gen/ TestBodyGen internal/gen/emit_handle.go \
  's/^\(\t*\)"\\tif len(v) > ", cp, " {\\n",$/\1"\\tif len(v) >= ", cp, " {\\n",/'
go_row BD-02 bd46 "TestBodyRoundTrip rc=0" /w/go/ecr test -run '^TestBodyRoundTrip$' ./internal/lesson/
bd46_plant BD-02p "TestBodyRoundTrip fails on the plant" ecr ./internal/lesson/ TestBodyRoundTrip \
  engine/jacquard/seam.go 's/^\(\t*\)return compDef{cid: c\.CID, tag: true, body: true}, nil$/\1return compDef{cid: c.CID, size: c.Size, def: colDef{typ: reflect.ArrayOf(c.Size, reflect.TypeFor[byte]())}}, nil/'
bd46_plant BD-02q "TestBodyRoundTrip fails on the plant" ecr ./internal/lesson/ TestBodyRoundTrip sqlite/read.go \
  's/^\(\t*\)if len(list) == 0 {$/\1if len(list) >= 0 {/'
bd46_plant BD-02r "TestBodyRoundTrip fails on the plant" ecr ./internal/lesson/ TestBodyRoundTrip sqlite/read.go \
  's/^\(\t*\)return append(dst, v\.\.\.), true, nil$/\1return append(dst, v[:len(v)\/2]...), true, nil/'
go_row BD-02s bd46 "TestStoreBody rc=0" /w/go/sqlite test -run '^TestStoreBody$' .
bd46_plant BD-02sp "TestStoreBody fails on the plant" sqlite . TestStoreBody sqlite/read.go \
  's/^\(\t*\)return dst, false, nil$/\1return dst, true, nil/'
go_row BD-03 bd46 "TestBodyOnly rc=0" /w/go/ecr test -run '^TestBodyOnly$' ./internal/lesson/
bd46_plant BD-03p "TestBodyOnly fails on the plant" ecr ./internal/lesson/ TestBodyOnly sqlite/read.go "$bd46_join"
go_row BD-03s bd46 "TestHydrateBody rc=0" /w/go/sqlite test -run '^TestHydrateBody$' .
bd46_plant BD-03sp "TestHydrateBody fails on the plant" sqlite . TestHydrateBody sqlite/read.go "$bd46_join"
go_row BD-04 bd46 "TestBodyCap rc=0" /w/go/ecr test -run '^TestBodyCap$' ./internal/lesson/
bd46_plant BD-04p "TestBodyCap fails on the plant" ecr ./internal/lesson/ TestBodyCap rt/check.go "$bd46_cap"
bd46_plant BD-04q "TestBodyCap fails on the plant" ecr ./internal/lesson/ TestBodyCap ecr/internal/lesson/lesson_gen.go \
  's/^\(\t*\)if len(v) > CapFigures {$/\1if len(v) > CapFigures+1 {/'
go_row BD-04s bd46 "TestCheckBody rc=0" /w/go test -run '^TestCheckBody$' ./rt/
bd46_plant BD-04sp "TestCheckBody fails on the plant" . ./rt/ TestCheckBody rt/check.go "$bd46_cap"
go_row BD-05 bd46 "TestBodyQueryTerm rc=0" /w/go test -run '^TestBodyQueryTerm$' ./internal/gen/
bd46_plant BD-05p "TestBodyQueryTerm fails on the plant" . ./internal/gen/ TestBodyQueryTerm internal/gen/check.go \
  's/^\(\t\t\t\t\)case form == "body":$/\1case form == "body" \&\& false:/'
go_row BD-06 bd46 "TestBody rc=0" /w/go test -run '^TestBody$' ./engine/jacquard/
bd46_plant BD-06p "TestBody fails on the plant" . ./engine/jacquard/ TestBody engine/jacquard/engine.go \
  's/^\(\t*\)case cd\.body:$/\1case false:/'
bd46_plant BD-06q "TestBody fails on the plant" . ./engine/jacquard/ TestBody engine/jacquard/model/model.go \
  's/^\(\t\)case def\.Form == ecd\.Body:$/\1case false:/'
