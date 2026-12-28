#!/usr/bin/env bash
set -euo pipefail

tag=$1
amd64=$2
arm64=$3
crane manifest "$tag" | jq -e --arg amd64 "$amd64" --arg arm64 "$arm64" '
  (.manifests | length) == 2 and
  ([.manifests[] | select(.platform.os == "linux") | {key: .platform.architecture, value: .digest}]
   | from_entries) == {amd64: $amd64, arm64: $arm64}
' >/dev/null

for arch in amd64 arm64; do
  crane config "${tag%:*}@${!arch}" | jq -e --arg arch "$arch" '
    .os == "linux" and .architecture == $arch
  ' >/dev/null
done
