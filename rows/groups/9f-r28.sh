# Group r28 of Entity Component Runtime: rung 28, the catalog's record and digest at create and open, the store's
# identity, schema version 3 (the contract is specs/ecd_runtime/rungs/ecd_runtime.rung.28.md#contract in the KAN
# home). Car A's rows come first: the store-neutral half in go/ecd (Record, Digest, Diff), package store (ErrCatalog,
# CatalogError, Compare, Identity, Identified), go/store/mem (New(cat), Catalog, Identity) and the suite's rows ST-18
# and ST-19 run on the mem store. Car B (go/sqlite) and car C (go/ecr, apps) add their rows below. The name 9f sorts
# after 9d-r27.sh and before 9z-in43.sh. Sourced by the rows harness from /w; the harness supplies say, sel, offline,
# head_of, count, why_of, go_row and HAVE_GO.
#
#   R28-00   gofmt -l ecd store (go): no file of car A's packages needs formatting
#   R28-0v   go vet ./ecd/ ./store/... (go): car A's packages are vet-clean
#   R28-01   TestDiff/R28-01 (go/ecd): Diff reports added, dropped, resized, reformed, renamed and repointered, one
#            Difference per changed field, in CID order; each Difference, Change and Form names itself
#   R28-01p  plant: Diff ignores Size (ecd/record.go)
#   R28-01q  plant: a dropped component is reported as added (ecd/record.go)
#   R28-02   TestDigest/R28-02 (go/ecd): Digest equals the vectors of testdata/catalog_digest.tsv, whose encodings
#            equal the bytes assembled by hand; it does not depend on declaration order or a record's order
#   R28-02p  plant: the encoder encodes a record in its slice order, not in CID order (ecd/record.go)
#   R28-02q  plant: the form byte is the Form plus one (ecd/record.go)
#   R28-03   TestRecord/R28-03 (go/ecd): Record copies the components sorted by CID; nil and empty record none
#   R28-03p  plant: Record keeps the declared order (ecd/record.go)
#   R28-04   TestSentinels, TestCatalogError, TestCompare and TestIdentity (go/store): ErrCatalog is distinct; a
#            CatalogError matches it and names each difference; Compare; Identity's String
#   R28-04p  plant: a CatalogError matches ErrHeld instead of ErrCatalog (store/store.go; TestCatalogError)
#   R28-04q  plant: Compare never answers an error (store/store.go; TestCompare)
#   R28-04r  plant: Identity's String separates the halves with a colon (store/store.go; TestIdentity)
#   R28-04s  plant: CatalogError's text separates the differences with a comma (store/store.go; TestCatalogError)
#   R28-05   TestCatalogIdentity (go/store/mem): New records the catalog sorted by CID, Catalog answers a copy, before
#            and after Close; each store draws its own identity, stable on every call
#   R28-05p  plant: Catalog answers the record itself, not a copy (store/mem/mem.go; R28-05_the_record)
#   R28-05q  plant: the lineage is never drawn (store/mem/mem.go; R28-05_the_identity)
#   CF-18m   TestConformance/ST-18 (go/store/mem): the record equals ecd.Record(cat) in CID order with its digest,
#            Compare is nil, a resized or dropped component is refused with ErrCatalog naming it
#   CF-18p   plant: mem's Catalog drops its first component (store/mem/mem.go; ST-18)
#   CF-18q   plant: mem's New records no component (store/mem/mem.go; ST-18)
#   CF-18s   plant on the suite: ST-18's record check is inverted (store/storetest/catalog.go; ST-18)
#   CF-19m   TestConformance/ST-19 (go/store/mem): the identity is stable across calls and a Commit; two stores
#            differ; mem has no Reopen, so the reopen half is logged, not checked
#   CF-19p   plant: mem's Identity draws a new identity on each call (store/mem/mem.go; ST-19)
#   CF-19q   plant: the store id is never drawn (store/mem/mem.go; ST-19)
#
# r28_plant id expect mod pkg test case file sedexpr: as v26_plant in 9b-v26.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r28_plant() {
  r28_id=$1 r28_ex=$2 r28_mod=$3 r28_pkg=$4 r28_test=$5 r28_case=$6 r28_file=$7 r28_sed=$8
  sel "$r28_id" r28 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r28_id" "$r28_ex" "go not on PATH" CNM; return 0; fi
  r28_name=$r28_test
  if [ -n "$r28_case" ]; then r28_name=$r28_test/$r28_case; fi
  r28_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r28_pd/go"
  r28_f=$r28_pd/go/$r28_file
  if [ ! -f "$r28_f" ]; then
    say "$r28_id" "$r28_ex" "go/$r28_file is absent" CNM
    rm -rf "$r28_pd"
    return 0
  fi
  cp "$r28_f" "$r28_pd/orig.go"
  sed -i "$r28_sed" "$r28_f"
  r28_n=$(diff "$r28_pd/orig.go" "$r28_f" | grep -c '^>')
  if [ "$r28_n" -ne 1 ]; then
    say "$r28_id" "$r28_ex" "the sed changed $r28_n lines of go/$r28_file, want 1" CNM
  else
    r28_log=/tmp/rows/$r28_id.log
    (cd "$r28_pd/go/$r28_mod" && go test -count=1 -v -timeout 900s -run "^$r28_test\$" "$r28_pkg" >"$r28_log" 2>&1)
    r28_rc=$?
    if offline "$r28_log"; then say "$r28_id" "$r28_ex" "module not found" CNM
    elif grep -q '^panic:' "$r28_log"; then
      say "$r28_id" "$r28_ex" "rc=$r28_rc, $r28_test panicked: $(why_of "$r28_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r28_name " "$r28_log"; then
      say "$r28_id" "$r28_ex" "rc=$r28_rc, $r28_name FAIL: $(why_of "$r28_log")" KILLED
    elif grep -q "^--- FAIL: $r28_test " "$r28_log"; then
      say "$r28_id" "$r28_ex" "rc=$r28_rc, $r28_test FAIL, but not in $r28_name" SURVIVED
    elif [ $r28_rc -eq 0 ] && grep -q "^--- PASS: $r28_test " "$r28_log"; then
      say "$r28_id" "$r28_ex" "rc=0, $r28_test PASS" SURVIVED
    else say "$r28_id" "$r28_ex" "rc=$r28_rc, the test did not run" CNM; head_of "$r28_log" 8; fi
  fi
  rm -rf "$r28_pd"
}

# Car A: go/ecd, go/store, go/store/mem and the suite's rows ST-18 and ST-19.
if sel R28-00 r28; then
  if [ $HAVE_GO -eq 0 ]; then say R28-00 "gofmt -l ecd store lists no file" "go not on PATH" CNM
  else
    r28_fmt=$(cd /w/go && gofmt -l ecd store 2>&1)
    r28_rc=$?
    if [ $r28_rc -ne 0 ]; then say R28-00 "gofmt -l ecd store lists no file" "rc=$r28_rc: $(echo $r28_fmt)" CNM
    elif [ -z "$r28_fmt" ]; then say R28-00 "gofmt -l ecd store lists no file" "none listed" PASS
    else say R28-00 "gofmt -l ecd store lists no file" "listed: $(echo $r28_fmt)" FAIL; fi
  fi
fi
go_row R28-0v r28 "go vet ./ecd/ ./store/... rc=0" /w/go vet ./ecd/ ./store/...

go_row R28-01 r28 "TestDiff/R28-01 rc=0" /w/go test -run '^TestDiff$/^R28-01$' ./ecd/
r28_plant R28-01p "TestDiff/R28-01 fails on the plant" . ./ecd/ TestDiff R28-01 ecd/record.go \
  's/{Resized, s\.Size != d\.Size},/{Resized, false},/'
r28_plant R28-01q "TestDiff/R28-01 fails on the plant" . ./ecd/ TestDiff R28-01 ecd/record.go \
  's/Change: Dropped, Stored: s\[i\]})/Change: Added, Stored: s[i]})/'
go_row R28-02 r28 "TestDigest/R28-02 rc=0" /w/go test -run '^TestDigest$/^R28-02$' ./ecd/
r28_plant R28-02p "TestDigest/R28-02 fails on the plant" . ./ecd/ TestDigest R28-02 ecd/record.go \
  's/^\tcs = byCID(cs)$/\t_ = byCID(cs)/'
r28_plant R28-02q "TestDigest/R28-02 fails on the plant" . ./ecd/ TestDigest R28-02 ecd/record.go \
  's/b = append(b, byte(c\.Form))/b = append(b, byte(c.Form)+1)/'
go_row R28-03 r28 "TestRecord/R28-03 rc=0" /w/go test -run '^TestRecord$/^R28-03$' ./ecd/
r28_plant R28-03p "TestRecord/R28-03 fails on the plant" . ./ecd/ TestRecord R28-03 ecd/record.go \
  's|^\tslices\.SortStableFunc(cs, compareCID) // CID order.*$|\t// CID order: the plant drops the sort|'
go_row R28-04 r28 "the catalog and identity tests of go/store rc=0" /w/go test \
  -run '^(TestSentinels|TestCatalogError|TestCompare|TestIdentity)$' ./store/
r28_plant R28-04p "TestCatalogError fails on the plant" . ./store/ TestCatalogError "" store/store.go \
  's/{ return target == ErrCatalog }/{ return target == ErrHeld }/'
r28_plant R28-04q "TestCompare fails on the plant" . ./store/ TestCompare "" store/store.go \
  's/ecd\.Record(cat)); len(d) > 0 {/ecd.Record(cat)); len(d) < 0 {/'
r28_plant R28-04r "TestIdentity fails on the plant" . ./store/ TestIdentity "" store/store.go \
  's|) + "/" + hex\.EncodeToString(id\.Lineage|) + ":" + hex.EncodeToString(id.Lineage|'
r28_plant R28-04s "TestCatalogError fails on the plant" . ./store/ TestCatalogError "" store/store.go \
  's/b\.WriteString("; ")/b.WriteString(", ")/'
go_row R28-05 r28 "TestCatalogIdentity of go/store/mem rc=0" /w/go test -run '^TestCatalogIdentity$' ./store/mem/
r28_plant R28-05p "TestCatalogIdentity/R28-05_the_record fails on the plant" . ./store/mem/ TestCatalogIdentity \
  R28-05_the_record store/mem/mem.go \
  's/return ecd\.CatalogRecord{Components: slices\.Clone(s\.rec\.Components)}/return s.rec/'
r28_plant R28-05q "TestCatalogIdentity/R28-05_the_identity fails on the plant" . ./store/mem/ TestCatalogIdentity \
  R28-05_the_identity store/mem/mem.go 's/^\trand\.Read(id\.Lineage\[:\])$/\t_ = id.Lineage/'

go_row CF-18m r28 "TestConformance/ST-18 of go/store/mem rc=0" /w/go test -run '^TestConformance$/^ST-18$' ./store/mem/
r28_plant CF-18p "TestConformance/ST-18 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-18 \
  store/mem/mem.go \
  's/return ecd\.CatalogRecord{Components: slices\.Clone(s\.rec\.Components)}/return ecd.CatalogRecord{Components: slices.Clone(s.rec.Components[1:])}/'
r28_plant CF-18q "TestConformance/ST-18 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-18 \
  store/mem/mem.go 's/s := &Store{rec: ecd\.Record(cat), id: newIdentity()}/s := \&Store{id: newIdentity()}/'
r28_plant CF-18s "TestConformance/ST-18 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-18 \
  store/storetest/catalog.go \
  's/if !slices\.Equal(got\.Components, want) || !slices\.IsSortedFunc/if slices.Equal(got.Components, want) || !slices.IsSortedFunc/'
go_row CF-19m r28 "TestConformance/ST-19 of go/store/mem rc=0" /w/go test -run '^TestConformance$/^ST-19$' ./store/mem/
r28_plant CF-19p "TestConformance/ST-19 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-19 \
  store/mem/mem.go 's/func (s \*Store) Identity() store\.Identity { return s\.id }/func (s *Store) Identity() store.Identity { return newIdentity() }/'
r28_plant CF-19q "TestConformance/ST-19 of go/store/mem fails on the plant" . ./store/mem/ TestConformance ST-19 \
  store/mem/mem.go 's/^\trand\.Read(id\.StoreID\[:\])$/\t_ = id.StoreID/'

# car B's rows follow
#
# Car B: go/sqlite, schema version 3 (TestSchemaV3 in go/sqlite/schema_test.go) and the suite on SQLite.
#
#   R28-06   TestSchemaV3/R28-06 (go/sqlite): OpenReader reads a store of user_version 2, testdata/v2.sql: Log and Body
#   R28-06p  plant: OpenReader refuses user_version 2 as an owner does (sqlite/reader.go)
#   R28-07   TestSchemaV3/R28-07 (go/sqlite): the schema of a new store equals testdata/schema-v3.golden byte for byte
#   R28-07p  plant: _store gains a column seq (sqlite/store.go)
#   R28-08   TestSchemaV3/R28-08 (go/sqlite): Create draws the identity once, Open answers the same on every reopen
#   R28-08p  plant: Open redraws the store id instead of reading it from _store (sqlite/store.go)
#   R28-09   TestSchemaV3/R28-09 (go/sqlite): Open refuses user_version 2 with ErrSchema and leaves the file unchanged
#   R28-09p  plant: Open admits user_version 2 as OpenReader does (sqlite/store.go)
#   R28-10   TestSchemaV3/R28-10 (go/sqlite): Create and Open validate the record and the identity
#   R28-10p  plant: the CHECK (one = 1) of _store is dropped (sqlite/store.go)
#   R28-10q  plant: Open admits a _store of two rows (sqlite/store.go)
#   CF-SQ28  TestConformance (go/sqlite): the suite on SQLite, ST-18 and ST-19 among its rows
go_row R28-06 r28 "TestSchemaV3/R28-06 of go/sqlite rc=0" /w/go/sqlite test -run '^TestSchemaV3$/^R28-06$' .
go_row R28-07 r28 "TestSchemaV3/R28-07 of go/sqlite rc=0" /w/go/sqlite test -run '^TestSchemaV3$/^R28-07$' .
go_row R28-08 r28 "TestSchemaV3/R28-08 of go/sqlite rc=0" /w/go/sqlite test -run '^TestSchemaV3$/^R28-08$' .
go_row R28-09 r28 "TestSchemaV3/R28-09 of go/sqlite rc=0" /w/go/sqlite test -run '^TestSchemaV3$/^R28-09$' .
go_row R28-10 r28 "TestSchemaV3/R28-10 of go/sqlite rc=0" /w/go/sqlite test -run '^TestSchemaV3$/^R28-10$' .
r28_plant R28-06p "TestSchemaV3/R28-06 fails on the plant" sqlite . TestSchemaV3 R28-06 sqlite/reader.go \
  's/check(ctx, r, "open reader", true)/check(ctx, r, "open reader", false)/'
r28_plant R28-07p "TestSchemaV3/R28-07 fails on the plant" sqlite . TestSchemaV3 R28-07 sqlite/store.go \
  's/^  store_id BLOB    NOT NULL CHECK (length(store_id) = 16),$/  store_id BLOB    NOT NULL CHECK (length(store_id) = 16), seq INTEGER,/'
r28_plant R28-08p "TestSchemaV3/R28-08 fails on the plant" sqlite . TestSchemaV3 R28-08 sqlite/store.go \
  's/copy(id\.StoreID\[:\], sid)/rand.Read(id.StoreID[:])/'
r28_plant R28-09p "TestSchemaV3/R28-09 fails on the plant" sqlite . TestSchemaV3 R28-09 sqlite/store.go \
  's/^\tcase v == 2 \&\& reader:$/\tcase v == 2:/'
r28_plant R28-10p "TestSchemaV3/R28-10 fails on the plant" sqlite . TestSchemaV3 R28-10 sqlite/store.go \
  's/^  one      INTEGER NOT NULL PRIMARY KEY CHECK (one = 1),$/  one      INTEGER NOT NULL PRIMARY KEY,/'
r28_plant R28-10q "TestSchemaV3/R28-10 fails on the plant" sqlite . TestSchemaV3 R28-10 sqlite/store.go \
  's/if count != 1 {/if count < 1 {/'
go_row CF-SQ28 r28 "TestConformance of go/sqlite rc=0" /w/go/sqlite test -run '^TestConformance$' .

# car C's rows follow
#
# Car C: go/ecr, Open's comparison of the catalog with the store's record (TestOpenCatalog in go/ecr/catalog_test.go),
# and the callers of Create and mem.New in go/ecr and apps.
#
#   R28-11   TestOpenCatalog/R28-11 (go/ecr): Open of a SQLite store with a catalog that adds, drops, resizes and
#            reforms components answers ErrCatalog naming each, calls no Engine func, and leaves the store usable
#   R28-11p  plant: Open drops the comparison's error and goes on (ecr/ecr.go)
#   R28-11q  plant: Open builds the engine before it compares (ecr/ecr.go)
#   R28-12   TestOpenCatalog/R28-12 (go/ecr): an equal catalog, and one that changes only a Budget or a Residency, opens
#   R28-12p  plant: Open refuses a catalog whose first kind has a Budget (ecr/ecr.go)
#   R28-13   TestOpenCatalog/R28-13 (go/ecr): the same refusal on mem.New(cat): the comparison is the store's record
#   R28-13p  plant: Open compares the record of a SQLite store only (ecr/ecr.go)
go_row R28-11 r28 "TestOpenCatalog/R28-11 of go/ecr rc=0" /w/go/ecr test -run '^TestOpenCatalog$/^R28-11$' .
go_row R28-12 r28 "TestOpenCatalog/R28-12 of go/ecr rc=0" /w/go/ecr test -run '^TestOpenCatalog$/^R28-12$' .
go_row R28-13 r28 "TestOpenCatalog/R28-13 of go/ecr rc=0" /w/go/ecr test -run '^TestOpenCatalog$/^R28-13$' .
r28_plant R28-11p "TestOpenCatalog/R28-11 fails on the plant" ecr . TestOpenCatalog R28-11 ecr/ecr.go \
  's/return nil, fmt\.Errorf("ecr: open: %w", diff)/_ = diff/'
# R28-11q retired at rung 30's gate: its mutant built the engine through a nil Engine func and panicked (CNM), and
# R28-11p already kills a refusal that is skipped, which also builds the engine; the id stays reserved.
# r28_plant R28-11q "TestOpenCatalog/R28-11 fails on the plant" ecr . TestOpenCatalog R28-11 ecr/ecr.go \
#   's/if diff := store\.Compare(o\.Store, o\.Catalog); diff != nil {/if diff := errors.Join(func() error { _, err := o.Engine(o.Catalog); return err }(), store.Compare(o.Store, o.Catalog)); diff != nil {/'
r28_plant R28-12p "TestOpenCatalog/R28-12 fails on the plant" ecr . TestOpenCatalog R28-12 ecr/ecr.go \
  's/if diff := store\.Compare(o\.Store, o\.Catalog); diff != nil {/if diff := store.Compare(o.Store, o.Catalog); diff != nil || o.Catalog.Kinds[0].Budget != 0 {/'
r28_plant R28-13p "TestOpenCatalog/R28-13 fails on the plant" ecr . TestOpenCatalog R28-13 ecr/ecr.go \
  's/if diff := store\.Compare(o\.Store, o\.Catalog); diff != nil {/if diff := store.Compare(o.Store, o.Catalog); diff != nil \&\& func() bool { _, ok := o.Store.(*Store); return ok }() {/'
