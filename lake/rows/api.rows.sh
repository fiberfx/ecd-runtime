#!/bin/sh
# ecr-lake rung 1, car A: the rows of the /api surface, run INSIDE the image as rung1.rows.sh is:
#   docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh IMAGE -s < rows/api.rows.sh
# It mints one sql token into /tmp/access.tsv (serve needs a consumer), starts `ecr-lake serve`, and prints one
# `ROW <id> | expect | observed | PASS|FAIL|CNM` line per row and an END line with the counts; it exits 0 only if
# every row passes. The body is one function, called on the last line with stdin from /dev/null, so `sh -s` has
# read the whole script before any command runs. A1 checks the JSON with a grammar in perl-base's regex engine,
# because the image holds perl but neither jq nor python; without perl A1 is CNM.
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
	c=$(get /api/openapi.json)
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
	c=$(get /api)
	ct=$(header Content-Type)
	n=$(grep -ci '<script' "$W/body")
	ok=0
	[ "$c" = 200 ] && [ "$n" = 0 ] && grep -qF 'href="/api/openapi.json"' "$W/body" && ok=1
	row A2 '200 text/html, 0 lines with <script, links /api/openapi.json' "$c $ct, $n lines with <script" "$(verdict $ok)"

	# A3: the Markdown lists POST /api/v1/sql as its own heading.
	c=$(get /api.md)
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

	kill -TERM $PID
	wait $PID
	finish
}

main < /dev/null
