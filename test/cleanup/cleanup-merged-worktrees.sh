#!/bin/bash
# Preview by default. Use --remove to delete eligible worktrees and branches.
set -euo pipefail
if (( $# > 1 )) || [[ $# == 1 && $1 != --remove ]]; then
  echo "Usage: $0 [--remove]" >&2
  exit 2
fi
mode=${1:-}
unset CDPATH
caller=$(pwd -P)
cd -P "$(dirname "$0")/../.."
checkout=$PWD
common=$(git rev-parse --path-format=absolute --git-common-dir)
cd -P "$common/.."
git rev-parse --verify refs/heads/main >/dev/null

check_worktree() {
  local path=$1 branch=$2 locked=$3 name status ignored
  [[ $path == "$PWD/tmp/"* ]] || return 0
  name=${path#"$PWD/tmp/"}
  [[ $name != */* ]] || return 0
  if [[ $name == persistent-js || $branch == refs/heads/persistent-work ||
        $branch == refs/heads/main || $path == "$checkout" ||
        "$caller/" == "$path/"* || $locked == yes || -z $branch || ! -f $path/.git ]]; then
    echo "Keeping tmp/$name (protected or unavailable)"
    return 0
  fi
  if ! git merge-base --is-ancestor "$branch" refs/heads/main; then
    echo "Keeping tmp/$name (unmerged)"
    return 0
  fi
  status=$(git -C "$path" status --porcelain --untracked-files=all)
  # Git removes ignored files too. Allow only known build outputs and logs.
  ignored=$(git -C "$path" ls-files --others --ignored --exclude-standard | awk '
    /(^|\/)\.DS_Store$/ || /^(bin\/test\/|tmp\/Else\.app\.build\/|tmp\/test\/)/ {next}
    /^tmp\/(compile|final-compile|native-smoke|recheck|smoke-compile|tests)\.log$/ {next}
    {print}')
  if [[ -n $status$ignored ]]; then
    echo "Keeping tmp/$name (local files)"
  elif [[ $mode == --remove ]]; then
    git worktree remove "$path"
    echo "Removed tmp/$name"
  else
    echo "Would remove tmp/$name and its merged branch"
  fi
}

git worktree list --porcelain -z | while IFS= read -r -d '' field; do
  case $field in
    "worktree "*) path=${field#worktree }; branch=; locked=no ;;
    "branch "*) branch=${field#branch } ;;
    locked|"locked "*) locked=yes ;;
    "") check_worktree "$path" "$branch" "$locked" ;;
  esac
done

# Recheck branch ownership after removing checkouts. Never force-delete a branch.
git for-each-ref --merged=refs/heads/main \
  --format='%(if)%(worktreepath)%(then)%(else)%(refname:strip=2)%(end)' refs/heads |
while IFS= read -r branch; do
  case $branch in
    ''|main|persistent-work) continue ;;
  esac
  if [[ $mode == --remove ]]; then
    git branch -d -- "$branch"
  else
    echo "Would delete branch $branch"
  fi
done
