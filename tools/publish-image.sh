#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ ${GITHUB_ACTIONS:-} != true || ${GITHUB_EVENT_NAME:-} != push ||
      ${GITHUB_REPOSITORY:-} != jdevera/audiobook-pipeline || ${GITHUB_REF_TYPE:-} != tag ||
      ! ${GITHUB_REF_NAME:-} =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ||
      ${GITHUB_REF:-} != "refs/tags/${GITHUB_REF_NAME:-}" || ! ${GITHUB_SHA:-} =~ ^[0-9a-f]{40}$ ||
      ${GITHUB_WORKFLOW_REF:-} != "${GITHUB_REPOSITORY:-}/.github/workflows/release.yml@${GITHUB_REF:-}" ]]; then
  echo "Publishing requires a version tag push in this repository's release workflow." >&2
  exit 1
fi

archives=${1:?Expected the downloaded image directory}
image=ghcr.io/jdevera/abp
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Check all four archives before writing anything to the registry.
for kind in sources runtime; do
  for arch in amd64 arm64; do
    layout="$work/$kind-$arch"
    mkdir "$layout"
    tar -xf "$archives/$arch/$kind.tar" -C "$layout"
    digest=$(jq -er --arg arch "$arch" '
      select(.manifests | length == 1) | .manifests[0]
      | select(.platform.os == "linux" and .platform.architecture == $arch)
      | .digest | select(test("^sha256:[0-9a-f]{64}$"))
    ' "$layout/index.json")
    config=$(jq -er .config.digest "$layout/blobs/sha256/${digest#sha256:}")
    jq -e --arg arch "$arch" '.os == "linux" and .architecture == $arch' \
      "$layout/blobs/sha256/${config#sha256:}" >/dev/null
    printf '%s\n' "$digest" > "$layout/digest"
  done
done

printf '%s\n' "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
for kind in sources runtime; do
  uploads=()
  for arch in amd64 arm64; do
    layout="$work/$kind-$arch"
    crane push "$layout" "$image@$(cat "$layout/digest")" &
    uploads+=("$!")
  done
  status=0
  for pid in "${uploads[@]}"; do
    wait "$pid" || status=$?
  done
  if (( status != 0 )); then exit "$status"; fi

  suffix=
  if [[ $kind == sources ]]; then suffix=-sources; fi
  amd64=$(cat "$work/$kind-amd64/digest")
  arm64=$(cat "$work/$kind-arm64/digest")
  tag="$image:$GITHUB_REF_NAME$suffix"
  index=$(crane index append -m "$image@$amd64" -m "$image@$arm64" -t "$tag")
  tools/check-index.sh "$tag" "$amd64" "$arm64"
  crane tag "$index" "$GITHUB_SHA$suffix"
  tools/check-index.sh "$image:$GITHUB_SHA$suffix" "$amd64" "$arm64"
done
