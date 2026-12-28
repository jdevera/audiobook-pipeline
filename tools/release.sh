#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

usage() {
  echo "Usage: tools/release.sh vX.Y.Z [--dry-run]" >&2
  exit 1
}

fail() {
  echo "$*" >&2
  exit 1
}

dry_run=false
if [[ ${1:-} == --dry-run ]]; then
  dry_run=true
  shift
fi
tag=${1:-}
if [[ ${2:-} == --dry-run ]]; then
  dry_run=true
  shift
fi
version='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
[[ $# == 1 && $tag =~ $version ]] || usage

repo=jdevera/audiobook-pipeline
head=$(git rev-parse HEAD)
check_main() {
  [[ $(git branch --show-current) == main && $(git rev-parse HEAD) == "$head" ]] || fail "Release from main."
  [[ -z $(git status --porcelain --untracked-files=normal) ]] || fail "Commit or remove outstanding changes first."
}

check_main
remote_refs() {
  git ls-remote --refs --sort=-version:refname origin refs/heads/main 'refs/tags/v*'
}
refs=$(remote_refs)
[[ $(awk '$2 == "refs/heads/main" {print $1}' <<< "$refs") == "$head" ]] || fail "Push main before releasing."
[[ -z $(git tag --list "$tag") ]] || fail "$tag already exists."
local_tags=$(git tag --list 'v*' --sort=-version:refname)
last=
while read -r sha ref; do
  [[ $ref == refs/tags/* && ${ref#refs/tags/} =~ $version ]] || continue
  last=${ref#refs/tags/}
  [[ $(git rev-parse --verify "refs/tags/$last") == "$sha" ]] || fail "Fetch the latest tags from origin first."
  break
done <<< "$refs"
[[ -n $last ]] || fail "No previous release tag found."
while read -r local_tag; do
  [[ $local_tag =~ $version ]] || continue
  [[ $local_tag == "$last" ]] || fail "Local and remote release tags differ."
  break
done <<< "$local_tags"
[[ $tag != "$last" && $(printf '%s\n' "$last" "$tag" | sort -V | tail -1) == "$tag" ]] || fail "Choose a version higher than $last."
git merge-base --is-ancestor "$last" "$head" || fail "$last is outside the history of main."
[[ $(git rev-parse "$last^{commit}") != "$head" ]] || fail "No changes since $last."

result=$(gh run list --repo "$repo" --workflow checks.yml --branch main --event push --commit "$head" \
  --limit 1 --json headSha,status,conclusion --jq '.[0] | select(.status == "completed" and .conclusion == "success") | .headSha')
[[ $result == "$head" ]] || fail "Checks must pass on this commit of main."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
notes="$work/notes.md"
range="$last..$head"
if command -v claude >/dev/null; then
  {
    cat tools/release-notes.md
    git log --format='%B' "$range"
    git diff --no-ext-diff "$range"
  } | claude -p --tools "" --no-session-persistence > "$notes"
else
  git log --format='%s' "$range" | sed -nE 's/^(feat|fix)(\([^)]*\))?!?: (.*)$/- \3/p' > "$notes"
fi

read -r -a editor <<< "${EDITOR:-vi}"
"${editor[@]}" "$notes"
grep -q '[^[:space:]]' "$notes" || fail "Release notes are empty."
cat "$notes"
printf '\n'
if $dry_run; then
  echo "Dry run finished before tagging $tag."
  exit 0
fi
read -r -p "Create and push $tag? [y/N] " answer
[[ $answer == y || $answer == Y ]] || exit 0
check_main
[[ $(remote_refs) == "$refs" ]] || fail "Remote refs changed. Start again."
git tag -a --cleanup=verbatim -F "$notes" "$tag" "$head"
git push origin "refs/tags/$tag:refs/tags/$tag"
