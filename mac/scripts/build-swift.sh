#!/bin/sh
# Give the Swift driver persistent per-file outputs for parallel batches and
# incremental builds. Each executable has its own dependency graph.
set -eu
output=$1
dir=$2
shift 2
mkdir -p "$dir"
printf '%s\n' "$@" | awk -v dir="$dir" '
    BEGIN { printf "{\"\":{\"swift-dependencies\":\"%s/master.swiftdeps\"}", dir }
    /\.swift$/ {
        name = $0
        gsub("/", "_", name)
        printf ",\n\"%s\":{\"object\":\"%s/%s.o\",\"swift-dependencies\":\"%s/%s.swiftdeps\"}", $0, dir, name, dir, name
    }
    END { print "}" }
' > "$dir/outputs.json"
exec xcrun swiftc -swift-version 6 -j "${SWIFT_JOBS:-6}" -enable-batch-mode \
    -incremental -output-file-map "$dir/outputs.json" "$@" -o "$output"
