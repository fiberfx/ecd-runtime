#!/bin/sh
# ecr-lake rung 1: the plants (rung 1, "Rows and plants"). For each plant a copy of HEAD:lake gets one one-line sed,
# is built on the box as ecr-lake:rung1-$S-pN with LAKE_TESTS=skip (so the defect reaches the image rather than
# stopping at go test), and HEAD's rows run on it; the plant is KILLED when its named row FAILs.
#   lake/rows/plant.sh [1 2 3]     from a checkout at the commit whose control rows ran; BOX defaults to ecd-box
# Exit 0 only if every plant asked for is KILLED.
set -eu
BOX=${BOX:-ecd-box}
cd "$(git rev-parse --show-toplevel)"
S=$(git rev-parse --short=12 HEAD)
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# plant N: the file, the one-line sed and the row it must turn red.
plant() {
	case $1 in
	1) # the handler takes a missing Authorization as valid
		file=lake/access.go row=V1
		expr='s/if len(values) != 1 {/if len(values) == 0 { return 0 }; if len(values) != 1 {/' ;;
	2) # Query skips the statement-type gate
		file=lake/engine.go row=V4
		expr='s/err != nil || t != duckdb.STATEMENT_TYPE_SELECT {/false \&\& (err != nil || t != duckdb.STATEMENT_TYPE_SELECT) {/' ;;
	3) # enable_external_access is left true
		file=lake/engine.go row=V5
		expr='/"SET enable_external_access = false",/d' ;;
	*) echo "plant $1: not 1, 2 or 3" >&2; exit 2 ;;
	esac
}

[ $# -gt 0 ] || set -- 1 2 3
all=0
for n in "$@"; do
	plant "$n"
	dir=$TMP/p$n
	mkdir -p "$dir"
	git archive --format=tar HEAD:lake | tar -x -C "$dir"
	before=$(cksum < "$dir/$file")
	sed "$expr" "$dir/$file" > "$TMP/patched" && cat "$TMP/patched" > "$dir/$file"
	if [ "$(cksum < "$dir/$file")" = "$before" ]; then
		echo "PLANT P$n | $file unchanged: the sed matched nothing | NOT-APPLIED"
		all=1
		continue
	fi
	tag=ecr-lake:rung1-$S-p$n
	if ! tar -C "$dir" -cf - . | ssh "$BOX" "docker build -q --build-arg LAKE_TESTS=skip -t $tag -f Dockerfile -" > "$TMP/build.p$n" 2>&1; then
		echo "PLANT P$n | the image did not build: $(tail -n 3 "$TMP/build.p$n" | tr '\n' ' ') | CNM"
		all=1
		continue
	fi
	git show HEAD:lake/rows/rung1.rows.sh |
		ssh "$BOX" "docker run --rm -i --network none --memory 256m --cpus 1 --entrypoint sh $tag -s" > "$TMP/rows.p$n" 2>&1 || true
	line=$(grep "^ROW $row |" "$TMP/rows.p$n" || true)
	case $line in
	*'| FAIL') v=KILLED ;;
	*'| PASS') v=SURVIVED; all=1 ;;
	*) v=CNM; all=1 ;;
	esac
	echo "PLANT P$n | $tag $(cut -c1-19 "$TMP/build.p$n") | $file: $expr | $row ${line##*| } | $v"
	echo "  $line"
	echo "  $(grep '^END' "$TMP/rows.p$n" || echo 'END missing')"
done
exit $all
