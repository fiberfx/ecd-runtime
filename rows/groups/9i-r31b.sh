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
