# Group r31b of Entity Component Runtime: rung 31, car B, the engine seam's read side (B4), the seam enums' names (B7)
# and the presence row (S4, decision 7: a Row of CID 0 and no value names an entity alive with no component value; the
# design is the rung's contract). The name 9i sorts after 9g-r30.sh and before 9z-in43.sh. Sourced by the rows harness
# from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   R31-03   TestEngineReader (go/ecd): EngineReader's methods are exactly At, Get, Query, State and Stats, Engine holds
#            them, and Apply, Hydrate, Start, Evict, Close and Name are not in EngineReader
#   R31-03p  plant: Stats moves out of EngineReader into Engine, after Close (ecd/engine.go)
#   R31-04   TestEnumString (go/ecd): Residency, State and OpCode print their lower-case names, and residency(0),
#            state(9), opcode(0) for values that name none
#   R31-04p  plant: Touched prints "all" (ecd/engine.go)
#   R31-05   TestHydrateEmpty (go/sqlite): an All kind holding X, alive with no component value, hydrates Warm with P
#            and X on the model and on Jacquard; a Get of X answers ErrAbsent for every CID; the query of aaa with no
#            All and None [2] lists P and X; the destroyed Z yields no presence row and is not listed
#   R31-05p  plant: the hydration's query joins state with an inner join, so X has no row (sqlite/read.go)
#   R31-05q  plant: cRows skips the presence row of a NULL cid (sqlite/cconn.go)
#   R31-05s  TestConformance/ST-21 (go/sqlite): the presence row through Rows and Hydrate, All and Touched
#   R31-05sp plant: a view's Rows joins state with an inner join, so W, X and Y have no row (sqlite/read.go)
#   R31-06   TestHydrateModel (go/store/mem): the same on mem, and a Touched W with no value resident after Rows
#   R31-06p  plant: the hydration passes over an entity with no component value (store/mem/read.go)
#   R31-06s  TestConformance/ST-21 (go/store/mem): the presence row through Rows and Hydrate, All and Touched
#   R31-06sp plant: a view's Rows passes over an entity with no component value (store/mem/read.go)
#   R31-07   TestHydratePresence (go/engine/jacquard): Hydrate of P's row and X's presence row makes the All kind Warm
#            with both on Jacquard and on the model, Get of X ErrAbsent, the query with no All lists both; a row of
#            CID 0 with a value is refused with ErrOp
#   R31-07p  plant: Jacquard reads the presence row as a row of an undeclared CID (engine/jacquard/hydrate.go)
#   R31-07q  plant: the model reads the presence row as a row of an undeclared CID (engine/jacquard/model/model.go)
#   R31-07a  TestArkCompare (go/enginecmp/ark): ark and the model agree over seeded histories whose hydrations carry
#            the presence rows of entities with no component
#   R31-07r  plant: ark reads the presence row as a row of an undeclared CID (enginecmp/ark/apply.go)
#   R31-08   TestHydrateTouchedPresence (go/engine/jacquard): a Touched W hydrated from its presence row answers
#            ErrAbsent, not ErrMiss, on Jacquard and on the model; U, which no row names, answers ErrMiss
#   R31-08p  plant: Jacquard reads the presence row as a row of an undeclared CID (engine/jacquard/hydrate.go)
#
# r31b_plant id expect mod pkg test case file sedexpr: as r30_plant in 9g-r30.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r31b_plant() {
  r31b_id=$1 r31b_ex=$2 r31b_mod=$3 r31b_pkg=$4 r31b_test=$5 r31b_case=$6 r31b_file=$7 r31b_sed=$8
  sel "$r31b_id" r31b || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r31b_id" "$r31b_ex" "go not on PATH" CNM; return 0; fi
  r31b_name=$r31b_test
  if [ -n "$r31b_case" ]; then r31b_name=$r31b_test/$r31b_case; fi
  r31b_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r31b_pd/go"
  r31b_f=$r31b_pd/go/$r31b_file
  if [ ! -f "$r31b_f" ]; then
    say "$r31b_id" "$r31b_ex" "go/$r31b_file is absent" CNM
    rm -rf "$r31b_pd"
    return 0
  fi
  cp "$r31b_f" "$r31b_pd/orig.go"
  sed -i "$r31b_sed" "$r31b_f"
  r31b_n=$(diff "$r31b_pd/orig.go" "$r31b_f" | grep -c '^>')
  if [ "$r31b_n" -ne 1 ]; then
    say "$r31b_id" "$r31b_ex" "the sed changed $r31b_n lines of go/$r31b_file, want 1" CNM
  else
    r31b_log=/tmp/rows/$r31b_id.log
    (cd "$r31b_pd/go/$r31b_mod" && go test -count=1 -v -timeout 900s -run "^$r31b_test\$" "$r31b_pkg" >"$r31b_log" 2>&1)
    r31b_rc=$?
    if offline "$r31b_log"; then say "$r31b_id" "$r31b_ex" "module not found" CNM
    elif grep -q '^panic:' "$r31b_log"; then
      say "$r31b_id" "$r31b_ex" "rc=$r31b_rc, $r31b_test panicked: $(why_of "$r31b_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r31b_name " "$r31b_log"; then
      say "$r31b_id" "$r31b_ex" "rc=$r31b_rc, $r31b_name FAIL: $(why_of "$r31b_log")" KILLED
    elif grep -q "^--- FAIL: $r31b_test " "$r31b_log"; then
      say "$r31b_id" "$r31b_ex" "rc=$r31b_rc, $r31b_test FAIL, but not in $r31b_name" SURVIVED
    elif [ $r31b_rc -eq 0 ] && grep -q "^--- PASS: $r31b_test " "$r31b_log"; then
      say "$r31b_id" "$r31b_ex" "rc=0, $r31b_test PASS" SURVIVED
    else say "$r31b_id" "$r31b_ex" "rc=$r31b_rc, the test did not run" CNM; head_of "$r31b_log" 8; fi
  fi
  rm -rf "$r31b_pd"
}

# B4 and B7: package ecd.
go_row R31-03 r31b "TestEngineReader rc=0" /w/go test -run '^TestEngineReader$' ./ecd/
r31b_plant R31-03p "TestEngineReader fails on the plant" . ./ecd/ TestEngineReader "" ecd/engine.go \
  '/^\tStats() Stats$/d; s/^\tClose() error$/\tClose() error; Stats() Stats/'
go_row R31-04 r31b "TestEnumString rc=0" /w/go test -run '^TestEnumString$' ./ecd/
r31b_plant R31-04p "TestEnumString fails on the plant" . ./ecd/ TestEnumString "" ecd/engine.go \
  's/return "touched"/return "all"/'

# S4, the presence row: the stores (SQLite, mem, and the suite's row ST-21 on both) and the engines (Jacquard, the
# model, ark).
go_row R31-05 r31b "TestHydrateEmpty of go/sqlite rc=0" /w/go/sqlite test -run '^TestHydrateEmpty$' .
r31b_plant R31-05p "TestHydrateEmpty fails on the plant" sqlite . TestHydrateEmpty "" sqlite/read.go \
  's/ LEFT JOIN state s ON s\.id = e\.id$/ JOIN state s ON s.id = e.id/'
r31b_plant R31-05q "TestHydrateEmpty fails on the plant" sqlite . TestHydrateEmpty "" sqlite/cconn.go \
  's/^\t\t\*r = ecd\.Row{Entity: e} \/\/ the presence row of a live entity with no component value$/\t\treturn s.next(r)/'
go_row R31-05s r31b "TestConformance/ST-21 of go/sqlite rc=0" /w/go/sqlite test -run '^TestConformance$/^ST-21$' .
r31b_plant R31-05sp "TestConformance/ST-21 of go/sqlite fails on the plant" sqlite . TestConformance ST-21 \
  sqlite/read.go 's/ LEFT JOIN state s ON s\.id = n\.id$/ JOIN state s ON s.id = n.id/'
go_row R31-06 r31b "TestHydrateModel rc=0" /w/go test -run '^TestHydrateModel$' ./store/mem/
r31b_plant R31-06p "TestHydrateModel fails on the plant" . ./store/mem/ TestHydrateModel "" store/mem/read.go \
  's/case len(n\.val\.comps) == 0:/case false:/'
go_row R31-06s r31b "TestConformance/ST-21 of go/store/mem rc=0" /w/go test -run '^TestConformance$/^ST-21$' ./store/mem/
r31b_plant R31-06sp "TestConformance/ST-21 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-21 \
  store/mem/read.go 's/^\t\t\t\*r = ecd\.Row{Entity: s\.id} \/\/ the presence row of a live entity with no component value$/\t\t\tcontinue/'
go_row R31-07 r31b "TestHydratePresence rc=0" /w/go test -run '^TestHydratePresence$' ./engine/jacquard/
r31b_plant R31-07p "TestHydratePresence fails on the plant" . ./engine/jacquard/ TestHydratePresence "" \
  engine/jacquard/hydrate.go 's/^\t\tif r\.CID == 0 \&\& len(r\.Value) == 0 {$/\t\tif false {/'
r31b_plant R31-07q "TestHydratePresence fails on the plant" . ./engine/jacquard/ TestHydratePresence "" \
  engine/jacquard/model/model.go 's/^\t\tif r\.CID == 0 \&\& len(r\.Value) == 0 {/\t\tif false {/'
go_row R31-07a r31b "TestArkCompare rc=0" /w/go/enginecmp test -run '^TestArkCompare$' ./ark/
r31b_plant R31-07r "TestArkCompare fails on the plant" enginecmp ./ark/ TestArkCompare "" enginecmp/ark/apply.go \
  's/^\t\tif r\.CID == 0 \&\& len(r\.Value) == 0 {/\t\tif false {/'
go_row R31-08 r31b "TestHydrateTouchedPresence rc=0" /w/go test -run '^TestHydrateTouchedPresence$' ./engine/jacquard/
r31b_plant R31-08p "TestHydrateTouchedPresence fails on the plant" . ./engine/jacquard/ TestHydrateTouchedPresence "" \
  engine/jacquard/hydrate.go 's/^\t\tif r\.CID == 0 \&\& len(r\.Value) == 0 {$/\t\tif false {/'
