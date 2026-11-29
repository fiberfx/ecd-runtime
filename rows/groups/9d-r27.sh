# Group r27 of Entity Component Runtime: rung 27, the store conformance suite, package go/store/storetest, which turns
# the duties of package store (go/store/doc.go) into rows ST-01 to ST-17 that any store runs, and Differential, which
# runs seeded histories through two stores and reports the first answer in which they differ. Car T's rows run the
# suite on SQLite and on the store of package mem (car M), and the differential of the two, then plant faults in the
# suite itself, each of which must make SQLite's run fail, so a row of the suite that passes is a row that measures.
# Car M's plants on the mem store follow at the end. The name 9d sorts after 9c-rr1.sh and before 9z-in43.sh. Sourced
# by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   SC-00    go vet ./store/storetest/ (go): the suite is vet-clean
#   SC-SQ    TestConformance (go/sqlite): the suite's rows ST-01 to ST-17 on SQLite, the reopen rows ST-15 and ST-16
#            among them
#   SC-ME    TestConformance (go/store/mem): the suite's rows on the mem store, of class D0, with no Reopen: ST-15 and
#            SC-16 skip
#   SC-DF    TestDifferential (go/sqlite): eight seeded histories through SQLite and the mem store, compared after each
#            Commit and in full after the 30th and the last
#   SC-01p   plant: the outcome check of commitWant is inverted (store/storetest/fixture.go; ST-01)
#   SC-01q   plant: the seq check of commitWant is inverted (store/storetest/fixture.go; ST-01)
#   SC-01r   plant: the dense seqs of Log(0) are not checked (store/storetest/commit.go; ST-01)
#   SC-02p   plant: sameLog's order check is inverted (store/storetest/fixture.go; ST-02)
#   SC-05p   plant: the view's seq after the Commit inside it is not checked (store/storetest/view.go; ST-05)
#   SC-07p   plant: Body of an entity with no value is to answer true (store/storetest/view.go; ST-07)
#   SC-08p   plant: a View inside a view is to answer no ErrNested (store/storetest/view.go; ST-08)
#   SC-10p   plant: the ErrSeq check of CommitAt is inverted (store/storetest/commit.go; ST-10)
#   SC-11p   plant: a Commit with a cancelled ctx is to answer no context.Canceled (store/storetest/commit.go; ST-11)
#   SC-13p   plant: the failing kind of Hydrate is to answer no ErrOp (store/storetest/lifecycle.go; ST-13)
#   SC-15p   plant: diff's comparison of two logs is inverted (store/storetest/fixture.go; ST-15)
#   SC-DFp   plant: Differential's comparison of the outcomes is inverted (store/storetest/differential.go;
#            TestDifferential)
#
# r27_plant id expect mod pkg test case file sedexpr: as v26_plant in 9b-v26.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r27_plant() {
  r27_id=$1 r27_ex=$2 r27_mod=$3 r27_pkg=$4 r27_test=$5 r27_case=$6 r27_file=$7 r27_sed=$8
  sel "$r27_id" r27 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r27_id" "$r27_ex" "go not on PATH" CNM; return 0; fi
  r27_name=$r27_test
  if [ -n "$r27_case" ]; then r27_name=$r27_test/$r27_case; fi
  r27_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r27_pd/go"
  r27_f=$r27_pd/go/$r27_file
  if [ ! -f "$r27_f" ]; then
    say "$r27_id" "$r27_ex" "go/$r27_file is absent" CNM
    rm -rf "$r27_pd"
    return 0
  fi
  cp "$r27_f" "$r27_pd/orig.go"
  sed -i "$r27_sed" "$r27_f"
  r27_n=$(diff "$r27_pd/orig.go" "$r27_f" | grep -c '^>')
  if [ "$r27_n" -ne 1 ]; then
    say "$r27_id" "$r27_ex" "the sed changed $r27_n lines of go/$r27_file, want 1" CNM
  else
    r27_log=/tmp/rows/$r27_id.log
    (cd "$r27_pd/go/$r27_mod" && go test -count=1 -v -timeout 900s -run "^$r27_test\$" "$r27_pkg" >"$r27_log" 2>&1)
    r27_rc=$?
    if offline "$r27_log"; then say "$r27_id" "$r27_ex" "module not found" CNM
    elif grep -q '^panic:' "$r27_log"; then
      say "$r27_id" "$r27_ex" "rc=$r27_rc, $r27_test panicked: $(why_of "$r27_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r27_name " "$r27_log"; then
      say "$r27_id" "$r27_ex" "rc=$r27_rc, $r27_name FAIL: $(why_of "$r27_log")" KILLED
    elif grep -q "^--- FAIL: $r27_test " "$r27_log"; then
      say "$r27_id" "$r27_ex" "rc=$r27_rc, $r27_test FAIL, but not in $r27_name" SURVIVED
    elif [ $r27_rc -eq 0 ] && grep -q "^--- PASS: $r27_test " "$r27_log"; then
      say "$r27_id" "$r27_ex" "rc=0, $r27_test PASS" SURVIVED
    else say "$r27_id" "$r27_ex" "rc=$r27_rc, the test did not run" CNM; head_of "$r27_log" 8; fi
  fi
  rm -rf "$r27_pd"
}

go_row SC-00 r27 "go vet ./store/storetest/ rc=0" /w/go vet ./store/storetest/
go_row SC-SQ r27 "TestConformance of go/sqlite rc=0" /w/go/sqlite test -run '^TestConformance$' .
go_row SC-ME r27 "TestConformance of go/store/mem rc=0" /w/go test -run '^TestConformance$' ./store/mem/
go_row SC-DF r27 "TestDifferential of go/sqlite rc=0" /w/go/sqlite test -run '^TestDifferential$' .

# Plants on the suite: each must make SQLite's run of the suite fail in the named row.
r27_plant SC-01p "TestConformance/ST-01 fails on the plant" sqlite . TestConformance ST-01 store/storetest/fixture.go \
  's/if got != seq || !slices\.Equal(out, want) {/if got != seq || slices.Equal(out, want) {/'
r27_plant SC-01q "TestConformance/ST-01 fails on the plant" sqlite . TestConformance ST-01 store/storetest/fixture.go \
  's/if got != seq || !slices\.Equal(out, want) {/if got == seq || !slices.Equal(out, want) {/'
r27_plant SC-01r "TestConformance/ST-01 fails on the plant" sqlite . TestConformance ST-01 store/storetest/commit.go \
  's/; !slices\.Equal(seqs, want) {/; slices.Equal(seqs, want) {/'
r27_plant SC-02p "TestConformance/ST-02 fails on the plant" sqlite . TestConformance ST-02 store/storetest/fixture.go \
  's/cmp\.Compare(a\.deed\.Ord, b\.deed\.Ord)) >= 0 {/cmp.Compare(a.deed.Ord, b.deed.Ord)) < 0 {/'
r27_plant SC-05p "TestConformance/ST-05 fails on the plant" sqlite . TestConformance ST-05 store/storetest/view.go \
  's/if got := v\.Seq(); got != 1 {/if got := v.Seq(); got == 1 {/'
r27_plant SC-07p "TestConformance/ST-07 fails on the plant" sqlite . TestConformance ST-07 store/storetest/view.go \
  's/if got, ok := bodyOf(t, s, none\.id, none\.cid, dst); ok || /if got, ok := bodyOf(t, s, none.id, none.cid, dst); !ok || /'
r27_plant SC-08p "TestConformance/ST-08 fails on the plant" sqlite . TestConformance ST-08 store/storetest/view.go \
  's/if !errors\.Is(err, store\.ErrNested) || called {/if errors.Is(err, store.ErrNested) || called {/'
r27_plant SC-10p "TestConformance/ST-10 fails on the plant" sqlite . TestConformance ST-10 store/storetest/commit.go \
  's/if !errors\.Is(err, store\.ErrSeq) || seq != 0 || out\[0\] != ecd\.Unknown {/if errors.Is(err, store.ErrSeq) || seq != 0 || out[0] != ecd.Unknown {/'
r27_plant SC-11p "TestConformance/ST-11 fails on the plant" sqlite . TestConformance ST-11 store/storetest/commit.go \
  's/s\.Commit(ctx, deeds, out); !errors\.Is(err, context\.Canceled)/s.Commit(ctx, deeds, out); errors.Is(err, context.Canceled)/'
r27_plant SC-13p "TestConformance/ST-13 fails on the plant" sqlite . TestConformance ST-13 store/storetest/lifecycle.go \
  's/!errors\.Is(err, ecd\.ErrOp)/errors.Is(err, ecd.ErrOp)/'
r27_plant SC-15p "TestConformance/ST-15 fails on the plant" sqlite . TestConformance ST-15 store/storetest/fixture.go \
  's/if x\.seq != y\.seq || !bytes\.Equal(encodeDeed(x\.deed), encodeDeed(y\.deed)) {/if x.seq != y.seq || bytes.Equal(encodeDeed(x.deed), encodeDeed(y.deed)) {/'
r27_plant SC-DFp "TestDifferential fails on the plant" sqlite . TestDifferential "" store/storetest/differential.go \
  's/if seqA != seqB || !slices\.Equal(outA, outB) {/if seqA != seqB || slices.Equal(outA, outB) {/'

# car M's plants follow
#
#   M27-00   the unit tests of go/store/mem (car M): a view keeps its seq while commits land (M27-01), Commit's outcomes
#            and seq (M27-02), tombstones (M27-03), CommitAt's ErrSeq (M27-04), ErrNested (M27-05), Close (M27-06), a
#            reader on another goroutine during commits (M27-07, no plant: its mutant is caught by chance, not by
#            rule, and the rows run no -race), Hydrate into the model (M27-08)
#   M27-01p  plant: an insert changes a published node in place (store/mem/tree.go; TestViewKeepsSeq)
#   M27-02p  plant: a deed eid committed before is not answered Conflict (store/mem/mem.go; TestCommitOutcomes)
#   M27-03p  plant: a tombstone no longer refuses a spawn (store/mem/mem.go; TestTombstone)
#   M27-04p  plant: CommitAt accepts any seq (store/mem/mem.go; TestCommitAtSeq)
#   M27-05p  plant: the nesting guard admits every View (store/mem/mem.go; TestNested)
#   M27-06p  plant: Close leaves the store open (store/mem/mem.go; TestClose)
#   M27-08p  plant: a live entity with no value hydrates (store/mem/read.go; TestHydrateModel)
go_row M27-00 r27 "the unit tests of go/store/mem rc=0" /w/go test \
  -run '^(TestViewKeepsSeq|TestCommitOutcomes|TestTombstone|TestCommitAtSeq|TestNested|TestClose|TestReaderConcurrent|TestHydrateModel)$' ./store/mem/
r27_plant M27-01p "TestViewKeepsSeq fails on the plant" . ./store/mem/ TestViewKeepsSeq "" store/mem/tree.go \
  's/cp := clone(n)/cp := n/'
r27_plant M27-02p "TestCommitOutcomes fails on the plant" . ./store/mem/ TestCommitOutcomes "" store/mem/mem.go \
  's/if _, ok := done\.get(d\.ID); ok {/if _, ok := done.get(d.ID); false \&\& ok {/'
r27_plant M27-03p "TestTombstone fails on the plant" . ./store/mem/ TestTombstone "" store/mem/mem.go \
  's/if ok { \/\/ alive or a tombstone/if alive { \/\/ alive or a tombstone/'
r27_plant M27-04p "TestCommitAtSeq fails on the plant" . ./store/mem/ TestCommitAtSeq "" store/mem/mem.go \
  's/if expect \&\& next != want {/if false \&\& expect \&\& next != want {/'
r27_plant M27-05p "TestNested fails on the plant" . ./store/mem/ TestNested "" store/mem/mem.go \
  's/if !h\.busy\.CompareAndSwap(false, true) {/if false \&\& !h.busy.CompareAndSwap(false, true) {/'
r27_plant M27-06p "TestClose fails on the plant" . ./store/mem/ TestClose "" store/mem/mem.go \
  's/s\.closed\.Store(true)/s.closed.Store(false)/'
r27_plant M27-08p "TestHydrateModel fails on the plant" . ./store/mem/ TestHydrateModel "" store/mem/read.go \
  's/case len(n\.val\.comps) == 0:/case false:/'
