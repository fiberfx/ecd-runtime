# Group f31 of Entity Component Runtime: rung 31, car F, mx-team's trial finding against 6c74f22: a rebuild's
# refusals that a consumer can match and read. store.ErrReplay is matched when the destination answers a replayed deed
# other than ecd.Committed (store.Rebuild, sqlite.Rebuild and ecr.Rebuild, aliased as ecr.ErrReplay), and the ErrSeq
# refusal of CommitAt says, in the same words in go/store/mem and go/sqlite, which seq is missing, that the seq is
# already committed, or that no transaction has seq 0. The suite's row ST-10 holds the words on both stores. The name
# 9h sorts after 9g-r30.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies say, sel,
# offline, head_of, count, why_of, go_row and HAVE_GO. The checks of the words in go/store/mem's TestCommitAtSeq (M27-04
# in row M27-00, 9d-r27.sh) and go/sqlite's TestCommitAt (row CA-01, 98-st44.sh) run in their own groups' rows.
#
#   F31-00   gofmt -l (go): no file that car F changed needs formatting
#   F31-0v   go vet ./store/... (go): package store, mem and the suite are vet-clean
#   F31-0s   go vet . (go/sqlite): package sqlite is vet-clean
#   F31-0e   go vet . (go/ecr): package ecr is vet-clean
#   F31-01   TestRebuild/F31-01 (go/store): on mem, a gap at seq 2 answers ErrSeq and says "seq 2 is missing", a
#            destination at seq 1 says "seq 1 is already committed", and a refused deed answers ErrReplay, not ErrSeq
#   F31-01p  plant: Rebuild wraps ErrReplay with %v, not %w (store/rebuild.go; F31-01)
#   F31-01q  plant: mem's refusal says "is absent" for a missing seq (store/mem/mem.go; F31-01)
#   F31-02   TestRebuildFacade/F31-02 (go/ecr): a source with a hole at seq 3 is refused with ecr.ErrSeq and "seq 3 is
#            missing", and nothing is at the path or at its .rebuild file
#   F31-02p  plant: SQLite's refusal says "is absent" for a missing seq (sqlite/commit.go; F31-02)
#   F31-03   TestRebuildFacade/F31-03 (go/ecr): a source whose seq 3 repeats the deed of seq 1 is refused with
#            ecr.ErrReplay, not ecr.ErrSeq, and nothing is at the path or at its .rebuild file
#   F31-03p  plant: Rebuild wraps ErrReplay with %v, not %w (store/rebuild.go; F31-03)
#   F31-04   TestConformance (go/store/mem): ST-01 to ST-20 on mem, ST-10 with the words of each refusal
#   F31-04p  plant: mem's refusal says "is absent" for a missing seq (store/mem/mem.go; ST-10)
#   F31-04q  plant: mem's refusal says "is committed" for a committed seq (store/mem/mem.go; ST-10)
#   F31-05   TestConformance (go/sqlite): ST-01 to ST-20 on SQLite, ST-10 with the words of each refusal
#   F31-05p  plant: SQLite's refusal says "is absent" for a missing seq (sqlite/commit.go; ST-10)
#
# f31_plant id expect mod pkg test case file sedexpr: as r30_plant in 9g-r30.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
f31_plant() {
  f31_id=$1 f31_ex=$2 f31_mod=$3 f31_pkg=$4 f31_test=$5 f31_case=$6 f31_file=$7 f31_sed=$8
  sel "$f31_id" f31 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$f31_id" "$f31_ex" "go not on PATH" CNM; return 0; fi
  f31_name=$f31_test
  if [ -n "$f31_case" ]; then f31_name=$f31_test/$f31_case; fi
  f31_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$f31_pd/go"
  f31_f=$f31_pd/go/$f31_file
  if [ ! -f "$f31_f" ]; then
    say "$f31_id" "$f31_ex" "go/$f31_file is absent" CNM
    rm -rf "$f31_pd"
    return 0
  fi
  cp "$f31_f" "$f31_pd/orig.go"
  sed -i "$f31_sed" "$f31_f"
  f31_n=$(diff "$f31_pd/orig.go" "$f31_f" | grep -c '^>')
  if [ "$f31_n" -ne 1 ]; then
    say "$f31_id" "$f31_ex" "the sed changed $f31_n lines of go/$f31_file, want 1" CNM
  else
    f31_log=/tmp/rows/$f31_id.log
    (cd "$f31_pd/go/$f31_mod" && go test -count=1 -v -timeout 900s -run "^$f31_test\$" "$f31_pkg" >"$f31_log" 2>&1)
    f31_rc=$?
    if offline "$f31_log"; then say "$f31_id" "$f31_ex" "module not found" CNM
    elif grep -q '^panic:' "$f31_log"; then
      say "$f31_id" "$f31_ex" "rc=$f31_rc, $f31_test panicked: $(why_of "$f31_log")" CNM
    elif grep -q -E "^ *--- FAIL: $f31_name " "$f31_log"; then
      say "$f31_id" "$f31_ex" "rc=$f31_rc, $f31_name FAIL: $(why_of "$f31_log")" KILLED
    elif grep -q "^--- FAIL: $f31_test " "$f31_log"; then
      say "$f31_id" "$f31_ex" "rc=$f31_rc, $f31_test FAIL, but not in $f31_name" SURVIVED
    elif [ $f31_rc -eq 0 ] && grep -q "^--- PASS: $f31_test " "$f31_log"; then
      say "$f31_id" "$f31_ex" "rc=0, $f31_test PASS" SURVIVED
    else say "$f31_id" "$f31_ex" "rc=$f31_rc, the test did not run" CNM; head_of "$f31_log" 8; fi
  fi
  rm -rf "$f31_pd"
}

f31_files="store/store.go store/rebuild.go store/rebuild_test.go store/mem/mem.go store/mem/mem_test.go
store/storetest/commit.go sqlite/commit.go sqlite/guard_test.go ecr/reader.go ecr/rebuild_test.go"
if sel F31-00 f31; then
  if [ $HAVE_GO -eq 0 ]; then say F31-00 "gofmt -l of car F's files lists no file" "go not on PATH" CNM
  else
    f31_fmt=$(cd /w/go && gofmt -l $f31_files 2>&1)
    f31_rc=$?
    if [ $f31_rc -ne 0 ]; then say F31-00 "gofmt -l of car F's files lists no file" "rc=$f31_rc: $(echo $f31_fmt)" CNM
    elif [ -z "$f31_fmt" ]; then say F31-00 "gofmt -l of car F's files lists no file" "none listed" PASS
    else say F31-00 "gofmt -l of car F's files lists no file" "listed: $(echo $f31_fmt)" FAIL; fi
  fi
fi
go_row F31-0v f31 "go vet ./store/... rc=0" /w/go vet ./store/...
go_row F31-0s f31 "go vet of go/sqlite rc=0" /w/go/sqlite vet .
go_row F31-0e f31 "go vet of go/ecr rc=0" /w/go/ecr vet .

go_row F31-01 f31 "TestRebuild/F31-01 rc=0" /w/go test -run '^TestRebuild$/^F31-01$' ./store/
f31_plant F31-01p "TestRebuild/F31-01 fails on the plant" . ./store/ TestRebuild F31-01 store/rebuild.go \
  's/answered %v, not Committed: %w/answered %v, not Committed: %v/'
f31_plant F31-01q "TestRebuild/F31-01 fails on the plant" . ./store/ TestRebuild F31-01 store/mem/mem.go \
  's/: seq %d is missing, /: seq %d is absent, /'
go_row F31-02 f31 "TestRebuildFacade/F31-02 rc=0" /w/go/ecr test -run '^TestRebuildFacade$/^F31-02$' .
f31_plant F31-02p "TestRebuildFacade/F31-02 fails on the plant" ecr . TestRebuildFacade F31-02 sqlite/commit.go \
  's/: seq %d is missing, /: seq %d is absent, /'
go_row F31-03 f31 "TestRebuildFacade/F31-03 rc=0" /w/go/ecr test -run '^TestRebuildFacade$/^F31-03$' .
f31_plant F31-03p "TestRebuildFacade/F31-03 fails on the plant" ecr . TestRebuildFacade F31-03 store/rebuild.go \
  's/answered %v, not Committed: %w/answered %v, not Committed: %v/'

go_row F31-04 f31 "TestConformance of go/store/mem rc=0" /w/go test -run '^TestConformance$' ./store/mem/
f31_plant F31-04p "TestConformance/ST-10 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-10 \
  store/mem/mem.go 's/: seq %d is missing, /: seq %d is absent, /'
f31_plant F31-04q "TestConformance/ST-10 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-10 \
  store/mem/mem.go 's/: seq %d is already committed, /: seq %d is committed, /'
go_row F31-05 f31 "TestConformance of go/sqlite rc=0" /w/go/sqlite test -run '^TestConformance$' .
f31_plant F31-05p "TestConformance/ST-10 of go/sqlite fails on the plant" sqlite . TestConformance ST-10 \
  sqlite/commit.go 's/: seq %d is missing, /: seq %d is absent, /'
