#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

shellcheck tools/*.sh hooks/040-match/after/10-banner plex-agent/build.sh test/live/*.sh
