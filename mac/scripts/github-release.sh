#!/bin/bash
# Promote the exact local release-mac archive. Never sign or rebuild here.
set -euo pipefail

fail() {
    echo "$*" >&2
    exit 1
}

action=$1
version=$2
[[ $action == release || $action == publish ]] || fail "Unknown action"
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && $version == "$(cat internal/lib/version/VERSION)" ]] ||
    fail "Expected the current release version"
tag=v$version
archive=Else-macarm64.zip
root=bin/release/$version
if [[ -n ${BUILD_NUMBER:-} ]]; then
    dir=$root/$BUILD_NUMBER
else
    shopt -s nullglob
    builds=("$root"/*/"$archive")
    (( ${#builds[@]} )) || fail "No signed ZIP in $root. Run make release-mac first."
    (( ${#builds[@]} == 1 )) || fail "Multiple builds in $root. Specify BUILD_NUMBER."
    dir=${builds[0]%/*}
fi
build=${dir##*/}
[[ $build =~ ^[1-9][0-9]*$ && $dir == "$root/$build" ]] || fail "Invalid build number"

mkdir -p tmp
stage=$(mktemp -d tmp/github-release.XXXXXXXX)
trap 'rm -rf "$stage" || echo "Could not fully clean $stage" >&2' EXIT
zip=$stage/$archive
cp "$dir/$archive" "$dir/$archive.sha256" "$stage/"
(cd "$stage" && shasum -a 256 "$archive" | cmp - "$archive.sha256") || fail "Checksum mismatch"
ditto -x -k "$zip" "$stage/check"
app=$stage/check/Else.app
codesign --verify --deep --strict "$app"
xcrun stapler validate "$app"
spctl --assess --type execute "$app"
field() {
    plutil -extract "$1" raw "$app/Contents/Info.plist"
}
revision=$(field ElseGitCommit)
[[ $(field CFBundleIdentifier) == com.elsebrowser.Else &&
   $(field ElseGitDirty) == false && $(field CFBundleVersion) == "$build" &&
   $(field CFBundleShortVersionString) == "$version" &&
   $revision =~ ^[0-9a-f]+$ && $(git rev-parse --verify "$revision^{commit}") == "$revision" &&
   $(git show "$revision:internal/lib/version/VERSION") == "$version" ]] ||
    fail "Archive metadata does not match a clean build of $version ($build)"
echo "Verified $version ($build) at $revision"

repo=github.com/elsebrowser/else
url=$(git remote get-url --push origin)
case $url in
    git@github.com:elsebrowser/else.git|https://github.com/elsebrowser/else.git|https://github.com/elsebrowser/else) ;;
    *) fail "Expected origin to push to $repo" ;;
esac
github() {
    gh release "$@" --repo "$repo"
}
gh auth status --hostname github.com >/dev/null
git fetch --no-tags "$url" main
git merge-base --is-ancestor "$revision" FETCH_HEAD || fail "Build commit is missing from GitHub main"

ref=refs/tags/$tag
if [[ $action == release ]]; then
    existing=$(gh api --hostname github.com --paginate repos/elsebrowser/else/releases \
        --jq ".[] | select(.tag_name == \"$tag\") | .id")
    [[ -z $existing ]] || fail "A release or draft already exists for $tag"
    title="Else Browser $version (alpha)"
    echo 'Requires an Apple Silicon Mac running macOS 26 or later. Download **Else-macarm64.zip**, unzip it and move Else.app to Applications. Updates are manual.' > "$stage/notes"
    git show "$revision:CHANGELOG.md" | awk -v version="$version" '
        $1 == "##" { selected = ($2 == version && $3 == "(alpha)"); next }
        selected { print; if (NF) found = 1 }
        END { exit !found }
    ' >> "$stage/notes" || fail "Missing alpha notes for $version"
    if git show-ref --verify --quiet "$ref"; then
        [[ $(git rev-parse "$ref^{commit}") == "$revision" ]] || fail "$tag already points elsewhere"
    else
        git tag -a "$tag" "$revision" -m "$title"
    fi
    git push --no-follow-tags origin "$ref:$ref"
    github create "$tag" "$zip" "$zip.sha256" --verify-tag --draft --prerelease \
        --title "$title" --notes-file "$stage/notes"
else
    git fetch --no-tags "$url" "$ref"
    [[ $(git rev-parse 'FETCH_HEAD^{commit}') == "$revision" ]] || fail "Remote tag differs from build"
    assets=$(github view "$tag" --json isDraft,isPrerelease,assets \
        --jq 'select(.isDraft and .isPrerelease) | [.assets[].name] | sort | join(" ")')
    [[ $assets == "$archive $archive.sha256" ]] || fail "Expected a draft prerelease with ZIP and checksum"
    github download "$tag" --dir "$stage/download" --pattern "$archive" --pattern "$archive.sha256"
    cmp "$zip" "$stage/download/$archive"
    cmp "$zip.sha256" "$stage/download/$archive.sha256"
    github edit "$tag" --verify-tag --draft=false --prerelease --latest=false
fi
