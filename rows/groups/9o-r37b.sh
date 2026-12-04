# Group vk of Entity Component Runtime, rung 37 car B: the base of the Valkey store (story 59, RUL-0440 items 1, 3
# and 4). go/valkey gains the store's key layout (keys.go), the Store type with Close, Catalog, Identity and Class
# (store.go; Commit, CommitAt, View and Hydrate are cars C and D's), Create and Open with their refusals (open.go),
# the owner lease (own.go) and the catalog record's encoding (catalog.go). go/valkey now requires ecd-runtime/go with
# replace ../, so a plant copies the whole of /w/go. The test rows start their own valkey-server from PATH on a free
# port of 127.0.0.1, AOF fsynced at every write; a test without valkey-server on PATH is skipped before its subtests,
# so its row is CNM, never a pass. The name 9o sorts after 9n-r35l.sh and before 9z-in43.sh. Sourced by the rows
# harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and HAVE_GO.
#
#   VK-13    TestOwn/VK-13: a second Open of a held store answers store.ErrHeld in this process and in another (the
#            test binary run as a child), a second Create answers store.ErrExist; the renewal keeps the lease past
#            three leases; an owner whose token changed is poisoned with ErrHeld and leaves the other token in own;
#            Close releases the lease; a dead owner's lease refuses an Open at once and admits one a lease later
#   VK-13p   plant: the lease is taken by SET own without NX (own.go)
#   VK-14    TestOpen/VK-14: Open reopens a good store with its identity and catalog record, and refuses with ErrFormat
#            a meta format other than ecr-valkey/1 (left as it was, lease released) and a catalog record it cannot
#            read (another encoding, cut short, a digest of other components); the version rule judges its table;
#            Create and Open on a server without AOF answer ErrServer and write nothing
#   VK-14p   plant: the AOF check admits every server (open.go)
#   VK-14v   could-not-measure by design: no valkey-server below 9.2.0 is in the run's inputs, so the refusal of a live
#            old server is not run; VK-14 judges the version rule on its table
#   VK-15    TestOpen/VK-15: Class answers store.D2 after Create and after Open, and meta's class is D2
#   VK-15p   plant: Class answers store.D0 (store.go)
#   VK-16    gofmt -l of car B's files lists none
#
# r37b_plant id expect test case file sedexpr: copies /w/go to a temporary directory, applies the one-line sed to
# go/valkey/<file> there and runs only the subtest case of test in go/valkey there. KILLED: the subtest failed, and
# the observed text names its first failing line. SURVIVED: it passed, or the test failed in another subtest only.
# CNM: the sed did not change exactly one line, the file was missing, the test was skipped (no valkey-server or no go
# on PATH) or panicked, a module was missing, or the subtest did not run, which includes a mutant that does not
# compile.
r37b_path=$PATH
PATH=/w/inputs/valkey:$PATH
export PATH

# r37b_changed A B: the number of lines in which two text files differ (the larger of the removed and added sides).
r37b_changed() {
  r37b_d=$(diff "$1" "$2" 2>/dev/null)
  r37b_nl=$(printf '%s\n' "$r37b_d" | grep -c '^<')
  r37b_ng=$(printf '%s\n' "$r37b_d" | grep -c '^>')
  if [ "$r37b_nl" -gt "$r37b_ng" ]; then echo "$r37b_nl"; else echo "$r37b_ng"; fi
}

r37b_plant() {
  r37b_id=$1 r37b_ex=$2 r37b_test=$3 r37b_case=$4 r37b_file=$5 r37b_sed=$6
  sel "$r37b_id" vk || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$r37b_id" "$r37b_ex" "go not on PATH" CNM; return 0; fi
  r37b_name=$r37b_test/$r37b_case
  r37b_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$r37b_pd/go"
  r37b_f=$r37b_pd/go/valkey/$r37b_file
  if [ ! -f "$r37b_f" ]; then
    say "$r37b_id" "$r37b_ex" "go/valkey/$r37b_file is absent" CNM
    rm -rf "$r37b_pd"
    return 0
  fi
  cp "$r37b_f" "$r37b_pd/orig"
  sed -i "$r37b_sed" "$r37b_f"
  r37b_n=$(r37b_changed "$r37b_pd/orig" "$r37b_f")
  if [ "$r37b_n" -ne 1 ]; then
    say "$r37b_id" "$r37b_ex" "the sed changed $r37b_n lines of go/valkey/$r37b_file, want 1" CNM
  else
    r37b_log=/tmp/rows/$r37b_id.log
    (cd "$r37b_pd/go/valkey" &&
      go test -count=1 -v -timeout 300s -run "^$r37b_test\$/^$r37b_case\$" . >"$r37b_log" 2>&1)
    r37b_rc=$?
    if offline "$r37b_log"; then say "$r37b_id" "$r37b_ex" "module not found" CNM
    elif grep -q '^panic:' "$r37b_log"; then
      say "$r37b_id" "$r37b_ex" "rc=$r37b_rc, $r37b_test panicked: $(why_of "$r37b_log")" CNM
    elif grep -q -E "^ *--- FAIL: $r37b_name " "$r37b_log"; then
      say "$r37b_id" "$r37b_ex" "rc=$r37b_rc, $r37b_name FAIL: $(why_of "$r37b_log")" KILLED
    elif grep -q "^--- FAIL: $r37b_test " "$r37b_log"; then
      say "$r37b_id" "$r37b_ex" "rc=$r37b_rc, $r37b_test FAIL, but not in $r37b_name" SURVIVED
    elif grep -q "^--- SKIP: $r37b_test " "$r37b_log"; then
      say "$r37b_id" "$r37b_ex" "$r37b_test skipped: $(grep -m1 -o 'could-not-measure.*' "$r37b_log" | cut -c1-100)" CNM
    elif [ $r37b_rc -eq 0 ] && grep -q -E "^ *--- PASS: $r37b_name " "$r37b_log"; then
      say "$r37b_id" "$r37b_ex" "rc=0, $r37b_name PASS" SURVIVED
    else say "$r37b_id" "$r37b_ex" "rc=$r37b_rc, $r37b_name did not run" CNM; head_of "$r37b_log" 8; fi
  fi
  rm -rf "$r37b_pd"
}

go_row VK-13 vk "TestOwn/VK-13 rc=0" /w/go/valkey test -run '^TestOwn$/^VK-13$' .
r37b_plant VK-13p "TestOwn/VK-13 fails on the plant" TestOwn VK-13 own.go \
  's/^\(\t*\)return \[\]string{"SET", k\.own(), token, "NX", "PX", leaseMS(lease)}$/\1return []string{"SET", k.own(), token, "PX", leaseMS(lease)}/'
go_row VK-14 vk "TestOpen/VK-14 rc=0" /w/go/valkey test -run '^TestOpen$/^VK-14$' .
r37b_plant VK-14p "TestOpen/VK-14 fails on the plant" TestOpen VK-14 open.go \
  's/^\(\t*\)if aof := infoField(per, "aof_enabled"); aof != "1" {$/\1if aof := infoField(per, "aof_enabled"); aof == "never" {/'
if sel VK-14v vk; then
  say VK-14v "Open refuses a live server below 9.2.0" \
    "no valkey-server below 9.2.0 in the run's inputs; VK-14 judges the version rule on its table" CNM
fi
go_row VK-15 vk "TestOpen/VK-15 rc=0" /w/go/valkey test -run '^TestOpen$/^VK-15$' .
r37b_plant VK-15p "TestOpen/VK-15 fails on the plant" TestOpen VK-15 store.go \
  's/^func (s \*Store) Class() store\.Class { return store\.D2 }$/func (s *Store) Class() store.Class { return store.D0 }/'

r37b_files="valkey/keys.go valkey/store.go valkey/open.go valkey/own.go valkey/catalog.go valkey/doc.go
valkey/open_test.go valkey/own_test.go"
if sel VK-16 vk; then
  if [ $HAVE_GO -eq 0 ]; then say VK-16 "gofmt -l of car B's files lists no file" "go not on PATH" CNM
  else
    r37b_fmt=$(cd /w/go && gofmt -l $r37b_files 2>&1)
    r37b_rc=$?
    if [ $r37b_rc -ne 0 ]; then say VK-16 "gofmt -l of car B's files lists no file" "rc=$r37b_rc: $(echo $r37b_fmt)" CNM
    elif [ -z "$r37b_fmt" ]; then say VK-16 "gofmt -l of car B's files lists no file" "none listed" PASS
    else say VK-16 "gofmt -l of car B's files lists no file" "listed: $(echo $r37b_fmt)" FAIL; fi
  fi
fi

PATH=$r37b_path
export PATH
