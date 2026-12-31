#!/bin/sh
# Local Developer ID distribution. Nothing here publishes a GitHub release.
set -eu

fail() {
    echo "$*" >&2
    exit 1
}

case ${BUILD_NUMBER:-} in
    ''|0*|*[!0-9]*) fail "Set BUILD_NUMBER to a positive integer without leading zeros" ;;
esac
profile=${NOTARY_PROFILE:-else-notary}
[ "$(uname -m)" = arm64 ] || fail "Build the Apple Silicon release on arm64"
revision=$(git rev-parse --verify HEAD)
version=$(cat internal/lib/version/VERSION)
destination=bin/release/$version/$BUILD_NUMBER
[ ! -e "$destination" ] || fail "Release already exists at $destination"

clean_checkout() {
    changes=$(git status --porcelain)
    [ -z "$changes" ] && [ "$(git rev-parse HEAD)" = "$revision" ] ||
        fail "Release requires a clean checkout at $revision"
}
clean_checkout

identities=$(security find-identity -v -p codesigning)
RELEASE_IDENTITY=$(printf '%s\n' "$identities" | awk '
    BEGIN { requested = toupper(ENVIRON["RELEASE_IDENTITY"]) }
    $3 == "\"Developer" && $4 == "ID" && $5 == "Application:" &&
    length($2) == 40 && $2 ~ /^[[:xdigit:]]+$/ {
        hash = toupper($2)
        if (!length(requested) || hash == requested) print hash
    }
' | sort -u)
[ -n "$RELEASE_IDENTITY" ] || fail "No matching valid Developer ID Application signing identity"
[ "${#RELEASE_IDENTITY}" -eq 40 ] ||
    fail "Multiple Developer ID Application identities. Set RELEASE_IDENTITY to the certificate hash"
xcrun notarytool history --keychain-profile "$profile" >/dev/null

mkdir -p tmp "bin/release/$version"
stage=$(mktemp -d tmp/release.XXXXXXXX)
trap 'rm -rf "$stage" || echo "Could not fully clean $stage" >&2' EXIT
app=$stage/Else.app
plist=$app/Contents/Info.plist
make candidate-mac APP="$app" SMOKE=0 BUILD_NUMBER="$BUILD_NUMBER"
clean_checkout
[ "$(plutil -extract ElseGitCommit raw "$plist")" = "$revision" ] &&
    [ "$(plutil -extract ElseGitDirty raw "$plist")" = false ] &&
    [ "$(plutil -extract CFBundleVersion raw "$plist")" = "$BUILD_NUMBER" ] &&
    [ "$(plutil -extract CFBundleShortVersionString raw "$plist")" = "$version" ] ||
    fail "Candidate does not match $version at $revision"

make sign-release-mac APP="$app" SMOKE=0 RELEASE_IDENTITY="$RELEASE_IDENTITY"
ditto -c -k --keepParent "$app" "$stage/submission.zip"
result=$stage/result.plist
xcrun notarytool submit "$stage/submission.zip" --keychain-profile "$profile" \
    --wait --output-format plist > "$result" || { cat "$result" >&2; exit 1; }
id=$(plutil -extract id raw "$result")
echo "Notarization submission $id"
xcrun notarytool log "$id" --keychain-profile "$profile"
[ "$(plutil -extract status raw "$result")" = Accepted ] || fail "Notarization failed"
xcrun stapler staple "$app"

archive=Else-macarm64.zip
mkdir "$stage/output"
ditto -c -k --keepParent "$app" "$stage/output/$archive"
ditto -x -k "$stage/output/$archive" "$stage/check"
verified=$stage/check/Else.app
sh mac/test/sandbox/check-supervised.sh "$verified"
xcrun stapler validate "$verified"
spctl --assess --type execute --verbose "$verified"
(cd "$stage/output" && shasum -a 256 "$archive" > "$archive.sha256")
mkdir "$destination"
mv "$stage/output/$archive" "$stage/output/$archive.sha256" "$destination/"
echo "Verified $version ($revision) in $destination"
