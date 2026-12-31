#!/bin/sh
# Run from the repository root after building the signed supervised app.
set -eu
app=$1
base="$app/Contents/XPCServices/com.elsebrowser.Else"
engine="$base.EngineService.xpc"
workers="$base.WorkerService.xpc"
check() {
    actual=$(codesign -d --entitlements - --xml "$1" 2>/dev/null | plutil -p -)
    expected=$(plutil -p "$2")
    if [ "$actual" != "$expected" ]; then
        printf '%s\n' "$actual"
        echo "Unexpected entitlements for $1, expected $2" >&2
        exit 1
    fi
}
codesign --verify --strict --deep "$app"
identity() {
    codesign --verify --strict -R="identifier \"$2\" and anchor apple generic" "$1"
    info=$(codesign -dv "$1" 2>&1)
    test "$(printf '%s\n' "$info" | sed -n 's/^TeamIdentifier=//p')" = "$team"
    printf '%s\n' "$info" | grep -q 'flags=.*runtime'
}
team=$(codesign -dv "$app" 2>&1 | sed -n 's/^TeamIdentifier=//p')
case "$team" in
    ''|*[!A-Z0-9]*)
        echo "Missing signing team for $app. Set MAC_IDENTITY to your Apple Development identity and rebuild." >&2
        exit 1 ;;
esac
case "$app" in
    *Smoke.app) identity "$app" com.elsebrowser.Else.Smoke ;;
    *) identity "$app" com.elsebrowser.Else ;;
esac
identity "$engine" com.elsebrowser.Else.EngineService
identity "$engine/Contents/Helpers/else-engine" com.elsebrowser.Else.engine
identity "$workers" com.elsebrowser.Else.WorkerService
identity "$workers/Contents/Helpers/else-media" com.elsebrowser.Else.media
# macOS may ask for access to a previous build's container by display name.
for info in "$app/Contents/Info.plist" "$engine/Contents/Info.plist" "$workers/Contents/Info.plist" mac/media/Info.plist; do
    for key in CFBundleName CFBundleDisplayName; do
        if [ -z "$(plutil -extract "$key" raw "$info")" ]; then
            echo "Missing $key in $info" >&2
            exit 1
        fi
    done
done
minimum=$(plutil -extract LSMinimumSystemVersion raw "$app/Contents/Info.plist")
test "$minimum" = "$(plutil -extract LSMinimumSystemVersion raw mac/app/Info.plist)"
if [ "$(uname -m)" = arm64 ]; then
    for native in "$app/Contents/MacOS/Else" "$engine/Contents/MacOS/EngineService" \
        "$workers/Contents/MacOS/WorkerService" "$workers/Contents/Helpers/else-media"; do
        if [ "$(otool -l "$native" | awk '$1 == "minos" {print $2}')" != "$minimum" ]; then
            echo "Expected macOS $minimum deployment target in $native" >&2
            exit 1
        fi
        if ! lipo -archs "$native" | grep -qw arm64e; then
            echo "Missing pointer-authenticated arm64e slice in $native" >&2
            exit 1
        fi
    done
fi
renderer="$workers/Contents/Helpers/else-renderer"
identity "$renderer" com.elsebrowser.Else.renderer
js="$workers/Contents/Helpers/else-js"
identity "$js" com.elsebrowser.Else.js
go version -m "$js" | grep -Eq '^[[:space:]]*path[[:space:]]+github.com/elsebrowser/else/internal/script/javascript/worker$'
if ! go version -m "$js" | grep -Eq '^[[:space:]]*build[[:space:]]+-tags=renderer$'; then
    echo "Expected restricted JavaScript worker in supervised bundle" >&2
    exit 1
fi
cmp internal/script/launch/worker.sb "$workers/Contents/Resources/worker.sb"
test -s "$app/Contents/Resources/LICENSE-ekuma"
test ! -e "$app/Contents/Helpers/else-js"
check "$workers" mac/worker-service/Service.entitlements
for component in "$renderer" "$js"; do
    entitlements=$(codesign -d --entitlements - --xml "$component" 2>/dev/null)
    if [ -n "$entitlements" ]; then
        echo "Unexpected entitlements for $component" >&2
        exit 1
    fi
done
go version -m "$renderer" | grep -Eq '^[[:space:]]*build[[:space:]]+-tags=renderer$'
check "$app" "${2:-mac/app/App.entitlements}"
check "$engine" mac/engine-service/Service.entitlements
check "$engine/Contents/Helpers/else-engine" mac/shared/Helper.entitlements
if ! go version -m "$engine/Contents/Helpers/else-engine" | grep -Eq '^[[:space:]]*path[[:space:]]+github.com/elsebrowser/else/cmd/else-supervisor$'; then
    echo "Expected the Go supervisor in $engine" >&2
    exit 1
fi
check "$workers/Contents/Helpers/else-media" mac/media/Media.entitlements
cmp internal/supervisor/service/renderer.sb "$workers/Contents/Resources/renderer.sb"
test -x "$workers/Contents/Helpers/else-renderer"
test ! -e "$app/Contents/Helpers/else-engine"
test ! -e "$engine/Contents/Helpers/else-media"
echo "PASS ${app##*/} signing identities, entitlements, isolated worker paths and bundled renderer and script policies"
