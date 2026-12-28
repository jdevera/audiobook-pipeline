#!/usr/bin/env bash
set -euo pipefail

archive=$1
arch=$2
digest=$(tar -xOf "$archive" index.json | jq -er --arg arch "$arch" '
  select(.manifests | length == 1) | .manifests[0]
  | select(.platform.os == "linux" and .platform.architecture == $arch)
  | .digest | select(test("^sha256:[0-9a-f]{64}$"))
') || { echo "$archive: expected one linux/$arch image" >&2; exit 1; }

size=$(tar -xOf "$archive" "blobs/sha256/${digest#sha256:}" | jq -er '
  .layers | select(length > 0)
  | select(all(.[]; .mediaType | test("^application/vnd\\.(oci\\.image\\.layer\\.v1\\.tar\\+(gzip|zstd)|docker\\.image\\.rootfs\\.diff\\.tar\\.gzip)$")))
  | map(.size) | add
') || { echo "$archive: expected compressed image layers" >&2; exit 1; }
echo "$archive: $size compressed bytes"
