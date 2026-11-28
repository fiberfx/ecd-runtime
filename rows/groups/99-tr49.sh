# Group tr49 of Entity Component Runtime: rung 24, car T (epic 10). Story 49, typed reads from the store: for each kind
# that lists components the generator writes ReadK(s, ids), which decodes from the store, at one seq that it returns,
# the whole entities of kind K that are alive and whole, by eid, and ReadKOne(s, id), both over ecd.StoreReader (the
# store's Rows, Scan and Body; ecr.StoreReader in the facade); and a marked handle's ScanAt, which returns the seq at
# which its scan read, while Scan keeps its callback (issues 7 and 8). The number 99 is above every group file present.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   TR-01    TestReadGen (go/internal/gen): Generate writes ReadK over ecd.StoreReader (ecr.StoreReader in the mode ecr),
#            which refuses an id of another kind before it reads and passes the number of required components to
#            readEntities, ReadKOne through ReadK, and memberK, which sets the Has field of an optional component; a
#            detached catalog's reads take the system; Scan calls ScanAt, which returns the seq; a kind with no
#            component writes no read; a component whose name makes ReadK or ReadKOne is refused at the kind
#   TR-01p   plant: the collision check holds no ReadK and no ReadKOne (internal/gen/check.go; TestReadGen, case clash)
#   TR-01q   plant: memberK sets the Has field of an optional component to false (internal/gen/emit_read.go;
#            TestReadGen, case optional)
#   TR-02    TestRead (go/internal/llm), criterion A1 over an ecd.StoreReader of the stored values: ReadCnv, ReadArc and
#            ReadSes answer the store's seq and what GetCnv, GetArc and GetSes answer on the engine that the same
#            flushes reached, model and jacquard, an optional component as its Has field; ReadKOne answers the same for
#            each id; ids repeated and in another order, and no id, answer the same
#   TR-02p   plant: readEntities drops the last entity of the rows (internal/llm/llm_gen.go; TestRead, case model)
#   TR-02q   plant: memberCnv leaves HasParent false (internal/llm/llm_gen.go; TestRead, case model)
#   TR-02r   plant: readEntities carries an entity's values into the next one (internal/llm/llm_gen.go; TestRead, case
#            model)
#   TR-03    TestStoreRead (go/ecr, internal/llm), criterion A1 on a host over an owner store: ReadCnv and ReadArc of the
#            Store answer the seq of the last flush and the whole entities flushed, as GetCnv and GetArc answer on the
#            engine; after a reopen, GetSes answers ErrMiss from the engine (the Touched kind ses is not resident) and
#            ReadSes and ReadSesOne read it from the store; ecr.StoreReader is ecd.StoreReader
#   TR-03p   plant: readEntities keeps seq 0 (ecr/internal/llm/llm_gen.go; TestStoreRead)
#   TR-04    TestScanAt (go/internal/llm), criterion A2 over a scanner of the stored values: Turn.ScanAt yields what
#            Turn.Scan yields and returns the store's seq, also when an error of f stops it; an error of the store before
#            the read answers 0
#   TR-04p   plant: scanValues keeps seq 0 (internal/llm/llm_gen.go; TestScanAt)
#   TR-05    TestScanAtHost (go/ecr, internal/llm), criterion A2 on a host: Turn.ScanAt of the Store returns the seq of
#            the last flush; a Flush from its f commits at the next seq, and the scan still yields the values and
#            returns the seq that it read at; the next ScanAt returns the new seq and values; Turn.Scan, whose callback
#            is unchanged, yields the same entities
#   TR-05p   plant: scanValues keeps seq 0 (ecr/internal/llm/llm_gen.go; TestScanAtHost)
#   TR-06    TestRead, case kind (bad input): an arc, or a cnv of another system, among the ids of ReadCnv answers an
#            error that matches ecd.ErrKind and names it, with seq 0 and no map, before any call of Rows; so does
#            ReadCnvOne
#   TR-06p   plant: ReadCnv checks no kind and leaves the refusal to the store (internal/llm/llm_gen.go; TestRead, case
#            kind)
#   TR-07    TestRead, case length (bad input): a stored usage one byte short stops ReadCnv with an error that matches
#            ecd.ErrValue and names the entity and the component; a value of a component that cnv does not list is not
#            decoded
#   TR-07p   plant: decodeMember ignores an error of Decode (internal/llm/llm_gen.go; TestRead, case length)
#   TR-07q   plant: readEntities returns the error without the entity (internal/llm/llm_gen.go; TestRead, case length)
#   TR-08    TestRead, case model (bad input): a cnv with no usage, its required component, is absent from ReadCnv's map
#            and ReadCnvOne answers false, as GetCnv does; so are a destroyed cnv and an eid never minted
#   TR-08p   plant: readEntities takes an entity that lacks a required component (internal/llm/llm_gen.go; TestRead,
#            case model)
#   TR-09    TestReaderRead (go/ecr, internal/llm), criterion A3: on a reader that sqlite.OpenReader opened beside the
#            owner, ReadCnv, ReadCnvOne, ReadSes, Turn.ScanAt and Turn.Scan answer what they answer on the owner's Store,
#            the same seq and entities, before and after a flush of the owner. The test is built with the tag reader49
#            until the reader of story 45 (car S) is in the tree, so the row answers CNM ("no test ran") until the
#            integration deletes lines 1 to 5 of go/ecr/internal/llm/reader_test.go, its build line and note
#   TR-09p   plant: readEntities keeps seq 0 (ecr/internal/llm/llm_gen.go; TestReaderRead); CNM while TR-09 is CNM
#
# The rows load the driver and its modules from the module inputs, as the rows of group sq40 do.
#
# tr49_plant id expect mod pkg test case file sedexpr: copies /w/go to a temporary directory, applies the one-line sed
# to go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy. The copy is
# the whole of /w/go, since go/ecr replaces the main module and go/sqlite by directories of the copy. KILLED: the test
# failed in its case (the whole test when case is empty), and the observed text names its first failing line.
# SURVIVED: it passed, or failed in another case only. CNM: the sed did not change exactly one line, the file or a
# module was missing, the test panicked, or the test did not run, which includes a mutant that does not compile.
tr49_plant() {
  tr49_id=$1 tr49_ex=$2 tr49_mod=$3 tr49_pkg=$4 tr49_test=$5 tr49_case=$6 tr49_file=$7 tr49_sed=$8
  sel "$tr49_id" tr49 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$tr49_id" "$tr49_ex" "go not on PATH" CNM; return 0; fi
  tr49_name=$tr49_test
  if [ -n "$tr49_case" ]; then tr49_name=$tr49_test/$tr49_case; fi
  tr49_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$tr49_pd/go"
  tr49_f=$tr49_pd/go/$tr49_file
  if [ ! -f "$tr49_f" ]; then
    say "$tr49_id" "$tr49_ex" "go/$tr49_file is absent" CNM
    rm -rf "$tr49_pd"
    return 0
  fi
  cp "$tr49_f" "$tr49_pd/orig.go"
  sed -i "$tr49_sed" "$tr49_f"
  tr49_n=$(diff "$tr49_pd/orig.go" "$tr49_f" | grep -c '^>')
  if [ "$tr49_n" -ne 1 ]; then
    say "$tr49_id" "$tr49_ex" "the sed changed $tr49_n lines of go/$tr49_file, want 1" CNM
  else
    tr49_log=/tmp/rows/$tr49_id.log
    (cd "$tr49_pd/go/$tr49_mod" && go test -count=1 -v -timeout 900s -run "^$tr49_test\$" "$tr49_pkg" >"$tr49_log" 2>&1)
    tr49_rc=$?
    if offline "$tr49_log"; then say "$tr49_id" "$tr49_ex" "module not found" CNM
    elif grep -q '^panic:' "$tr49_log"; then
      say "$tr49_id" "$tr49_ex" "rc=$tr49_rc, $tr49_test panicked: $(why_of "$tr49_log")" CNM
    elif grep -q -E "^ *--- FAIL: $tr49_name " "$tr49_log"; then
      say "$tr49_id" "$tr49_ex" "rc=$tr49_rc, $tr49_name FAIL: $(why_of "$tr49_log")" KILLED
    elif grep -q "^--- FAIL: $tr49_test " "$tr49_log"; then
      say "$tr49_id" "$tr49_ex" "rc=$tr49_rc, $tr49_test FAIL, but not in $tr49_name" SURVIVED
    elif [ $tr49_rc -eq 0 ] && grep -q "^--- PASS: $tr49_test " "$tr49_log"; then
      say "$tr49_id" "$tr49_ex" "rc=0, $tr49_test PASS" SURVIVED
    else say "$tr49_id" "$tr49_ex" "rc=$tr49_rc, the test did not run" CNM; head_of "$tr49_log" 8; fi
  fi
  rm -rf "$tr49_pd"
}

# The line of readEntities that takes a whole entity, and the one that keeps the seq.
tr49_whole='if n > 0 && req == required {$'
tr49_seq0='/^func readEntities/,/^}/s/^\(\t*\)at = seq$/\1at = 0/'
# The line of scanValues that keeps the seq.
tr49_scan0='/^func scanValues/,/^}/s/^\(\t*\)at = seq$/\1at = 0/'

go_row TR-01 tr49 "TestReadGen rc=0" /w/go test -run '^TestReadGen$' ./internal/gen/
tr49_plant TR-01p "TestReadGen/clash fails on the plant" . ./internal/gen/ TestReadGen clash internal/gen/check.go \
  's/"Get" + K, "Read" + K, "Read" + K + "One"} {$/"Get" + K} {/'
tr49_plant TR-01q "TestReadGen/optional fails on the plant" . ./internal/gen/ TestReadGen optional internal/gen/emit_read.go \
  's/" = true\\n")$/" = false\\n")/'
go_row TR-02 tr49 "TestRead rc=0" /w/go test -run '^TestRead$' ./internal/llm/
tr49_plant TR-02p "TestRead/model fails on the plant" . ./internal/llm/ TestRead model internal/llm/llm_gen.go \
  "s/^\\(\\t*\\)$tr49_whole/\\1if n > 0 \\&\\& req == required \\&\\& ok {/"
tr49_plant TR-02q "TestRead/model fails on the plant" . ./internal/llm/ TestRead model internal/llm/llm_gen.go \
  's/^\(\t*\)v\.HasParent = true$/\1v.HasParent = false/'
tr49_plant TR-02r "TestRead/model fails on the plant" . ./internal/llm/ TestRead model internal/llm/llm_gen.go \
  's/^\(\t*\)id, v, n, req = r\.Entity, \*new(T), 0, 0$/\1id, n, req = r.Entity, 0, 0/'
go_row TR-03 tr49 "TestStoreRead rc=0" /w/go/ecr test -run '^TestStoreRead$' ./internal/llm/
tr49_plant TR-03p "TestStoreRead fails on the plant" ecr ./internal/llm/ TestStoreRead "" ecr/internal/llm/llm_gen.go \
  "$tr49_seq0"
go_row TR-04 tr49 "TestScanAt rc=0" /w/go test -run '^TestScanAt$' ./internal/llm/
tr49_plant TR-04p "TestScanAt fails on the plant" . ./internal/llm/ TestScanAt "" internal/llm/llm_gen.go \
  "$tr49_scan0"
go_row TR-05 tr49 "TestScanAtHost rc=0" /w/go/ecr test -run '^TestScanAtHost$' ./internal/llm/
tr49_plant TR-05p "TestScanAtHost fails on the plant" ecr ./internal/llm/ TestScanAtHost "" ecr/internal/llm/llm_gen.go \
  "$tr49_scan0"
go_row TR-06 tr49 "TestRead rc=0, case kind" /w/go test -run '^TestRead$/^kind$' ./internal/llm/
tr49_plant TR-06p "TestRead/kind fails on the plant" . ./internal/llm/ TestRead kind internal/llm/llm_gen.go \
  '/^func ReadCnv(/,/^}/s/if id\.System() != System || id\.Kind() != CodeCnv {$/if false {/'
go_row TR-07 tr49 "TestRead rc=0, case length" /w/go test -run '^TestRead$/^length$' ./internal/llm/
tr49_plant TR-07p "TestRead/length fails on the plant" . ./internal/llm/ TestRead length internal/llm/llm_gen.go \
  's/if err := p\.Decode(b); err != nil {$/if err := p.Decode(b); false \&\& err != nil {/'
tr49_plant TR-07q "TestRead/length fails on the plant" . ./internal/llm/ TestRead length internal/llm/llm_gen.go \
  's/return fmt\.Errorf("llm: read of %v: %w", r\.Entity, err)$/return err/'
go_row TR-08 tr49 "TestRead rc=0, case model" /w/go test -run '^TestRead$/^model$' ./internal/llm/
tr49_plant TR-08p "TestRead/model fails on the plant" . ./internal/llm/ TestRead model internal/llm/llm_gen.go \
  "s/^\\(\\t*\\)$tr49_whole/\\1if n > 0 {/"
go_row TR-09 tr49 "TestReaderRead rc=0" /w/go/ecr test -run '^TestReaderRead$' ./internal/llm/
tr49_plant TR-09p "TestReaderRead fails on the plant" ecr ./internal/llm/ TestReaderRead "" ecr/internal/llm/llm_gen.go \
  "$tr49_seq0"
