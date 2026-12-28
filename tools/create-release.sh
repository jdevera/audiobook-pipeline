#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ ${GITHUB_ACTIONS:-} != true || ${GITHUB_EVENT_NAME:-} != push ||
      ${GITHUB_REPOSITORY:-} != jdevera/audiobook-pipeline || ${GITHUB_REF_TYPE:-} != tag ||
      ! ${GITHUB_REF_NAME:-} =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ||
      ${GITHUB_REF:-} != "refs/tags/${GITHUB_REF_NAME:-}" ||
      ${GITHUB_WORKFLOW_REF:-} != "${GITHUB_REPOSITORY:-}/.github/workflows/release.yml@${GITHUB_REF:-}" ]]; then
  echo "Release creation requires a version tag push in the release workflow." >&2
  exit 1
fi

notes=$(mktemp)
trap 'rm -f "$notes"' EXIT
git cat-file tag "$GITHUB_REF" | sed '1,/^$/d' > "$notes"
grep -q '[^[:space:]]' "$notes" || { echo "The tag has no release notes." >&2; exit 1; }
cd "$RUNNER_TEMP/cli"
shasum -a 256 -c SHA256SUMS
gh release create "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" --verify-tag --title "$GITHUB_REF_NAME" \
  --notes-file "$notes" abp-darwin-arm64.tar.gz abp-linux-{arm64,amd64}.tar.gz SHA256SUMS abp.rb
