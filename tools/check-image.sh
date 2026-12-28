#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

container=$(docker create abp-runtime)
trap 'docker rm "$container" >/dev/null' EXIT
size=$(docker export "$container" | wc -c)
echo "Runtime size: $size bytes"
if (( size > 120000000 )); then
  echo "Runtime exceeds 120 MB" >&2
  exit 1
fi

docker run --rm --network none --entrypoint sh abp-runtime -ec '
  version=$(ffmpeg -version)
  if echo "$version" | grep -Ei "nonfree|libfdk[-_]aac"; then exit 1; fi
  cd /usr/share/doc/abp
  for file in LICENSE THIRD-PARTY.md SOURCES programs.tsv debian.tsv go-modules/versions go-modules/go/LICENSE; do
    test -s "$file"
  done
  for dir in /usr/share/src/abp /abp /upstream /debian; do test ! -e "$dir"; done
  test -z "$(find / -name "*parakeet*.bin" -o -name "*.gguf" 2>/dev/null)"
'

if [[ -n ${1:-} ]]; then
  arch=$1
  output=${2:?Expected an output directory}
  mkdir -p "$output"
  for kind in runtime sources; do
    [[ $(docker image inspect --format '{{.Os}}/{{.Architecture}}' "abp-$kind") == "linux/$arch" ]]
    docker image save --platform "linux/$arch" -o "$output/$kind.tar" "abp-$kind"
    tools/check-archive.sh "$output/$kind.tar" "$arch"
  done
fi
