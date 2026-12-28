# Group cd of Entity Component Runtime: from a deed to the request that made it, and from a request or a flow to its
# deeds. The reference server chatd, a module of its own under apps, gives each deed Fibervisor's node of its request,
# and "ecr inspect --span" (go/ecr/inspect/span.go, go/ecr/cmd/ecr) finds the deeds of such a node. The name 9q sorts
# after 9p, the last of the groups 9a to 9p.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, why_of and HAVE_GO. The run's
# paths hold go and apps. chatd reaches the runtime and chatlog's generated package through replaces of ../../go,
# ../../go/ecr, ../../go/sqlite and ../; its other requirement, code.jonnify.com/mx-echo/v7 v7.4.0, comes from the
# module inputs. The inputs also hold Fibervisor's fv as /w/inputs/fv/fv, else FV names one or PATH holds it. Where
# there is no fv, or it cannot run a command, CD-01 to CD-04, CD-06, CD-07 and CD-15 and their plants are CNM.
#
# CD-01 to CD-07 and CD-15 start chatd on a new store, under `fv run --calls lines` in every row but CD-05, send it
# requests, and read the deeds from the store beside the owner. Their plants are faults of apps/chatd/main.go. CD-10 to
# CD-14 and CD-16 build a store by commits, and their plants are faults of the file each names.
#
#   CD-01    TestCall: a write with a caller's traceparent and a correlation id makes a deed whose span id `fv show`
#            answers with the call: its route, status, correlation id and link
#   CD-01p   plant: the attempt's node stands in place of the call's
#   CD-02    TestTrace: the deed's trace id is the caller's, and the run's for a request with no caller
#   CD-02p   plant: the caller's ids are not taken
#   CD-03    TestNothingRecorded: after a request that records nothing, the deed of an untraced write names its own call
#   CD-03p   plant: the ids are set only for a request that names a caller
#   CD-04    TestMalformed: with a malformed traceparent the request succeeds, and its deed has the run's trace and the
#            call's node
#   CD-04p   plant: a traceparent that does not parse leaves both ids empty
#   CD-05    TestAlone: without Fibervisor a deed has the caller's two ids, or none
#   CD-05p   plant: the branch without Fibervisor is gone
#   CD-06    TestStartUp: the deed that chatd makes as it starts names the attempt
#   CD-06p   plant: the attempt's node is left out
#   CD-07    TestAtOnce: of 100 writes at once each deed names its own call and has its own caller's trace
#   CD-07p   plant: the request's goroutine sets the ids, before the owner takes the work
#   CD-10    TestSpans (go/ecr/inspect): the span ids of a flow's calls answer the deeds they made, in seq order, each
#            with its entities and trace id, and the ids that made none apart, once each
#   CD-10p   plant: the scan takes the first deed alone (span.go)
#   CD-11    TestSpansOther (go/ecr/inspect): a span id answers its own deed and none other of its trace, and a call that
#            made no deed is not found, exit 1
#   CD-11p   plant: every deed that carries a span is taken (span.go)
#   CD-12    TestSpansBad (go/ecr/inspect): 15 and 17 digits, an upper-case digit, an empty text, zeros, a bad id among
#            good ones and an empty list are refused, exit 2, before the store is opened
#   CD-12p   plant: the store is opened first (span.go)
#   CD-13    TestSpansZero (go/ecr/inspect): the zero span id is refused and does not answer the deeds with no span
#   CD-13p   plant: the zero id is not refused (span.go)
#   CD-14    TestSpansBesideOwner (go/ecr/inspect): beside an owner that commits during the read the answer names no deed
#            above its seq, and it is the same after the owner has closed the store
#   CD-14p   plant: the seq and the deeds are read in two views (span.go)
#   CD-15    TestFlow (apps/chatd): the calls that fv holds of a correlation id, a room, a read and a message, answer the
#            two deeds they made, the read apart, and nothing of another flow
#   CD-15p   plant: the attempt's node stands in place of the call's
#   CD-16    TestSpanCommand (go/ecr/cmd/ecr): ecr inspect --span takes one id, or - for those on stdin, prints JSON or
#            sections, and exits 1, 2 and 3 as for an eid, with nothing on stdout
#   CD-16p   plant: - is taken for a span id (main.go)
if [ -x /w/inputs/fv/fv ]; then FV=/w/inputs/fv/fv; fi
FV=${FV:-$(command -v fv)}
export FV
cd_st=$(mktemp -d /tmp/rows/fv.XXXXXX)
if [ -z "$FV" ]; then cd_fv="no fv in the inputs, in FV or on PATH"
elif FV_STATE=$cd_st "$FV" run --calls lines -- true >/tmp/rows/cd-fv.log 2>&1; then cd_fv=
else cd_fv="fv cannot run a command: $(tail -1 /tmp/rows/cd-fv.log | cut -c1-120)"; fi
rm -rf "$cd_st"

# cd_at module package file: the module directory under /w, the package and the planted file of the rows that follow.
cd_at() { cd_mod=$1 cd_pkg=$2 cd_file=$3; }

# cd_test id expect test dir: runs the test in dir; sets cd_rc and cd_log, and returns 1 after saying CNM when the row
# measured nothing.
cd_test() {
  cd_log=/tmp/rows/$1.log
  (cd "$4/$cd_mod" && go test -count=1 -v -timeout 120s -run "^$3\$" "$cd_pkg" >"$cd_log" 2>&1)
  cd_rc=$?
  if offline "$cd_log"; then say "$1" "$2" "module not found" CNM; head_of "$cd_log" 8
  elif grep -q "^--- SKIP: $3 " "$cd_log"; then say "$1" "$2" "$3 skipped: no fv" CNM
  elif grep -q '^panic:' "$cd_log"; then say "$1" "$2" "rc=$cd_rc, $3 panicked: $(why_of "$cd_log" | tr -d '\\')" CNM
  elif ! grep -q -E "^--- (PASS|FAIL): $3 " "$cd_log"; then
    say "$1" "$2" "rc=$cd_rc, the test did not run" CNM
    head_of "$cd_log" 8
  else return 0; fi
  return 1
}

# cd_ready id expect: false after saying CNM when the row cannot run here.
cd_ready() {
  if [ $HAVE_GO -eq 0 ]; then say "$1" "$2" "go not on PATH" CNM; return 1; fi
  if [ ! -f "/w/$cd_mod/$cd_file" ]; then say "$1" "$2" "/w/$cd_mod/$cd_file is absent" CNM; return 1; fi
  case $1 in
    CD-05*|CD-1[0-4]*|CD-16*) ;;
    *) if [ -n "$cd_fv" ]; then say "$1" "$2" "$cd_fv" CNM; return 1; fi ;;
  esac
}

cd_row() { # id test
  sel "$1" cd || return 0
  cd_ex="$2 rc=0"
  cd_ready "$1" "$cd_ex" || return 0
  cd_test "$1" "$cd_ex" "$2" /w || return 0
  if [ $cd_rc -eq 0 ]; then say "$1" "$cd_ex" "rc=0, $2 PASS" PASS
  else say "$1" "$cd_ex" "rc=$cd_rc, $2 FAIL: $(why_of "$cd_log" | tr -d '\\')" FAIL; head_of "$cd_log" 20; fi
}

cd_plant() { # id test sed: the sed writes one line of the planted file in a copy
  sel "$1" cd || return 0
  cd_ex="$2 fails on the plant"
  cd_ready "$1" "$cd_ex" || return 0
  cd_d=$(mktemp -d /tmp/rows/cd.XXXXXX)
  cp -a /w/go /w/apps "$cd_d/"
  sed -i "$3" "$cd_d/$cd_mod/$cd_file"
  cd_n=$(diff "/w/$cd_mod/$cd_file" "$cd_d/$cd_mod/$cd_file" | grep -c '^>')
  if [ "$cd_n" -ne 1 ]; then say "$1" "$cd_ex" "the sed wrote $cd_n lines of $cd_mod/$cd_file, want 1" CNM
  elif cd_test "$1" "$cd_ex" "$2" "$cd_d"; then
    if [ $cd_rc -ne 0 ]; then say "$1" "$cd_ex" "rc=$cd_rc, $2 FAIL: $(why_of "$cd_log" | tr -d '\\')" KILLED
    else say "$1" "$cd_ex" "rc=0, $2 PASS" SURVIVED; fi
  fi
  rm -rf "$cd_d"
}

cd_at apps/chatd . main.go
cd_row CD-01 TestCall
cd_plant CD-01p TestCall 's/^\t\t\tnode = call$/\t\t\t_ = call/'
cd_row CD-02 TestTrace
cd_plant CD-02p TestTrace 's/^\t\t\tt, s = caller, parent$/\t\t\t_, _ = caller, parent/'
cd_row CD-03 TestNothingRecorded
cd_plant CD-03p TestNothingRecorded 's/^\ta\.b\.SetSpan(span(a\.sup, r))$/\tif r != nil \&\& r.Header.Get("traceparent") != "" { a.b.SetSpan(span(a.sup, r)) }/'
cd_row CD-04 TestMalformed
cd_plant CD-04p TestMalformed 's/^\t\tif err == nil {$/\t\tif err != nil \&\& r.Header.Get("traceparent") != "" { return t, s }; if err == nil {/'
cd_row CD-05 TestAlone
cd_plant CD-05p TestAlone 's/^\tif sup\.AttemptNode == "" {$/\tif false {/'
cd_row CD-06 TestStartUp
cd_plant CD-06p TestStartUp 's/^\tnode := sup\.AttemptNode$/\tnode := ""/'
cd_row CD-07 TestAtOnce
cd_plant CD-07p TestAtOnce '/^\ta\.b\.SetSpan(span(a\.sup, r))$/d; s/^\terr = a\.do(func() (err error) {$/\ta.b.SetSpan(span(a.sup, r)); err = a.do(func() (err error) {/'
cd_row CD-15 TestFlow
cd_plant CD-15p TestFlow 's/^\t\t\tnode = call$/\t\t\t_ = call/'

cd_at go/ecr ./inspect/ inspect/span.go
cd_row CD-10 TestSpans
cd_plant CD-10p TestSpans 's/; !asked {$/; !asked || len(rep.Deeds) > 0 {/'
cd_row CD-11 TestSpansOther
cd_plant CD-11p TestSpansOther 's/if _, asked := made\[d\.SpanID\]; !asked {$/if d.SpanID.IsZero() {/'
cd_row CD-12 TestSpansBad
cd_plant CD-12p TestSpansBad 's/^\tids, err := ParseSpans(texts)$/\tif r, err := sqlite.OpenReader(context.Background(), o.Store); err != nil { return nil, fmt.Errorf("%w: %w", ErrStore, err) } else { r.Close() }; ids, err := ParseSpans(texts)/'
cd_row CD-13 TestSpansZero
cd_plant CD-13p TestSpansZero 's/^\t\tif id\.IsZero() {$/\t\tif false {/'
cd_row CD-14 TestSpansBesideOwner
cd_plant CD-14p TestSpansBesideOwner '/^\t\trep\.Seq = v\.Seq()$/d; s/^\terr := r\.View(ctx, func(v \*ecd\.View) error {$/\tif err := r.View(ctx, func(v *ecd.View) error { rep.Seq = v.Seq(); return nil }); err != nil { return nil, err }; err := r.View(ctx, func(v *ecd.View) error {/'

cd_at go/ecr ./cmd/ecr/ cmd/ecr/main.go
cd_row CD-16 TestSpanCommand
cd_plant CD-16p TestSpanCommand 's/^\tif text == "-" {$/\tif false {/'
