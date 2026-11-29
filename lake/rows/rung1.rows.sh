#!/bin/sh
# ecr-lake rung 1: the rows of the record (rung 1, "Rows and plants"), run INSIDE the image:
#   docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh IMAGE -s < rows/rung1.rows.sh
# It mints four tokens (views; sql; expired; disabled) into /tmp/access.tsv, starts `ecr-lake serve`, compares its
# answers with /srv/lake/store.manifest.json and prints one `ROW <id> | expect | observed | PASS|FAIL|CNM` line per
# row and an END line with the counts; it exits 0 only if every row passes. The body is one function, called on the
# last line with stdin from /dev/null, so `sh -s` has read the whole script before any command runs.
# K1 is a known limit kept visible (the Director's ruling, 2026-11-29 about 20:45Z): ECR's entity, state, deed and
# ecd_history are WITHOUT ROWID, and DuckDB 2.0's sqlite extension scans count(*) as SELECT ROWID, so
# `SELECT count(*) FROM ecr.deed` answers 400 with the engine's error, not a 500; G4 counts a column instead.
set -u

BASE=http://127.0.0.1:8080
MANIFEST=/srv/lake/store.manifest.json
STORE=/srv/lake/store.db
ACCESS=/tmp/access.tsv
REFUSED='refused: not exactly one query'
W=/tmp/rows
pass=0 fail=0 cnm=0

row() { # ID EXPECT OBSERVED VERDICT
	printf 'ROW %s | expect %s | observed %s | %s\n' "$1" "$2" "$3" "$4"
	case $4 in PASS) pass=$((pass + 1)) ;; FAIL) fail=$((fail + 1)) ;; *) cnm=$((cnm + 1)) ;; esac
}
verdict() { if [ "$1" = 1 ]; then echo PASS; else echo FAIL; fi; }
short() { tr -d '\n' < "$W/body" | cut -c1-"${1:-120}"; }
finish() {
	echo "END pass=$pass fail=$fail cnm=$cnm of $((pass + fail + cnm))"
	if [ $fail -ne 0 ] || [ $cnm -ne 0 ]; then
		sed 's/^/LOG /' "$W/serve.log" 2>/dev/null | tail -n 20
		exit 1
	fi
	exit 0
}

# get PATH TOKEN | sql TOKEN STATEMENT: the status on stdout, the body in $W/body, the headers in $W/hdr.
get() {
	if [ -n "$2" ]; then
		curl -s -o "$W/body" -D "$W/hdr" -w '%{http_code}' -H "Authorization: Bearer $2" "$BASE$1"
	else
		curl -s -o "$W/body" -D "$W/hdr" -w '%{http_code}' "$BASE$1"
	fi
}
sql() {
	printf '{"sql":"%s"}' "$2" > "$W/req.json"
	curl -s -o "$W/body" -D "$W/hdr" -w '%{http_code}' -H "Authorization: Bearer $1" \
		-H 'Content-Type: application/json' --data-binary @"$W/req.json" "$BASE/v1/sql"
}

# mint NAME BYTES: random bytes into $W/NAME.bin, the base64url token without padding on stdout; hash NAME: its sha256.
mint() {
	head -c "$2" /dev/urandom > "$W/$1.bin"
	base64 -w0 "$W/$1.bin" | tr '+/' '-_' | tr -d '='
}
hash() { sha256sum "$W/$1.bin" | cut -d' ' -f1; }

main() {
	mkdir -p "$W"
	M=$(tr -d ' \n' < "$MANIFEST")
	mstr() { printf '%s' "$M" | sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"; }
	mnum() { printf '%s' "$M" | sed -n "s/.*\"$1\":\([0-9][0-9]*\).*/\1/p"; }
	m_store=$(mstr store) m_lineage=$(mstr lineage) m_sha=$(mstr sha256)
	m_seq=$(mnum seq) m_deeds=$(mnum deeds) m_live=$(mnum live) m_gone=$(mnum gone)
	m_names=$(printf '%s' "$M" | sed -n 's/.*"components":\[\([^]]*\)\].*/\1/p' | tr -d '"')
	if [ -z "$m_store" ] || [ -z "$m_seq" ] || [ -z "$m_deeds" ] || [ -z "$m_names" ] || [ -z "$m_sha" ]; then
		row SETUP "the manifest's store, seq, deeds, components, sha256" "$(head -c 200 "$MANIFEST")" CNM
		finish
	fi

	T_VIEWS=$(mint views 32) T_SQL=$(mint sql 32) T_EXPIRED=$(mint expired 32) T_DISABLED=$(mint disabled 32)
	T_UNKNOWN=$(mint unknown 32) T_SHORT=$(mint short 31)
	{
		printf 'name\ttoken_sha256\tscopes\tnot_after\tdisabled\n'
		printf 'rows-views\t%s\tviews\t-\t0\n' "$(hash views)"
		printf 'rows-sql\t%s\tsql\t2099-01-01T00:00:00Z\t0\n' "$(hash sql)"
		printf 'rows-expired\t%s\tviews,sql\t2020-01-01T00:00:00Z\t0\n' "$(hash expired)"
		printf 'rows-disabled\t%s\tviews,sql\t-\t1\n' "$(hash disabled)"
	} > "$ACCESS"

	env -u LAKE_ACCESS LAKE_ACCESS_FILE="$ACCESS" ecr-lake serve > "$W/serve.log" 2>&1 &
	PID=$!
	up=0 i=0
	while [ $i -lt 150 ]; do
		if curl -fs -o /dev/null "$BASE/healthz"; then up=1; break; fi
		kill -0 $PID 2>/dev/null || break
		sleep 0.2
		i=$((i + 1))
	done
	if [ $up -ne 1 ]; then
		row START "ecr-lake serve answers /healthz within 30s" "$(tail -n 3 "$W/serve.log" | tr '\n' ' ')" CNM
		finish
	fi

	# G1: health, no token; a 200 reads exactly one ecr._store row, so it proves sqlite loaded and the copy attached.
	c=$(get /healthz "")
	case "$c $(short)" in '200 '*'"ok":true'*'"duckdb":"v2.0.0 sqlite '*) ok=1 ;; *) ok=0 ;; esac
	row G1 '200 {"ok":true,"duckdb":"v2.0.0 sqlite <extension version>"}' "$c $(short)" "$(verdict $ok)"

	# G2: ecr_store equals the manifest; Lake-Tokens names its store and seq.
	want="\"rows\":[[\"$m_store\",\"$m_lineage\",$m_seq,$m_deeds,$m_live,$m_gone]]"
	c=$(get /v1/views/ecr_store "$T_VIEWS")
	lt=$(tr -d '\r' < "$W/hdr" | sed -n 's/^[Ll]ake-[Tt]okens: //p')
	ok=0
	[ "$c" = 200 ] && grep -qF "$want" "$W/body" && [ "$lt" = "ecr:$m_store=$m_seq" ] && ok=1
	row G2 "200 $want, Lake-Tokens ecr:$m_store=$m_seq" "$c $(short 200), Lake-Tokens $lt" "$(verdict $ok)"

	# G3: ecr_catalog's names in CID order; ecr_deeds_by_hour's six hours summing to the deeds.
	c1=$(get /v1/views/ecr_catalog "$T_VIEWS")
	names=$(grep -o '\[[0-9][0-9]*,"[^"]*"' "$W/body" | sed 's/^\[[0-9]*,"//; s/"$//' | paste -sd, -)
	c2=$(get /v1/views/ecr_deeds_by_hour "$T_VIEWS")
	hours=$(grep -o '"[^"]*",[0-9][0-9]*\]' "$W/body" | awk -F, '{ gsub(/[^0-9]/, "", $NF); n++; s += $NF } END { print n + 0, s + 0 }')
	ok=0
	[ "$c1 $c2" = "200 200" ] && [ "$names" = "$m_names" ] && [ "$hours" = "6 $m_deeds" ] && ok=1
	row G3 "200 200, names $m_names, 6 hours summing to $m_deeds" "$c1 $c2, names $names, hours and sum $hours" "$(verdict $ok)"

	# G4: one SELECT through POST /v1/sql.
	c=$(sql "$T_SQL" 'SELECT count(seq) AS n FROM ecr.deed')
	ok=0
	[ "$c" = 200 ] && grep -qF "\"rows\":[[$m_deeds]]" "$W/body" && ok=1
	row G4 "200 rows [[$m_deeds]]" "$c $(short)" "$(verdict $ok)"

	# K1, the known limit: count(*) over a WITHOUT ROWID table answers 400 with the engine's ROWID error, no rows.
	c=$(sql "$T_SQL" 'SELECT count(*) FROM ecr.deed')
	ok=0
	[ "$c" = 400 ] && grep -q 'ROWID' "$W/body" && ! grep -q '"rows"' "$W/body" && ok=1
	row K1 '400 naming ROWID, no rows (known limit)' "$c $(short)" "$(verdict $ok)"

	# V1: no Authorization.
	c=$(get /v1/views/ecr_store "")
	ok=0
	[ "$c" = 401 ] && ! grep -q '"rows"' "$W/body" && ok=1
	row V1 '401, no rows' "$c $(short)" "$(verdict $ok)"

	# V2: unknown, 31-byte, expired and disabled tokens.
	obs="" ok=1
	for t in "$T_UNKNOWN" "$T_SHORT" "$T_EXPIRED" "$T_DISABLED"; do
		c=$(get /v1/views/ecr_store "$t")
		obs="$obs $c"
		[ "$c" = 401 ] || ok=0
	done
	row V2 '401 401 401 401 (unknown, 31 bytes, expired, disabled)' "$obs" "$(verdict $ok)"

	# V3: the sql route with the views token.
	c=$(sql "$T_VIEWS" 'SELECT count(seq) AS n FROM ecr.deed')
	ok=0
	[ "$c" = 403 ] && ok=1
	row V3 '403' "$c $(short)" "$(verdict $ok)"

	# V4: anything but one SELECT is refused at the gate; then G4 is unchanged and the copy is the manifest's.
	obs="" ok=1
	for q in "ATTACH ':memory:' AS m" 'DETACH ecr' 'INSERT INTO ecr.entity SELECT * FROM ecr.entity' \
		'SET threads=4' "COPY ecr.deed TO '/tmp/x.csv'" 'SELECT 1; SELECT 2'; do
		c=$(sql "$T_SQL" "$q")
		obs="$obs $c"
		[ "$c" = 400 ] && grep -qF "$REFUSED" "$W/body" || { ok=0; obs="$obs($(short 60))"; }
	done
	c=$(sql "$T_SQL" 'SELECT count(seq) AS n FROM ecr.deed')
	grep -qF "\"rows\":[[$m_deeds]]" "$W/body" || ok=0
	sha=$(sha256sum "$STORE" | cut -d' ' -f1)
	[ "$sha" = "$m_sha" ] || ok=0
	[ -e /tmp/x.csv ] && { ok=0; obs="$obs /tmp/x.csv written"; }
	row V4 "400 \"$REFUSED\" x6; then G4 [[$m_deeds]]; sha256 $m_sha" "$obs; G4 $c $(short 40); sha256 $sha" "$(verdict $ok)"

	# V5: file reads stop at the engine; the sqlite_scan target is a real copy, so only the engine can refuse it.
	cp "$STORE" /tmp/other.db
	obs="" ok=1
	for q in "SELECT * FROM read_csv('/etc/passwd')" "SELECT * FROM sqlite_scan('/tmp/other.db', 'deed')"; do
		c=$(sql "$T_SQL" "$q")
		obs="$obs $c($(short 60))"
		[ "$c" = 400 ] && ! grep -q '"rows"' "$W/body" || ok=0
	done
	row V5 '400 400, no rows' "$obs" "$(verdict $ok)"

	# V6: an unknown view.
	c=$(get /v1/views/nope "$T_VIEWS")
	ok=0
	[ "$c" = 404 ] && ok=1
	row V6 '404' "$c $(short)" "$(verdict $ok)"

	# V7: over the row cap.
	c=$(sql "$T_SQL" 'SELECT * FROM range(20000)')
	ok=0
	[ "$c" = 413 ] && ok=1
	row V7 '413' "$c $(short)" "$(verdict $ok)"

	# G5: 50 more G2 requests; the process lives inside the container's limit and stops cleanly on SIGTERM.
	n=0 i=0
	while [ $i -lt 50 ]; do
		c=$(get /v1/views/ecr_store "$T_VIEWS")
		[ "$c" = 200 ] && n=$((n + 1))
		i=$((i + 1))
	done
	alive=no
	kill -0 $PID 2>/dev/null && alive=yes
	hwm=$(sed -n 's/^VmHWM:[[:space:]]*//p' "/proc/$PID/status" 2>/dev/null)
	peak=$(cat /sys/fs/cgroup/memory.peak 2>/dev/null || cat /sys/fs/cgroup/memory/memory.max_usage_in_bytes 2>/dev/null || echo unreadable)
	limit=$(cat /sys/fs/cgroup/memory.max 2>/dev/null || cat /sys/fs/cgroup/memory/memory.limit_in_bytes 2>/dev/null || echo unreadable)
	kill -TERM $PID
	wait $PID
	rc=$?
	ok=0
	[ $n = 50 ] && [ $alive = yes ] && [ $rc = 0 ] && ok=1
	case $peak in *[!0-9]*) ;; *) [ "$peak" -lt 268435456 ] || ok=0 ;; esac
	row G5 '50 x 200, alive, peak under 268435456, SIGTERM exit 0' \
		"$n x 200, alive $alive, cgroup peak $peak of $limit, door VmHWM $hwm, SIGTERM exit $rc" "$(verdict $ok)"

	# V8: bad starts exit 2 naming the variable, the line or the path; PORT 8091 so a wrong start cannot collide.
	printf 'name\ttoken_sha256\tscopes\tnot_after\tdisabled\nx\tnot-hex\tviews\t-\t0\n' > /tmp/bad.tsv
	out1=$(env -u LAKE_ACCESS -u LAKE_ACCESS_FILE PORT=8091 timeout 10 ecr-lake serve 2>&1)
	rc1=$?
	out2=$(env -u LAKE_ACCESS PORT=8091 LAKE_ACCESS_FILE=/tmp/bad.tsv timeout 10 ecr-lake serve 2>&1)
	rc2=$?
	out3=$(env -u LAKE_ACCESS PORT=8091 LAKE_ACCESS_FILE="$ACCESS" LAKE_STORE=/tmp/nope.db timeout 10 ecr-lake serve 2>&1)
	rc3=$?
	ok=1
	[ $rc1 = 2 ] && case $out1 in *LAKE_ACCESS*) ;; *) false ;; esac || ok=0
	[ $rc2 = 2 ] && case $out2 in *'line 2'*) ;; *) false ;; esac || ok=0
	[ $rc3 = 2 ] && case $out3 in */tmp/nope.db*) ;; *) false ;; esac || ok=0
	row V8 'exit 2 x3, naming LAKE_ACCESS, line 2, /tmp/nope.db' \
		"$rc1 (${out1#*ecr-lake: }); $rc2 (${out2#*ecr-lake: }); $rc3 (${out3#*ecr-lake: })" "$(verdict $ok)"

	finish
}

main < /dev/null
