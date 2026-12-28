#!/usr/bin/env bash
set -euo pipefail

: "${GH_TOKEN:?Set HOMEBREW_TAP_TOKEN}"
repo=repos/jdevera/homebrew-tap
sha=$(gh api "$repo/contents?ref=main" --jq '.[] | select(.path == "abp.rb") | .sha')
content=$(base64 < "$RUNNER_TEMP/abp.rb" | tr -d '\n')
fields=(-f "message=chore(abp): update to $GITHUB_REF_NAME" -f branch=main -f "content=$content")
if [[ -n $sha ]]; then
  fields+=(-f "sha=$sha")
fi
gh api --method PUT "$repo/contents/abp.rb" "${fields[@]}" --silent
