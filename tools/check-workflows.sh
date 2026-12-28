#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if (( $# == 0 )); then set -- .github/workflows/*.yml; fi
actionlint "$@"
awk '
  /^[[:space:]]*(-[[:space:]]+)?run:[[:space:]]*[|>]/ {
    indent = match($0, /[^ ]/) - 1
    if ($0 ~ /^[[:space:]]*-/) indent += 2
    count = 0
    block = 1
    next
  }
  block && NF {
    if (match($0, /[^ ]/) <= indent + 1) block = 0
    else if (++count == 4) {
      print FILENAME ":" FNR ": move run steps longer than three lines into tools/" > "/dev/stderr"
      failed = 1
    }
  }
  END { exit failed }
' "$@"
