#!/bin/sh
set -eu
cd "$(dirname "$0")"
case "${1:-}" in
  "") bundle=Audnexus.bundle ;;
  --dev) bundle="Audnexus Dev.bundle" ;;
  *) echo 'usage: build.sh [--dev]' >&2; exit 2 ;;
esac
mkdir -p dist
tmp=$(mktemp -d dist/.bundle.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
cp -R Contents LICENSE "$tmp/"
if [ "${1:-}" = --dev ]; then
  for file in Contents/Info.plist Contents/Code/__init__.py; do
    sed -e 's/com.plexapp.agents.audnexus</com.plexapp.agents.audnexus.dev</' \
        -e 's/Audnexus Agent/Audnexus Dev/g' "$tmp/$file" > "$tmp/$file.partial"
    mv "$tmp/$file.partial" "$tmp/$file"
  done
fi
rm -rf "dist/$bundle"
mv "$tmp" "dist/$bundle"
