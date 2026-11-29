# Group vk of Entity Component Runtime: rung 33, the ground of the Valkey store (RUL-0440 items 1, 2 and 6). V1: the
# run's inputs hold valkey-server and valkey-cli 9.2.0 under /w/inputs/valkey and valkey-go v1.0.78 with its module
# graph in the GOPROXY tree. V2: the nested module go/valkey holds the store's client layer over valkey-go, a writer
# on one dedicated connection that never resends and keeps the outcome classes of a send apart. The test rows start
# their own valkey-server from PATH on a free port of 127.0.0.1, with AOF fsynced at every write, and VK-03 and VK-04
# reach it through the TCP proxy of go/valkey/proxy_test.go, which drops the server's replies or cuts its links. A
# test without valkey-server on PATH is skipped before its subtests, so its row is CNM, never a pass. The name 9h
# sorts between 9g-r30.sh and 9z-in43.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   VK-00    valkey-server from /w/inputs/valkey, started on 127.0.0.1:6621 with --appendonly yes --appendfsync
#            always --save "" and no module, answers PING; INFO server holds valkey_version 9.2.0 or later and the
#            process id of the server started, INFO persistence aof_enabled:1; the version rule judges its table
#            (9.2.0, 9.2.1, 9.10.0 and 10.0.0 new enough; 9.1.9, 9.0.0, 8.9.9 and 7.2.4 not); an absent binary or a
#            busy port is CNM
#   VK-00p   plant: the version rule accepts 9.1 (this file's vk_new_enough, in a copy)
#   VK-01    TestConnection/VK-01: a commit's commands and its WAITAOF share the writer's dedicated connection: the
#            CLIENT ID of its pre command is the writer's, WAITAOF answers local 1, and the server's CLIENT LIST shows
#            waitaof as the last command of that connection
#   VK-01p   plant: the pipeline, its WAITAOF in it, goes to the pooled client (client.go)
#   VK-02    TestHandOver/VK-02: a send whose ctx was done before the hand-over answers not sent, errNotSent with
#            context.Canceled and not errUnconfirmed; the key is absent, and the writer's next send is done
#   VK-02p   plant: a done ctx is counted as sent, class lost (client.go)
#   VK-03    TestHandOver/VK-03: replies dropped by the proxy after EXEC answer lost, errUnconfirmed, within the
#            bound; the proxy forwarded one EXEC, and the transaction's INCR ran once
#   VK-03p   plant: a send that lost a reply takes a new connection and sends again, once (client.go)
#   VK-04    TestConnection/VK-04: after the proxy cut the writer's connection, a send answers errUnconfirmed and the
#            next one not sent with errBroken; the proxy accepted no new connection, and the key is absent
#   VK-04p   plant: the poisoned writer dedicates a new connection under the same handle (client.go)
#   VK-05    TestExec/VK-05: EXEC answered Null (IFEQ on another value) and EXECABORT (SET without its value queued)
#            are discarded, errDiscarded and not errUnconfirmed, and leave the key absent; then EXEC IFEQ on the value
#            runs
#   VK-05p   plant: EXEC's Null is read as done (client.go)
#   VK-06    TestModule/VK-06: go mod tidy in a copy of go/valkey, GOFLAGS=-mod=mod and the run's GOPROXY, leaves go.mod
#            and go.sum byte-equal
#   VK-06p   plant: the go.sum line of golang.org/x/text v0.41.0's zip dropped (go.sum)
#
# vk_plant id expect test case file sedexpr: copies /w/go/valkey, a module that requires valkey-go and has no replace,
# to a temporary directory, applies the one-line sed to <file> there and runs only the subtest case of test there.
# KILLED: the subtest failed, and the observed text names its first failing line. SURVIVED: it passed, or the test
# failed in another subtest only. CNM: the sed did not change exactly one line, the file was missing, the test was
# skipped (no valkey-server or no go on PATH) or panicked, a module was missing, or the subtest did not run, which
# includes a mutant that does not compile.
vk_path=$PATH
PATH=/w/inputs/valkey:$PATH
export PATH

# vk_changed A B: the number of lines in which two text files differ (the larger of the removed and added sides).
vk_changed() {
  vk_d=$(diff "$1" "$2" 2>/dev/null)
  vk_nl=$(printf '%s\n' "$vk_d" | grep -c '^<')
  vk_ng=$(printf '%s\n' "$vk_d" | grep -c '^>')
  if [ "$vk_nl" -gt "$vk_ng" ]; then echo "$vk_nl"; else echo "$vk_ng"; fi
}

vk_plant() {
  vk_id=$1 vk_ex=$2 vk_test=$3 vk_case=$4 vk_file=$5 vk_sed=$6
  sel "$vk_id" vk || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$vk_id" "$vk_ex" "go not on PATH" CNM; return 0; fi
  vk_name=$vk_test/$vk_case
  vk_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go/valkey "$vk_pd/valkey"
  vk_f=$vk_pd/valkey/$vk_file
  if [ ! -f "$vk_f" ]; then
    say "$vk_id" "$vk_ex" "go/valkey/$vk_file is absent" CNM
    rm -rf "$vk_pd"
    return 0
  fi
  cp "$vk_f" "$vk_pd/orig"
  sed -i "$vk_sed" "$vk_f"
  vk_n=$(vk_changed "$vk_pd/orig" "$vk_f")
  if [ "$vk_n" -ne 1 ]; then
    say "$vk_id" "$vk_ex" "the sed changed $vk_n lines of go/valkey/$vk_file, want 1" CNM
  else
    vk_log=/tmp/rows/$vk_id.log
    (cd "$vk_pd/valkey" && go test -count=1 -v -timeout 300s -run "^$vk_test\$/^$vk_case\$" . >"$vk_log" 2>&1)
    vk_rc=$?
    if offline "$vk_log"; then say "$vk_id" "$vk_ex" "module not found" CNM
    elif grep -q '^panic:' "$vk_log"; then
      say "$vk_id" "$vk_ex" "rc=$vk_rc, $vk_test panicked: $(why_of "$vk_log")" CNM
    elif grep -q -E "^ *--- FAIL: $vk_name " "$vk_log"; then
      say "$vk_id" "$vk_ex" "rc=$vk_rc, $vk_name FAIL: $(why_of "$vk_log")" KILLED
    elif grep -q "^--- FAIL: $vk_test " "$vk_log"; then
      say "$vk_id" "$vk_ex" "rc=$vk_rc, $vk_test FAIL, but not in $vk_name" SURVIVED
    elif grep -q "^--- SKIP: $vk_test " "$vk_log"; then
      say "$vk_id" "$vk_ex" "$vk_test skipped: $(grep -m1 -o 'could-not-measure.*' "$vk_log" | cut -c1-100)" CNM
    elif [ $vk_rc -eq 0 ] && grep -q -E "^ *--- PASS: $vk_name " "$vk_log"; then
      say "$vk_id" "$vk_ex" "rc=0, $vk_name PASS" SURVIVED
    else say "$vk_id" "$vk_ex" "rc=$vk_rc, $vk_name did not run" CNM; head_of "$vk_log" 8; fi
  fi
  rm -rf "$vk_pd"
}

# vk_new_enough V: true when the version V (major.minor.patch, digits) is 9.2.0 or later, the first with EXEC's
# conditions.
vk_new_enough() {
  case $1 in ''|*[!0-9.]*) return 1 ;; esac
  vk_maj=${1%%.*}
  vk_r=${1#*.}
  vk_min=${vk_r%%.*}
  [ "$vk_r" != "$1" ] && [ -n "$vk_maj" ] && [ -n "$vk_min" ] || return 1
  [ "$vk_maj" -gt 9 ] || { [ "$vk_maj" -eq 9 ] && [ "$vk_min" -ge 2 ]; }
}

# vk_rule_table: the version rule on its edges; prints the first version it misjudges and returns 1, or returns 0.
vk_rule_table() {
  for vk_v in 9.2.0 9.2.1 9.10.0 10.0.0; do
    vk_new_enough "$vk_v" || { echo "the rule refuses $vk_v"; return 1; }
  done
  for vk_v in 9.1.9 9.0.0 8.9.9 7.2.4; do
    vk_new_enough "$vk_v" && { echo "the rule accepts $vk_v"; return 1; }
  done
  return 0
}

# vk00_live: starts valkey-server on 127.0.0.1:6621 as VK-00 says, reads INFO server and INFO persistence, and shuts
# it down. It prints what it observed and returns 0 (as expected), 1 (not) or 2 (not measurable).
vk00_live() {
  vk_bin=$(command -v valkey-server 2>/dev/null)
  vk_cli=$(command -v valkey-cli 2>/dev/null)
  if [ -z "$vk_bin" ] || [ -z "$vk_cli" ]; then echo "valkey-server or valkey-cli is not on PATH"; return 2; fi
  if "$vk_cli" -h 127.0.0.1 -p 6621 ping >/dev/null 2>&1; then echo "127.0.0.1:6621 already answers"; return 2; fi
  vk_sd=$(mktemp -d /tmp/rows/vk00.XXXXXX)
  "$vk_bin" --port 6621 --bind 127.0.0.1 --appendonly yes --appendfsync always --save "" --daemonize yes \
    --dir "$vk_sd" --pidfile "$vk_sd/valkey.pid" --logfile "$vk_sd/valkey.log" >"$vk_sd/start.log" 2>&1
  vk_i=0
  until [ "$("$vk_cli" -h 127.0.0.1 -p 6621 ping 2>/dev/null)" = PONG ]; do
    vk_i=$((vk_i + 1))
    if [ $vk_i -gt 50 ]; then
      echo "no PONG within 5 s: $(tail -1 "$vk_sd/valkey.log" "$vk_sd/start.log" 2>/dev/null | tr '\n' ' ' | cut -c1-120)"
      rm -rf "$vk_sd"
      return 2
    fi
    sleep 0.1
  done
  vk_srv=$("$vk_cli" -h 127.0.0.1 -p 6621 info server 2>&1 | tr -d '\r')
  vk_per=$("$vk_cli" -h 127.0.0.1 -p 6621 info persistence 2>&1 | tr -d '\r')
  vk_pid=$(cat "$vk_sd/valkey.pid" 2>/dev/null)
  "$vk_cli" -h 127.0.0.1 -p 6621 shutdown nosave >/dev/null 2>&1
  vk_i=0
  while [ -n "$vk_pid" ] && kill -0 "$vk_pid" 2>/dev/null && [ $vk_i -lt 50 ]; do vk_i=$((vk_i + 1)); sleep 0.1; done
  rm -rf "$vk_sd"
  vk_ver=$(printf '%s\n' "$vk_srv" | sed -n 's/^valkey_version://p')
  vk_spid=$(printf '%s\n' "$vk_srv" | sed -n 's/^process_id://p')
  vk_aof=$(printf '%s\n' "$vk_per" | sed -n 's/^aof_enabled://p')
  if [ -z "$vk_pid" ] || [ "$vk_spid" != "$vk_pid" ]; then
    echo "INFO server answered process_id '$vk_spid', the started server's pid file '$vk_pid'"
    return 2
  fi
  if ! vk_new_enough "$vk_ver"; then echo "valkey_version '$vk_ver', want 9.2.0 or later"; return 1; fi
  if [ "$vk_aof" != 1 ]; then echo "valkey_version $vk_ver, aof_enabled '$vk_aof', want 1"; return 1; fi
  echo "valkey_version $vk_ver, aof_enabled 1, process_id $vk_spid"
}

# VK-00
vk_ex="valkey-server answers valkey_version 9.2.0 or later and aof_enabled:1, and the version rule judges its table"
if sel VK-00 vk; then
  if vk_o=$(vk_rule_table); then
    vk_o=$(vk00_live)
    case $? in
      0) say VK-00 "$vk_ex" "$vk_o" PASS ;;
      1) say VK-00 "$vk_ex" "$vk_o" FAIL ;;
      *) say VK-00 "$vk_ex" "$vk_o" CNM ;;
    esac
  else
    say VK-00 "$vk_ex" "$vk_o" FAIL
  fi
fi
vk_ex="the version rule planted to accept 9.1 misjudges its table, so VK-00 turns red"
if sel VK-00p vk; then
  if [ -z "$(command -v valkey-server 2>/dev/null)" ]; then
    say VK-00p "$vk_ex" "valkey-server is not on PATH, so VK-00 is CNM" CNM
  else
    sed -n '/^vk_new_enough() {$/,/^}$/p' /w/rows/groups/9h-vk1.sh >/tmp/rows/vk00p.orig
    sed 's/-ge 2 ]; }$/-ge 1 ]; }/' /tmp/rows/vk00p.orig >/tmp/rows/vk00p.sh
    vk_n=$(vk_changed /tmp/rows/vk00p.orig /tmp/rows/vk00p.sh)
    if [ "$vk_n" -ne 1 ]; then
      say VK-00p "$vk_ex" "the sed changed $vk_n lines of vk_new_enough, want 1" CNM
    elif vk_o=$(. /tmp/rows/vk00p.sh && vk_rule_table); then
      say VK-00p "$vk_ex" "the planted rule judges every version of the table as the rule does" SURVIVED
    else
      say VK-00p "$vk_ex" "$vk_o" KILLED
    fi
  fi
fi

go_row VK-01 vk "TestConnection/VK-01 rc=0" /w/go/valkey test -run '^TestConnection$/^VK-01$' .
vk_plant VK-01p "TestConnection/VK-01 fails on the plant" TestConnection VK-01 client.go \
  's/^\(\t*\)res := w\.dc\.DoMulti(bctx, cmds\.\.\.)$/\1res := w.c.vk.DoMulti(bctx, cmds...)/'
go_row VK-02 vk "TestHandOver/VK-02 rc=0" /w/go/valkey test -run '^TestHandOver$/^VK-02$' .
vk_plant VK-02p "TestHandOver/VK-02 fails on the plant" TestHandOver VK-02 client.go \
  's/^\(\t*\)return reply{class: classNotSent}, w\.end(classNotSent, err)$/\1return reply{class: classLost}, w.end(classLost, err)/'
go_row VK-03 vk "TestHandOver/VK-03 rc=0" /w/go/valkey test -run '^TestHandOver$/^VK-03$' .
vk_plant VK-03p "TestHandOver/VK-03 fails on the plant" TestHandOver VK-03 client.go \
  's/^\(\t*\)res := w\.dc\.DoMulti(bctx, cmds\.\.\.)$/\1res := w.dc.DoMulti(bctx, cmds...); if transportErr(res) != nil { w.dc.Close(); w.dc, _ = w.c.vk.Dedicate(); res = w.dc.DoMulti(context.Background(), cmds...) }/'
go_row VK-04 vk "TestConnection/VK-04 rc=0" /w/go/valkey test -run '^TestConnection$/^VK-04$' .
vk_plant VK-04p "TestConnection/VK-04 fails on the plant" TestConnection VK-04 client.go \
  's/^\(\t*\)w\.err = cause$/\1w.dc, _ = w.c.vk.Dedicate()/'
go_row VK-05 vk "TestExec/VK-05 rc=0" /w/go/valkey test -run '^TestExec$/^VK-05$' .
vk_plant VK-05p "TestExec/VK-05 fails on the plant" TestExec VK-05 client.go \
  's/^\(\t*\)return classDiscarded, errNull$/\1return classDone, nil/'
go_row VK-06 vk "TestModule/VK-06 rc=0" /w/go/valkey test -run '^TestModule$/^VK-06$' .
vk_plant VK-06p "TestModule/VK-06 fails on the plant" TestModule VK-06 go.sum \
  '/^golang\.org\/x\/text v0\.41\.0 h1:/d'

PATH=$vk_path
export PATH
