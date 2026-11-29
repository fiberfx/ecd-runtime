# Group r35l of Entity Component Runtime: rung 35, car L, story 56's A3: contract row L08 in go/sqlite, under
# RUL-0440 item 5 and RUL-0439 item 6. A COMMIT that fails (go/sqlite/commit.go, the seam commitTx) answers every deed
# ecd.Unknown and an error that matches store.ErrUnconfirmed beside what it matched before, and poisons the store:
# every later Commit and CommitAt answers Unknown and ErrUnconfirmed before any SQL until a new Open, whose view
# settles each deed by its eid. An error before the COMMIT rolls back and poisons nothing. The rows R35-L1 and R35-L1p
# are the R34-02 that rung 34 planned and did not build. The name 9n sorts after 9m-r35u.sh and before 9z-in43.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   R35-L0   gofmt -l (go): no file that car L changed needs formatting
#   R35-L1   TestUnconfirmedCommit/R35-L1 (go/sqlite): passes: a COMMIT that fails (injected through commitTx, rolled
#            back) answers seq 0, every deed Unknown and an error that matches store.ErrUnconfirmed and the COMMIT's
#   R35-L1p  plant: the COMMIT's error wraps ErrUnconfirmed with %v, not %w (sqlite/commit.go; R35-L1)
#   R35-L2   TestUnconfirmedCommit/R35-L2 (go/sqlite): passes: after it, with the real COMMIT put back, a Commit and a
#            CommitAt each answer seq 0, Unknown and an error that matches ErrUnconfirmed and says "poisoned" and
#            "reopened", and the log of the store opened again holds no deed
#   R35-L2p  plant: the poison flag is never set (sqlite/commit.go; R35-L2)
#   R35-L2q  plant: commitIf's poisoned check is never true (sqlite/commit.go; R35-L2)
#   R35-L3   TestUnconfirmedCommit/R35-L3 (go/sqlite): passes: after Close, a new Open is not poisoned and commits; its
#            view settles the deed by its eid: absent when the COMMIT rolled back, at seq 2 when it committed before
#            the error, and the deed before it at seq 1
#   R35-L4   TestUnconfirmedCommit/R35-L4 (go/sqlite): passes: a ctx done before BEGIN, a CommitAt at the wrong seq, a
#            ctx done inside commitTx before tx.Commit (database/sql answers ctx's error or sql.ErrTxDone and sends no
#            COMMIT) and a statement's error (a TEMP trigger's RAISE) each match no ErrUnconfirmed, and the next Commit
#            commits
#   R35-L4p  plant: every error of the transaction poisons, not only the COMMIT's (sqlite/commit.go; R35-L4)
#   R35-L4q  plant: every error of commitTx counts as sent, a COMMIT that database/sql did not send included
#            (sqlite/commit.go; R35-L4)
#   R35-L5   not built: go/ecr's tests cannot reach commitTx, an unexported variable of go/sqlite, so no ecr test sees
#            ErrUnconfirmed from SQLite; the alias itself is R34-03
#
# SQLite's D2 against RUL-0439 item 6, each target and the row at this rung that measures it; the census read every
# group of rows/groups and the tests of go/sqlite at 8d1bf44 for a kill, a crash, a torn or a partial seq, and a cut
# -wal. No row is said for a target: CNM below is a gap of the batch, the Director's to rule.
#
#   R35-D2a  D1: a kill of the store's process after N acknowledged commits loses none: CNM. LK-02 (TestLockRelease)
#            SIGKILLs a child that holds the store and committed nothing (N = 0); SQ-11 (TestFlushReopen) reopens after
#            a clean Close only
#   R35-D2b  D1: a kill leaves no part of a seq: CNM. No row kills the process inside a commit
#   R35-D2c  Committed only after the medium's own fsync evidence for that commit, on the same connection: SQ-14
#            (TestL24Conns: the writer's one connection reads synchronous 2, FULL, and journal_mode wal, so a COMMIT
#            that succeeds has synced that commit's WAL frames) and R35-L1 (a COMMIT that fails never answers
#            Committed). The fsync itself is not observed, as RUL-0439 allows ("the D2 claim rests on that
#            evidence"); darwin's fullfsync is not run on the box
#   R35-D2d  a commit whose evidence is missing or short answers Unknown and poisons the handle: R35-L1, R35-L2. On
#            SQLite the evidence is the COMMIT's answer, whole or missing; it has no short count, as WAITAOF has
#   R35-D2e  a read-back after the reopen settles each deed: R35-L3
#   R35-D2f  a medium cut inside the last commit reloads whole seqs only: CNM. No row cuts the -wal inside the last
#            commit's frames and opens the store again
#
# r35l_plant id expect mod pkg test case file sedexpr: as r34_plant in 9l-r34.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r35l_plant() {
  r35l_id=$1 r35l_ex=$2 r35l_mod=$3 r35l_pkg=$4 r35l_test=$5 r35l_case=$6 r35l_file=$7 r35l_sed=$8
  sel "$r35l_id" r35l || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35l_id" "$r35l_ex" "go not on PATH" CNM; return 0; fi
  r35l_name=$r35l_test
  if [ -n "$r35l_case" ]; then r35l_name=$r35l_test/$r35l_case; fi
  r35l_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r35l_pd/go"
  r35l_f=$r35l_pd/go/$r35l_file
  if [ ! -f "$r35l_f" ]; then
    say "$r35l_id" "$r35l_ex" "go/$r35l_file is absent" CNM
    rm -rf "$r35l_pd"
    return 0
  fi
  cp "$r35l_f" "$r35l_pd/orig.go"
  sed -i "$r35l_sed" "$r35l_f"
  r35l_n=$(diff "$r35l_pd/orig.go" "$r35l_f" | grep -c '^>')
  if [ "$r35l_n" -ne 1 ]; then
    say "$r35l_id" "$r35l_ex" "the sed changed $r35l_n lines of go/$r35l_file, want 1" CNM
  else
    r35l_log=/tmp/rows/$r35l_id.log
    (cd "$r35l_pd/go/$r35l_mod" && go test -count=1 -v -timeout 900s -run "^$r35l_test\$" "$r35l_pkg" >"$r35l_log" 2>&1)
    r35l_rc=$?
    if offline "$r35l_log"; then say "$r35l_id" "$r35l_ex" "module not found" CNM
    elif grep -q '^panic:' "$r35l_log"; then
      say "$r35l_id" "$r35l_ex" "rc=$r35l_rc, $r35l_test panicked: $(why_of "$r35l_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r35l_name " "$r35l_log"; then
      say "$r35l_id" "$r35l_ex" "rc=$r35l_rc, $r35l_name FAIL: $(why_of "$r35l_log")" KILLED
    elif grep -q "^--- FAIL: $r35l_test " "$r35l_log"; then
      say "$r35l_id" "$r35l_ex" "rc=$r35l_rc, $r35l_test FAIL, but not in $r35l_name" SURVIVED
    elif [ $r35l_rc -eq 0 ] && grep -q "^--- PASS: $r35l_test " "$r35l_log"; then
      say "$r35l_id" "$r35l_ex" "rc=0, $r35l_test PASS" SURVIVED
    else say "$r35l_id" "$r35l_ex" "rc=$r35l_rc, the test did not run" CNM; head_of "$r35l_log" 8; fi
  fi
  rm -rf "$r35l_pd"
}

r35l_files="sqlite/commit.go sqlite/store.go sqlite/doc.go sqlite/l08_test.go"
if sel R35-L0 r35l; then
  if [ $HAVE_GO -eq 0 ]; then say R35-L0 "gofmt -l of car L's files lists no file" "go not on PATH" CNM
  else
    r35l_fmt=$(cd /w/go && gofmt -l $r35l_files 2>&1)
    r35l_rc=$?
    if [ $r35l_rc -ne 0 ]; then say R35-L0 "gofmt -l of car L's files lists no file" "rc=$r35l_rc: $(echo $r35l_fmt)" CNM
    elif [ -z "$r35l_fmt" ]; then say R35-L0 "gofmt -l of car L's files lists no file" "none listed" PASS
    else say R35-L0 "gofmt -l of car L's files lists no file" "listed: $(echo $r35l_fmt)" FAIL; fi
  fi
fi

# r35l_sub id expect case: runs TestUnconfirmedCommit/case in go/sqlite and says PASS only when the subtest's own
# verdict line is PASS. A go_row would pass a skipped subtest, or one that did not run, since its parent passes.
r35l_sub() {
  r35l_sid=$1 r35l_sex=$2 r35l_case=$3
  sel "$r35l_sid" r35l || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r35l_sid" "$r35l_sex" "go not on PATH" CNM; return 0; fi
  r35l_log=/tmp/rows/$r35l_sid.log
  (cd /w/go/sqlite && go test -count=1 -v -timeout 900s -run "^TestUnconfirmedCommit\$/^$r35l_case\$" . \
    >"$r35l_log" 2>&1)
  r35l_rc=$?
  if offline "$r35l_log"; then say "$r35l_sid" "$r35l_sex" "module not found" CNM
  elif [ $r35l_rc -ne 0 ]; then say "$r35l_sid" "$r35l_sex" "rc=$r35l_rc: $(why_of "$r35l_log")" FAIL
  elif ! grep -q "^ *--- PASS: TestUnconfirmedCommit/$r35l_case " "$r35l_log"; then
    say "$r35l_sid" "$r35l_sex" "rc=0, TestUnconfirmedCommit/$r35l_case not PASS" FAIL; head_of "$r35l_log" 8
  else say "$r35l_sid" "$r35l_sex" "rc=0, TestUnconfirmedCommit/$r35l_case PASS" PASS; fi
}

r35l_sub R35-L1 "TestUnconfirmedCommit/R35-L1 of go/sqlite passes" R35-L1
r35l_plant R35-L1p "TestUnconfirmedCommit/R35-L1 fails on the plant" sqlite . TestUnconfirmedCommit R35-L1 \
  sqlite/commit.go 's/%w: %w", store\.ErrUnconfirmed, err)/%v: %w", store.ErrUnconfirmed, err)/'
r35l_sub R35-L2 "TestUnconfirmedCommit/R35-L2 of go/sqlite passes" R35-L2
r35l_plant R35-L2p "TestUnconfirmedCommit/R35-L2 fails on the plant" sqlite . TestUnconfirmedCommit R35-L2 \
  sqlite/commit.go 's/s\.poisoned\.Store(true)/s.poisoned.Store(false)/'
r35l_plant R35-L2q "TestUnconfirmedCommit/R35-L2 fails on the plant" sqlite . TestUnconfirmedCommit R35-L2 \
  sqlite/commit.go 's/if s\.poisoned\.Load() {/if false {/'
r35l_sub R35-L3 "TestUnconfirmedCommit/R35-L3 of go/sqlite passes" R35-L3
r35l_sub R35-L4 "TestUnconfirmedCommit/R35-L4 of go/sqlite passes" R35-L4
r35l_plant R35-L4p "TestUnconfirmedCommit/R35-L4 fails on the plant" sqlite . TestUnconfirmedCommit R35-L4 \
  sqlite/commit.go 's/if sent {/if sent || err != nil {/'
r35l_plant R35-L4q "TestUnconfirmedCommit/R35-L4 fails on the plant" sqlite . TestUnconfirmedCommit R35-L4 \
  sqlite/commit.go 's/return 0, !unsent(ctx, err), err/return 0, true, err/'
