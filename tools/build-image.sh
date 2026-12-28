#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

version=${1:?Usage: tools/build-image.sh vX.Y.Z [commit]}
commit=${2:-$(git rev-parse HEAD)}
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected vX.Y.Z" >&2; exit 1; }
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo "Expected a full commit ID" >&2; exit 1; }

docker build --target test .
docker build --build-arg "VERSION=$version" --target sources -t abp-sources .
docker build --build-arg "VERSION=$version" -t abp-runtime \
  --label "org.opencontainers.image.revision=$commit" .
