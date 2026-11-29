# Group r34 of Entity Component Runtime: rung 34 (VS) of the Valkey lane, RUL-0440 item 5 and RUL-0439. The seam's
# Commit contract admits a commit whose outcome the store cannot confirm: store.ErrUnconfirmed, under which the deeds
# may have committed, every deed answers ecd.Unknown and the store refuses every later Commit until it is reopened;
# go/store/mem never answers it, and ecr aliases it as ecr.ErrUnconfirmed. The suite's row ST-22 checks ownership at
# open for every store that has a second open (storetest.Options.Second): a second open of a held store answers
# ErrHeld, and the store opens again after Close. The name 9l sorts after 9k-r31d.sh and before 9z-in43.sh. Sourced
# by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   R34-00   gofmt -l (go): no file that car VS changed needs formatting
#   R34-01   TestConformance/ST-22 (go/sqlite): passes, not skipped: a second sqlite.Open of a held store answers
#            ErrHeld, the holder then commits, and Reopen opens it again at its seq and holds it
#   R34-01p  plant: the lock is taken shared, so a second open of a held store succeeds (sqlite/lock_unix.go; ST-22)
#   R34-01m  TestConformance/ST-22 (go/store/mem): skipped, its message "not applicable: no second open"
#   R34-02   not built: go/sqlite at 853ab01 has no L08 path (no poisoned handle after an unconfirmed COMMIT), so no
#            error of it can match store.ErrUnconfirmed yet; the Director's to rule
#   R34-03   TestOpenHeld (go/ecr): the alias table holds ErrUnconfirmed beside the other sentinels of package store
#   R34-03p  plant: ecr's alias holds store.ErrClosed, not store.ErrUnconfirmed (ecr/reader.go; TestOpenHeld)
#
# r34_plant id expect mod pkg test case file sedexpr: as f31_plant in 9h-f31.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r34_plant() {
  r34_id=$1 r34_ex=$2 r34_mod=$3 r34_pkg=$4 r34_test=$5 r34_case=$6 r34_file=$7 r34_sed=$8
  sel "$r34_id" r34 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r34_id" "$r34_ex" "go not on PATH" CNM; return 0; fi
  r34_name=$r34_test
  if [ -n "$r34_case" ]; then r34_name=$r34_test/$r34_case; fi
  r34_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r34_pd/go"
  r34_f=$r34_pd/go/$r34_file
  if [ ! -f "$r34_f" ]; then
    say "$r34_id" "$r34_ex" "go/$r34_file is absent" CNM
    rm -rf "$r34_pd"
    return 0
  fi
  cp "$r34_f" "$r34_pd/orig.go"
  sed -i "$r34_sed" "$r34_f"
  r34_n=$(diff "$r34_pd/orig.go" "$r34_f" | grep -c '^>')
  if [ "$r34_n" -ne 1 ]; then
    say "$r34_id" "$r34_ex" "the sed changed $r34_n lines of go/$r34_file, want 1" CNM
  else
    r34_log=/tmp/rows/$r34_id.log
    (cd "$r34_pd/go/$r34_mod" && go test -count=1 -v -timeout 900s -run "^$r34_test\$" "$r34_pkg" >"$r34_log" 2>&1)
    r34_rc=$?
    if offline "$r34_log"; then say "$r34_id" "$r34_ex" "module not found" CNM
    elif grep -q '^panic:' "$r34_log"; then
      say "$r34_id" "$r34_ex" "rc=$r34_rc, $r34_test panicked: $(why_of "$r34_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r34_name " "$r34_log"; then
      say "$r34_id" "$r34_ex" "rc=$r34_rc, $r34_name FAIL: $(why_of "$r34_log")" KILLED
    elif grep -q "^--- FAIL: $r34_test " "$r34_log"; then
      say "$r34_id" "$r34_ex" "rc=$r34_rc, $r34_test FAIL, but not in $r34_name" SURVIVED
    elif [ $r34_rc -eq 0 ] && grep -q "^--- PASS: $r34_test " "$r34_log"; then
      say "$r34_id" "$r34_ex" "rc=0, $r34_test PASS" SURVIVED
    else say "$r34_id" "$r34_ex" "rc=$r34_rc, the test did not run" CNM; head_of "$r34_log" 8; fi
  fi
  rm -rf "$r34_pd"
}

r34_files="store/store.go store/doc.go store/mem/doc.go store/mem/conformance_test.go store/storetest/storetest.go
store/storetest/own.go sqlite/conformance_test.go ecr/reader.go ecr/reader_test.go"
if sel R34-00 r34; then
  if [ $HAVE_GO -eq 0 ]; then say R34-00 "gofmt -l of car VS's files lists no file" "go not on PATH" CNM
  else
    r34_fmt=$(cd /w/go && gofmt -l $r34_files 2>&1)
    r34_rc=$?
    if [ $r34_rc -ne 0 ]; then say R34-00 "gofmt -l of car VS's files lists no file" "rc=$r34_rc: $(echo $r34_fmt)" CNM
    elif [ -z "$r34_fmt" ]; then say R34-00 "gofmt -l of car VS's files lists no file" "none listed" PASS
    else say R34-00 "gofmt -l of car VS's files lists no file" "listed: $(echo $r34_fmt)" FAIL; fi
  fi
fi

# r34_sub id expect dir case verdict: runs TestConformance/case in module directory dir and says PASS when the
# subtest's verdict line is verdict (PASS or SKIP) and, for SKIP, the log says "not applicable: no second open". A
# go_row would pass a skipped subtest, since its parent passes.
r34_sub() {
  r34_sid=$1 r34_sex=$2 r34_dir=$3 r34_case=$4 r34_want=$5
  sel "$r34_sid" r34 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r34_sid" "$r34_sex" "go not on PATH" CNM; return 0; fi
  r34_log=/tmp/rows/$r34_sid.log
  (cd "$r34_dir" && go test -count=1 -v -timeout 900s -run "^TestConformance\$/^$r34_case\$" . >"$r34_log" 2>&1)
  r34_rc=$?
  if offline "$r34_log"; then say "$r34_sid" "$r34_sex" "module not found" CNM
  elif [ $r34_rc -ne 0 ]; then say "$r34_sid" "$r34_sex" "rc=$r34_rc: $(why_of "$r34_log")" FAIL
  elif ! grep -q "^ *--- $r34_want: TestConformance/$r34_case " "$r34_log"; then
    say "$r34_sid" "$r34_sex" "rc=0, TestConformance/$r34_case not $r34_want" FAIL; head_of "$r34_log" 8
  elif [ "$r34_want" = SKIP ] && ! grep -q 'not applicable: no second open' "$r34_log"; then
    say "$r34_sid" "$r34_sex" "rc=0, skipped without the words \"not applicable: no second open\"" FAIL
  else say "$r34_sid" "$r34_sex" "rc=0, TestConformance/$r34_case $r34_want" PASS; fi
}

r34_sub R34-01 "TestConformance/ST-22 of go/sqlite passes" /w/go/sqlite ST-22 PASS
r34_plant R34-01p "TestConformance/ST-22 of go/sqlite fails on the plant" sqlite . TestConformance ST-22 \
  sqlite/lock_unix.go 's/syscall\.LOCK_EX|syscall\.LOCK_NB/syscall.LOCK_SH|syscall.LOCK_NB/'
r34_sub R34-01m "TestConformance/ST-22 of go/store/mem skips, not applicable" /w/go/store/mem ST-22 SKIP

go_row R34-03 r34 "TestOpenHeld rc=0" /w/go/ecr test -run '^TestOpenHeld$' .
r34_plant R34-03p "TestOpenHeld fails on the plant" ecr . TestOpenHeld "" ecr/reader.go \
  's/ErrUnconfirmed = store\.ErrUnconfirmed/ErrUnconfirmed = store.ErrClosed/'
