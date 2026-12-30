#!/bin/bash
set -euo pipefail

mkdir -p /go-notices/go
go version > /go-notices/go/version
test -s /usr/local/go/LICENSE
cp /usr/local/go/LICENSE /usr/local/go/PATENTS /go-notices/go/
(cd /usr/local/go && find src/vendor -type f \( -name LICENSE -o -name PATENTS -o -name NOTICE \) -exec cp --parents -t /go-notices/go/ {} +)

go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/abp | sort -u > /tmp/modules
while read -r name version dir; do
  if [ -z "$name" ]; then continue; fi
  dest="/go-notices/$name"
  mkdir -p "$dest"
  printf '%s %s\n' "$name" "$version" >> /go-notices/versions
  (cd "$dir" && find . -maxdepth 2 -type f \( -iname "*license*" -o -iname "notice*" -o -name PATENTS -o -name COPYING \) -exec cp --parents -t "$dest/" {} +)
  test -s "$dest/LICENSE" || test -s "$dest/LICENSE.txt" || exit 1
  if [ "$name" = golang.org/x/image ]; then
    cp "$dir/font/gofont/ttfs/README" "$dest/Go-fonts.txt"
  fi
done < /tmp/modules
