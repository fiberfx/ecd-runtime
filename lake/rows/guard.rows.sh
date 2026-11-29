#!/bin/sh
# ecr-lake rung 1: the engine guards' rows, run INSIDE the image as rung1.rows.sh is:
#   docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh IMAGE -s < rows/guard.rows.sh
# It mints one sql token into /tmp/access.tsv, starts `ecr-lake serve` and prints one
# `ROW <id> | expect | observed | PASS|FAIL|CNM` line per row and an END line with the counts; it exits 0 only if
# every row passes. The body is one function, called on the last line with stdin from /dev/null, so `sh -s` has read
# the whole script before any command runs.
# G-S1: a call of sqlite_query, sqlite_attach, query or json_execute_serialized_sql is refused by name before prepare.
# G-S2: DuckDB's temp_directory is the engine's own folder of mode 0700 under /tmp, not the working directory's .tmp;
#   its max_temp_directory_size is 256.0 MiB.
# G-S3: a result over 8 MiB of row data answers 413, with no rows.
# G-S4: a statement past QueryTimeout, 10 s, answers 400 naming it, and /healthz answers 200 at once meanwhile.
# The plants, in plant.sh's form (Query skips the name check; Ping waits for the engine):
#   file=lake/engine.go row=G-S1 expr='s/if noCall.MatchString(query) {/if false \&\& noCall.MatchString(query) {/'
#   file=lake/engine.go row=G-S4 expr='s/if !d.mu.TryLock() {/d.mu.Lock(); if false {/'
set -u

BASE=http://127.0.0.1:8080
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

# sql TOKEN STATEMENT: the status on stdout, the body in $W/body, the headers in $W/hdr. STATEMENT is JSON string
# content, so a double quote in it is written \".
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
	T_SQL=$(mint sql 32)
	{
		printf 'name\ttoken_sha256\tscopes\tnot_after\tdisabled\n'
		printf 'rows-sql\t%s\tsql\t-\t0\n' "$(hash sql)"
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

	# G-S1: each spelling of a refused call answers 400 with the refusal and no rows; then a plain SELECT answers 200.
	obs="" ok=1
	for q in "SELECT * FROM sqlite_query('ecr', 'select 1')" "SELECT * FROM SQLITE_QUERY('ecr', 'select 1')" \
		"SELECT * FROM \\\"sqlite_query\\\"('ecr', 'select 1')" "SELECT * FROM sqlite_query /*x*/ ('ecr', 'select 1')" \
		"SELECT * FROM sqlite_attach('/srv/lake/store.db')" \
		"SELECT * FROM query('SELECT * FROM sqlite_' || 'query(''ecr'', ''select 1'')')"; do
		c=$(sql "$T_SQL" "$q")
		obs="$obs $c"
		[ "$c" = 400 ] && grep -qF "$REFUSED" "$W/body" && ! grep -q '"rows"' "$W/body" || { ok=0; obs="$obs($(short 60))"; }
	done
	c=$(sql "$T_SQL" 'SELECT count(seq) AS n FROM ecr.deed')
	obs="$obs; control $c"
	[ "$c" = 200 ] && grep -q '"rows":\[\[[0-9]' "$W/body" || ok=0
	row G-S1 "400 \"$REFUSED\" x6, no rows; then a SELECT 200" "$obs" "$(verdict $ok)"

	# G-S2: the setting names /tmp/ecr-lake-spill-*, a directory of mode 700, and the working directory has no .tmp.
	c=$(sql "$T_SQL" "SELECT current_setting('temp_directory') AS t")
	dir=$(sed -n 's/.*"rows":\[\["\([^"]*\)"\]\].*/\1/p' "$W/body")
	mode=$(stat -c %a "$dir" 2>/dev/null || echo none)
	cwdtmp=absent
	[ -e "$PWD/.tmp" ] && cwdtmp=present
	ok=0
	case $dir in /tmp/ecr-lake-spill-?*) [ "$c" = 200 ] && [ "$mode" = 700 ] && [ $cwdtmp = absent ] && ok=1 ;; esac
	c2=$(sql "$T_SQL" "SELECT current_setting('max_temp_directory_size') AS m")
	cap=$(sed -n 's/.*"rows":\[\["\([^"]*\)"\]\].*/\1/p' "$W/body")
	[ "$c2 $cap" = "200 256.0 MiB" ] || ok=0
	row G-S2 "200 /tmp/ecr-lake-spill-*, mode 700, $PWD/.tmp absent; cap 200 256.0 MiB" \
		"$c $dir, mode $mode, $PWD/.tmp $cwdtmp; cap $c2 $cap" "$(verdict $ok)"

	# G-S3: 9000 rows of 1000 bytes, under the row cap, pass the byte budget at row 8389; the door lives on.
	c=$(sql "$T_SQL" "SELECT repeat('x', 1000) AS s FROM range(9000)")
	alive=no
	kill -0 $PID 2>/dev/null && alive=yes
	ok=0
	[ "$c" = 413 ] && ! grep -q '"rows"' "$W/body" && [ $alive = yes ] && ok=1
	row G-S3 '413, no rows, the door alive' "$c $(short), alive $alive" "$(verdict $ok)"

	# G-S4: a count of 10^12 rows runs in the background; a second later /healthz answers within 1 s, and the count
	# answers 400 naming the 10 s limit within 15 s of its start.
	printf '{"sql":"%s"}' 'SELECT count(*) AS n FROM range(1000000) a, range(1000000) b' > "$W/long.json"
	t0=$(date +%s)
	curl -s -o "$W/long.body" -w '%{http_code}' -H "Authorization: Bearer $T_SQL" -H 'Content-Type: application/json' \
		--data-binary @"$W/long.json" "$BASE/v1/sql" > "$W/long.code" &
	LP=$!
	sleep 1
	h=$(curl -s -m 5 -o "$W/body" -w '%{http_code} %{time_total}' "$BASE/healthz")
	hb=$(short 80)
	wait $LP
	took=$(($(date +%s) - t0))
	lc=$(cat "$W/long.code")
	ok=0
	case $h in '200 '*) awk "BEGIN { exit !(${h#200 } < 1) }" && grep -q '"ok":true' "$W/body" &&
		[ "$lc" = 400 ] && grep -q 'ran over 10s' "$W/long.body" && [ "$took" -le 15 ] && ok=1 ;; esac
	row G-S4 "healthz 200 under 1 s during the count; count 400 \"ran over 10s\" within 15 s" \
		"healthz $h s $hb; count $lc $(tr -d '\n' < "$W/long.body" | cut -c1-80) after ${took}s" "$(verdict $ok)"

	kill -TERM $PID
	wait $PID
	finish
}

main < /dev/null
