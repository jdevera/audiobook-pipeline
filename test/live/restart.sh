#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$(mktemp -d "${TMPDIR:-/tmp}"/abp-restart.XXXXXXXX)
prefix=abp-restart-$(echo "${root##*.}" | tr "[:upper:]" "[:lower:]")
server=$prefix-catalogue
worker=$prefix-worker
cleanup() {
  docker rm -f "$worker" "$server" >/dev/null 2>&1 || true
  docker image rm "$prefix-build" "$prefix-image" >/dev/null 2>&1 || true
  rm -rf "$root"
}
trap cleanup EXIT
docker build --target build -t "$prefix-build" .
docker build -t "$prefix-image" .
mkdir "$root"/{input,state,work,library}
chmod 755 "$root"
ffmpeg -v error -f lavfi -i color=c=blue:s=1200x1200 -frames:v 1 "$root/input/cover.jpg"
printf '00:00:00.000 Opening\n00:01:30.000 Ending\n' > "$root/input/chapters.txt"
docker run -d --name "$server" --network none -v "$PWD/test/live/catalogue.go:/fixture/catalogue.go:ro" -v "$root/input:/input:ro" -e GOPROXY=off --entrypoint go "$prefix-build" run /fixture/catalogue.go
args=(--network "container:$server" --user "$(id -u):$(id -g)" -v "$root/input:/input:ro" -v "$root/work:/work" -v "$root/state:/state" -v "$root/library:/library" -e ABP_LIBRARY=/library -e ABP_STORES=us -e ABP_AUDIBLE_URL=http://127.0.0.1:8080/products -e ABP_AUDNEXUS_URL=http://127.0.0.1:8080 -e ABP_SPEECH=off)
abp() { docker run --rm "${args[@]}" "$prefix-image" "$@"; }
for n in 1 2 3; do
  case $n in
    1) title=First; ext=mp3; codec=libmp3lame; stage=10 ;;
    2) title=Second; ext=mp3; codec=libmp3lame; stage=20 ;;
    3) title=Third; ext=m4b; codec=aac; stage=80 ;;
  esac
  dir="$root/input/$title [B00000000$n]"
  mkdir "$dir"
  ffmpeg -v error -f lavfi -i "sine=frequency=$((440+n*40)):duration=180" -metadata artist="Alex Stone" -metadata album="$title" -metadata title="$title" -c:a "$codec" -b:a 64k "$dir/$title [B00000000$n].$ext"
  if [[ $stage != 20 ]]; then
    dd if=/dev/zero of="$dir/extra.pdf" bs=1m count=384 2>/dev/null
  fi
  id=$(abp add "/input/$(basename "$dir")")
  working=$(abp show "$id" --json | jq -r .Book.WorkDir)
  if [[ $stage == 80 ]]; then
    abp pause "$id" --after embed
    abp work
    abp approve "$id" match
    abp work
    abp chapters "$id" --import /input/chapters.txt
    abp work
    abp approve "$id" chapters
    abp work
    abp show "$id" --json | jq -e '.Book.Status=="paused" and .Book.Stage==70'
    abp resume "$id"
  fi
  docker create --name "$worker" "${args[@]}" "$prefix-image" work
  docker start "$worker"
  case $stage in
    10) target="$root$working/source.partial/extra.pdf" ;;
    20) target="$root$working/book.m4b.partial.partial" ;;
    80) target="$root/library/.abp-$id/extras/extra.pdf" ;;
  esac
  for _ in {1..1200}; do
    if [[ -s $target ]] && (( $(stat -f %z "$target") > 262144 )); then break; fi
    sleep .01
  done
  test -s "$target"
  test "$(stat -f %z "$target")" -gt 262144
  docker kill "$worker"
  test "$(docker wait "$worker")" = 137
  echo "Interrupted $stage: $(stat -f %z "$target") bytes"
  abp show "$id" --json | jq -e --argjson stage "$stage" '.Book.Status=="running" and .Book.Stage==$stage'
  docker start -a "$worker"
  docker rm "$worker"
  if [[ $stage != 80 ]]; then
    abp approve "$id" match
    abp work
    abp chapters "$id" --import /input/chapters.txt
    abp work
    abp approve "$id" chapters
    abp work
  fi
  abp ls --all
  abp show "$id" --json | jq -e '.Book.Status=="imported" and any(.Events[]; .Message=="restarted after an interruption")'
  abp check "$id"
  echo "$title finished"
done
