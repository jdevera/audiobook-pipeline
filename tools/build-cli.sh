#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:?Usage: tools/build-cli.sh OUTPUT_DIR}
mkdir -p "$out"
for platform in darwin-arm64 linux-arm64 linux-amd64; do
  system=${platform%-*}
  arch=${platform#*-}
  archive="$out/abp-$system-$arch.tar.gz"
  CGO_ENABLED=0 GOOS=$system GOARCH=$arch go build -trimpath -o "$out/abp.partial" ./cmd/abp
  mv "$out/abp.partial" "$out/abp"
  if [[ $(go env GOOS) == "$system" && $(go env GOARCH) == "$arch" ]]; then
    "$out/abp" context ls
  fi
  tar -czf "$archive.partial" -C "$out" abp
  mv "$archive.partial" "$archive"
done
rm "$out/abp"
(
  cd "$out"
  shasum -a 256 abp-*.tar.gz > SHA256SUMS.partial
  mv SHA256SUMS.partial SHA256SUMS
)
go run ./tools/cli-release < "$out/SHA256SUMS" > "$out/abp.rb.partial"
mv "$out/abp.rb.partial" "$out/abp.rb"
