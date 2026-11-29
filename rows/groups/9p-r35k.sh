# Group r35k of Entity Component Runtime: rung 35, car K, RUL-0439 item 6. D2 is D1's rows plus more; car L's census
# found three of its targets could-not-measure at 8d1bf44, which go/sqlite/d2_test.go measures: a SIGKILL of the owner
# process after N acknowledged commits loses none (D2a, of D1), a SIGKILL while it commits leaves no part of a seq
# (D2b, of D1), and a medium cut inside the last commit's frames of the -wal reloads whole seqs only (D2f). Power loss
# is not measured: the D2 claim rests on WAL with synchronous FULL, whose pragmas row SQ-14 reads. The name 9p sorts
# after 9n-r35l.sh and 9o-r37b.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies
# say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   R35-K0    gofmt -l (go): go/sqlite/d2_test.go needs no formatting
#   R35-K1    TestD2KillAcked/R35-K1 (go/sqlite): passes, not skipped: a child process creates the store, commits 20
#             transactions of 5 deeds, acknowledging each once Commit returned, and is SIGKILLed with the store open;
#             sqlite.Open answers the seqs 1 to k whole, each with its deeds byte for byte, k at or above the last ack
#   R35-K1p   plant: the store's seq must exceed the last acknowledged seq (sqlite/d2_test.go; R35-K1)
#   R35-K2    TestD2KillMidCommit/R35-K2 (go/sqlite): passes, not skipped: in 3 rounds a child commits without end,
#             5 deeds a transaction, and is SIGKILLed 1 to 20 ms after its first ack; sqlite.Open answers the seqs 1 to
#             k, contiguous, each with all its 5 deeds byte for byte, k at or above the last ack
#   R35-K2p   plant: each seq must hold 4 deeds, not 5 (sqlite/d2_test.go; R35-K2)
#   R35-K3    TestD2CutWAL/R35-K3 (go/sqlite): passes: the file and -wal of an open store of 10 commits, copied
#             without the -shm, the -wal cut half-way through the page of the last commit's commit frame, open with
#             sqlite.Open to the seqs 1 to 9 whole, exactly: the -wal holds 10 commit frames, no padded copy
#   R35-K3p   plant: the reloaded seq must be 10, which a cut inside the last commit cannot give (sqlite/d2_test.go;
#             R35-K3)
#   R35-K3b   TestD2CutWAL/R35-K3b (go/sqlite): passes: the same copy, cut half-way through the first of the last
#             commit's several frames (a body of 28 KiB), opens to the seqs 1 to 9 whole, exactly
#   R35-K3bp  plant: the reloaded seq must be 10 (sqlite/d2_test.go; R35-K3b)
#
# r35k_plant id expect mod pkg test case file sedexpr: as r34_plant in 9l-r34.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r35k_plant() {
  r35k_id=$1 r35k_ex=$2 r35k_mod=$3 r35k_pkg=$4 r35k_test=$5 r35k_case=$6 r35k_file=$7 r35k_sed=$8
  sel "$r35k_id" r35k || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35k_id" "$r35k_ex" "go not on PATH" CNM; return 0; fi
  r35k_name=$r35k_test
  if [ -n "$r35k_case" ]; then r35k_name=$r35k_test/$r35k_case; fi
  r35k_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r35k_pd/go"
  r35k_f=$r35k_pd/go/$r35k_file
  if [ ! -f "$r35k_f" ]; then
    say "$r35k_id" "$r35k_ex" "go/$r35k_file is absent" CNM
    rm -rf "$r35k_pd"
    return 0
  fi
  cp "$r35k_f" "$r35k_pd/orig.go"
  sed -i "$r35k_sed" "$r35k_f"
  r35k_n=$(diff "$r35k_pd/orig.go" "$r35k_f" | grep -c '^>')
  if [ "$r35k_n" -ne 1 ]; then
    say "$r35k_id" "$r35k_ex" "the sed changed $r35k_n lines of go/$r35k_file, want 1" CNM
  else
    r35k_log=/tmp/rows/$r35k_id.log
    (cd "$r35k_pd/go/$r35k_mod" && go test -count=1 -v -timeout 900s -run "^$r35k_test\$" "$r35k_pkg" >"$r35k_log" 2>&1)
    r35k_rc=$?
    if offline "$r35k_log"; then say "$r35k_id" "$r35k_ex" "module not found" CNM
    elif grep -q '^panic:' "$r35k_log"; then
      say "$r35k_id" "$r35k_ex" "rc=$r35k_rc, $r35k_test panicked: $(why_of "$r35k_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r35k_name " "$r35k_log"; then
      say "$r35k_id" "$r35k_ex" "rc=$r35k_rc, $r35k_name FAIL: $(why_of "$r35k_log")" KILLED
    elif grep -q "^--- FAIL: $r35k_test " "$r35k_log"; then
      say "$r35k_id" "$r35k_ex" "rc=$r35k_rc, $r35k_test FAIL, but not in $r35k_name" SURVIVED
    elif [ $r35k_rc -eq 0 ] && grep -q "^--- PASS: $r35k_test " "$r35k_log"; then
      say "$r35k_id" "$r35k_ex" "rc=0, $r35k_test PASS" SURVIVED
    else say "$r35k_id" "$r35k_ex" "rc=$r35k_rc, the test did not run" CNM; head_of "$r35k_log" 8; fi
  fi
  rm -rf "$r35k_pd"
}

if sel R35-K0 r35k; then
  if [ $HAVE_GO -eq 0 ]; then say R35-K0 "gofmt -l of go/sqlite/d2_test.go lists no file" "go not on PATH" CNM
  else
    r35k_fmt=$(cd /w/go && gofmt -l sqlite/d2_test.go 2>&1)
    r35k_rc=$?
    if [ $r35k_rc -ne 0 ]; then say R35-K0 "gofmt -l of go/sqlite/d2_test.go lists no file" "rc=$r35k_rc: $(echo $r35k_fmt)" CNM
    elif [ -z "$r35k_fmt" ]; then say R35-K0 "gofmt -l of go/sqlite/d2_test.go lists no file" "none listed" PASS
    else say R35-K0 "gofmt -l of go/sqlite/d2_test.go lists no file" "listed: $(echo $r35k_fmt)" FAIL; fi
  fi
fi

# r35k_sub id expect test case: runs test/case of go/sqlite and says PASS only when the subtest's own verdict line is
# PASS. A go_row would pass a skipped subtest, since its parent passes; here a SKIP is a FAIL.
r35k_sub() {
  r35k_sid=$1 r35k_sex=$2 r35k_test=$3 r35k_case=$4
  sel "$r35k_sid" r35k || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35k_sid" "$r35k_sex" "go not on PATH" CNM; return 0; fi
  r35k_log=/tmp/rows/$r35k_sid.log
  (cd /w/go/sqlite && go test -count=1 -v -timeout 900s -run "^$r35k_test\$/^$r35k_case\$" . >"$r35k_log" 2>&1)
  r35k_rc=$?
  if offline "$r35k_log"; then say "$r35k_sid" "$r35k_sex" "module not found" CNM
  elif [ $r35k_rc -ne 0 ]; then say "$r35k_sid" "$r35k_sex" "rc=$r35k_rc: $(why_of "$r35k_log")" FAIL
  elif ! grep -q "^ *--- PASS: $r35k_test/$r35k_case " "$r35k_log"; then
    say "$r35k_sid" "$r35k_sex" "rc=0, $r35k_test/$r35k_case not PASS" FAIL; head_of "$r35k_log" 8
  else say "$r35k_sid" "$r35k_sex" "rc=0, $r35k_test/$r35k_case PASS" PASS; fi
}

r35k_sub R35-K1 "TestD2KillAcked/R35-K1 passes: no acknowledged commit is lost to a SIGKILL" TestD2KillAcked R35-K1
r35k_plant R35-K1p "TestD2KillAcked/R35-K1 fails on the plant" sqlite . TestD2KillAcked R35-K1 \
  sqlite/d2_test.go 's/if k < acked {/if k < acked+1 {/'
r35k_sub R35-K2 "TestD2KillMidCommit/R35-K2 passes: a SIGKILL while committing leaves whole seqs" \
  TestD2KillMidCommit R35-K2
r35k_plant R35-K2p "TestD2KillMidCommit/R35-K2 fails on the plant" sqlite . TestD2KillMidCommit R35-K2 \
  sqlite/d2_test.go 's/reopened, d2Per, /reopened, d2Per-1, /'
r35k_sub R35-K3 "TestD2CutWAL/R35-K3 passes: a cut in the last commit frame reloads whole seqs" TestD2CutWAL R35-K3
r35k_plant R35-K3p "TestD2CutWAL/R35-K3 fails on the plant" sqlite . TestD2CutWAL R35-K3 \
  sqlite/d2_test.go 's/if k != n-1 {/if k != n {/'
r35k_sub R35-K3b "TestD2CutWAL/R35-K3b passes: a cut in an earlier frame of the last commit reloads whole seqs" \
  TestD2CutWAL R35-K3b
r35k_plant R35-K3bp "TestD2CutWAL/R35-K3b fails on the plant" sqlite . TestD2CutWAL R35-K3b \
  sqlite/d2_test.go 's/if k+1 != n {/if k != n {/'
