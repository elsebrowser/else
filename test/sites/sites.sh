#!/bin/bash
# Records every site in test/sites/sites.txt that has no recording yet, then has
# Chrome take the pictures that are missing, offline from the recordings. What
# is already saved is left alone, so run it again to retry only what failed.
# A page exported by Chrome to testdata/imports/HOST.har is imported from
# there rather than fetched.
#
#   test/sites/sites.sh          fetch what is missing
#   test/sites/sites.sh list     say what is missing, without fetching anything
#   test/sites/sites.sh score [NAME ...]
#                           score the code of this checkout on the sites named,
#                           or on all of them and the main suite
#
# Run it with `make sites`, which builds the tools first. score builds its own
# in bin/test/sites and can run from a worktree. It writes the scores of each site to
# testdata/scores/NAME.txt in the main checkout, and with SAVE=1 our pictures of
# it to testdata/scores/NAME/.
set -uo pipefail
cd "$(dirname "$0")/../.."
main=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
only=${1:-}
if [ "$only" != score ] && [ $# -gt 1 ] || { [ -n "$only" ] && [ "$only" != list ] && [ "$only" != score ]; }; then
	echo "usage: test/sites/sites.sh [list | score [NAME ...]]" >&2
	exit 2
fi
failed=()
missing=0

# recording prints the folder of a site's finished recording. The recorder
# writes results.json last, so one that stopped early does not count.
recording() {
	local file
	for file in testdata/recordings/"$1"-[0-9]*/results.json; do
		[ -f "$file" ] && dirname "$file" && return
	done
	return 1
}

# score_one takes a name for the output, results, recordings and Chrome's pictures.
score_one() {
	local save=
	[ -n "${SAVE:-}" ] && save=$out/$1 && mkdir -p "$save"
	SAVE=$save FULL=$4 "$scorer" -score "$2" "$3" > "$out/$1.txt" 2>&1
}

if [ "$only" = score ]; then
	shift
	list=$PWD/test/sites/sites.txt scorer=$PWD/bin/test/sites/sitecompare-tool out=$main/testdata/scores
	mkdir -p "$out" || exit 1
	make sitecompare bin/test/sites/else-media || exit 1
	cd "$main" || exit 1
	names=("$@") suite=
	if [ $# = 0 ]; then
		suite=suite
		names=($(awk '/^[a-z]/ {print $1}' "$list"))
		score_one suite testdata/compare/standards/results.json testdata/recordings/suite-20-nonjs-20261224 testdata/compare/full-pages-all &
	fi
	for name in "${names[@]}"; do
		if ! dir=$(recording "$name") || [ ! -d "testdata/compare/full-pages-$name/02" ]; then
			echo "$name: not saved yet, run make sites"
			rm -f "$out/$name.txt" # an earlier score
			continue
		fi
		while [ "$(jobs -rp | wc -l)" -ge 5 ]; do sleep 0.1; done
		score_one "$name" "$dir/results.json" "$dir" "testdata/compare/full-pages-$name" &
	done
	wait
	for name in $suite "${names[@]}"; do
		[ -f "$out/$name.txt" ] && grep '|\|failed:' "$out/$name.txt" | { [ "$name" = suite ] && cat || tail -n +2; }
	done
	exit
fi

while read -r name url from <&3; do
	case $name in ''|'#'*) continue ;; esac
	screens=testdata/compare/full-pages-$name
	if ! dir=$(recording "$name"); then
		missing=$((missing + 1))
		# A site that refuses Else can be saved from Chrome's DevTools instead.
		host=${url#https://}
		har=testdata/imports/${host%%/*}.har
		if [ "$from" = har ] && [ ! -f "$har" ]; then
			echo "$name: waiting for $har, from $url"
			continue
		fi
		echo "$name: no recording, $url"
		[ "$only" = list ] && continue
		dir=testdata/recordings/$name-$(date +%Y%m%d)
		if [ -f "$har" ]; then
			bin/test/sites/sitecompare-tool -har "$har" -import "$dir" "$url"
		else
			bin/test/sites/elserecord "$dir" "$url"
		fi
		if [ $? != 0 ]; then
			failed+=("$name (recording)")
			continue
		fi
	elif [ -d "$screens/01" ] && [ -d "$screens/02" ]; then
		continue
	else
		missing=$((missing + 1))
		echo "$name: no Chrome pictures, $url"
		[ "$only" = list ] && continue
	fi
	bin/test/sites/sitecompare-tool -full "$dir/results.json" "$dir" "$screens" || failed+=("$name (Chrome pictures)")
done 3< test/sites/sites.txt

[ $missing = 0 ] && echo "Every site in test/sites/sites.txt is saved."
if [ ${#failed[@]} -gt 0 ]; then
	echo
	echo "Failed, run again to retry:"
	printf '  %s\n' "${failed[@]}"
	echo
	echo "If a site refuses Else, open its page in a private Chrome window, export a"
	echo "HAR from DevTools > Network to testdata/imports/HOST.har and run again."
	echo "Mark it har in test/sites/sites.txt so that it is not contacted."
	exit 1
fi
