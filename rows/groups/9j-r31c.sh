# Group r31c of Entity Component Runtime: rung 31, car C, the generator (audit B5, S5 and the generated side of B4;
# the contract is the rung 31 design, section 1's "Generated code" and decisions 8 to 10). The generated handles and
# declared queries have exported types (<Comp>Handle, <Query>Query), Iter is All(e EngineReader) and keeps its error
# result, no handle or query has a CID or QID method, the codes and System are typed constants, every generated
# function of two or more results names them, every one that takes an engine takes an EngineReader, and the handle of
# an eid-typed component has SetRef. The checker refuses a catalog whose names make another handle's or query's type.
# The name 9j sorts after 9i-r31b.sh and before 9k-r31d.sh and 9z-in43.sh. Sourced by the rows harness from /w; the
# harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   R31-0f   gofmt -l (go): no file that car C changed needs formatting
#   R31-0v   go vet (go) of the generator, the command and the generated packages of the main module
#   R31-0w   go vet (go/ecr) of the generated packages of go/ecr
#   R31-0t   go test (go) of the generator, the command and the generated packages of the main module: every test,
#            those that car C moved from Iter, CID() and QID() among them
#   R31-0u   go test (go/ecr) of go/ecr/internal/lesson and go/ecr/internal/llm: every test
#   R31-09   TestGolden and TestHandleNames (go/internal/gen): the five committed generated files equal Generate's
#            output in both modes; TitleHandle, TitledQuery, All(e EngineReader) with its error result, no CID() or
#            QID() method, named results; a component or query whose name makes another's type is refused
#   R31-09p  plant: the handle type is unexported again (internal/gen/emit_handle.go; TestHandleNames, case core)
#   R31-09q  plant: All is written as Iter (internal/gen/emit_iter.go; TestHandleNames, case core)
#   R31-09r  plant: the type of a declared query is not held (internal/gen/check.go; TestHandleNames, case query)
#   R31-09s  plant: the type of a handle is not held (internal/gen/check.go; TestHandleNames, case handle)
#   R31-10   TestCodeGen (go/internal/gen) and TestCodeConst (go/internal/gentest/lesson, go/ecr/internal/lesson): each
#            generated CodeX and System is a typed constant equal to eid.MustCode of its name
#   R31-10p  plant: the generator writes each code plus one (internal/gen/emit.go; TestCodeGen, case core)
#   R31-11   TestSetRefGen (go/internal/gen) and TestSetRefHost (go/ecr/internal/llm): the eid-typed component's handle,
#            and only it, has SetRef; a flush writes the target's eid, a placeholder's of the same buffer included
#   R31-11p  plant: every component's handle gets SetRef (internal/gen/emit_handle.go; TestSetRefGen, case core)
#   R31-11q  plant: the generated SetRef names r as the target (ecr/internal/llm/llm_gen.go; TestSetRefHost, case model)
#
# r31c_plant id expect mod pkg test case file sedexpr: as r30_plant in 9g-r30.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r31c_plant() {
  r31c_id=$1 r31c_ex=$2 r31c_mod=$3 r31c_pkg=$4 r31c_test=$5 r31c_case=$6 r31c_file=$7 r31c_sed=$8
  sel "$r31c_id" r31c || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r31c_id" "$r31c_ex" "go not on PATH" CNM; return 0; fi
  r31c_name=$r31c_test
  if [ -n "$r31c_case" ]; then r31c_name=$r31c_test/$r31c_case; fi
  r31c_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r31c_pd/go"
  r31c_f=$r31c_pd/go/$r31c_file
  if [ ! -f "$r31c_f" ]; then
    say "$r31c_id" "$r31c_ex" "go/$r31c_file is absent" CNM
    rm -rf "$r31c_pd"
    return 0
  fi
  cp "$r31c_f" "$r31c_pd/orig.go"
  sed -i "$r31c_sed" "$r31c_f"
  r31c_n=$(diff "$r31c_pd/orig.go" "$r31c_f" | grep -c '^>')
  if [ "$r31c_n" -ne 1 ]; then
    say "$r31c_id" "$r31c_ex" "the sed changed $r31c_n lines of go/$r31c_file, want 1" CNM
  else
    r31c_log=/tmp/rows/$r31c_id.log
    (cd "$r31c_pd/go/$r31c_mod" && go test -count=1 -v -timeout 900s -run "^$r31c_test\$" "$r31c_pkg" >"$r31c_log" 2>&1)
    r31c_rc=$?
    if offline "$r31c_log"; then say "$r31c_id" "$r31c_ex" "module not found" CNM
    elif grep -q '^panic:' "$r31c_log"; then
      say "$r31c_id" "$r31c_ex" "rc=$r31c_rc, $r31c_test panicked: $(why_of "$r31c_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r31c_name " "$r31c_log"; then
      say "$r31c_id" "$r31c_ex" "rc=$r31c_rc, $r31c_name FAIL: $(why_of "$r31c_log")" KILLED
    elif grep -q "^--- FAIL: $r31c_test " "$r31c_log"; then
      say "$r31c_id" "$r31c_ex" "rc=$r31c_rc, $r31c_test FAIL, but not in $r31c_name" SURVIVED
    elif [ $r31c_rc -eq 0 ] && grep -q "^--- PASS: $r31c_test " "$r31c_log"; then
      say "$r31c_id" "$r31c_ex" "rc=0, $r31c_test PASS" SURVIVED
    else say "$r31c_id" "$r31c_ex" "rc=$r31c_rc, the test did not run" CNM; head_of "$r31c_log" 8; fi
  fi
  rm -rf "$r31c_pd"
}

# Car C: the generator, the command and the five generated packages with their tests.
r31c_files="internal/gen cmd/gen internal/gentest internal/llm ecr/internal/lesson ecr/internal/llm"
if sel R31-0f r31c; then
  if [ $HAVE_GO -eq 0 ]; then say R31-0f "gofmt -l of car C's files lists no file" "go not on PATH" CNM
  else
    r31c_fmt=$(cd /w/go && gofmt -l $r31c_files 2>&1)
    r31c_rc=$?
    if [ $r31c_rc -ne 0 ]; then say R31-0f "gofmt -l of car C's files lists no file" "rc=$r31c_rc: $(echo $r31c_fmt)" CNM
    elif [ -z "$r31c_fmt" ]; then say R31-0f "gofmt -l of car C's files lists no file" "none listed" PASS
    else say R31-0f "gofmt -l of car C's files lists no file" "listed: $(echo $r31c_fmt)" FAIL; fi
  fi
fi
go_row R31-0v r31c "go vet of the generator and the generated packages rc=0" /w/go vet ./internal/gen/ ./cmd/gen/ ./internal/gentest/... ./internal/llm/
go_row R31-0w r31c "go vet of go/ecr's generated packages rc=0" /w/go/ecr vet ./internal/lesson/ ./internal/llm/
go_row R31-0t r31c "go test of the generator and the generated packages rc=0" /w/go test ./internal/gen/ ./cmd/gen/ ./internal/gentest/... ./internal/llm/
go_row R31-0u r31c "go test of go/ecr's generated packages rc=0" /w/go/ecr test ./internal/lesson/ ./internal/llm/

go_row R31-09 r31c "TestGolden and TestHandleNames rc=0" /w/go test -run '^(TestGolden|TestHandleNames)$' ./internal/gen/
r31c_plant R31-09p "TestHandleNames/core fails on the plant" . ./internal/gen/ TestHandleNames core internal/gen/emit_handle.go \
  's/^func handleName(k \*comp) string { return k\.g + "Handle" }$/func handleName(k *comp) string { return lowerFirst(k.g) + "Handle" }/'
r31c_plant R31-09q "TestHandleNames/core fails on the plant" . ./internal/gen/ TestHandleNames core internal/gen/emit_iter.go \
  's/") All(e "/") Iter(e "/'
r31c_plant R31-09r "TestHandleNames/query fails on the plant" . ./internal/gen/ TestHandleNames query internal/gen/check.go \
  's/\[\]string{"QID" + g, g, g + "Row", g + "Query"} {$/[]string{"QID" + g, g, g + "Row"} {/'
r31c_plant R31-09s "TestHandleNames/handle fails on the plant" . ./internal/gen/ TestHandleNames handle internal/gen/check.go \
  's/ids := \[\]string{"CID" + g, g, g + "Handle"}$/ids := []string{"CID" + g, g}/'

go_row R31-10 r31c "TestCodeGen and TestCodeConst rc=0" /w/go test -run '^(TestCodeGen|TestCodeConst)$' ./internal/gen/ ./internal/gentest/lesson/
go_row R31-10e r31c "TestCodeConst of go/ecr/internal/lesson rc=0" /w/go/ecr test -run '^TestCodeConst$' ./internal/lesson/
r31c_plant R31-10p "TestCodeGen/core fails on the plant" . ./internal/gen/ TestCodeGen core internal/gen/emit.go \
  's/return fmt\.Sprintf("0x%04x", uint64(c))$/return fmt.Sprintf("0x%04x", uint64(c)+1)/'

go_row R31-11 r31c "TestSetRefGen rc=0" /w/go test -run '^TestSetRefGen$' ./internal/gen/
go_row R31-11h r31c "TestSetRefHost rc=0" /w/go/ecr test -run '^TestSetRefHost$' ./internal/llm/
r31c_plant R31-11p "TestSetRefGen/core fails on the plant" . ./internal/gen/ TestSetRefGen core internal/gen/emit_handle.go \
  's/^\(\t*\)if k\.single && k\.ft\.Base == "eid" {$/\1if true {/'
r31c_plant R31-11q "TestSetRefHost/model fails on the plant" ecr ./internal/llm/ TestSetRefHost model ecr/internal/llm/llm_gen.go \
  's/^\tb\.SetRef(r, CIDParent, target)$/\tb.SetRef(r, CIDParent, r)/'
