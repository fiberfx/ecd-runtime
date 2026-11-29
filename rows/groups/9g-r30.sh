# Group r30 of Entity Component Runtime: rung 30, Rebuild over the store seam (S12, RUL-0435 items 1 to 3; the
# contract is specs/ecd_runtime/rungs/ecd_runtime.rung.30.md#contract in the KAN home). Car A's rows come first: the
# store-neutral half in package store (DeedSource, Importer's CommitAt with the commit time, Rebuild), go/store/mem's
# CommitAt with ms, go/sqlite's CommitAt with ms, and the suite's rows ST-10 (the commit time) and ST-20 (a rebuild
# into a new store of the same Factory) on the mem store and on SQLite. Car B (go/sqlite's file-level Rebuild) and
# car C (go/ecr, the notes) add their rows below. The name 9g sorts after 9f-r28.sh and before 9z-in43.sh. Sourced by
# the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   R30-00   gofmt -l (go): no file that car A changed needs formatting
#   R30-0v   go vet ./store/... (go): package store, mem and the suite are vet-clean
#   R30-01   TestRebuild/R30-01 (go/store): a mem history of three seqs at known times rebuilt from a view's Log, and
#            from a source that reuses its slices, keeps every eid, seq, Ord, trace id, span id and commit time
#   R30-01p  plant: Rebuild passes ms 0 to CommitAt (store/rebuild.go)
#   R30-01q  plant: Rebuild filters the source's ops slice in place (store/rebuild.go)
#   R30-01r  plant: Rebuild keeps the source's values (store/rebuild.go)
#   R30-01m  plant: mem's CommitAt ignores ms (store/mem/mem.go)
#   R30-02   TestRebuild/R30-02 (go/store): a source of ms 0 is stamped within the replay's window
#   R30-02p  plant: mem's CommitAt stamps no time for ms 0 (store/mem/mem.go)
#   R30-03   TestRebuild/R30-03 (go/store): component 7 dropped: its ops skipped, a deed left with no op kept at its
#            seq and Ord, a seq of such a deed alone kept, and the entity left with no value hydrates as present (S4, rung 31: Get answers ErrAbsent)
#   R30-03p  plant: the drop filter is skipped (store/rebuild.go)
#   R30-03q  plant: a deed left with no op is dropped (store/rebuild.go)
#   R30-04   TestRebuild/R30-04 (go/store): an undeclared CID refused with ErrCatalog naming seq, deed and CID, the
#            destination at seq 0; two times in one seq, a deed not Committed, a drop of a declared CID or of 0, a
#            destination that is no Importer, a gap and a non-empty destination (ErrSeq), and a failing source
#   R30-04p  plant: an undeclared CID is let through (store/rebuild.go)
#   R30-04q  plant: two times in one seq are let through (store/rebuild.go)
#   R30-04r  plant: an outcome other than Committed is let through (store/rebuild.go)
#   R30-04s  plant: a drop of a declared CID is let through (store/rebuild.go)
#   R30-09   TestRebuild/R30-09 (go/store): storetest.Rebuild from mem to mem, compared through the suite's capture
#            (SQLite to mem and mem to SQLite run in go/sqlite, car B's)
#   R30-09p  plant: mem's CommitAt ignores ms (store/mem/mem.go; R30-09)
#   CF-ME30  TestConformance (go/store/mem): ST-01 to ST-20 on mem, ST-10 with the commit time and ST-20 among them
#   CF-ME30p plant: mem's CommitAt ignores ms (store/mem/mem.go; ST-10)
#   CF-ME30q plant on the suite: ST-20's check of the known time is inverted (store/storetest/rebuild.go; ST-20)
#   CF-ME30r plant: mem's CommitAt stamps no time for ms 0 (store/mem/mem.go; ST-10)
#   CF-SQ30  TestConformance (go/sqlite): ST-01 to ST-20 on SQLite, ST-10 with the commit time and ST-20 among them
#   CF-SQ30p plant: SQLite's CommitAt ignores ms (sqlite/commit.go; ST-10)
#   CF-SQ30q plant: SQLite's CommitAt ignores ms (sqlite/commit.go; ST-20)
#   CF-SQ30r plant: SQLite's CommitAt stamps no time for ms 0 (sqlite/commit.go; ST-10)
#
# r30_plant id expect mod pkg test case file sedexpr: as r28_plant in 9f-r28.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r30_plant() {
  r30_id=$1 r30_ex=$2 r30_mod=$3 r30_pkg=$4 r30_test=$5 r30_case=$6 r30_file=$7 r30_sed=$8
  sel "$r30_id" r30 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r30_id" "$r30_ex" "go not on PATH" CNM; return 0; fi
  r30_name=$r30_test
  if [ -n "$r30_case" ]; then r30_name=$r30_test/$r30_case; fi
  r30_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r30_pd/go"
  r30_f=$r30_pd/go/$r30_file
  if [ ! -f "$r30_f" ]; then
    say "$r30_id" "$r30_ex" "go/$r30_file is absent" CNM
    rm -rf "$r30_pd"
    return 0
  fi
  cp "$r30_f" "$r30_pd/orig.go"
  sed -i "$r30_sed" "$r30_f"
  r30_n=$(diff "$r30_pd/orig.go" "$r30_f" | grep -c '^>')
  if [ "$r30_n" -ne 1 ]; then
    say "$r30_id" "$r30_ex" "the sed changed $r30_n lines of go/$r30_file, want 1" CNM
  else
    r30_log=/tmp/rows/$r30_id.log
    (cd "$r30_pd/go/$r30_mod" && go test -count=1 -v -timeout 900s -run "^$r30_test\$" "$r30_pkg" >"$r30_log" 2>&1)
    r30_rc=$?
    if offline "$r30_log"; then say "$r30_id" "$r30_ex" "module not found" CNM
    elif grep -q '^panic:' "$r30_log"; then
      say "$r30_id" "$r30_ex" "rc=$r30_rc, $r30_test panicked: $(why_of "$r30_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r30_name " "$r30_log"; then
      say "$r30_id" "$r30_ex" "rc=$r30_rc, $r30_name FAIL: $(why_of "$r30_log")" KILLED
    elif grep -q "^--- FAIL: $r30_test " "$r30_log"; then
      say "$r30_id" "$r30_ex" "rc=$r30_rc, $r30_test FAIL, but not in $r30_name" SURVIVED
    elif [ $r30_rc -eq 0 ] && grep -q "^--- PASS: $r30_test " "$r30_log"; then
      say "$r30_id" "$r30_ex" "rc=0, $r30_test PASS" SURVIVED
    else say "$r30_id" "$r30_ex" "rc=$r30_rc, the test did not run" CNM; head_of "$r30_log" 8; fi
  fi
  rm -rf "$r30_pd"
}

# Car A: package store, go/store/mem, go/sqlite's CommitAt and the suite's rows ST-10 and ST-20.
r30_files="store/store.go store/doc.go store/rebuild.go store/rebuild_test.go store/mem/mem.go store/mem/mem_test.go
store/mem/conformance_test.go store/storetest sqlite/commit.go sqlite/guard_test.go sqlite/view_test.go"
if sel R30-00 r30; then
  if [ $HAVE_GO -eq 0 ]; then say R30-00 "gofmt -l of car A's files lists no file" "go not on PATH" CNM
  else
    r30_fmt=$(cd /w/go && gofmt -l $r30_files 2>&1)
    r30_rc=$?
    if [ $r30_rc -ne 0 ]; then say R30-00 "gofmt -l of car A's files lists no file" "rc=$r30_rc: $(echo $r30_fmt)" CNM
    elif [ -z "$r30_fmt" ]; then say R30-00 "gofmt -l of car A's files lists no file" "none listed" PASS
    else say R30-00 "gofmt -l of car A's files lists no file" "listed: $(echo $r30_fmt)" FAIL; fi
  fi
fi
go_row R30-0v r30 "go vet ./store/... rc=0" /w/go vet ./store/...

go_row R30-01 r30 "TestRebuild/R30-01 rc=0" /w/go test -run '^TestRebuild$/^R30-01$' ./store/
r30_plant R30-01p "TestRebuild/R30-01 fails on the plant" . ./store/ TestRebuild R30-01 store/rebuild.go \
  's/r\.im\.CommitAt(r\.ctx, r\.seq, r\.ms, r\.group, out)/r.im.CommitAt(r.ctx, r.seq, 0, r.group, out)/'
r30_plant R30-01q "TestRebuild/R30-01 fails on the plant" . ./store/ TestRebuild R30-01 store/rebuild.go \
  's/ops := make(\[\]ecd\.Op, 0, len(d\.Ops))/ops := d.Ops[:0]/'
r30_plant R30-01r "TestRebuild/R30-01 fails on the plant" . ./store/ TestRebuild R30-01 store/rebuild.go \
  's/op\.Value = bytes\.Clone(op\.Value)/_, op.Value = bytes.Clone(op.Value), op.Value/'
r30_plant R30-01m "TestRebuild/R30-01 fails on the plant" . ./store/ TestRebuild R30-01 store/mem/mem.go \
  's/^\tat := ms$/\tat := int64(0)/'
go_row R30-02 r30 "TestRebuild/R30-02 rc=0" /w/go test -run '^TestRebuild$/^R30-02$' ./store/
r30_plant R30-02p "TestRebuild/R30-02 fails on the plant" . ./store/ TestRebuild R30-02 store/mem/mem.go \
  's/^\tif at == 0 {$/\tif at < 0 {/'
go_row R30-03 r30 "TestRebuild/R30-03 rc=0" /w/go test -run '^TestRebuild$/^R30-03$' ./store/
r30_plant R30-03p "TestRebuild/R30-03 fails on the plant" . ./store/ TestRebuild R30-03 store/rebuild.go \
  's/if r\.dropped\[op\.CID\] {/if false \&\& r.dropped[op.CID] {/'
r30_plant R30-03q "TestRebuild/R30-03 fails on the plant" . ./store/ TestRebuild R30-03 store/rebuild.go \
  's/^\tr\.group = append(r\.group, d)$/\tif len(ops) > 0 { r.group = append(r.group, d) }/'
go_row R30-04 r30 "TestRebuild/R30-04 rc=0" /w/go test -run '^TestRebuild$/^R30-04$' ./store/
r30_plant R30-04p "TestRebuild/R30-04 fails on the plant" . ./store/ TestRebuild R30-04 store/rebuild.go \
  's/if !r\.declared\[op\.CID\] {/if false \&\& !r.declared[op.CID] {/'
r30_plant R30-04q "TestRebuild/R30-04 fails on the plant" . ./store/ TestRebuild R30-04 store/rebuild.go \
  's/if len(r\.group) > 0 \&\& ms != r\.ms {/if false \&\& ms != r.ms {/'
r30_plant R30-04r "TestRebuild/R30-04 fails on the plant" . ./store/ TestRebuild R30-04 store/rebuild.go \
  's/if o != ecd\.Committed {/if false \&\& o != ecd.Committed {/'
r30_plant R30-04s "TestRebuild/R30-04 fails on the plant" . ./store/ TestRebuild R30-04 store/rebuild.go \
  's/if r\.declared\[c\] {/if false \&\& r.declared[c] {/'
go_row R30-09 r30 "TestRebuild/R30-09 rc=0" /w/go test -run '^TestRebuild$/^R30-09$' ./store/
r30_plant R30-09p "TestRebuild/R30-09 fails on the plant" . ./store/ TestRebuild R30-09 store/mem/mem.go \
  's/^\tat := ms$/\tat := int64(0)/'

go_row CF-ME30 r30 "TestConformance of go/store/mem rc=0" /w/go test -run '^TestConformance$' ./store/mem/
r30_plant CF-ME30p "TestConformance/ST-10 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-10 \
  store/mem/mem.go 's/^\tat := ms$/\tat := int64(0)/'
r30_plant CF-ME30q "TestConformance/ST-20 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-20 \
  store/storetest/rebuild.go 's/if rebuilt\.log\[0\]\.ms != knownMs {/if rebuilt.log[0].ms == knownMs {/'
r30_plant CF-ME30r "TestConformance/ST-10 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-10 \
  store/mem/mem.go 's/^\tif at == 0 {$/\tif at < 0 {/'
go_row CF-SQ30 r30 "TestConformance of go/sqlite rc=0" /w/go/sqlite test -run '^TestConformance$' .
r30_plant CF-SQ30p "TestConformance/ST-10 of go/sqlite fails on the plant" sqlite . TestConformance ST-10 \
  sqlite/commit.go 's/^\tat := ms$/\tat := int64(0)/'
r30_plant CF-SQ30q "TestConformance/ST-20 of go/sqlite fails on the plant" sqlite . TestConformance ST-20 \
  sqlite/commit.go 's/^\tat := ms$/\tat := int64(0)/'
r30_plant CF-SQ30r "TestConformance/ST-10 of go/sqlite fails on the plant" sqlite . TestConformance ST-10 \
  sqlite/commit.go 's/^\tif at == 0 {$/\tif at < 0 {/'

# car B's rows follow
#   R30-05   TestRebuild/R30-05 (go/sqlite): a store of user version 2 rebuilt into version 3 through one view's Log
#   R30-05p  plant: the parent is written as 16 zero bytes, not NULL, for a zero from (sqlite/rebuild.go)
#   R30-06   TestRebuild/R30-06: a source that fails or panics leaves nothing at the path and no temp file
#   R30-06p  plant: the temp store is written at the path itself (sqlite/rebuild.go)
#   R30-06q  plant: the temp file is not removed, so a leftover makes the next Rebuild fail (sqlite/rebuild.go)
#   R30-07   TestRebuild/R30-07: ErrHeld while an owner holds the path, ErrExist after its Close
#   R30-07p  plant: the path is checked before the lock, so the held case answers ErrExist (sqlite/rebuild.go)
#   R30-08   TestRebuild/R30-08: a version 3 source keeps its store id with a new lineage and a history row of cause rebuild
#   R30-08p  plant: the history row is written with cause create (sqlite/rebuild.go)
#   R30-09s  TestRebuild/R30-09s: SQLite to mem and mem to SQLite equal
#   R30-09sp plant: the Log of a view shifts every commit time by 1 ms (sqlite/read.go)
for r30_n in 05 06 07 08 09s; do
  go_row R30-$r30_n r30 "TestRebuild/R30-$r30_n of go/sqlite rc=0" /w/go/sqlite test -run "^TestRebuild\$/^R30-$r30_n\$" .
done
r30_plant R30-05p "TestRebuild/R30-05 fails on the plant" sqlite . TestRebuild R30-05 sqlite/rebuild.go \
  's/^\tif from\.Lineage != (\[16\]byte{}) {$/\tif true {/'
r30_plant R30-06p "TestRebuild/R30-06 fails on the plant" sqlite . TestRebuild R30-06 sqlite/rebuild.go \
  's/^\ttmp := abs + "\.rebuild"$/\ttmp := abs/'
r30_plant R30-06q "TestRebuild/R30-06 fails on the plant" sqlite . TestRebuild R30-06 sqlite/rebuild.go \
  's/^\tremove(tmp)$/\t_ = tmp/'
r30_plant R30-07p "TestRebuild/R30-07 fails on the plant" sqlite . TestRebuild R30-07 sqlite/rebuild.go \
  's/^\tl, err := lockFile(lockPath(abs))$/\tl, err := lockFile(lockPath(abs)); if e := absent("rebuild", abs); e != nil { err = e }/'
r30_plant R30-08p "TestRebuild/R30-08 fails on the plant" sqlite . TestRebuild R30-08 sqlite/rebuild.go \
  "s/VALUES (?, ?, ?, 'rebuild', ?)/VALUES (?, ?, ?, 'create', ?)/"
r30_plant R30-09sp "TestRebuild/R30-09s fails on the plant" sqlite . TestRebuild R30-09s sqlite/read.go \
  's/^\t\tif err := f(uint64(seq), at\.Int64, d); err != nil {/\t\tif err := f(uint64(seq), at.Int64+1, d); err != nil {/'

# car C's rows follow
#   R30-10   TestRebuildFacade/R30-10 (go/ecr): ecr.Rebuild is SQLite's: a nil catalog refused, an empty source opened, a
#            store at the path refused with ErrExist
#   R30-10p  plant: the facade's Rebuild answers 0 and nil without rebuilding (ecr/ecr.go)
go_row R30-10 r30 "TestRebuildFacade/R30-10 rc=0" /w/go/ecr test -run '^TestRebuildFacade$/^R30-10$' .
r30_plant R30-10p "TestRebuildFacade/R30-10 fails on the plant" ecr . TestRebuildFacade R30-10 ecr/ecr.go \
  's/^\treturn sqlite\.Rebuild(ctx, path, cat, src, from, drops)$/\treturn 0, nil/'
