# Group v26 of Entity Component Runtime: rung 26, the store seam's core (RUL-0434, RUL-0435; the contract is
# specs/ecd_runtime/rungs/ecd_runtime.rung.26.md#contract in the KAN home). Car C0's rows come first: the View over a
# Snapshot, Outcome and the deed codec in ecd, and package store. The cars CR, CS, CG and CE add their rows below. The
# name 9b sorts after 9a-wa25.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies say,
# sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   V26-09   TestView/V26-09 (go/ecd): a view used after its callback returned answers ErrView, and never reaches the
#            snapshot
#   V26-09p  plant: RunView never marks the view done (ecd/view.go)
#   V26-13   TestView/V26-13 (go/ecd): a sentinel returned from the callbacks of RunView, Rows, Scan and Log comes
#            back == itself, never wrapped
#   V26-13p  plant: RunView wraps f's error (ecd/view.go)
#   V26-20   TestViewRows (go/ecd): an eid of another kind is refused before f; the snapshot gets the ids sorted,
#            unique and in a slice of its own
#   V26-20p  plant: the kind check is skipped (ecd/view.go; TestViewRows/another_kind_refused)
#   V26-20q  plant: the ids are sorted backwards (ecd/view.go; TestViewRows/sorted,_unique,_cloned)
#   V26-21   TestViewScan (go/ecd): an after of another kind is refused; the zero after and an after of kind k pass
#   V26-21p  plant: the after check is skipped (ecd/view.go)
#   V26-22   TestViewLog (go/ecd): Log hands the snapshot the caller's after
#   V26-22p  plant: Log skips one seq (ecd/view.go)
#   V26-23   TestDeedCodec (go/ecd): the codec's bytes, a round trip, values that alias the body, a malformed body
#            that matches ErrDeed
#   V26-23p  plant: a value's capacity runs past its length (ecd/deedcodec.go; TestDeedCodec/values_alias_the_body)
#   V26-23q  plant: a malformed body no longer matches ErrDeed (ecd/deedcodec.go; TestDeedCodec/malformed)
#   V26-24   FuzzDecodeOps (go/ecd): the seed corpus of the deed codec
#   V26-25   TestOutcome (go/ecd): Outcome's String
#   V26-25p  plant: Refused prints another word (ecd/outcome.go)
#   V26-26   TestClass and TestSentinels (go/store): Class's String; the sentinels are distinct
#   V26-26p  plant: a class prints in lower case (store/store.go; TestClass)
#   V26-26q  plant: ErrBusy is ErrHeld (store/store.go; TestSentinels)
#
# The rows of the cars CR (go/rt), CS (go/sqlite), CG (the generator and the generated reads) and CE (the facade):
#
#   V26-02   TestFlush/V26-02 (go/rt): a cancel before Commit answers context.Canceled, Pending names the records and
#            the next Flush commits them
#   V26-02p  plant: the kept path empties the buffers (rt/flush.go; case V26-02)
#   V26-02q  plant: a cancel before the resolve step drops the records (rt/flush.go; V26-02/cancelled_before_Flush)
#   V26-02r  plant: the commit step ignores a cancel seen before the call (rt/flush.go;
#            V26-02/cancelled_during_the_build)
#   V26-02s  plant: a Commit error that matches ctx.Err() is dropped (rt/flush.go;
#            V26-02/cancelled_inside_Commit_before_it_commits)
#   V26-04   TestFlush/V26-04 (go/rt): a cancel inside a Commit that committed changes nothing; the engine reaches the seq
#   V26-04p  plant: Flush returns on ctx.Err() after the commit (rt/flush.go; case V26-04)
#   V26-15   go test -tags ecrdebug ./rt/: the tests of go/rt with the owner check built in
#   V26-01   TestView/V26-01 (go/sqlite): Rows, Scan, Log and Body in one view answer at v.Seq() across a commit
#   V26-01p  plant: the view's transaction ends before f runs (sqlite/read.go)
#   V26-03   TestCommit/V26-03 (go/sqlite): a cancelled ctx at Commit answers every outcome Unknown, nothing committed
#   V26-03p  plant: Commit ignores ctx (sqlite/commit.go)
#   V26-05   TestLog/V26-05 (go/sqlite): Log's ms lies between the times around the Commit, equal across one seq
#   V26-05p  plant: ms passed as 0 (sqlite/read.go)
#   V26-06   TestOpen/V26-06 (go/sqlite): no func Migrate; Open refuses user_version 1 with ErrSchema
#   V26-06p  plant: the check accepts version 1 (sqlite/store.go)
#   V26-07   TestBusy/V26-07 (go/sqlite): under an exclusive lock View, Commit and Hydrate match store.ErrBusy
#   V26-07p  plant: the busy Is answers false (sqlite/errors.go)
#   V26-10   TestView/V26-10 (go/sqlite): a View or Hydrate inside a view answers ErrNested
#   V26-10p  plant: the guard always admits (sqlite/store.go)
#   V26-12   TestLog/V26-12 (go/sqlite): a stored time of 0 reads back as ms 0
#   V26-12p  plant: 0 read as a time (sqlite/read.go)
#   V26-13s  TestView/V26-13 (go/sqlite): a sentinel from the callbacks of View, Log, Scan and Rows comes back == itself
#   V26-13sp plant: View wraps f's error (sqlite/read.go)
#   V26-16   TestView/nested-read (go/sqlite): a Body inside a Scan's callback of the same view reads the same seq
#   V26-08   TestRead/V26-08 (go/internal/llm): ReadCnv, ReadCnvOne and Turn.Scan take an *ecd.View and answer at v.Seq()
#   V26-08p  plant: the generated Scan reads from the first eid whatever its after (internal/llm/llm_gen.go)
#   V26-08q  plant: the generated Scan swallows its callback's error (internal/llm/llm_gen.go)
#   V26-08b  TestGet/V26-08 (go/internal/gentest/lesson): a body's Get takes an *ecd.View and answers at v.Seq()
#   V26-08r  plant: Figures.Get reads the lesson text (internal/gentest/lesson/lesson_gen.go)
#   V26-14   TestReadGen/no_seq (go/internal/gen): the generated reads return no seq
#   V26-14p  plant: the generated Scan returns a seq again (internal/gen/emit_scan.go)
#   V26-11   TestOpenContext/V26-11 (go/ecr): ecr.Open with a cancelled ctx fails with context.Canceled, before the
#            engine is built, and a cancel while it hydrates closes the engine and leaves the store open, the caller's,
#            so the next Open succeeds (rung 29: Open takes an opened store)
#   V26-11p  plant: Open drops its ctx check (ecr/ecr.go; V26-11/cancelled_before_Open)
#   V26-11q  plant: a failed Open leaves its engine open (ecr/ecr.go; V26-11/cancelled_while_Open_hydrates; since
#            rung 29 a failed Open leaves the store open, the caller's, and 9e-r29.sh plants that)
#
# v26_plant id expect mod pkg test case file sedexpr: as wa25_plant in 9a-wa25.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
v26_plant() {
  v26_id=$1 v26_ex=$2 v26_mod=$3 v26_pkg=$4 v26_test=$5 v26_case=$6 v26_file=$7 v26_sed=$8
  sel "$v26_id" v26 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$v26_id" "$v26_ex" "go not on PATH" CNM; return 0; fi
  v26_name=$v26_test
  if [ -n "$v26_case" ]; then v26_name=$v26_test/$v26_case; fi
  v26_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$v26_pd/go"
  v26_f=$v26_pd/go/$v26_file
  if [ ! -f "$v26_f" ]; then
    say "$v26_id" "$v26_ex" "go/$v26_file is absent" CNM
    rm -rf "$v26_pd"
    return 0
  fi
  cp "$v26_f" "$v26_pd/orig.go"
  sed -i "$v26_sed" "$v26_f"
  v26_n=$(diff "$v26_pd/orig.go" "$v26_f" | grep -c '^>')
  if [ "$v26_n" -ne 1 ]; then
    say "$v26_id" "$v26_ex" "the sed changed $v26_n lines of go/$v26_file, want 1" CNM
  else
    v26_log=/tmp/rows/$v26_id.log
    (cd "$v26_pd/go/$v26_mod" && go test -count=1 -v -timeout 900s -run "^$v26_test\$" "$v26_pkg" >"$v26_log" 2>&1)
    v26_rc=$?
    if offline "$v26_log"; then say "$v26_id" "$v26_ex" "module not found" CNM
    elif grep -q '^panic:' "$v26_log"; then
      say "$v26_id" "$v26_ex" "rc=$v26_rc, $v26_test panicked: $(why_of "$v26_log")" CNM
    elif grep -q -E "^ *--- FAIL: $v26_name " "$v26_log"; then
      say "$v26_id" "$v26_ex" "rc=$v26_rc, $v26_name FAIL: $(why_of "$v26_log")" KILLED
    elif grep -q "^--- FAIL: $v26_test " "$v26_log"; then
      say "$v26_id" "$v26_ex" "rc=$v26_rc, $v26_test FAIL, but not in $v26_name" SURVIVED
    elif [ $v26_rc -eq 0 ] && grep -q "^--- PASS: $v26_test " "$v26_log"; then
      say "$v26_id" "$v26_ex" "rc=0, $v26_test PASS" SURVIVED
    else say "$v26_id" "$v26_ex" "rc=$v26_rc, the test did not run" CNM; head_of "$v26_log" 8; fi
  fi
  rm -rf "$v26_pd"
}

go_row V26-09 v26 "TestView/V26-09 rc=0" /w/go test -run '^TestView$/^V26-09$' ./ecd/
v26_plant V26-09p "TestView/V26-09 fails on the plant" . ./ecd/ TestView V26-09 ecd/view.go \
  's/^\(\t*\)defer v\.done\.Store(true)$/\1defer v.done.Store(false)/'
go_row V26-13 v26 "TestView/V26-13 rc=0" /w/go test -run '^TestView$/^V26-13$' ./ecd/
v26_plant V26-13p "TestView/V26-13 fails on the plant" . ./ecd/ TestView V26-13 ecd/view.go \
  's/^\treturn f(v)$/\tif err := f(v); err != nil { return fmt.Errorf("%w", err) }; return nil/'
go_row V26-20 v26 "TestViewRows rc=0" /w/go test -run '^TestViewRows$' ./ecd/
v26_plant V26-20p "TestViewRows/another_kind_refused fails on the plant" . ./ecd/ TestViewRows another_kind_refused \
  ecd/view.go 's/^\(\t*\)if KindOf(id) != k {$/\1if false {/'
v26_plant V26-20q "TestViewRows/sorted,_unique,_cloned fails on the plant" . ./ecd/ TestViewRows 'sorted,_unique,_cloned' \
  ecd/view.go 's/return bytes\.Compare(a\[:\], b\[:\])/return bytes.Compare(b[:], a[:])/'
go_row V26-21 v26 "TestViewScan rc=0" /w/go test -run '^TestViewScan$' ./ecd/
v26_plant V26-21p "TestViewScan fails on the plant" . ./ecd/ TestViewScan "" ecd/view.go \
  's/^\(\t*\)if after != (eid\.ID{}) && KindOf(after) != k {$/\1if false {/'
go_row V26-22 v26 "TestViewLog rc=0" /w/go test -run '^TestViewLog$' ./ecd/
v26_plant V26-22p "TestViewLog fails on the plant" . ./ecd/ TestViewLog "" ecd/view.go \
  's/^\(\t*\)return v\.s\.Log(after, f)$/\1return v.s.Log(after+1, f)/'
go_row V26-23 v26 "TestDeedCodec rc=0" /w/go test -run '^TestDeedCodec$' ./ecd/
v26_plant V26-23p "TestDeedCodec/values_alias_the_body fails on the plant" . ./ecd/ TestDeedCodec values_alias_the_body \
  ecd/deedcodec.go 's/^\(\t*\)op\.Value = b\[:n:n\]$/\1op.Value = b[:n]/'
v26_plant V26-23q "TestDeedCodec/malformed fails on the plant" . ./ecd/ TestDeedCodec malformed ecd/deedcodec.go \
  's/fmt\.Errorf("%w: ends inside the op at byte %d", ErrDeed, at)/fmt.Errorf("%v: ends inside the op at byte %d", ErrDeed, at)/'
go_row V26-24 v26 "FuzzDecodeOps seeds rc=0" /w/go test -run '^FuzzDecodeOps$' ./ecd/
go_row V26-25 v26 "TestOutcome rc=0" /w/go test -run '^TestOutcome$' ./ecd/
v26_plant V26-25p "TestOutcome fails on the plant" . ./ecd/ TestOutcome "" ecd/outcome.go \
  's/^\(\t*\)return "refused"$/\1return "refuse"/'
go_row V26-26 v26 "TestClass and TestSentinels rc=0" /w/go test -run '^(TestClass|TestSentinels)$' ./store/
v26_plant V26-26p "TestClass fails on the plant" . ./store/ TestClass "" store/store.go \
  's/return "D" + strconv\.Itoa(int(c))/return "d" + strconv.Itoa(int(c))/'
v26_plant V26-26q "TestSentinels fails on the plant" . ./store/ TestSentinels "" store/store.go \
  's/^\(\t*\)ErrBusy = errors\.New("store: busy")$/\1ErrBusy = ErrHeld/'

# Car CR: go/rt.
go_row V26-02 v26 "TestFlush/V26-02 rc=0" /w/go test -run '^TestFlush$/^V26-02$' ./rt/
v26_plant V26-02p "TestFlush/V26-02 fails on the plant" . ./rt/ TestFlush V26-02 rt/flush.go \
  's/return refusal("kept", bufs, cause)/return dropped(bufs, cause)/'
v26_plant V26-02q "TestFlush/V26-02/cancelled_before_Flush fails on the plant" . ./rt/ TestFlush \
  V26-02/cancelled_before_Flush rt/flush.go 's/return Result{}, kept(bufs, err)/return Result{}, dropped(bufs, err)/'
v26_plant V26-02r "TestFlush/V26-02/cancelled_during_the_build fails on the plant" . ./rt/ TestFlush \
  V26-02/cancelled_during_the_build rt/flush.go 's/if cause := ctx.Err(); cause != nil {/if cause := ctx.Err(); false {/'
v26_plant V26-02s "TestFlush/V26-02/cancelled_inside_Commit_before_it_commits fails on the plant" . ./rt/ TestFlush \
  V26-02/cancelled_inside_Commit_before_it_commits rt/flush.go 's/errors.Is(err, cerr)/errors.Is(err, nil)/'
go_row V26-04 v26 "TestFlush/V26-04 rc=0" /w/go test -run '^TestFlush$/^V26-04$' ./rt/
v26_plant V26-04p "TestFlush/V26-04 fails on the plant" . ./rt/ TestFlush V26-04 rt/flush.go \
  's/return r.apply(seq, deeds, out, sets)/if err := ctx.Err(); err != nil { return Result{}, err }; return r.apply(seq, deeds, out, sets)/'
go_row V26-15 v26 "go test -tags ecrdebug ./rt/ rc=0" /w/go test -tags ecrdebug ./rt/

# Car CS: go/sqlite, a module of its own.
go_row V26-01 v26 "TestView/V26-01 rc=0" /w/go/sqlite test -run '^TestView$/^V26-01$' .
v26_plant V26-01p "TestView/V26-01 fails on the plant" sqlite . TestView V26-01 sqlite/read.go \
  's|defer tx.Rollback() // the reader writes nothing|conn.ExecContext(ctx, "COMMIT"); defer tx.Rollback() // the reader writes nothing|'
go_row V26-03 v26 "TestCommit/V26-03 rc=0" /w/go/sqlite test -run '^TestCommit$/^V26-03$' .
v26_plant V26-03p "TestCommit/V26-03 fails on the plant" sqlite . TestCommit V26-03 sqlite/commit.go \
  's/s.commit(ctx, deeds/s.commit(context.Background(), deeds/'
go_row V26-05 v26 "TestLog/V26-05 rc=0" /w/go/sqlite test -run '^TestLog$/^V26-05$' .
v26_plant V26-05p "TestLog/V26-05 fails on the plant" sqlite . TestLog V26-05 sqlite/read.go \
  's/f(uint64(seq), at.Int64, d)/f(uint64(seq), 0, d)/'
go_row V26-06 v26 "TestOpen/V26-06 rc=0" /w/go/sqlite test -run '^TestOpen$/^V26-06$' .
v26_plant V26-06p "TestOpen/V26-06 fails on the plant" sqlite . TestOpen V26-06 sqlite/store.go \
  's/if v != 2 || mode != "wal" {/if v < 1 || v > 2 || mode != "wal" {/'
go_row V26-07 v26 "TestBusy/V26-07 rc=0" /w/go/sqlite test -run '^TestBusy$/^V26-07$' .
v26_plant V26-07p "TestBusy/V26-07 fails on the plant" sqlite . TestBusy V26-07 sqlite/errors.go \
  's/rc&0xff == sqlite3.SQLITE_BUSY/rc\&0xff == sqlite3.SQLITE_LOCKED/'
go_row V26-10 v26 "TestView/V26-10 rc=0" /w/go/sqlite test -run '^TestView$/^V26-10$' .
v26_plant V26-10p "TestView/V26-10 fails on the plant" sqlite . TestView V26-10 sqlite/store.go \
  's/!s.busy.CompareAndSwap(false, true)/!s.busy.CompareAndSwap(s.busy.Load(), true)/'
go_row V26-12 v26 "TestLog/V26-12 rc=0" /w/go/sqlite test -run '^TestLog$/^V26-12$' .
v26_plant V26-12p "TestLog/V26-12 fails on the plant" sqlite . TestLog V26-12 sqlite/read.go \
  's/f(uint64(seq), at.Int64, d)/f(uint64(seq), at.Int64|1, d)/'
go_row V26-13s v26 "TestView/V26-13 of go/sqlite rc=0" /w/go/sqlite test -run '^TestView$/^V26-13$' .
v26_plant V26-13sp "TestView/V26-13 of go/sqlite fails on the plant" sqlite . TestView V26-13 sqlite/read.go \
  's/return ecd.RunView(&snapshot{tx: tx, seq: seq}, f)/return medium(ecd.RunView(\&snapshot{tx: tx, seq: seq}, f))/'
go_row V26-16 v26 "TestView/nested-read rc=0" /w/go/sqlite test -run '^TestView$/^nested-read$' .

# Car CG: the generator and the generated reads.
go_row V26-08 v26 "TestRead/V26-08 rc=0" /w/go test -run '^TestRead$/^V26-08$' ./internal/llm/
v26_plant V26-08p "TestRead/V26-08 fails on the plant" . ./internal/llm/ TestRead V26-08 internal/llm/llm_gen.go \
  's/return v.Scan(k, c, after, func/return v.Scan(k, c, eid.ID{}, func/'
v26_plant V26-08q "TestRead/V26-08 fails on the plant" . ./internal/llm/ TestRead V26-08 internal/llm/llm_gen.go \
  's/if err := f(r.Entity, x); err != nil {/if err := f(r.Entity, x); err != nil \&\& false {/'
go_row V26-08b v26 "TestGet/V26-08 rc=0" /w/go test -run '^TestGet$/^V26-08$' ./internal/gentest/lesson/
v26_plant V26-08r "TestGet/V26-08 fails on the plant" . ./internal/gentest/lesson/ TestGet V26-08 \
  internal/gentest/lesson/lesson_gen.go 's/return v.Body(id, CIDFigures, nil)/return v.Body(id, CIDLessonText, nil)/'
go_row V26-14 v26 "TestReadGen/no_seq rc=0" /w/go test -run '^TestReadGen$/^no_seq$' ./internal/gen/
v26_plant V26-14p "TestReadGen/no_seq fails on the plant" . ./internal/gen/ TestReadGen no_seq internal/gen/emit_scan.go \
  's/", val ", typ, ") error) error {/", val ", typ, ") error) (seq uint64, err error) {/'

# Car CE: the facade, a module of its own.
go_row V26-11 v26 "TestOpenContext/V26-11 rc=0" /w/go/ecr test -run '^TestOpenContext$/^V26-11$' .
v26_plant V26-11p "TestOpenContext/V26-11/cancelled_before_Open fails on the plant" ecr . TestOpenContext \
  V26-11/cancelled_before_Open ecr/ecr.go 's/^\(\t*\)if err := ctx\.Err(); err != nil {$/\1if err := ctx.Err(); false \&\& err != nil {/'
v26_plant V26-11q "TestOpenContext/V26-11/cancelled_while_Open_hydrates fails on the plant" ecr . TestOpenContext \
  V26-11/cancelled_while_Open_hydrates ecr/ecr.go 's/^\(\t*\)h := &Host{engine: e}$/\1h := \&Host{}/'
