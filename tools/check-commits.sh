#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# Earlier commits predate the Conventional Commits rule.
boundary=f0f8d86f8b220769754f12e23169f92b640c8f61
base=$1
head=$2
range=("$head" "^$boundary")
if [[ $base != 0000000000000000000000000000000000000000 ]]; then
  range+=("^$base")
fi
commits=$(git rev-list "${range[@]}")
for commit in $commits; do
  echo "Checking $commit"
  git show -s --format=%B "$commit" | cog verify --file -
done
