#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

case "$ARCH" in
  amd64|arm64) ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

export DOCKER_CONFIG
DOCKER_CONFIG=$(mktemp -d)
trap 'rm -rf "$DOCKER_CONFIG"' EXIT
printf '%s\n' "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
unset GH_TOKEN

export BUILDX_BUILDER=abp-release
docker buildx create --name "$BUILDX_BUILDER" --driver docker-container
trap 'docker buildx rm "$BUILDX_BUILDER"; rm -rf "$DOCKER_CONFIG"' EXIT
export ABP_BUILD_CACHE="ghcr.io/jdevera/abp-buildcache:$ARCH"
tools/build-image.sh "$GITHUB_REF_NAME" "$GITHUB_SHA" "$ARCH" "$RUNNER_TEMP/images"
