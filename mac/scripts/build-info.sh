#!/bin/sh
# Source archives still have the release version and build number.
set -eu
dir=$(dirname "$0")/..
version=$(cat "$dir/../internal/lib/version/VERSION")
cp "$dir/app/Info.plist" "$1"
if [ -n "${2:-}" ]; then
    plutil -replace CFBundleVersion -string "$2" "$1"
fi
plutil -insert CFBundleShortVersionString -string "$version" "$1"
if revision=$(git rev-parse --verify HEAD 2>/dev/null); then
    plutil -insert ElseGitCommit -string "$revision" "$1"
    if changes=$(git --no-optional-locks status --porcelain --untracked-files=normal); then
        dirty=false
        if [ -n "$changes" ]; then dirty=true; fi
        plutil -insert ElseGitDirty -bool "$dirty" "$1"
    fi
fi
