#!/bin/sh
# ecr-lake rung 1, car A: the rows of the /api/v1 surface, LAKE_HOST and a start without an access table, run INSIDE
# the image as rung1.rows.sh is:
#   docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh IMAGE -s < rows/api.rows.sh
# It mints one sql token into /tmp/access.tsv (serve needs a consumer), starts `ecr-lake serve`, and prints one
# `ROW <id> | expect | observed | PASS|FAIL|CNM` line per row and an END line with the counts; it exits 0 only if
# every row passes. The body is one function, called on the last line with stdin from /dev/null, so `sh -s` has
# read the whole script before any command runs. A1 checks the JSON with a grammar in perl-base's regex engine,
# because the image holds perl but neither jq nor python; without perl A1 is CNM. A6 reads the listening sockets
# from /proc/net/tcp and tcp6, the kernel's own record of the address a socket is bound to.
# Plant A-P1, in the form of rows/plant.sh (a one-line sed on a copy of HEAD:lake): the sql path leaves the document.
# Built with LAKE_TESTS=skip, A3 must FAIL (the JSON stays valid, so A1 passes); built without, go test's
# TestAPIDrift fails the build first.
#   file=lake/openapi.json row=A3 expr='/^    "\/api\/v1\/sql": {$/,/^    },$/d'
set -u

BASE=http://127.0.0.1:8080
ACCESS=/tmp/access.tsv
W=/tmp/rows-api
pass=0 fail=0 cnm=0

# JSON_PL exits 0 when its whole input is one JSON value (RFC 8259's grammar).
JSON_PL='exit(/\A(?&value)\z
	(?(DEFINE)
		(?<ws>     [\x20\x09\x0a\x0d]*+ )
		(?<value>  (?&ws) (?: (?&object) | (?&array) | (?&string) | (?&number) | true | false | null ) (?&ws) )
		(?<object> \{ (?&ws) (?: (?&pair) (?: , (?&pair) )*+ )?+ \} )
		(?<pair>   (?&ws) (?&string) (?&ws) : (?&value) )
		(?<array>  \[ (?&ws) (?: (?&value) (?: , (?&value) )*+ )?+ \] )
		(?<string> " (?: [^"\\\x00-\x1f]++ | \\ ["\\\/bfnrt] | \\u [0-9a-fA-F]{4} )*+ " )
		(?<number> -?+ (?: 0 | [1-9][0-9]*+ ) (?: \. [0-9]++ )?+ (?: [eE] [+-]?+ [0-9]++ )?+ )
	)/x ? 0 : 1);'

row() { # ID EXPECT OBSERVED VERDICT
	printf 'ROW %s | expect %s | observed %s | %s\n' "$1" "$2" "$3" "$4"
	case $4 in PASS) pass=$((pass + 1)) ;; FAIL) fail=$((fail + 1)) ;; *) cnm=$((cnm + 1)) ;; esac
}
verdict() { if [ "$1" = 1 ]; then echo PASS; else echo FAIL; fi; }
short() { tr -d '\n' < "$W/body" | cut -c1-"${1:-120}"; }
header() { tr -d '\r' < "$W/hdr" | sed -n "s/^$1: //Ip"; }
finish() {
	echo "END pass=$pass fail=$fail cnm=$cnm of $((pass + fail + cnm))"
	if [ $fail -ne 0 ] || [ $cnm -ne 0 ]; then
		sed 's/^/LOG /' "$W/serve.log" 2>/dev/null | tail -n 20
		exit 1
	fi
	exit 0
}

# listeners PORT_HEX: the local addresses of the LISTEN sockets on that port, as /proc/net writes them.
listeners() {
	cat /proc/net/tcp /proc/net/tcp6 2> /dev/null |
		awk -v p=":$1" '$4 == "0A" && substr($2, length($2) - 4) == p { print $2 }' | paste -sd' ' -
}

# get PATH | post PATH BODY, without a token: the status on stdout, the body in $W/body, the headers in $W/hdr.
get() { curl -s -o "$W/body" -D "$W/hdr" -w '%{http_code}' "$BASE$1"; }
post() {
	printf '%s' "$2" > "$W/req.json"
	curl -s -o "$W/body" -D "$W/hdr" -w '%{http_code}' -H 'Content-Type: application/json' \
		--data-binary @"$W/req.json" "$BASE$1"
}

main() {
	mkdir -p "$W"
	head -c 32 /dev/urandom > "$W/sql.bin"
	{
		printf 'name\ttoken_sha256\tscopes\tnot_after\tdisabled\n'
		printf 'rows-sql\t%s\tsql\t-\t0\n' "$(sha256sum "$W/sql.bin" | cut -d' ' -f1)"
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

	# A1: the document is one JSON value, by a grammar outside the door, and declares openapi 3.1.x.
	c=$(get /api/v1/openapi.json)
	ct=$(header Content-Type)
	ver=$(grep -o '"openapi": *"[^"]*"' "$W/body" | head -n 1 | sed 's/.*"\([^"]*\)"$/\1/')
	valid=unmeasured
	if command -v perl > /dev/null 2>&1; then
		if perl -0777 -ne "$JSON_PL" "$W/body"; then valid=yes; else valid=no; fi
	fi
	ok=0
	[ "$c" = 200 ] && [ "$ct" = application/json ] && [ "$valid" = yes ] && case $ver in 3.1.*) true ;; *) false ;; esac && ok=1
	v=$(verdict $ok)
	[ "$valid" = unmeasured ] && v=CNM
	row A1 '200 application/json, valid JSON, openapi 3.1.x' "$c $ct, valid $valid, openapi $ver" "$v"

	# A2: the Swagger view is HTML without a script, and links the document.
	c=$(get /api/v1/docs)
	ct=$(header Content-Type)
	n=$(grep -ci '<script' "$W/body")
	ok=0
	[ "$c" = 200 ] && [ "$n" = 0 ] && grep -qF 'href="/api/v1/openapi.json"' "$W/body" && ok=1
	row A2 '200 text/html, 0 lines with <script, links /api/v1/openapi.json' "$c $ct, $n lines with <script" "$(verdict $ok)"

	# A3: the Markdown lists POST /api/v1/sql as its own heading.
	c=$(get /api/v1/docs.md)
	ct=$(header Content-Type)
	ok=0
	[ "$c" = 200 ] && grep -qx '### POST /api/v1/sql' "$W/body" && ok=1
	row A3 '200 text/markdown, the line "### POST /api/v1/sql"' "$c $ct, $(grep -c '^### [A-Z][A-Z]* /' "$W/body") operation headings, sql $(grep -cx '### POST /api/v1/sql' "$W/body")" "$(verdict $ok)"

	# A4: POST /api/v1/sql without a token is 401 with WWW-Authenticate: Bearer and no rows.
	c=$(post /api/v1/sql '{"sql":"SELECT count(seq) AS n FROM ecr.deed"}')
	wa=$(header WWW-Authenticate)
	ok=0
	[ "$c" = 401 ] && [ "$wa" = Bearer ] && ! grep -q '"rows"' "$W/body" && ok=1
	row A4 '401, WWW-Authenticate Bearer, no rows' "$c $(short), WWW-Authenticate $wa" "$(verdict $ok)"

	# A5: the jonnify application owns /api outside /api/v1; the lake answers 404 there.
	obs="" ok=1
	for p in /api/openapi.json /api/docs /api /api.md /api/swagger /api/eid/x; do
		c=$(get "$p")
		obs="$obs $c"
		[ "$c" = 404 ] || ok=0
	done
	row A5 '404 x6 (/api/openapi.json /api/docs /api /api.md /api/swagger /api/eid/x)' "$obs" "$(verdict $ok)"

	# A6: without LAKE_HOST the door listens on every interface; LAKE_HOST=127.0.0.1 binds loopback only and still
	# answers there; a LAKE_HOST no interface holds exits 2 naming LAKE_HOST.
	all=$(listeners 1F90)
	kill -TERM $PID
	wait $PID
	env -u LAKE_ACCESS LAKE_ACCESS_FILE="$ACCESS" LAKE_HOST=127.0.0.1 PORT=8092 ecr-lake serve > "$W/serve.log" 2>&1 &
	PID=$!
	i=0 c=000
	while [ $i -lt 150 ]; do
		c=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8092/healthz) && [ "$c" = 200 ] && break
		kill -0 $PID 2>/dev/null || break
		sleep 0.2
		i=$((i + 1))
	done
	lo=$(listeners 1F9C)
	kill -TERM $PID
	wait $PID
	out=$(env -u LAKE_ACCESS LAKE_ACCESS_FILE="$ACCESS" LAKE_HOST=203.0.113.9 PORT=8093 timeout 30 ecr-lake serve 2>&1)
	rc=$?
	ok=0
	case " $all " in *' 00000000:1F90 '* | *' 00000000000000000000000000000000:1F90 '*) ok=1 ;; esac
	[ "$c" = 200 ] && [ "$lo" = 0100007F:1F9C ] || ok=0
	[ $rc = 2 ] && case $out in *LAKE_HOST*203.0.113.9*) ;; *) false ;; esac || ok=0
	row A6 'unset: listens on 0.0.0.0 or ::; 127.0.0.1: 200 and only 0100007F:1F9C; 203.0.113.9: exit 2 naming LAKE_HOST' \
		"unset: $all; 127.0.0.1: $c, $lo; 203.0.113.9: exit $rc (${out#*ecr-lake: })" "$(verdict $ok)"

	# A7: neither LAKE_ACCESS nor LAKE_ACCESS_FILE: the door starts, logs that it has no table, answers health and its
	# documents, and answers 401 to views and sql, even with a token minted for the table it does not have.
	BASE=http://127.0.0.1:8094
	env -u LAKE_ACCESS -u LAKE_ACCESS_FILE PORT=8094 ecr-lake serve > "$W/serve.log" 2>&1 &
	PID=$!
	i=0 h=000
	while [ $i -lt 150 ]; do
		h=$(get /healthz) && [ "$h" = 200 ] && break
		kill -0 $PID 2>/dev/null || break
		sleep 0.2
		i=$((i + 1))
	done
	v=$(get /api/v1/views/ecr_store)
	vt=$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $(base64 -w0 "$W/sql.bin" | tr '+/' '-_' | tr -d '=')" "$BASE/api/v1/views/ecr_store")
	q=$(post /api/v1/sql '{"sql":"SELECT count(seq) AS n FROM ecr.deed"}')
	d=$(get /api/v1/docs)
	m=$(get /api/v1/docs.md)
	logged=no
	grep -q 'lake: no access table: views and sql answer 401' "$W/serve.log" && logged=yes
	kill -TERM $PID
	wait $PID
	rc=$?
	ok=0
	[ "$h $v $vt $q $d $m $logged $rc" = "200 401 401 401 200 200 yes 0" ] && ok=1
	row A7 'healthz 200, views 401, views with a token 401, sql 401, docs 200, docs.md 200, logged yes, SIGTERM exit 0' \
		"healthz $h, views $v, views with a token $vt, sql $q, docs $d, docs.md $m, logged $logged, SIGTERM exit $rc" "$(verdict $ok)"

	finish
}

main < /dev/null
