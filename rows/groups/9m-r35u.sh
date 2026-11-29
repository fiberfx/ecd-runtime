# Group r35u of Entity Component Runtime: rung 35, car U, story 67. sqlite.Upgrade, and ecr.UpgradeStore over it,
# opens a store owned and moves one of user version 2 (go/v0.10.x) to version 3 first, under one hold of the store's
# lock from the read of the old file to the return of the owned store. The old file's -shm and -wal files, then the
# file itself (last), take the backup's names "<path>.v2.bak-shm", "<path>.v2.bak-wal" and "<path>.v2.bak", so a crash
# never leaves a file beside a log that is not its own; a move stopped after the file's rename (the path, its -wal and
# -shm missing, the backup and "<path>.rebuild" there) is finished by the next Upgrade, and any other mix is refused
# naming the files. Rebuild and Upgrade share one helper, rebuildTo, under the lock each holds. The name 9m sorts after
# 9l-r34.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies say, sel, offline,
# head_of, count, why_of, go_row and HAVE_GO.
#
#   R35-U0   gofmt -l (go): no file that car U changed needs formatting
#   R35-U1   TestUpgrade/R35-U1 (go/sqlite) passes: a store of version 2 upgrades, owned (a second Open answers
#            ErrHeld), From 2, Seq 2, the backup byte-identical to the old file, every deed's eid, seq, ord, trace,
#            span and commit time read back, a new store id, one history row of cause rebuild with no parent
#            and only "<path>.lock" of the lock files beside it; the backup with its -wal file answers the whole log
#   R35-U1p  plant: the backup's rename skipped, so the rebuilt store replaces the old file (sqlite/upgrade.go; U1)
#   R35-U2   TestUpgrade/R35-U2 passes: a store of version 3 opens as it is, From 3, the same store id, nothing renamed
#   R35-U3   TestUpgrade/R35-U3 passes: while the store's lock is held (a store of version 2, a store of version 3
#            that an Open holds), Upgrade answers ErrHeld naming the store and renames nothing
#   R35-U3p  plant: Upgrade takes no lock (sqlite/upgrade.go; U3)
#   R35-U4   TestUpgrade/R35-U4 passes: refusals that rename nothing: a backup, or its -wal or -shm file alone,
#            already there (ErrExist, naming it), user version 1, a SQLite file that is not a store and a file that is
#            not SQLite (ErrSchema), a missing path (no file made, not even the lock file)
#   R35-U4p  plant: the backup's file is not checked before the move (sqlite/upgrade.go; U4)
#   R35-U4q  plant: the backup's -wal file is not checked before the move (sqlite/upgrade.go; U4)
#   R35-U5   TestUpgrade/R35-U5 passes: a move stopped before the swap is finished and opened; the backup alone, and
#            the stopped move with a -wal file at the path's name, answer an error naming the files, nothing changed
#   R35-U5p  plant: recovery's finish of the swap skipped (sqlite/upgrade.go; U5)
#   R35-U6   TestUpgrade/R35-U6 passes: a second Upgrade after a successful one rebuilds nothing, From 3, same store id
#   R35-U7   TestUpgrade/R35-U7 passes, not skipped: an Upgrade through a symlink moves the real file and leaves the
#            symlink naming the store of version 3
#   R35-U10  TestUpgrade/R35-U10 passes: a crash injected before each of the four renames (-shm, -wal, the file, the
#            swap), on a store with a deed in its -wal file only: the next Upgrade finishes with every deed (k 1, 4)
#            or refuses naming the backup's files (k 2, 3), and never opens a file beside a log not its own
#   R35-U10p plant: the rename order puts the old file before its -shm and -wal files (sqlite/upgrade.go; U10, at k 2,
#            whose next Upgrade finds the path missing beside the old log: the order's fault, not a missing file)
#   R35-U11  TestUpgrade/R35-U11 passes: a store whose deed of seq 2 lives only in its -wal file upgrades to Seq 2,
#            and the backup read through OpenReader with its -wal file answers seq 2 too
#   R35-U12  TestUpgrade/R35-U12 passes: OpenReader of a file that is not SQLite (SQLITE_NOTADB) matches ErrSchema
#   R35-U13  TestUpgrade/R35-U13 passes: an empty store of version 2 upgrades, From 2, Seq 0
#   R35-U14  TestUpgrade/R35-U14 passes: a rename's error that is no crash (k 2, 3, 4) reverses the renames done: the
#            file of version 2 back with its -wal and -shm files, nothing at the backup's names, the next Upgrade whole
#   R35-U14p plant: the reversal is skipped (sqlite/upgrade.go; U14)
#   R35-U15  TestUpgrade/R35-U15 passes: a -wal file that an OpenReader makes at the path's name during the move, before
#            the swap or before the open, is refused naming it, the files left as they are
#   R35-U15p plant: no check of the path's -wal and -shm files before the swap (sqlite/upgrade.go; U15)
#   R35-U16  TestUpgrade/R35-U16 passes: a stopped move whose "<path>.rebuild-wal" is not empty is refused, naming it
#   R35-U16p plant: recovery does not check "<path>.rebuild-wal" (sqlite/upgrade.go; U16)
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

r35u_files="sqlite/upgrade.go sqlite/upgrade_test.go sqlite/upgrade_export_test.go sqlite/rebuild.go sqlite/reader.go
sqlite/errors.go sqlite/store.go sqlite/doc.go sqlite/schema_test.go ecr/ecr.go ecr/upgrade_test.go"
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
  's/{real, bak, false},/{real, real, false},/'
r35u_sub R35-U2 "TestUpgrade/R35-U2 passes: a store of version 3 opens as it is" R35-U2
r35u_sub R35-U3 "TestUpgrade/R35-U3 passes: a held store answers ErrHeld, nothing renamed" R35-U3
r35u_plant R35-U3p "TestUpgrade/R35-U3 fails on the plant" sqlite . TestUpgrade R35-U3 sqlite/upgrade.go \
  's/l, err := lockFile(lockPath(real))/l, err := (*os.File)(nil), error(nil)/'
r35u_sub R35-U4 "TestUpgrade/R35-U4 passes: refusals rename nothing" R35-U4
r35u_plant R35-U4p "TestUpgrade/R35-U4 fails on the plant" sqlite . TestUpgrade R35-U4 sqlite/upgrade.go \
  's/present(bak, bak+"-wal", bak+"-shm")/present(bak+"-wal", bak+"-shm")/'
r35u_plant R35-U4q "TestUpgrade/R35-U4 fails on the plant" sqlite . TestUpgrade R35-U4 sqlite/upgrade.go \
  's/present(bak, bak+"-wal", bak+"-shm")/present(bak, bak+"-shm")/'
r35u_sub R35-U5 "TestUpgrade/R35-U5 passes: a stopped move is finished, other mixes are named" R35-U5
r35u_plant R35-U5p "TestUpgrade/R35-U5 fails on the plant" sqlite . TestUpgrade R35-U5 sqlite/upgrade.go \
  's/if err := upgradeRename(tmp, real); err != nil {/if err := error(nil); err != nil {/'
r35u_sub R35-U6 "TestUpgrade/R35-U6 passes: a second Upgrade rebuilds nothing" R35-U6
r35u_sub R35-U7 "TestUpgrade/R35-U7 passes, not skipped: an Upgrade through a symlink moves the real file" R35-U7
r35u_sub R35-U10 "TestUpgrade/R35-U10 passes: a crash at each rename is finished or named" R35-U10
r35u_plant R35-U10p "TestUpgrade/R35-U10 fails on the plant" sqlite . TestUpgrade R35-U10 sqlite/upgrade.go \
  's/order := \[\.\.\.\]int{0, 1, 2, 3}/order := [...]int{2, 0, 1, 3}/'
r35u_sub R35-U11 "TestUpgrade/R35-U11 passes: deeds in the -wal file only are kept, in the store and the backup" R35-U11
r35u_sub R35-U12 "TestUpgrade/R35-U12 passes: OpenReader of a file that is not SQLite matches ErrSchema" R35-U12
r35u_sub R35-U13 "TestUpgrade/R35-U13 passes: an empty store of version 2 upgrades at seq 0" R35-U13
r35u_sub R35-U14 "TestUpgrade/R35-U14 passes: a rename's error reverses the renames done" R35-U14
r35u_plant R35-U14p "TestUpgrade/R35-U14 fails on the plant" sqlite . TestUpgrade R35-U14 sqlite/upgrade.go \
  's/for j := len(done) - 1; j >= 0; j-- {/for j := -1; j >= 0; j-- {/'
r35u_sub R35-U15 "TestUpgrade/R35-U15 passes: a -wal file made during the move is refused" R35-U15
r35u_plant R35-U15p "TestUpgrade/R35-U15 fails on the plant" sqlite . TestUpgrade R35-U15 sqlite/upgrade.go \
  's/if st\.from == tmp {/if st.from == "" {/'
r35u_sub R35-U16 "TestUpgrade/R35-U16 passes: a rebuilt store with a -wal file is not finished" R35-U16
r35u_plant R35-U16p "TestUpgrade/R35-U16 fails on the plant" sqlite . TestUpgrade R35-U16 sqlite/upgrade.go \
  's/ || !emptyLog(tmp+"-wal") {/ {/'

go_row R35-U8 r35u "TestRebuild rc=0" /w/go/sqlite test -run '^TestRebuild$' .
go_row R35-U9 r35u "TestOpenHeld rc=0" /w/go/ecr test -run '^TestOpenHeld$' .
