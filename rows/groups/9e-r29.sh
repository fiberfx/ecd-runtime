# Group r29 of Entity Component Runtime: rung 29, the host takes any store (RUL-0434 item 1, RUL-0435 item 4; the
# contract is specs/ecd_runtime/rungs/ecd_runtime.rung.29.md in the KAN home). ecr.Options.Store, a store.Store that the
# caller opened and owns, replaces Path and Create; Open opens no file; a Host owns the store once Open returns it, and
# an Open that fails leaves the store open; Host keeps its fields unexported behind Store, Engine and Cold. Car CH's
# rows and plants on go/ecr. The name 9e sorts after 9d-r27.sh and before 9z-in43.sh. Sourced by the rows harness from
# /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   H29-01   TestHostStores/H29-01 (go/ecr): one host body on the mem store and on SQLite's from CreateStore: a deed
#            committed before Open is in the engine after it, a flush commits into the store, h.Store().View and
#            h.Engine() answer both entities, Cold() is nil, and both stores answer the same
#   H29-01p  plant: Open hydrates each All kind with a catalog of no kind (ecr/ecr.go)
#   H29-01q  plant: Cold returns an empty map where it returns nil (ecr/ecr.go)
#   H29-02   TestHostStores/H29-02 (go/ecr): a nil Options.Store is refused with ErrConfig before an engine is built
#   H29-02p  plant: the refusal of a nil Store wraps ErrValue (ecr/ecr.go)
#   H29-03   TestHostStores/H29-03 (go/ecr): an Open refused in its first step and one that fails while it hydrates
#            leave the store open, a View answers, and the test closes it
#   H29-03p  plant: the refusal of a DeedKind that is not a kind closes the store (ecr/ecr.go)
#   H29-04   TestHostStores/H29-04 (go/ecr): Host.Close closes the store, so a later View answers ErrClosed
#   H29-04p  plant: Close closes the store only when it has none (ecr/ecr.go)
#   H29-11   TestOpenContext (go/ecr): row V26-11 on an opened store: a done ctx fails Open, which closes its engine and
#            leaves the store open, the caller's to close or to pass to a new Open
#   H29-11p  plant: an Open that fails while it hydrates closes the store (ecr/ecr.go;
#            V26-11/cancelled_while_Open_hydrates)
#
# r29_plant id expect mod pkg test case file sedexpr: as v26_plant in 9b-v26.sh: copies /w/go, applies the one-line
# sed to go/<file> in the copy and runs only the named test of package pkg in module directory go/<mod>. KILLED: the
# test failed in its case (the whole test when case is empty). SURVIVED: it passed, or failed in another case only.
# CNM: the sed did not change exactly one line, the file was missing, the test panicked or did not run.
r29_plant() {
  r29_id=$1 r29_ex=$2 r29_mod=$3 r29_pkg=$4 r29_test=$5 r29_case=$6 r29_file=$7 r29_sed=$8
  sel "$r29_id" r29 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r29_id" "$r29_ex" "go not on PATH" CNM; return 0; fi
  r29_name=$r29_test
  if [ -n "$r29_case" ]; then r29_name=$r29_test/$r29_case; fi
  r29_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r29_pd/go"
  r29_f=$r29_pd/go/$r29_file
  if [ ! -f "$r29_f" ]; then
    say "$r29_id" "$r29_ex" "go/$r29_file is absent" CNM
    rm -rf "$r29_pd"
    return 0
  fi
  cp "$r29_f" "$r29_pd/orig.go"
  sed -i "$r29_sed" "$r29_f"
  r29_n=$(diff "$r29_pd/orig.go" "$r29_f" | grep -c '^>')
  if [ "$r29_n" -ne 1 ]; then
    say "$r29_id" "$r29_ex" "the sed changed $r29_n lines of go/$r29_file, want 1" CNM
  else
    r29_log=/tmp/rows/$r29_id.log
    (cd "$r29_pd/go/$r29_mod" && go test -count=1 -v -timeout 900s -run "^$r29_test\$" "$r29_pkg" >"$r29_log" 2>&1)
    r29_rc=$?
    if offline "$r29_log"; then say "$r29_id" "$r29_ex" "module not found" CNM
    elif grep -q '^panic:' "$r29_log"; then
      say "$r29_id" "$r29_ex" "rc=$r29_rc, $r29_test panicked: $(why_of "$r29_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r29_name " "$r29_log"; then
      say "$r29_id" "$r29_ex" "rc=$r29_rc, $r29_name FAIL: $(why_of "$r29_log")" KILLED
    elif grep -q "^--- FAIL: $r29_test " "$r29_log"; then
      say "$r29_id" "$r29_ex" "rc=$r29_rc, $r29_test FAIL, but not in $r29_name" SURVIVED
    elif [ $r29_rc -eq 0 ] && grep -q "^--- PASS: $r29_test " "$r29_log"; then
      say "$r29_id" "$r29_ex" "rc=0, $r29_test PASS" SURVIVED
    else say "$r29_id" "$r29_ex" "rc=$r29_rc, the test did not run" CNM; head_of "$r29_log" 8; fi
  fi
  rm -rf "$r29_pd"
}

go_row H29-01 r29 "TestHostStores/H29-01 rc=0" /w/go/ecr test -run '^TestHostStores$/^H29-01$' .
r29_plant H29-01p "TestHostStores/H29-01 fails on the plant" ecr . TestHostStores H29-01 ecr/ecr.go \
  's/^\(\t*\)_, err := s\.Hydrate(ctx, e, &one)$/\1_, err := s.Hydrate(ctx, e, withoutAll(\&one))/'
r29_plant H29-01q "TestHostStores/H29-01 fails on the plant" ecr . TestHostStores H29-01 ecr/ecr.go \
  's/^func (h \*Host) Cold() map\[Kind\]error { return h\.cold }$/func (h *Host) Cold() map[Kind]error { return map[Kind]error{} }/'
go_row H29-02 r29 "TestHostStores/H29-02 rc=0" /w/go/ecr test -run '^TestHostStores$/^H29-02$' .
r29_plant H29-02p "TestHostStores/H29-02 fails on the plant" ecr . TestHostStores H29-02 ecr/ecr.go \
  's/options have no Store: %w", ErrConfig)$/options have no Store: %w", ErrValue)/'
go_row H29-03 r29 "TestHostStores/H29-03 rc=0" /w/go/ecr test -run '^TestHostStores$/^H29-03$' .
r29_plant H29-03p "TestHostStores/H29-03 fails on the plant" ecr . TestHostStores H29-03 ecr/ecr.go \
  's/^\(\t*\)return nil, \(fmt\.Errorf("ecr: open: options DeedKind %v is not a kind: %w", o\.DeedKind, ErrConfig)\)$/\1return nil, errors.Join(\2, o.Store.Close())/'
go_row H29-04 r29 "TestHostStores/H29-04 rc=0" /w/go/ecr test -run '^TestHostStores$/^H29-04$' .
r29_plant H29-04p "TestHostStores/H29-04 fails on the plant" ecr . TestHostStores H29-04 ecr/ecr.go \
  's/^\(\t*\)if h\.store != nil {$/\1if h.store == nil {/'
go_row H29-11 r29 "TestOpenContext rc=0" /w/go/ecr test -run '^TestOpenContext$' .
r29_plant H29-11p "TestOpenContext/V26-11/cancelled_while_Open_hydrates fails on the plant" ecr . TestOpenContext \
  V26-11/cancelled_while_Open_hydrates ecr/ecr.go \
  's/^\(\t*\)cold, err := hydrate(ctx, o\.Store, e, o\.Catalog)$/\1cold, err := hydrate(ctx, o.Store, e, o.Catalog); if err != nil { o.Store.Close() }/'
