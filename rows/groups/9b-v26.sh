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
