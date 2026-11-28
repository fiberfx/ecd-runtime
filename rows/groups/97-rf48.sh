# Group rf48 of Entity Component Runtime: rung 24, car RF (epic 10). Story 48, a component names an entity spawned in
# the same deed: Buffer.SetRef sets an eid-typed component to a placeholder of the same buffer, and Flush writes the eid
# it mints for that spawn, in one deed, all or nothing. The facade parts of story 47: the doc of Hydrate of an All kind
# (A2), ecr.ParseTraceparent (A4), Result.Committed (A5) and the owner check under the build tag ecrdebug (A6). Story
# 44's A3: Host.Close answers ErrPending while a buffer holds a record. The number 97 is above every group file
# present.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   RF-01    TestSetRef (go/rt), on the model and Jacquard over the fake store: a course and three lessons, each
#            lesson's component 4 (eid-typed, 16 bytes) set by SetRef to the course's placeholder, commit in one deed
#            whose ops hold the eid minted for the course, which the engine answers (story 48, A1)
#   RF-01p   plant: the build writes a SetRef's recorded value, none, not its target's eid (rt/flush.go; TestSetRef)
#   RF-01h   TestRefHost (go/ecr), through Open on the SQLite store: Store.Log shows one deed whose ops hold the eid
#            minted for the course, the engine answers it before and after a reopen, a deed whose store refuses one op
#            commits neither the course nor its lessons, and a SetRef to another buffer's placeholder is refused with
#            ErrRef naming the component (story 48, A1 and bad input)
#   RF-01hp  plant: the build resolves every placeholder target to the last spawn of its buffer (rt/flush.go;
#            TestRefHost)
#   RF-02    TestSetRefBad/foreign (go/rt): a target that is a placeholder of another buffer or of an earlier flush, or
#            the zero Ref, refuses the flush with ErrRef naming the record and component 4, before any mint, commit or
#            apply (story 48, bad input)
#   RF-02p   plant: the resolve step accepts a placeholder of another buffer or of an earlier flush as a target
#            (rt/link.go; TestSetRefBad/foreign)
#   RF-02q   plant: the resolve step accepts the zero Ref as a target, so the flush writes the zero eid (rt/link.go;
#            TestSetRefBad/foreign)
#   RF-03    TestSetRefBad/destroyed (go/rt): a target that a Destroy of the same buffer names, by placeholder or by
#            eid, refuses the flush with ErrRef naming the component (story 48, bad input)
#   RF-03p   plant: the resolve step accepts a target that the buffer destroys (rt/link.go; TestSetRefBad/destroyed)
#   RF-04    TestSetRefBad/type (go/rt): a SetRef of a component of 8 bytes, of a tag or of an undeclared CID refuses
#            the flush with ErrRef naming the component (story 48, bad input, proposed)
#   RF-04p   plant: every declared component is eid-typed (rt/link.go; TestSetRefBad/type)
#   RF-05    TestHydrateDoc (go/ecr): the doc of ecr.Engine and the README's "Reading after a restart" state that
#            Hydrate of an All kind replaces every entity of that kind and that after Open a host does not call it, and
#            on the engine of Open a Hydrate of the rows of one entity leaves the other answering ErrAbsent (story 47,
#            A2)
#   RF-05p   plant: the doc of ecr.Engine says Hydrate of an All kind adds the entities (ecr/ecr.go; TestHydrateDoc)
#   RF-05q   plant: the README says Hydrate of an All kind adds the entities (README.md; TestHydrateDoc)
#   RF-06    TestParseTraceparent (go/ecr): the ids of ParseTraceID and ParseSpanID for the fields of a traceparent;
#            a wrong field count, version ff, bad flags and a refused id answer the zero ids and ErrTraceID or ErrSpanID
#            (story 47, A4)
#   RF-06p   plant: ParseTraceparent accepts version ff (ecr/trace.go; TestParseTraceparent)
#   RF-07    TestResultLog (go/ecr): of a flush of three deeds whose second the SQLite store refuses, Result.Committed is
#            what Store.Log returns for the flush's seq and holds no refused deed; a flush that commits none carries none
#            (story 47, A5)
#   RF-07p   plant: Result.Committed holds every deed of the flush, the refused one too (rt/flush.go; TestResultLog)
#   RF-07f   TestResultCommitted (go/rt): the same over the fake store, with a deed answered Conflict (story 47, A5)
#   RF-07fp  plant: Result.Committed holds the first committed deed only (rt/flush.go; TestResultCommitted)
#   RF-08    TestOwner (go/rt) built with -tags ecrdebug: a Flush or a Register off the goroutine of the first Flush
#            answers ecd.ErrOwner, the refused Flush leaves the buffer as it was, and the owner's next Flush commits
#            (story 47, A6)
#   RF-08p   plant: the check of the tag accepts every goroutine (rt/owner_debug.go; TestOwner, -tags ecrdebug)
#   RF-08o   TestOwnerOff (go/rt) built without the tag: a Flush and a Register from another goroutine succeed, so no
#            check runs (story 47, A6)
#   RF-08op  plant: the build without the tag refuses every Flush (rt/owner.go; TestOwnerOff)
#   RF-09    TestClosePending (go/ecr): Host.Close with records in a buffer answers ErrPending naming the system and
#            closes neither the engine nor the store; after a Flush, or a Discard, Close answers nil and closes both,
#            and discarded records are not committed (story 44, A3)
#   RF-09p   plant: Close ignores Pending (ecr/ecr.go; TestClosePending/flush)
#   RF-09q   plant: Discard keeps the records (rt/buffer.go; TestClosePending/discard)
#   RF-09r   TestPending and TestDiscard (go/rt): Pending names each system with records in flush order, with their
#            number, and Discard drops a buffer's records, refuses its placeholders and resets its ids (story 44, A3)
#   RF-09rp  plant: Pending counts 1 record for each system (rt/rt.go; TestPending)
#
# rf48_plant id expect mod pkg test case tags file sedexpr: copies /w/go and /w/README.md to a temporary directory,
# applies the one-line sed to <file> there (a path from the root of the tree, such as go/rt/flush.go or README.md) and
# runs only the named test, or its case when case is not "-", of package pkg in module directory go/<mod> of the copy,
# with -tags tags when tags is not "-". The copy holds the whole of /w/go, since go/ecr replaces the main module and
# go/sqlite by directories of the copy, and the README, which TestHydrateDoc reads from go/ecr as ../../README.md.
# KILLED: the test failed (in its case), and the observed text names its first failing line. SURVIVED: it passed.
# CNM: the sed did not change exactly one line, the file or a module was missing, the test panicked, or the test did
# not run, which includes a mutant that does not compile.
rf48_plant() {
  rf48_id=$1 rf48_ex=$2 rf48_mod=$3 rf48_pkg=$4 rf48_test=$5 rf48_case=$6 rf48_tags=$7 rf48_file=$8 rf48_sed=$9
  sel "$rf48_id" rf48 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$rf48_id" "$rf48_ex" "go not on PATH" CNM; return 0; fi
  rf48_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$rf48_pd/go"
  cp /w/README.md "$rf48_pd/README.md" 2>/dev/null
  rf48_f=$rf48_pd/$rf48_file
  if [ ! -f "$rf48_f" ]; then
    say "$rf48_id" "$rf48_ex" "$rf48_file is absent" CNM
    rm -rf "$rf48_pd"
    return 0
  fi
  cp "$rf48_f" "$rf48_pd/orig"
  sed -i "$rf48_sed" "$rf48_f"
  rf48_n=$(diff "$rf48_pd/orig" "$rf48_f" | grep -c '^>')
  rf48_name=$rf48_test rf48_run="^$rf48_test\$"
  if [ "$rf48_case" != - ]; then rf48_name=$rf48_test/$rf48_case rf48_run="^$rf48_test\$/^$rf48_case\$"; fi
  rf48_t=
  if [ "$rf48_tags" != - ]; then rf48_t="-tags=$rf48_tags"; fi
  if [ "$rf48_n" -ne 1 ]; then
    say "$rf48_id" "$rf48_ex" "the sed changed $rf48_n lines of $rf48_file, want 1" CNM
  else
    rf48_log=/tmp/rows/$rf48_id.log
    (cd "$rf48_pd/go/$rf48_mod" && go test -count=1 -v -timeout 900s $rf48_t -run "$rf48_run" "$rf48_pkg" \
      >"$rf48_log" 2>&1)
    rf48_rc=$?
    if offline "$rf48_log"; then say "$rf48_id" "$rf48_ex" "module not found" CNM
    elif grep -q '^panic:' "$rf48_log"; then
      say "$rf48_id" "$rf48_ex" "rc=$rf48_rc, $rf48_name panicked: $(why_of "$rf48_log")" CNM
    elif grep -q -E "^ *--- FAIL: $rf48_name " "$rf48_log"; then
      say "$rf48_id" "$rf48_ex" "rc=$rf48_rc, $rf48_name FAIL: $(why_of "$rf48_log")" KILLED
    elif [ $rf48_rc -eq 0 ] && grep -q -E "^ *--- PASS: $rf48_name " "$rf48_log"; then
      say "$rf48_id" "$rf48_ex" "rc=0, $rf48_name PASS" SURVIVED
    else say "$rf48_id" "$rf48_ex" "rc=$rf48_rc, the test did not run" CNM; head_of "$rf48_log" 8; fi
  fi
  rm -rf "$rf48_pd"
}

go_row RF-01 rf48 "TestSetRef rc=0" /w/go test -run '^TestSetRef$' ./rt/
rf48_plant RF-01p "TestSetRef fails on the plant" . ./rt/ TestSetRef - - go/rt/flush.go \
  's/^\(\t*\)if rec\.link {$/\1if false {/'
go_row RF-01h rf48 "TestRefHost rc=0" /w/go/ecr test -run '^TestRefHost$' .
rf48_plant RF-01hp "TestRefHost fails on the plant" ecr . TestRefHost - - go/rt/flush.go \
  's/^\(\t*\)to = spawned\[rec\.to\.n\]$/\1to = spawned[len(spawned)-1]/'
go_row RF-02 rf48 "TestSetRefBad/foreign rc=0" /w/go test -run '^TestSetRefBad$/^foreign$' ./rt/
rf48_plant RF-02p "TestSetRefBad/foreign fails on the plant" . ./rt/ TestSetRefBad foreign - go/rt/link.go \
  's/^\(\t*\)case rec\.to\.buf != nil && (rec\.to\.buf != b || rec\.to\.epoch != b\.epoch):$/\1case false:/'
rf48_plant RF-02q "TestSetRefBad/foreign fails on the plant" . ./rt/ TestSetRefBad foreign - go/rt/link.go \
  's/^\(\t*\)case rec\.to\.buf == nil \&\& rec\.to\.id == (eid\.ID{}):$/\1case false:/'
go_row RF-03 rf48 "TestSetRefBad/destroyed rc=0" /w/go test -run '^TestSetRefBad$/^destroyed$' ./rt/
rf48_plant RF-03p "TestSetRefBad/destroyed fails on the plant" . ./rt/ TestSetRefBad destroyed - go/rt/link.go \
  's/^\(\t*\)case gone\[rec\.to\]:$/\1case false:/'
go_row RF-04 rf48 "TestSetRefBad/type rc=0" /w/go test -run '^TestSetRefBad$/^type$' ./rt/
rf48_plant RF-04p "TestSetRefBad/type fails on the plant" . ./rt/ TestSetRefBad type - go/rt/link.go \
  's/^\(\t*\)return (def\.Form == ecd\.Component || def\.Form == ecd\.Edge) && .*$/\1return true/'
go_row RF-05 rf48 "TestHydrateDoc rc=0" /w/go/ecr test -run '^TestHydrateDoc$' .
rf48_plant RF-05p "TestHydrateDoc fails on the plant" ecr . TestHydrateDoc - - go/ecr/ecr.go \
  's/^\(\/\/ Engine is the seam of an engine\. Hydrate of an All kind\) replaces every entity of that kind/\1 adds the entities/'
rf48_plant RF-05q "TestHydrateDoc fails on the plant" ecr . TestHydrateDoc - - README.md \
  's/^\(Do not read an All kind through in the same way\. `Hydrate` of an All kind\) replaces every entity of that kind/\1 adds the entities/'
go_row RF-06 rf48 "TestParseTraceparent rc=0" /w/go/ecr test -run '^TestParseTraceparent$' .
rf48_plant RF-06p "TestParseTraceparent fails on the plant" ecr . TestParseTraceparent - - go/ecr/trace.go \
  's/^\(\t*\)if !hex2(f\[0\]) || f\[0\] == "ff" {$/\1if !hex2(f[0]) {/'
go_row RF-07 rf48 "TestResultLog rc=0" /w/go/ecr test -run '^TestResultLog$' .
rf48_plant RF-07p "TestResultLog fails on the plant" ecr . TestResultLog - - go/rt/flush.go \
  's/^\(\t*\)res\.Committed = committed$/\1res.Committed = deeds/'
go_row RF-07f rf48 "TestResultCommitted rc=0" /w/go test -run '^TestResultCommitted$' ./rt/
rf48_plant RF-07fp "TestResultCommitted fails on the plant" . ./rt/ TestResultCommitted - - go/rt/flush.go \
  's/^\(\t*\)res\.Committed = committed$/\1res.Committed = committed[:1]/'
go_row RF-08 rf48 "TestOwner -tags ecrdebug rc=0" /w/go test -tags ecrdebug -run '^TestOwner$' ./rt/
rf48_plant RF-08p "TestOwner -tags ecrdebug fails on the plant" . ./rt/ TestOwner - ecrdebug go/rt/owner_debug.go \
  's/^\(\t*\)if own := o\.g\.Load(); own != g {$/\1if own := o.g.Load(); false \&\& own != g {/'
go_row RF-08o rf48 "TestOwnerOff rc=0" /w/go test -run '^TestOwnerOff$' ./rt/
rf48_plant RF-08op "TestOwnerOff fails on the plant" . ./rt/ TestOwnerOff - - go/rt/owner.go \
  's/^func (\*owner) claim(string) error { return nil }$/func (*owner) claim(string) error { return ErrRef }/'
go_row RF-09 rf48 "TestClosePending rc=0" /w/go/ecr test -run '^TestClosePending$' .
rf48_plant RF-09p "TestClosePending/flush fails on the plant" ecr . TestClosePending flush - go/ecr/ecr.go \
  's/^\(\t*\)if err := h\.Pending(); err != nil {$/\1if err := h.Pending(); false \&\& err != nil {/'
rf48_plant RF-09q "TestClosePending/discard fails on the plant" ecr . TestClosePending discard - go/rt/buffer.go \
  's/^func (b \*Buffer) Discard() { b\.empty() }$/func (b *Buffer) Discard() {}/'
go_row RF-09r rf48 "TestPending and TestDiscard rc=0" /w/go test -run '^(TestPending|TestDiscard)$' ./rt/
rf48_plant RF-09rp "TestPending fails on the plant" . ./rt/ TestPending - - go/rt/rt.go \
  's/^\(\t*\)list = fmt\.Appendf(list, "system %q records %d", name, n)$/\1list = fmt.Appendf(list, "system %q records %d", name, 1)/'
