#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

version=${1:?Usage: tools/build-image.sh vX.Y.Z [commit] [architecture] [archive directory]}
commit=${2:-$(git rev-parse HEAD)}
archives=${4:-}
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected vX.Y.Z" >&2; exit 1; }
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo "Expected a full commit ID" >&2; exit 1; }

if [[ -n ${3:-} ]]; then
  case "$3:$(uname -m)" in
    amd64:x86_64|arm64:aarch64) export DOCKER_DEFAULT_PLATFORM="linux/$3" ;;
    *) echo "Expected a native $3 runner" >&2; exit 1 ;;
  esac
fi

test_options=(--target test --output type=cacheonly --no-cache-filter "agent-test,smoke,test")
if [[ -n ${ABP_BUILD_CACHE:-} ]]; then
  # A separate cache-only build doesn't make registry layers available to this build.
  test_options+=(--cache-from "type=registry,ref=$ABP_BUILD_CACHE")
fi
docker buildx build "${test_options[@]}" .

if [[ -n ${ABP_BUILD_CACHE:-} ]]; then
  # speech includes tools. Keep application code and test results out of the registry.
  docker buildx build --target speech --output type=cacheonly \
    --cache-from "type=registry,ref=$ABP_BUILD_CACHE" \
    --cache-to "type=registry,ref=$ABP_BUILD_CACHE,mode=max,ignore-error=true" .
fi

build_image() {
  local kind=$1
  shift
  local outputs=(--load)
  if [[ -n $archives ]]; then
    # Docker save can omit platform metadata after loading a single image.
    mkdir -p "$archives"
    local exporter="type=oci,dest=$archives/$kind.tar.partial"
    if [[ $kind == sources ]]; then
      # Normalize source layers at export without invalidating the toolchain cache.
      exporter+=,source-date-epoch=0,rewrite-timestamp=true
    fi
    outputs=(--provenance=false --output "$exporter")
  fi
  docker buildx build "${outputs[@]}" --build-arg "VERSION=$version" -t "abp-$kind" "$@" .
  if [[ -n $archives ]]; then
    mv "$archives/$kind.tar.partial" "$archives/$kind.tar"
    docker load -i "$archives/$kind.tar"
  fi
}

build_image sources --target sources
build_image runtime --label "org.opencontainers.image.revision=$commit"
