# Group wa25 of Entity Component Runtime: rung 25, wave A of the plan "ECR towards idiomatic Go" (safety and
# correctness; no host's API changes). Cars EA (the engines), SA (the store and the seam's doc) and GA (the generator).
# Rows that the cars' changes already reach elsewhere are not repeated: the Pointers refusal of the model and of Ark
# (TestCompare in jcmp, TestArkApply in ark19), the moved plants of j3, jcmp, j5h, mdl18, jcd18, ark19, sp60 and gt41,
# W3C versions above 00 (RF-06), the compiled generated variants (RP1, TH-02). The name 9a sorts after 99-tr49.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   WA-01    TestNewColDef (go/engine/jacquard), A1: a column's pointers come from its element type, through newColDef
#   WA-01p   plant: newColDef leaves pointers false (engine/jacquard/column.go; TestNewColDef)
#   WA-02    TestJ5PHydrateClock (go/engine/jacquard), A7: a hydration that frees a resident entity of a Touched kind
#            clears its clock mark; a refused hydration keeps it
#   WA-02p   plant: hydrate does not call onFree (engine/jacquard/hydrate.go; TestJ5PHydrateClock)
#   WA-03    TestCompare (go/engine/jacquard), A4: Jacquard answers as the model does for a Set and a row of str, a
#            component declared with Pointers, which no engine accepts
#   WA-03p   plant: Jacquard's check pass accepts a Set of a Pointers component (engine/jacquard/engine.go; TestCompare)
#   WA-04    FuzzCompare (go/engine/jacquard), A8: the seed corpus (seeds 1 to 4) of the fuzzed seam sim
#   WA-05    TestReadAllocs (go/internal/llm), A5: Turn.Has of a resident component, a step of Turn.Iter and a step of
#            Billed.Iter allocate 0 times, on the model and on Jacquard
#   WA-05p   plant: the generated has lends nil to the engine (internal/llm/llm_gen.go; TestReadAllocs, case model)
#   WA-06    TestRun, cases mode and name (go/cmd/gen), A6: an error of package gen is printed with one "gen: "
#   WA-06p   plant: cmd/gen prefixes an error of ParseMode again (cmd/gen/main.go; TestRun, case mode)
#   WA-07    FuzzParse (go/internal/gen), A8: the seed corpus (testdata catalogs, the llm catalog, minimal)
#   WA-08    TestErrorCode (go/sqlite), A6, repointed in rung 26: an error of Hydrate, as of a view, under an
#            exclusive lock matches store.ErrBusy (the contract no longer names Code() int)
#   WA-08p   plant: an error of an open connection is a fmt error again (sqlite/cconn.go; TestErrorCode)
#   WA-09    TestHydrateRowAllocs (go/sqlite), A9: a row of a hydration is read at 0 allocations
#   WA-09p   plant: each row's value is a new copy (sqlite/cconn.go; TestHydrateRowAllocs)
#   WA-10    retired in rung 26: FuzzDecodeDeed moved to ecd as FuzzDecodeOps (V26-24); the id stays reserved
#   WA-11    TestParseTraceparent (go/ecr), A6: a version above 00 reads the first four fields and anything after a
#            dash that follows the flags
#   WA-11p   plant: every version is held to exactly four fields (ecr/trace.go; TestParseTraceparent)
#   WA-12    TestCheck (go/rt), A4 before the commit: the runtime's check refuses a Set of a component with Pointers,
#            of any length and of its Size, with ErrOp, as every engine does, so no deed an engine refuses commits (E7)
#   WA-12p   plant: the check accepts a Set of a component with Pointers of its Size (rt/check.go; TestCheck)
#
# wa25_plant id expect mod pkg test case file sedexpr: copies /w/go to a temporary directory, applies the one-line sed
# to go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy. The copy is
# the whole of /w/go, since go/ecr replaces the main module and go/sqlite by directories of the copy. KILLED: the test
# failed in its case (the whole test when case is empty), and the observed text names its first failing line.
# SURVIVED: it passed, or failed in another case only. CNM: the sed did not change exactly one line, the file or a
# module was missing, the test panicked, or the test did not run, which includes a mutant that does not compile.
wa25_plant() {
  wa25_id=$1 wa25_ex=$2 wa25_mod=$3 wa25_pkg=$4 wa25_test=$5 wa25_case=$6 wa25_file=$7 wa25_sed=$8
  sel "$wa25_id" wa25 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$wa25_id" "$wa25_ex" "go not on PATH" CNM; return 0; fi
  wa25_name=$wa25_test
  if [ -n "$wa25_case" ]; then wa25_name=$wa25_test/$wa25_case; fi
  wa25_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$wa25_pd/go"
  wa25_f=$wa25_pd/go/$wa25_file
  if [ ! -f "$wa25_f" ]; then
    say "$wa25_id" "$wa25_ex" "go/$wa25_file is absent" CNM
    rm -rf "$wa25_pd"
    return 0
  fi
  cp "$wa25_f" "$wa25_pd/orig.go"
  sed -i "$wa25_sed" "$wa25_f"
  wa25_n=$(diff "$wa25_pd/orig.go" "$wa25_f" | grep -c '^>')
  if [ "$wa25_n" -ne 1 ]; then
    say "$wa25_id" "$wa25_ex" "the sed changed $wa25_n lines of go/$wa25_file, want 1" CNM
  else
    wa25_log=/tmp/rows/$wa25_id.log
    (cd "$wa25_pd/go/$wa25_mod" && go test -count=1 -v -timeout 900s -run "^$wa25_test\$" "$wa25_pkg" >"$wa25_log" 2>&1)
    wa25_rc=$?
    if offline "$wa25_log"; then say "$wa25_id" "$wa25_ex" "module not found" CNM
    elif grep -q '^panic:' "$wa25_log"; then
      say "$wa25_id" "$wa25_ex" "rc=$wa25_rc, $wa25_test panicked: $(why_of "$wa25_log")" CNM
    elif grep -q -E "^ *--- FAIL: $wa25_name " "$wa25_log"; then
      say "$wa25_id" "$wa25_ex" "rc=$wa25_rc, $wa25_name FAIL: $(why_of "$wa25_log")" KILLED
    elif grep -q "^--- FAIL: $wa25_test " "$wa25_log"; then
      say "$wa25_id" "$wa25_ex" "rc=$wa25_rc, $wa25_test FAIL, but not in $wa25_name" SURVIVED
    elif [ $wa25_rc -eq 0 ] && grep -q "^--- PASS: $wa25_test " "$wa25_log"; then
      say "$wa25_id" "$wa25_ex" "rc=0, $wa25_test PASS" SURVIVED
    else say "$wa25_id" "$wa25_ex" "rc=$wa25_rc, the test did not run" CNM; head_of "$wa25_log" 8; fi
  fi
  rm -rf "$wa25_pd"
}

go_row WA-01 wa25 "TestNewColDef rc=0" /w/go test -run '^TestNewColDef$' ./engine/jacquard/
wa25_plant WA-01p "TestNewColDef fails on the plant" . ./engine/jacquard/ TestNewColDef "" engine/jacquard/column.go \
  's/^func newColDef(t reflect\.Type) colDef { return colDef{typ: t, pointers: hasPointers(t)} }$/func newColDef(t reflect.Type) colDef { return colDef{typ: t} }/'
go_row WA-02 wa25 "TestJ5PHydrateClock rc=0" /w/go test -run '^TestJ5PHydrateClock$' ./engine/jacquard/
wa25_plant WA-02p "TestJ5PHydrateClock fails on the plant" . ./engine/jacquard/ TestJ5PHydrateClock "" \
  engine/jacquard/hydrate.go 's/^\(\t*\)en\.onFree(ki, e\.index)$/\1_, _ = ki, e/'
go_row WA-03 wa25 "TestCompare rc=0" /w/go test -run '^TestCompare$' ./engine/jacquard/
wa25_plant WA-03p "TestCompare fails on the plant" . ./engine/jacquard/ TestCompare "" engine/jacquard/engine.go \
  's/^\(\t*\)case !cd\.tag && cd\.noBytes:$/\1case false \&\& cd.noBytes:/'
go_row WA-04 wa25 "FuzzCompare seeds rc=0" /w/go test -run '^FuzzCompare$' ./engine/jacquard/
go_row WA-05 wa25 "TestReadAllocs rc=0" /w/go test -run '^TestReadAllocs$' ./internal/llm/
wa25_plant WA-05p "TestReadAllocs/model fails on the plant" . ./internal/llm/ TestReadAllocs model internal/llm/llm_gen.go \
  's/^\(\t*\)_, err := e\.Get(id, c, a\[:0\])$/\1_, err := e.Get(id, c, nil)/'
go_row WA-06 wa25 "TestRun/mode and TestRun/name rc=0" /w/go test -run '^TestRun$/^(mode|name)$' ./cmd/gen/
wa25_plant WA-06p "TestRun/mode fails on the plant" . ./cmd/gen/ TestRun mode cmd/gen/main.go \
  's#^\(\t*\)fmt\.Fprintln(stderr, err) // the errors of package gen carry the prefix "gen: "$#\1fmt.Fprintf(stderr, "gen: %v\\n", err)#'
go_row WA-07 wa25 "FuzzParse seeds rc=0" /w/go test -run '^FuzzParse$' ./internal/gen/
go_row WA-08 wa25 "TestErrorCode rc=0" /w/go/sqlite test -run '^TestErrorCode$' .
wa25_plant WA-08p "TestErrorCode fails on the plant" sqlite . TestErrorCode "" sqlite/cconn.go \
  's/^\(\t*\)return &cError{code: int(rc), msg: libc\.GoString(sqlite3\.Xsqlite3_errmsg(c\.tls, c\.db))}$/\1return fmt.Errorf("%s (%d)", libc.GoString(sqlite3.Xsqlite3_errmsg(c.tls, c.db)), rc)/'
go_row WA-09 wa25 "TestHydrateRowAllocs rc=0" /w/go/sqlite test -run '^TestHydrateRowAllocs$' .
wa25_plant WA-09p "TestHydrateRowAllocs fails on the plant" sqlite . TestHydrateRowAllocs "" sqlite/cconn.go \
  's/^\(\t*\)s\.val = append(s\.val\[:0\], s\.c\.blob(s\.stmt, 2)\.\.\.)$/\1s.val = append([]byte(nil), s.c.blob(s.stmt, 2)...)/'
# WA-10 retired in rung 26: FuzzDecodeDeed moved to ecd as FuzzDecodeOps (V26-24)
go_row WA-11 wa25 "TestParseTraceparent rc=0" /w/go/ecr test -run '^TestParseTraceparent$' .
wa25_plant WA-11p "TestParseTraceparent fails on the plant" ecr . TestParseTraceparent "" ecr/trace.go \
  's/^\(\t*\)if f\[0\] == "00" && len(f) != 4 {$/\1if len(f) != 4 {/'
go_row WA-12 wa25 "TestCheck rc=0" /w/go test -run '^TestCheck$' ./rt/
wa25_plant WA-12p "TestCheck fails on the plant" . ./rt/ TestCheck "" rt/check.go \
  's/^\(\t*\)case def\.Form != ecd\.Tag && def\.Pointers:$/\1case false:/'
