#!/usr/bin/env bash
set -euo pipefail

version=v0.22.1
archive=go-containerregistry_Linux_x86_64.tar.gz
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsSL --retry 3 "https://github.com/google/go-containerregistry/releases/download/$version/$archive" \
  -o "$work/$archive.partial"
printf '%s  %s\n' 0ab7a1d6932a213aed964ce97666c3077fe691c8606413674a8b3e0b9ec4cda0 \
  "$work/$archive.partial" | sha256sum -c -
mkdir -p "$GOBIN"
tar -xOf "$work/$archive.partial" crane > "$GOBIN/crane.partial"
chmod +x "$GOBIN/crane.partial"
mv "$GOBIN/crane.partial" "$GOBIN/crane"
