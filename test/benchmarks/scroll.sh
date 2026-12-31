#!/bin/sh
# Replay trusted local captures through the Go supervisor and fixture worker.
set -eu
cd "$(dirname "$0")/../.."
if [ "$#" -ne 2 ]; then
    echo "usage: test/benchmarks/scroll.sh HAR URL" >&2
    exit 2
fi
case "$1" in
    /*) ELSE_SCROLL_HAR="$1" ;;
    *) ELSE_SCROLL_HAR="$PWD/$1" ;;
esac
export ELSE_SCROLL_HAR ELSE_SCROLL_URL="$2" CGO_ENABLED=0
mkdir -p tmp bin/test/scroll
ELSE_SCROLL_ARCHIVE=$(mktemp "$PWD/tmp/scroll.XXXXXXXX")
export ELSE_SCROLL_ARCHIVE
trap 'rm -f "$ELSE_SCROLL_ARCHIVE"' EXIT
go test ./test/cmd/sitecompare -count=1 -run '^TestScrollArchive$'
export ELSE_TEST_JS_WORKER="$PWD/bin/test/scroll/else-js"
if [ "${PROFILE:-0}" = 1 ]; then
    mkdir -p testdata/reports
    ELSE_SCROLL_PROFILE=$(mktemp -d "$PWD/testdata/reports/scroll.XXXXXXXX")
    export ELSE_SCROLL_PROFILE
    echo "Worker profiles in $ELSE_SCROLL_PROFILE"
fi
go build -tags jsfixture -o "$ELSE_TEST_JS_WORKER" ./internal/script/javascript/worker
go test -c -tags jsfixture -o bin/test/scroll/engine.test ./cmd/else-engine
"$PWD/bin/test/scroll/engine.test" -test.run '^TestScrollReplay$' -test.v
