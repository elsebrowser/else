#!/bin/sh
# The WOFF2 decoder uses Brotli. Its optional HTTP compressor pulls in
# net/http, TLS and DNS through package initialization even when unused.
# Build against the pinned module's unmodified files except that adapter.
set -eu
export CGO_ENABLED=0
target=./cmd/else-engine
forbidden='net/http|crypto/tls|crypto/x509|.*/internal/(network/client|render/media|supervisor)'
if [ "${1:-}" = --javascript ]; then
    shift
    cd ./internal/script/javascript
    target=./worker
    # mime/multipart uses net/textproto, which imports net. Still exclude
    # the HTTP client, TLS, certificates and all privileged host packages.
else
    forbidden="net|$forbidden"
fi
module=github.com/andybalholm/brotli
source_dir=$(go list -f '{{.Dir}}' "$module")
test -f "$source_dir/http.go"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/brotli"
for file in "$source_dir"/*.go "$source_dir/go.mod" "$source_dir/matchfinder"; do
    case "$file" in */http.go|*_test.go) continue ;; esac
    ln -s "$file" "$work/brotli/"
done
cp go.mod go.sum "$work/"
# Go embeds the replacement path in the executable. Keep it stable between
# builds so the linker can reuse an unchanged renderer or JavaScript worker.
replacement=$work/brotli
if [ "${1:-}" = -o ]; then
    case "$2" in
        /*) replacement=$2.brotli ;;
        *) replacement=./$2.brotli ;;
    esac
    mkdir -p "$(dirname "$replacement")"
    test ! -e "$replacement"
    ln -s "$work/brotli" "$replacement"
    trap 'rm -f "$replacement"; rm -rf "$work"' EXIT
fi
go mod edit -modfile="$work/go.mod" -replace="$module=$replacement"
deps=$(go list -tags renderer -modfile="$work/go.mod" -deps "$target")
if printf '%s\n' "$deps" | grep -E "^($forbidden)$"; then
    echo "Unexpected privileged dependency in $target" >&2
    exit 1
fi
go build -trimpath -tags renderer -modfile="$work/go.mod" "$@" "$target"
