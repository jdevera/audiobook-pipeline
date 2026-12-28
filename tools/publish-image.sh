#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ ${GITHUB_ACTIONS:-} != true || ${GITHUB_EVENT_NAME:-} != push ||
      ${GITHUB_REPOSITORY:-} != jdevera/audiobook-pipeline || ${GITHUB_REF_TYPE:-} != tag ||
      ! ${GITHUB_REF_NAME:-} =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ||
      ${GITHUB_REF:-} != "refs/tags/${GITHUB_REF_NAME:-}" || ! ${GITHUB_SHA:-} =~ ^[0-9a-f]{40}$ ]]; then
  echo "Publishing requires a version tag push in this repository's GitHub Actions workflow." >&2
  exit 1
fi

image=ghcr.io/jdevera/abp
printf '%s\n' "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
for tag in "$GITHUB_REF_NAME" "$GITHUB_SHA"; do
  docker tag abp-sources "$image:$tag-sources"
  docker push "$image:$tag-sources"
done
for tag in "$GITHUB_REF_NAME" "$GITHUB_SHA"; do
  docker tag abp-runtime "$image:$tag"
  docker push "$image:$tag"
done
