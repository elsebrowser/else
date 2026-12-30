#!/bin/bash
# Run trusted local WPT fixtures. Paths are relative to the WPT checkout.
#
#   test/wpt/wpt.sh new PATH...       reuse prior passes and list new ones
#   test/wpt/wpt.sh fails PATH...     print failing subtests
#   test/wpt/wpt.sh renders PATH...   save pictures of failures
#   test/wpt/wpt.sh lost PATH...      rerun the selected paths, list lost passes
#   test/wpt/wpt.sh base              update the list of passes for new and lost
#   test/wpt/wpt.sh baseline PATH...  rerun and save the exact suite for check
#   test/wpt/wpt.sh check PATH...     rerun and fail on regressions or errors
#   test/wpt/wpt.sh clean             remove helper logs, keeping results and baselines
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/../.."
export LC_ALL=C
main=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
wpt=${WPT:-$main/../wpt}
runner=bin/test/wpt-fixture/wptreftest
data=testdata/wpt
if [ "${WPT_FONTS:-}" = relaxed ]; then data=$data/relaxed-fonts; fi
base=$data/baseline/passed.txt

usage() { sed -n '2,/^set /{/^set /d;s/^# \{0,1\}//;p;}' "$0"; exit 2; }
# An exploratory baseline may cover many more directories than today's run.
paths() {
    awk -v want="$1" '
        match($0, / (PASS|FAIL|SKIP|ERROR)( |$)/) {
            if (!want || substr($0, RSTART+1, length(want)) == want) print substr($0, 1, RSTART-1)
        }' | sort -u
}
save() {
    mkdir -p "$data/baseline"
    find "$data" -maxdepth 1 -name '*_*.txt' ! -name '*.times.txt' -exec cat {} + | paths PASS > "$base"
}
mode=${1:-}
[ $# -gt 0 ] && shift
case $mode in
base) save; exit ;;
clean) rm -f "$data"/{new,fails,renders,lost,baseline,check}.log; exit ;;
new|fails|renders|lost|baseline|check) [ $# -gt 0 ] || usage ;;
*) usage ;;
esac
case $mode in
new|lost)
    [ -f "$base" ] || save
    if [ "$mode" = lost ]; then set -- -full "$@"; fi
    ;;
fails) set -- -subtests "$@" ;;
renders) set -- -images "$@" ;;
baseline|check)
    revision=$(git -C "$wpt" rev-parse HEAD)
    snapshot=$data/baseline/$revision.txt
    if [ "$mode" = check ] && [ -n "${WPT_BASE:-}" ]; then
        if [ "$WPT_BASE" -ef . ]; then
            echo "WPT_BASE must point to another checkout." >&2
            exit 1
        fi
        make -C "$WPT_BASE" wpt-baseline WPT="$(cd "$wpt" && pwd)" DIRS="$*"
        snapshot=$WPT_BASE/$snapshot
    fi
    if [ "$mode" = check ] && [ ! -s "$snapshot" ]; then
        echo "No baseline for WPT $revision. Run make wpt-baseline on the reference code first." >&2
        exit 1
    fi
    set -- -full "$@"
    if [ "$mode" = check ] && [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
        set -- -scoresheet "$data/check.md" "$@"
    fi
    ;;
esac
make -s build-wpt-fixtures
mkdir -p "$data"
log=$data/$mode.log
"$runner" -wpt "$wpt" "$@" | tee "$log"
table=$(sed -n 's/^Results: //p' "$log")
test -s "$table"
case $mode in
new) paths PASS < "$table" | comm -13 "$base" - | sed 's/^/+ /' ;;
lost)
    paths "" < "$table" |
        comm -12 "$base" - | comm -23 - <(paths PASS < "$table") | sed 's/^/- /'
    ;;
baseline)
    # Never replace a useful reference with a broken run.
    if [ -n "$(paths ERROR < "$table")" ]; then
        echo "The reference run had errors. Baseline unchanged." >&2
        exit 1
    fi
    mkdir -p "$data/baseline"
    cp "$table" "$snapshot"
    echo "Baseline: $snapshot"
    ;;
check)
    if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
        cat "$data/check.md" >> "$GITHUB_STEP_SUMMARY"
    fi
    "$runner" -compare "$snapshot" "$table"
    ;;
esac
