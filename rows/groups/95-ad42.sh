# Group ad42 of Entity Component Runtime: story 42, ecr.Open serves the All kinds on Jacquard (rung 22, epic 7). Open
# hydrates each All kind of the catalog from one read transaction of the owner store, with a peak heap within G6, so
# reads and declared queries of an All kind answer from the engine; a kind whose rows exceed its Budget, or that holds
# an entity alive with no component value, stays Cold and is named in Host.Cold; a panic in a hydration makes the engine
# Stale and fails Open. The rows L11, L13 and L14 of the contract
# (specs/ecd_runtime/ecd_runtime.specs.md#rows), which rule E9 asks of an engine admitted for All kinds, run here on
# Jacquard through Open. L16 has no row: its premises, the gen job of mx.yml and the tables ecd_query and ecd_build,
# do not exist. The number 95 is above every group file present.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   AD-01           TestOpenAll (go/ecr): on a new store and on a store with entities of the All kinds aaa and ccc,
#                   Open returns every All kind Warm at the store's seq, Cold nil, each kind hydrated by one Hydrate
#                   call that yields every stored row of the kind; the Touched kind is not hydrated (criterion A1)
#   AD-01p          plant: Open hydrates the whole catalog for each All kind, so each kind is hydrated twice
#                   (ecr.go; TestOpenAll)
#   AD-02           TestReadHost (go/ecr, internal/llm): after a reopen, GetCnv, GetArc, Pinned.Has and Engine.Get
#                   answer from the engine, not ErrCold, as the store holds each entity, before and after a further
#                   flush; Session.Get of the Touched kind answers ErrMiss (criterion A2)
#   AD-02p          plant: Open hydrates no All kind, as before rung 22, so the reads answer ErrCold (ecr.go;
#                   TestReadHost)
#   AD-03           TestQueryHost (go/ecr): after a reopen of a store of 100,000 entities of aaa and 1,000 of ccc,
#                   every declared query answers from the engine what its SQL twin answers at the store's seq, and
#                   again after a flush of destroys, unsets and sets (criterion A3, row MQ-01's parity through Open)
#   AD-03p          plant: the hydration reads no row of the tag 3 (sqlite/read.go; TestQueryHost)
#   AD-04           TestBudgetHost (go/ecr): when aaa's rows exceed its Budget, Open returns the Host with Cold holding
#                   aaa alone, matching ErrBudget; aaa answers ErrCold to a Get and to its queries, ccc after it is
#                   Warm, the store reads aaa; with both kinds over their Budget the engine is at the store's seq and a
#                   flush applies; a reopen with no limit serves aaa as the store holds it (bad input)
#   AD-04p          plant: Open fails when an All kind exceeds its Budget (ecr.go; TestBudgetHost)
#   AD-04q          plant: a kind over its Budget ends the hydration, so ccc after it stays Cold (ecr.go;
#                   TestBudgetHost)
#   AD-05           TestStaleHost (go/ecr): a panic in the hydration of aaa, injected in the source of Jacquard's
#                   Hydrate, makes the engine Stale, every read answers ErrStale, and Open returns no Host and an
#                   error that matches ErrStale after closing the engine; a new Open serves the store (bad input)
#   AD-05p          plant: Open drops the error of the hydration and returns a Host over the stale engine (ecr.go;
#                   TestStaleHost)
#   AD-06           TestPeakHost (go/ecr), a gate row run with ECDRT_GATES=1: Open of a store of 100,000 entities of one
#                   All kind, each with 8 components of 8 bytes, G6's fixture, grows the heap objects, with the collector
#                   off, by at most 2 times their growth after a collection, and logs the ratio as "AD-06" (criterion A1,
#                   the peak of G6)
#   AD-06p          plant: the hydration copies each stored id and value of every row into a new slice, as database/sql
#                   does (sqlite/cconn.go; TestPeakHost)
#   AD-07           TestEmptyHost (go/ecr): when aaa holds an entity x alive with no component value, Open returns the
#                   Host with Cold holding aaa alone, matching ErrCold and naming x, ccc Warm; a Set on x commits and the
#                   engine stays at the store's seq, aaa Cold, not Stale; once x holds a component a reopen serves aaa
#                   (bad input)
#   AD-07p          plant: the hydration reads no live entity with no component value, so the kind loads without x and
#                   the Set makes the engine Stale (sqlite/read.go; TestEmptyHost)
#   AD-07q          plant: [retired in rung 31] Open leaves only a kind over its Budget Cold, so the refusal of x fails Open (ecr.go;
#                   TestEmptyHost)
#   AD-07s          TestHydrateEmpty (go/sqlite): Store.Hydrate refuses aaa, while it holds an entity spawned with no set
#                   or with its last component unset, with an error that matches ErrCold and names it, and the engine
#                   stays new with aaa Cold; a destroyed entity is passed over, and ccc still loads
#   AD-07sp         plant: the same plant as AD-07p, seen by the store (sqlite/read.go; TestHydrateEmpty)
#   L11-jacquard    TestL11Host (go/ecr): 10,000 random ops flushed through a Host, spawns with no set, tag-only
#                   spawns, unsets of a last component and the destroy of a table's last and only row among them; every
#                   read equals the store, each kind counts the store's live entities and the kind-scoped queries
#                   answer their own kind; a spawn of an undeclared kind is refused with ErrKind by Flush and Apply
#   L11-jacquard-p  plant: Jacquard keys an archetype by its component set alone, ignoring the kind
#                   (engine/jacquard/graph.go; TestL11Host)
#   L13-jacquard    TestL13Host (go/ecr): Open hydrates 100,000 entities of aaa and the engine equals the store; a
#                   panic injected at the 50,000th row makes the engine Stale and every read answers ErrStale; the
#                   engine of a new Open equals the store
#   L13-jacquard-p  plant: Jacquard recovers a panic in a hydration without becoming Stale
#                   (engine/jacquard/hydrate.go; TestL13Host)
#   L14-jacquard    TestL14Host (go/ecr): while ccc is Cold, its Budget below its rows, each query on it answers
#                   ErrCold, never an empty answer, and the store's twin is the caller's answer, which the engine gives
#                   once ccc is Warm; a stale engine answers ErrStale, and the rebuilt engine the twins
#   L14-jacquard-p  plant: Jacquard answers a query on a Cold kind with no eid and no error
#                   (engine/jacquard/query.go; TestL14Host)
#
# The rows load the driver and its modules from the module inputs, as the rows of group sq40 do.
#
# ad42_plant id expect mod pkg test file sedexpr: copies /w/go to a temporary directory, applies the one-line sed to
# go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy. The copy is
# the whole of /w/go, since go/ecr replaces the main module and go/sqlite by directories of the copy. KILLED: the test
# failed, and the observed text names its first failing line. SURVIVED: it passed. CNM: the sed did not change exactly
# one line, the file or a module was missing, the test panicked, or the test did not run, which includes a mutant that
# does not compile.
ad42_plant() {
  ad42_id=$1 ad42_ex=$2 ad42_mod=$3 ad42_pkg=$4 ad42_test=$5 ad42_file=$6 ad42_sed=$7
  sel "$ad42_id" ad42 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$ad42_id" "$ad42_ex" "go not on PATH" CNM; return 0; fi
  ad42_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$ad42_pd/go"
  ad42_f=$ad42_pd/go/$ad42_file
  if [ ! -f "$ad42_f" ]; then
    say "$ad42_id" "$ad42_ex" "go/$ad42_file is absent" CNM
    rm -rf "$ad42_pd"
    return 0
  fi
  cp "$ad42_f" "$ad42_pd/orig.go"
  sed -i "$ad42_sed" "$ad42_f"
  ad42_n=$(diff "$ad42_pd/orig.go" "$ad42_f" | grep -c '^>')
  if [ "$ad42_n" -ne 1 ]; then
    say "$ad42_id" "$ad42_ex" "the sed changed $ad42_n lines of go/$ad42_file, want 1" CNM
  else
    ad42_log=/tmp/rows/$ad42_id.log
    (cd "$ad42_pd/go/$ad42_mod" && go test -count=1 -v -timeout 900s -run "^$ad42_test\$" "$ad42_pkg" >"$ad42_log" 2>&1)
    ad42_rc=$?
    if offline "$ad42_log"; then say "$ad42_id" "$ad42_ex" "module not found" CNM
    elif grep -q '^panic:' "$ad42_log"; then
      say "$ad42_id" "$ad42_ex" "rc=$ad42_rc, $ad42_test panicked: $(why_of "$ad42_log")" CNM
    elif grep -q "^--- FAIL: $ad42_test " "$ad42_log"; then
      say "$ad42_id" "$ad42_ex" "rc=$ad42_rc, $ad42_test FAIL: $(why_of "$ad42_log")" KILLED
    elif [ $ad42_rc -eq 0 ] && grep -q "^--- PASS: $ad42_test " "$ad42_log"; then
      say "$ad42_id" "$ad42_ex" "rc=0, $ad42_test PASS" SURVIVED
    else say "$ad42_id" "$ad42_ex" "rc=$ad42_rc, the test did not run" CNM; head_of "$ad42_log" 8; fi
  fi
  rm -rf "$ad42_pd"
}

# The kind list of the one-kind catalog that Open hydrates, and the case of a refusal for the budget, one line each.
ad42_one='^\(\t*\)one\.Kinds = \[\]KindDef{k}$'
ad42_budget='^\(\t*\)case errors\.Is(err, ErrBudget), errors\.Is(err, ErrCold):$'
# The join of the hydration's query, which yields a row with a NULL cid for a live entity with no component value.
ad42_join='s/ LEFT JOIN state s ON s\.id = e\.id$/ JOIN state s ON s.id = e.id/'

go_row AD-01 ad42 "TestOpenAll rc=0" /w/go/ecr test -run '^TestOpenAll$' .
ad42_plant AD-01p "TestOpenAll fails on the plant" ecr . TestOpenAll ecr/ecr.go "s/$ad42_one/\1one.Kinds = cat.Kinds/"
go_row AD-02 ad42 "TestReadHost rc=0" /w/go/ecr test -run '^TestReadHost$' ./internal/llm/
ad42_plant AD-02p "TestReadHost fails on the plant" ecr ./internal/llm/ TestReadHost ecr/ecr.go \
  "s/$ad42_one/\1one.Kinds = nil/"
go_row AD-03 ad42 "TestQueryHost rc=0" /w/go/ecr test -run '^TestQueryHost$' .
ad42_plant AD-03p "TestQueryHost fails on the plant" ecr . TestQueryHost sqlite/read.go \
  's/ ORDER BY e\.id, s\.cid`$/ AND s.cid <> 3 ORDER BY e.id, s.cid`/'
go_row AD-04 ad42 "TestBudgetHost rc=0" /w/go/ecr test -run '^TestBudgetHost$' .
ad42_plant AD-04p "TestBudgetHost fails on the plant" ecr . TestBudgetHost ecr/ecr.go \
  "s/$ad42_budget/\1case errors.Is(err, ErrCold):/"
ad42_plant AD-04q "TestBudgetHost fails on the plant" ecr . TestBudgetHost ecr/ecr.go \
  's/^\(\t*\)cold\[k\.Kind\] = err$/\1return map[Kind]error{k.Kind: err}, nil/'
go_row AD-05 ad42 "TestStaleHost rc=0" /w/go/ecr test -run '^TestStaleHost$' .
ad42_plant AD-05p "TestStaleHost fails on the plant" ecr . TestStaleHost ecr/ecr.go \
  's/^\(\t*\)cold, err := hydrate(ctx, o\.Store, e, o\.Catalog)$/\1cold, _ := hydrate(ctx, o.Store, e, o.Catalog)/'
# ECDRT_GATES=1 makes the gate test of AD-06 run; it skips without it. It is set for AD-06 and AD-06p only.
ECDRT_GATES=1
export ECDRT_GATES
go_row AD-06 ad42 "TestPeakHost rc=0" /w/go/ecr test -run '^TestPeakHost$' .
ad42_plant AD-06p "TestPeakHost fails on the plant" ecr . TestPeakHost sqlite/cconn.go \
  's/^\(\t*\)return libc\.GoBytes(p, int(n))$/\1return append([]byte(nil), libc.GoBytes(p, int(n))...)/'
unset ECDRT_GATES
go_row AD-07 ad42 "TestEmptyHost rc=0" /w/go/ecr test -run '^TestEmptyHost$' .
ad42_plant AD-07p "TestEmptyHost fails on the plant" ecr . TestEmptyHost sqlite/read.go "$ad42_join"
# AD-07q retired in rung 31: with S4 no hydration answers ErrCold for an entity with no component, so its mutant is
# equivalent (TestEmptyHost now holds the presence row; R31-05 to R31-07).
go_row AD-07s ad42 "TestHydrateEmpty rc=0" /w/go/sqlite test -run '^TestHydrateEmpty$' .
ad42_plant AD-07sp "TestHydrateEmpty fails on the plant" sqlite . TestHydrateEmpty sqlite/read.go "$ad42_join"
go_row L11-jacquard ad42 "TestL11Host rc=0" /w/go/ecr test -run '^TestL11Host$' .
ad42_plant L11-jacquard-p "TestL11Host fails on the plant" ecr . TestL11Host engine/jacquard/graph.go \
  's/^\(\t\)return nodeKey{kind, \*m}$/\1return nodeKey{0, *m}/'
go_row L13-jacquard ad42 "TestL13Host rc=0" /w/go/ecr test -run '^TestL13Host$' .
ad42_plant L13-jacquard-p "TestL13Host fails on the plant" ecr . TestL13Host engine/jacquard/hydrate.go \
  's/^\(\t*\)err = en\.fail(\(fmt\.Errorf("jacquard: panic while hydrating .*)\))$/\1err = \2/'
go_row L14-jacquard ad42 "TestL14Host rc=0" /w/go/ecr test -run '^TestL14Host$' .
ad42_plant L14-jacquard-p "TestL14Host fails on the plant" ecr . TestL14Host engine/jacquard/query.go \
  's/^\(\t*\)return fmt\.Errorf("%w: query %d: kind %d is cold", ecd\.ErrCold, qid, ki)$/\1return nil/'
