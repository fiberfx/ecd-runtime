# Group rr1 of Entity Component Runtime: rung RR1 of milestone M2 (Litestream, reopened by RUL-0434), car A: the nested
# module go/litestream, a client of the control socket of a Litestream v0.5.18 sidecar over a unix socket, with the
# standard library only. Every test row runs the client against the fake sidecar of go/litestream/fake_test.go, an
# http.Server on a unix socket under the temporary directory that answers /info, /list and /sync, checks each sync body
# and injects a delay, a hang, a dropped connection, a lagging replicated_txid, 404, 409, 500 and synced_local. The
# name 9c sorts between 9a-wa25.sh and 9z-in43.sh.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   LS-00    go vet ./... in go/litestream
#   LS-00b   go build ./... in go/litestream
#   LS-01    TestDial/LS-01: a missing socket and a regular file answer ErrUnavailable, the file named not a socket;
#            a socket dials
#   LS-01p   plant: Dial takes a regular file for a socket (client.go)
#   LS-02    TestVersion/LS-02: Info reads the version, the pid and the start time; CheckVersion refuses another pin and
#            an empty one with ErrVersion and accepts the equal pin
#   LS-02p   plant: CheckVersion refuses only an empty pin (client.go)
#   LS-03    TestSync/LS-03: SyncWait sends the path, wait true and timeout 30 without a deadline, and confirms a
#            synced answer; a synced_local answer with equal txids does not confirm (ErrUnconfirmed)
#   LS-03p   plant: SyncWait checks no status (client.go)
#   LS-04    TestSync/LS-04: 404 answers a ServerError that matches ErrNotFound, 409 one that matches ErrNotOpen, 400 a
#            ServerError that matches neither, and none of them ErrUnconfirmed
#   LS-04p   plant: a ServerError of 409 unwraps to no sentinel (client.go)
#   LS-05    TestSync/LS-05: 500 answers ErrUnconfirmed wrapping the ServerError 500
#   LS-05p   plant: SyncWait answers a 500 as a bare ServerError (client.go)
#   LS-06    TestSync/LS-06: a deadline of 300 ms below the server's delay of 2 s answers ErrUnconfirmed within 1.5 s,
#            with timeout 1 sent; the timeout is the seconds left rounded up and at least 1, 30 without a deadline; a
#            cancel while the server hangs answers ErrUnconfirmed
#   LS-06p   plant: the timeout's floor is 0 (client.go)
#   LS-07    TestSync/LS-07: a replicated_txid below the txid answers ErrUnconfirmed with the Pos of the answer
#   LS-07p   plant: SyncWait does not compare the txids (client.go)
#   LS-08    TestSync/LS-08: a connection dropped after the server read the sync answers an error, ErrUnconfirmed
#   LS-08p   plant: SyncWait answers nil for an error of the transport (client.go)
#   LS-09    TestSync/LS-09: no_change with equal txids (7 and 7) confirms
#   LS-09p   plant: SyncWait confirms only a replicated txid above the txid (client.go)
#   LS-10    TestClose/LS-10: after Close, Info, List, SyncWait and a second Close answer ErrClosed, and no sync is sent
#   LS-10p   plant: a closed client still sends (client.go)
#   LS-11    TestSync/LS-11: a write, then a SyncWait, confirms a Pos that covers the write, and the replica holds it
#   LS-11p   plant: the wire name of the replicated txid is read as "replicated" (client.go)
#
# rr1_plant id expect test case file sedexpr: copies /w/go/litestream, a module with no requirement and no replace, to
# a temporary directory, applies the one-line sed to <file> there and runs only the subtest case of test there. KILLED:
# the subtest failed, and the observed text names its first failing line. SURVIVED: it passed, or the test failed in
# another subtest only. CNM: the sed did not change exactly one line, the file was missing, the test panicked, or the
# test did not run, which includes a mutant that does not compile.
rr1_plant() {
  rr1_id=$1 rr1_ex=$2 rr1_test=$3 rr1_case=$4 rr1_file=$5 rr1_sed=$6
  sel "$rr1_id" rr1 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$rr1_id" "$rr1_ex" "go not on PATH" CNM; return 0; fi
  rr1_name=$rr1_test/$rr1_case
  rr1_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go/litestream "$rr1_pd/litestream"
  rr1_f=$rr1_pd/litestream/$rr1_file
  if [ ! -f "$rr1_f" ]; then
    say "$rr1_id" "$rr1_ex" "go/litestream/$rr1_file is absent" CNM
    rm -rf "$rr1_pd"
    return 0
  fi
  cp "$rr1_f" "$rr1_pd/orig.go"
  sed -i "$rr1_sed" "$rr1_f"
  rr1_n=$(diff "$rr1_pd/orig.go" "$rr1_f" | grep -c '^>')
  if [ "$rr1_n" -ne 1 ]; then
    say "$rr1_id" "$rr1_ex" "the sed changed $rr1_n lines of go/litestream/$rr1_file, want 1" CNM
  else
    rr1_log=/tmp/rows/$rr1_id.log
    (cd "$rr1_pd/litestream" && go test -count=1 -v -timeout 300s -run "^$rr1_test\$/^$rr1_case\$" . >"$rr1_log" 2>&1)
    rr1_rc=$?
    if offline "$rr1_log"; then say "$rr1_id" "$rr1_ex" "module not found" CNM
    elif grep -q '^panic:' "$rr1_log"; then
      say "$rr1_id" "$rr1_ex" "rc=$rr1_rc, $rr1_test panicked: $(why_of "$rr1_log")" CNM
    elif grep -q -E "^ *--- FAIL: $rr1_name " "$rr1_log"; then
      say "$rr1_id" "$rr1_ex" "rc=$rr1_rc, $rr1_name FAIL: $(why_of "$rr1_log")" KILLED
    elif grep -q "^--- FAIL: $rr1_test " "$rr1_log"; then
      say "$rr1_id" "$rr1_ex" "rc=$rr1_rc, $rr1_test FAIL, but not in $rr1_name" SURVIVED
    elif [ $rr1_rc -eq 0 ] && grep -q "^--- PASS: $rr1_test " "$rr1_log"; then
      say "$rr1_id" "$rr1_ex" "rc=0, $rr1_name PASS" SURVIVED
    else say "$rr1_id" "$rr1_ex" "rc=$rr1_rc, the test did not run" CNM; head_of "$rr1_log" 8; fi
  fi
  rm -rf "$rr1_pd"
}

rr1_test() { # id test case: one subtest row of module go/litestream
  go_row "$1" rr1 "$2/$3 rc=0" /w/go/litestream test -run "^$2\$/^$3\$" .
}

go_row LS-00 rr1 "go vet rc=0" /w/go/litestream vet ./...
go_row LS-00b rr1 "go build rc=0" /w/go/litestream build ./...
rr1_test LS-01 TestDial LS-01
rr1_plant LS-01p "TestDial/LS-01 fails on the plant" TestDial LS-01 client.go \
  's/^\(\t*\)if fi\.Mode()&os\.ModeSocket == 0 {$/\1if fi.Mode()\&os.ModeSocket == 1 {/'
rr1_test LS-02 TestVersion LS-02
rr1_plant LS-02p "TestVersion/LS-02 fails on the plant" TestVersion LS-02 client.go \
  's/^\(\t*\)if pin == "" || info\.Version != pin {$/\1if pin == "" {/'
rr1_test LS-03 TestSync LS-03
rr1_plant LS-03p "TestSync/LS-03 fails on the plant" TestSync LS-03 client.go \
  's/^\(\t*\)case w\.Status != "synced" && w\.Status != "no_change":$/\1case false:/'
rr1_test LS-04 TestSync LS-04
rr1_plant LS-04p "TestSync/LS-04 fails on the plant" TestSync LS-04 client.go \
  's/^\(\t*\)case http\.StatusConflict:$/\1case -1:/'
rr1_test LS-05 TestSync LS-05
rr1_plant LS-05p "TestSync/LS-05 fails on the plant" TestSync LS-05 client.go \
  's/^\(\t*\)return Pos{}, &wrapped{ErrUnconfirmed, serverError(status, data)}$/\1return Pos{}, serverError(status, data)/'
rr1_test LS-06 TestSync LS-06
rr1_plant LS-06p "TestSync/LS-06 fails on the plant" TestSync LS-06 client.go \
  's/^\(\t*\)secs = 1$/\1secs = 0/'
rr1_test LS-07 TestSync LS-07
rr1_plant LS-07p "TestSync/LS-07 fails on the plant" TestSync LS-07 client.go \
  's/^\(\t*\)case pos\.ReplicatedTXID < pos\.TXID:$/\1case false:/'
rr1_test LS-08 TestSync LS-08
rr1_plant LS-08p "TestSync/LS-08 fails on the plant" TestSync LS-08 client.go \
  's/^\(\t*\)return Pos{}, &wrapped{ErrUnconfirmed, err}$/\1return Pos{}, nil/'
rr1_test LS-09 TestSync LS-09
rr1_plant LS-09p "TestSync/LS-09 fails on the plant" TestSync LS-09 client.go \
  's/^\(\t*\)case pos\.ReplicatedTXID < pos\.TXID:$/\1case pos.ReplicatedTXID <= pos.TXID:/'
rr1_test LS-10 TestClose LS-10
rr1_plant LS-10p "TestClose/LS-10 fails on the plant" TestClose LS-10 client.go \
  's/^\(\t*\)if c\.closed\.Load() {$/\1if false {/'
rr1_test LS-11 TestSync LS-11
rr1_plant LS-11p "TestSync/LS-11 fails on the plant" TestSync LS-11 client.go \
  's/^\(\t*ReplicatedTXID txid *\)`json:"replicated_txid"`$/\1`json:"replicated"`/'
