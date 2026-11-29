# Group r31d of Entity Component Runtime: rung 31, car D, the host and the runtime (audit items B3, B4, B7 and B8; the
# contract is the rung 31 design, section 1's go/rt and go/ecr). Host.Engine() returns the EngineReader, Host.Load and
# Host.Evict read Touched entities through and drop them and refuse an All kind with ErrAllKind, Runtime.Pending()
# returns []Held in flush order and Host.Close builds its ErrPending text from it, Buffer.SetSpan replaces Span, and
# every exported name of package ecr has a doc of its own. The name 9k sorts after 9g-r30.sh and before 9z-in43.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   R31-D0   gofmt -l (go): no file that car D changed needs formatting
#   R31-Dv   go vet ./rt/ (go) and go vet . (go/ecr): both vet-clean
#   R31-12   TestHostEngineReader (go/ecr): (*Host).Engine returns EngineReader
#   R31-12p  plant: Engine returns the whole Engine (ecr/ecr.go)
#   R31-13   TestHostLoad (go/ecr): Load of Touched ids of two kinds after a reopen makes each resident at the store's
#            seq; an id of an All kind answers ErrAllKind and one of an undeclared kind ErrKind, nothing resident
#   R31-13p  plant: the All guard of Load and Evict is dropped (ecr/ecr.go)
#   R31-18   TestHostEvict (go/ecr): Evict of resident Touched ids makes the next Get miss and Load restores them; an
#            id of an All kind answers ErrAllKind and that kind keeps every entity
#   R31-18p  plant: the All guard of Load and Evict is dropped (ecr/ecr.go; TestHostEvict)
#   R31-14   TestPending (go/rt): each buffer with records, in flush order, with its count; nil after Flush; an empty
#            buffer is not listed (replaces RF-09rp)
#   R31-14p  plant: Pending counts 1 record for each buffer (rt/rt.go)
#   R31-15   TestClosePending (go/ecr): Close with records answers ErrPending naming each system with its count; Close
#            after a flush or a Discard closes (replaces RF-09p)
#   R31-15p  plant: Close ignores Pending (ecr/ecr.go)
#   R31-16   TestBufferSpan/R31-16 (go/rt): SetSpan sets both ids on the next deed
#   R31-16p  plant: SetSpan sets the trace id alone (rt/buffer.go)
#   R31-17   TestAliasDocs (go/ecr): go/doc gives every exported name of package ecr a doc of its own
#   R31-17p  plant: the doc of EngineReader loses its name (ecr/ecr.go)
#
# r31d_plant id expect mod pkg test case file sedexpr: as r28_plant in 9f-r28.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r31d_plant() {
  r31d_id=$1 r31d_ex=$2 r31d_mod=$3 r31d_pkg=$4 r31d_test=$5 r31d_case=$6 r31d_file=$7 r31d_sed=$8
  sel "$r31d_id" r31d || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r31d_id" "$r31d_ex" "go not on PATH" CNM; return 0; fi
  r31d_name=$r31d_test
  if [ -n "$r31d_case" ]; then r31d_name=$r31d_test/$r31d_case; fi
  r31d_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r31d_pd/go"
  r31d_f=$r31d_pd/go/$r31d_file
  if [ ! -f "$r31d_f" ]; then
    say "$r31d_id" "$r31d_ex" "go/$r31d_file is absent" CNM
    rm -rf "$r31d_pd"
    return 0
  fi
  cp "$r31d_f" "$r31d_pd/orig.go"
  sed -i "$r31d_sed" "$r31d_f"
  r31d_n=$(diff "$r31d_pd/orig.go" "$r31d_f" | grep -c '^>')
  if [ "$r31d_n" -ne 1 ]; then
    say "$r31d_id" "$r31d_ex" "the sed changed $r31d_n lines of go/$r31d_file, want 1" CNM
  else
    r31d_log=/tmp/rows/$r31d_id.log
    (cd "$r31d_pd/go/$r31d_mod" && go test -count=1 -v -timeout 900s -run "^$r31d_test\$" "$r31d_pkg" >"$r31d_log" 2>&1)
    r31d_rc=$?
    if offline "$r31d_log"; then say "$r31d_id" "$r31d_ex" "module not found" CNM
    elif grep -q '^panic:' "$r31d_log"; then
      say "$r31d_id" "$r31d_ex" "rc=$r31d_rc, $r31d_test panicked: $(why_of "$r31d_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r31d_name " "$r31d_log"; then
      say "$r31d_id" "$r31d_ex" "rc=$r31d_rc, $r31d_name FAIL: $(why_of "$r31d_log")" KILLED
    elif grep -q "^--- FAIL: $r31d_test " "$r31d_log"; then
      say "$r31d_id" "$r31d_ex" "rc=$r31d_rc, $r31d_test FAIL, but not in $r31d_name" SURVIVED
    elif [ $r31d_rc -eq 0 ] && grep -q "^--- PASS: $r31d_test " "$r31d_log"; then
      say "$r31d_id" "$r31d_ex" "rc=0, $r31d_test PASS" SURVIVED
    else say "$r31d_id" "$r31d_ex" "rc=$r31d_rc, the test did not run" CNM; head_of "$r31d_log" 8; fi
  fi
  rm -rf "$r31d_pd"
}

r31d_files="rt/rt.go rt/buffer.go rt/pending_test.go rt/span_test.go rt/committed_test.go rt/flush_test.go ecr/ecr.go
ecr/export_test.go ecr/load_test.go ecr/doc_test.go ecr/close_test.go ecr/ecr_test.go ecr/host_test.go
ecr/example_test.go ecr/result_test.go"
if sel R31-D0 r31d; then
  if [ $HAVE_GO -eq 0 ]; then say R31-D0 "gofmt -l of car D's files lists no file" "go not on PATH" CNM
  else
    r31d_fmt=$(cd /w/go && gofmt -l $r31d_files 2>&1)
    r31d_rc=$?
    if [ $r31d_rc -ne 0 ]; then say R31-D0 "gofmt -l of car D's files lists no file" "rc=$r31d_rc: $(echo $r31d_fmt)" CNM
    elif [ -z "$r31d_fmt" ]; then say R31-D0 "gofmt -l of car D's files lists no file" "none listed" PASS
    else say R31-D0 "gofmt -l of car D's files lists no file" "listed: $(echo $r31d_fmt)" FAIL; fi
  fi
fi
go_row R31-Dv r31d "go vet ./rt/ rc=0" /w/go vet ./rt/
go_row R31-Dw r31d "go vet . of go/ecr rc=0" /w/go/ecr vet .

go_row R31-12 r31d "TestHostEngineReader rc=0" /w/go/ecr test -run '^TestHostEngineReader$' .
r31d_plant R31-12p "TestHostEngineReader fails on the plant" ecr . TestHostEngineReader '' ecr/ecr.go \
  's/^func (h \*Host) Engine() EngineReader { return h\.engine }$/func (h *Host) Engine() Engine { return h.engine }/'
go_row R31-13 r31d "TestHostLoad rc=0" /w/go/ecr test -run '^TestHostLoad$' .
r31d_plant R31-13p "TestHostLoad fails on the plant" ecr . TestHostLoad '' ecr/ecr.go \
  's/^\(\t*\)if r == All {$/\1if r == All \&\& false {/'
go_row R31-18 r31d "TestHostEvict rc=0" /w/go/ecr test -run '^TestHostEvict$' .
r31d_plant R31-18p "TestHostEvict fails on the plant" ecr . TestHostEvict '' ecr/ecr.go \
  's/^\(\t*\)if r == All {$/\1if r == All \&\& false {/'
go_row R31-14 r31d "TestPending rc=0" /w/go test -run '^TestPending$' ./rt/
r31d_plant R31-14p "TestPending fails on the plant" . ./rt/ TestPending '' rt/rt.go \
  's/Held{System: name, Records: n}/Held{System: name, Records: 1}/'
go_row R31-15 r31d "TestClosePending rc=0" /w/go/ecr test -run '^TestClosePending$' .
r31d_plant R31-15p "TestClosePending/flush fails on the plant" ecr . TestClosePending flush ecr/ecr.go \
  's/^\(\t*\)if h\.Runtime != nil && len(h\.Pending()) > 0 {$/\1if false \&\& h.Runtime != nil \&\& len(h.Pending()) > 0 {/'
go_row R31-16 r31d "TestBufferSpan/R31-16 rc=0" /w/go test -run '^TestBufferSpan$/^R31-16$' ./rt/
r31d_plant R31-16p "TestBufferSpan/R31-16 fails on the plant" . ./rt/ TestBufferSpan R31-16 rt/buffer.go \
  's/^func (b \*Buffer) SetSpan(t ecd\.TraceID, s ecd\.SpanID) { b\.trace, b\.span = t, s }$/func (b *Buffer) SetSpan(t ecd.TraceID, s ecd.SpanID) { b.trace = t }/'
go_row R31-17 r31d "TestAliasDocs rc=0" /w/go/ecr test -run '^TestAliasDocs$' .
r31d_plant R31-17p "TestAliasDocs fails on the plant" ecr . TestAliasDocs '' ecr/ecr.go \
  's/^\/\/ EngineReader is ecd\.EngineReader: /\/\/ /'
