# Group r35u of Entity Component Runtime: rung 35, car U, story 67. sqlite.Upgrade, and ecr.UpgradeStore over it,
# opens a store owned and moves one of user version 2 (go/v0.10.x) to version 3 first, under one hold of the store's
# lock from the read of the old file to the return of the owned store: the old file is kept whole at
# "<path>.v2.bak", the rebuilt store takes the path, and a move stopped after the backup's rename is finished by the
# next Upgrade. Rebuild and Upgrade share one helper, rebuildTo, under the lock each holds. The name 9m sorts after
# 9l-r34.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies say, sel, offline,
# head_of, count, why_of, go_row and HAVE_GO.
#
#   R35-U0   gofmt -l (go): no file that car U changed needs formatting
#   R35-U1   TestUpgrade/R35-U1 (go/sqlite) passes: a store of version 2 upgrades, owned (a second Open answers
#            ErrHeld), From 2, Seq 2, the backup byte-identical to the old file, every deed's eid, seq, ord, trace,
#            span and commit time read back, a new store id, one history row of cause rebuild with no parent
#   R35-U1p  plant: the backup's rename skipped, so the rebuilt store replaces the old file (sqlite/upgrade.go; U1)
#   R35-U2   TestUpgrade/R35-U2 passes: a store of version 3 opens as it is, From 3, the same store id, nothing renamed
#   R35-U3   TestUpgrade/R35-U3 passes: while the store's lock is held (a store of version 2, a store of version 3
#            that an Open holds), Upgrade answers ErrHeld naming the store and renames nothing
#   R35-U3p  plant: Upgrade takes no lock (sqlite/upgrade.go; U3)
#   R35-U4   TestUpgrade/R35-U4 passes: refusals that rename nothing: a backup already there (ErrExist), user version
#            1 and a SQLite file that is not a store (ErrSchema), a file that is not SQLite, a missing path (no file
#            made, not even the lock file)
#   R35-U4p  plant: the up-front refusal of a backup already there removed (sqlite/upgrade.go; U4)
#   R35-U5   TestUpgrade/R35-U5 passes: the path missing, the backup and a whole "<path>.rebuild" (a crash after the
#            backup's rename) are finished and opened; the backup alone answers an error naming both, nothing changed
#   R35-U5p  plant: recovery's finish of the swap skipped (sqlite/upgrade.go; U5)
#   R35-U6   TestUpgrade/R35-U6 passes: a second Upgrade after a successful one rebuilds nothing, From 3, same store id
#   R35-U7   TestUpgrade/R35-U7 passes, not skipped: an Upgrade through a symlink moves the real file and leaves the
#            symlink naming the store of version 3
#   R35-U8   TestRebuild (go/sqlite) rc=0: sqlite.Rebuild's rows R30-05 to R30-09s hold over the shared helper
#   R35-U9   TestOpenHeld (go/ecr) rc=0: the facade's test files compile, ecr.UpgradeStore among them, typed as
#            sqlite.Upgrade over ecr's aliases (go/ecr/upgrade_test.go)
#
# r35u_plant id expect mod pkg test case file sedexpr: as r34_plant in 9l-r34.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r35u_plant() {
  r35u_id=$1 r35u_ex=$2 r35u_mod=$3 r35u_pkg=$4 r35u_test=$5 r35u_case=$6 r35u_file=$7 r35u_sed=$8
  sel "$r35u_id" r35u || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35u_id" "$r35u_ex" "go not on PATH" CNM; return 0; fi
  r35u_name=$r35u_test
  if [ -n "$r35u_case" ]; then r35u_name=$r35u_test/$r35u_case; fi
  r35u_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r35u_pd/go"
  r35u_f=$r35u_pd/go/$r35u_file
  if [ ! -f "$r35u_f" ]; then
    say "$r35u_id" "$r35u_ex" "go/$r35u_file is absent" CNM
    rm -rf "$r35u_pd"
    return 0
  fi
  cp "$r35u_f" "$r35u_pd/orig.go"
  sed -i "$r35u_sed" "$r35u_f"
  r35u_n=$(diff "$r35u_pd/orig.go" "$r35u_f" | grep -c '^>')
  if [ "$r35u_n" -ne 1 ]; then
    say "$r35u_id" "$r35u_ex" "the sed changed $r35u_n lines of go/$r35u_file, want 1" CNM
  else
    r35u_log=/tmp/rows/$r35u_id.log
    (cd "$r35u_pd/go/$r35u_mod" && go test -count=1 -v -timeout 900s -run "^$r35u_test\$" "$r35u_pkg" >"$r35u_log" 2>&1)
    r35u_rc=$?
    if offline "$r35u_log"; then say "$r35u_id" "$r35u_ex" "module not found" CNM
    elif grep -q '^panic:' "$r35u_log"; then
      say "$r35u_id" "$r35u_ex" "rc=$r35u_rc, $r35u_test panicked: $(why_of "$r35u_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r35u_name " "$r35u_log"; then
      say "$r35u_id" "$r35u_ex" "rc=$r35u_rc, $r35u_name FAIL: $(why_of "$r35u_log")" KILLED
    elif grep -q "^--- FAIL: $r35u_test " "$r35u_log"; then
      say "$r35u_id" "$r35u_ex" "rc=$r35u_rc, $r35u_test FAIL, but not in $r35u_name" SURVIVED
    elif [ $r35u_rc -eq 0 ] && grep -q "^--- PASS: $r35u_test " "$r35u_log"; then
      say "$r35u_id" "$r35u_ex" "rc=0, $r35u_test PASS" SURVIVED
    else say "$r35u_id" "$r35u_ex" "rc=$r35u_rc, the test did not run" CNM; head_of "$r35u_log" 8; fi
  fi
  rm -rf "$r35u_pd"
}

r35u_files="sqlite/upgrade.go sqlite/upgrade_test.go sqlite/upgrade_export_test.go sqlite/rebuild.go ecr/ecr.go
ecr/upgrade_test.go"
if sel R35-U0 r35u; then
  if [ $HAVE_GO -eq 0 ]; then say R35-U0 "gofmt -l of car U's files lists no file" "go not on PATH" CNM
  else
    r35u_fmt=$(cd /w/go && gofmt -l $r35u_files 2>&1)
    r35u_rc=$?
    if [ $r35u_rc -ne 0 ]; then say R35-U0 "gofmt -l of car U's files lists no file" "rc=$r35u_rc: $(echo $r35u_fmt)" CNM
    elif [ -z "$r35u_fmt" ]; then say R35-U0 "gofmt -l of car U's files lists no file" "none listed" PASS
    else say R35-U0 "gofmt -l of car U's files lists no file" "listed: $(echo $r35u_fmt)" FAIL; fi
  fi
fi

# r35u_sub id expect case: runs TestUpgrade/case in go/sqlite and says PASS only when the subtest's own verdict line
# is PASS. A go_row would pass a skipped subtest, since its parent passes.
r35u_sub() {
  r35u_sid=$1 r35u_sex=$2 r35u_case=$3
  sel "$r35u_sid" r35u || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35u_sid" "$r35u_sex" "go not on PATH" CNM; return 0; fi
  r35u_log=/tmp/rows/$r35u_sid.log
  (cd /w/go/sqlite && go test -count=1 -v -timeout 900s -run "^TestUpgrade\$/^$r35u_case\$" . >"$r35u_log" 2>&1)
  r35u_rc=$?
  if offline "$r35u_log"; then say "$r35u_sid" "$r35u_sex" "module not found" CNM
  elif [ $r35u_rc -ne 0 ]; then say "$r35u_sid" "$r35u_sex" "rc=$r35u_rc: $(why_of "$r35u_log")" FAIL
  elif ! grep -q "^ *--- PASS: TestUpgrade/$r35u_case " "$r35u_log"; then
    say "$r35u_sid" "$r35u_sex" "rc=0, TestUpgrade/$r35u_case did not pass (skipped or not run)" FAIL
    head_of "$r35u_log" 8
  else say "$r35u_sid" "$r35u_sex" "rc=0, TestUpgrade/$r35u_case PASS" PASS; fi
}

r35u_sub R35-U1 "TestUpgrade/R35-U1 passes: a store of version 2 upgrades, owned, the backup whole" R35-U1
r35u_plant R35-U1p "TestUpgrade/R35-U1 fails on the plant" sqlite . TestUpgrade R35-U1 sqlite/upgrade.go \
  's/if err := os\.Rename(real, bak); err != nil {/if err := error(nil); err != nil {/'
r35u_sub R35-U2 "TestUpgrade/R35-U2 passes: a store of version 3 opens as it is" R35-U2
r35u_sub R35-U3 "TestUpgrade/R35-U3 passes: a held store answers ErrHeld, nothing renamed" R35-U3
r35u_plant R35-U3p "TestUpgrade/R35-U3 fails on the plant" sqlite . TestUpgrade R35-U3 sqlite/upgrade.go \
  's/l, err := lockFile(lockPath(real))/l, err := (*os.File)(nil), error(nil)/'
r35u_sub R35-U4 "TestUpgrade/R35-U4 passes: refusals rename nothing" R35-U4
r35u_plant R35-U4p "TestUpgrade/R35-U4 fails on the plant" sqlite . TestUpgrade R35-U4 sqlite/upgrade.go \
  's/absent("upgrade", bak); err != nil {/absent("upgrade", bak); err == errors.ErrUnsupported {/'
r35u_sub R35-U5 "TestUpgrade/R35-U5 passes: a stopped move is finished, a backup alone is named" R35-U5
r35u_plant R35-U5p "TestUpgrade/R35-U5 fails on the plant" sqlite . TestUpgrade R35-U5 sqlite/upgrade.go \
  's/if err := finish(real); err != nil {/if err := error(nil); err != nil {/'
r35u_sub R35-U6 "TestUpgrade/R35-U6 passes: a second Upgrade rebuilds nothing" R35-U6
r35u_sub R35-U7 "TestUpgrade/R35-U7 passes, not skipped: an Upgrade through a symlink moves the real file" R35-U7

go_row R35-U8 r35u "TestRebuild rc=0" /w/go/sqlite test -run '^TestRebuild$' .
go_row R35-U9 r35u "TestOpenHeld rc=0" /w/go/ecr test -run '^TestOpenHeld$' .
