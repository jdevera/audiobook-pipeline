#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
umask 022
export LIVE_ROOT
LIVE_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/abp-live.XXXXXXXX")
export LIVE_UID LIVE_GID
LIVE_UID=$(id -u)
LIVE_GID=$(id -g)
project="abp-live-$(basename "$LIVE_ROOT" | tr '[:upper:]' '[:lower:]' | tr -d '.')"
compose() { docker compose -p "$project" -f compose.yaml "$@"; }
cleanup() {
  compose down -v --remove-orphans --rmi local || true
  rm -rf "$LIVE_ROOT"
}
trap cleanup EXIT
mkdir -p "$LIVE_ROOT"/{library,legacy,baseline,input,state,work,plex,metadata,abs}
chmod 755 "$LIVE_ROOT"
plugins="$LIVE_ROOT/plex/Library/Application Support/Plex Media Server/Plug-ins"
mkdir -p "$plugins"
mkdir "$LIVE_ROOT/agent"
cp -R ../../plex-agent/{Contents,LICENSE,build.sh} "$LIVE_ROOT/agent/"
"$LIVE_ROOT/agent/build.sh"
cp -R "$LIVE_ROOT"/agent/dist/Audnexus.bundle "$plugins/"
reference=${ABP_AGENT_REFERENCE:?Set ABP_AGENT_REFERENCE to a clean Audnexus 1.3.2 checkout}
cp -R "$reference" "$plugins/Baseline.bundle"
for file in Contents/Info.plist Contents/Code/__init__.py; do
  path="$plugins/Baseline.bundle/$file"
  sed -e 's/com.plexapp.agents.audnexus</com.plexapp.agents.audnexus.baseline</' \
      -e 's/Audnexus Agent/Audnexus Baseline/g' "$path" > "$path.partial"
  mv "$path.partial" "$path"
done
# Only the disposable copy is instrumented. No outbound traffic is needed.
for bundle in Audnexus Baseline; do
  code="$plugins/$bundle.bundle/Contents/Code/__init__.py"
  sed '/^def make_request(url):/a\
    Log.Error("ABP_LEGACY_REQUEST")\
    if "/catalog/products" in url:\
        return json.dumps({"products": [{"title": "First", "asin": "B000000001", "authors": [{"name": "Alex Stone"}], "narrators": [{"name": "Legacy Narrator"}], "language": "english", "release_date": "2020-01-02"}]})\
    if "/authors" in url:\
        return json.dumps({"name": "Legacy Author", "description": "Legacy bio", "asin": "B000000099"})\
    return json.dumps({"title": "Legacy recording", "asin": "B000000001", "authors": [{"name": "Legacy Author"}], "narrators": [{"name": "Legacy Narrator"}], "genres": [], "publisherName": "Legacy Press", "summary": "Legacy summary", "releaseDate": "2020-01-02"})
' "$code" > "$code.partial"
  mv "$code.partial" "$code"
done
ffmpeg -v error -f lavfi -i color=c=blue:s=1200x1200 -frames:v 1 "$LIVE_ROOT/input/cover.jpg"
for n in 1 2 3; do
  title=$(sed -n "${n}p" <<'TITLES'
First
Second
Third
TITLES
)
  ffmpeg -v error -f lavfi -i "sine=frequency=$((440+n*40)):duration=180" \
    -metadata artist="Alex Stone" -metadata album="$title" -metadata title="$title" \
    -c:a aac -b:a 64k "$LIVE_ROOT/input/$title [B00000000$n].m4b"
done
printf '00:00:00.000 Opening\n00:01:30.000 Ending\n' > "$LIVE_ROOT/input/chapters.txt"

compose build abp
compose up -d --build plex abs catalogue
plex=http://127.0.0.1:32400
abs=http://127.0.0.1:80
get() { compose exec -T catalogue curl --fail-with-body -sS --max-time 10 -H "Accept: application/json" "$@"; }
wait_for() {
  for _ in $(seq 1 120); do
    if "$@" >/dev/null 2>&1; then return; fi
    sleep 2
  done
  echo "Timed out waiting for $1" >&2
  return 1
}
wait_for get "$plex/library/sections"
agents_ready() {
  local agents
  agents=$(get "$plex/system/agents") || return 1
  [[ $agents == *com.plexapp.agents.audnexus* && $agents == *com.plexapp.agents.audnexus.baseline* ]]
}
wait_for agents_ready
wait_for get "$abs/status"
get "$plex/identity" | jq -e '.MediaContainer.version | startswith("1.43.4")' >/dev/null
get -X POST -H 'Content-Type: application/json' \
  -d '{"newRoot":{"username":"reader","password":"temporary-reader"}}' "$abs/init" >/dev/null
login=$(get -X POST -H 'Content-Type: application/json' -H 'x-return-tokens: true' \
  -d '{"username":"reader","password":"temporary-reader"}' "$abs/login")
jq -er '.user.accessToken' <<<"$login" > "$LIVE_ROOT/state/abs-login"
key=$(jq -c '{name:"abp", userId:.user.id, isActive:true}' <<<"$login")
printf "Authorization: Bearer %s\n" "$(cat "$LIVE_ROOT/state/abs-login")" |
  get -H @- -X POST -H 'Content-Type: application/json' -d "$key" "$abs/api/api-keys" |
  jq -er '.apiKey.apiKey' > "$LIVE_ROOT/state/abs-token"
chmod 600 "$LIVE_ROOT/state/abs-token"
abs_request() { printf "Authorization: Bearer %s\n" "$(cat "$LIVE_ROOT/state/abs-token")" | get -H @- "$@"; }
echo "Creating Audiobookshelf library"
abs_request -X POST -H 'Content-Type: application/json' \
  -d '{"name":"Audiobooks","mediaType":"book","settings":{"metadataPrecedence":["folderStructure","absMetadata","nfoFile","txtFiles","opfFile","audioMetatags"]},"folders":[{"fullPath":"/audiobooks"}]}' \
  "$abs/api/libraries" | jq -e '.settings.metadataPrecedence[-1]=="audioMetatags"' >/dev/null
section() {
  get -X POST -G "$plex/library/sections" --data-urlencode "name=$1" \
    --data-urlencode 'type=artist' --data-urlencode 'scanner=Plex Music Scanner' \
    --data-urlencode "agent=${3:-com.plexapp.agents.audnexus}" --data-urlencode 'language=en' \
    --data-urlencode "location=$2" --data-urlencode "prefs[enableTrackOffsets]=1" >/dev/null
}
echo "Creating Plex library"
wait_for section Audiobooks /plex-books
abp() { compose run --rm --no-deps -T abp "$@"; }
for file in "$LIVE_ROOT"/input/*.m4b; do
  id=$(abp add "/input/$(basename "$file")")
  abp work
  if [[ $file == *First* ]]; then
    abp set "$id" series "Discworld #8; Discworld: City Watch #1"
    abp work
  fi
  abp approve "$id" match
  abp work
  abp chapters "$id" --import /input/chapters.txt
  abp work
  abp approve "$id" chapters
  abp work
  abp show "$id" --json | jq -e '.Book.Status == "imported"' >/dev/null
  abp check "$id"
  if [[ $file == *First* ]]; then first=$id; fi
done
first_dir="$LIVE_ROOT/library/Alex Stone/2020 - First"
test -f "$first_dir/First.m4b"
jq -e '.details.series == [{"name":"Discworld","position":"8"},{"name":"Discworld: City Watch","position":"1"}]' \
  "$first_dir/audiobook.json" >/dev/null
abs_library=$(abs_request "$abs/api/libraries" | jq -er '.libraries[] | select(.name=="Audiobooks").id')
abs_item=$(abs_request "$abs/api/libraries/$abs_library/items?limit=0&minified=0" |
  jq -er '.results[] | select(.media.metadata.title=="First").id')
abs_request "$abs/api/items/$abs_item?expanded=1" | jq -ce '
  .media.metadata.series | map({name, sequence}) |
  select(.[0].name=="Discworld" and (.[0].sequence | tostring)=="8")' |
  sed 's/^/Audiobookshelf series for First: /'
abp check --json | jq -e '.Books == 3 and .Different == 0'
section_id=$(get "$plex/library/sections" | jq -er '.MediaContainer.Directory[] | select(.title=="Audiobooks").key')
tracks() { get "$plex/library/sections/$section_id/all?type=10"; }
track() { tracks | jq -er '.MediaContainer.Metadata[] | select(.parentTitle=="First").ratingKey'; }
album=$(tracks | jq -er '.MediaContainer.Metadata[] | select(.parentTitle=="First").parentRatingKey')
artist=$(tracks | jq -er '.MediaContainer.Metadata[] | select(.parentTitle=="First").grandparentRatingKey')
show() { get "$plex/library/metadata/$1"; }
show "$album" | jq -e '.MediaContainer.Metadata[0] | .thumb and (.Style | map(.tag) | index("Sam Bell"))'
show "$artist" | jq -e '.MediaContainer.Metadata[0] | .thumb and .summary == "A test author."'
logs="$LIVE_ROOT/plex/Library/Application Support/Plex Media Server/Logs"
if grep -R -F 'ABP_LEGACY_REQUEST' "$logs"; then
  echo 'Unexpected legacy request for a file-backed book' >&2
  exit 1
fi

set_position() {
  local key
  key=$(track)
  get -G "$plex/:/timeline" --data-urlencode "ratingKey=$key" \
    --data-urlencode "key=/library/metadata/$key" --data-urlencode 'state=paused' \
    --data-urlencode 'time=75000' --data-urlencode 'duration=180000' \
    -H 'X-Plex-Client-Identifier: abp-live' >/dev/null
}
position() { show "$(track)" | jq -er '.MediaContainer.Metadata[0].viewOffset // 0'; }
set_position
before=$(position)
test "$before" -gt 0
get -X PUT "$plex/library/metadata/$album/refresh" >/dev/null
sleep 5
after_refresh=$(position)
abp set "$first" narrator 'New Reader'
abp work
abp check "$first"
show "$album" | jq -e '.MediaContainer.Metadata[0].Style | map(.tag) | index("New Reader")'
after_change=$(position)
folder=$(abp library | awk -F '  ' -v id="$first" '$1==id {print $3}')
test -n "$folder"
case "$folder" in /library/*) ;; *) exit 1 ;; esac
folder="$LIVE_ROOT$folder"
scan_rename() {
  local path="/plex-books${1#"$LIVE_ROOT/library"}"
  get "$plex/library/sections/$section_id/refresh" >/dev/null
  for _ in $(seq 1 60); do
    if tracks | jq -e --arg path "$path" '.MediaContainer.Metadata[] | select(.Media[].Part[].file==$path)' >/dev/null; then
      sleep 5
      return
    fi
    sleep 2
  done
  echo "Plex did not find $path" >&2
  return 1
}
mv "$folder/First.m4b" "$folder/Renamed.m4b"
scan_rename "$folder/Renamed.m4b"
after_file=$(position || echo missing)
set_position
before_folder=$(position)
test "$before_folder" -gt 0
mv "$folder" "$folder renamed"
scan_rename "$folder renamed/Renamed.m4b"
after_rename=$(position || echo missing)
printf 'Position in ms: initial %s, refresh %s, change %s, file rename %s, before folder rename %s, folder rename %s\n' \
  "$before" "$after_refresh" "$after_change" "$after_file" "$before_folder" "$after_rename"
test "$before" = "$after_refresh"
test "$before" = "$after_change"

# Compare the two legacy paths using identical replies and recordings.
for root in legacy baseline; do
  mkdir -p "$LIVE_ROOT/$root/Legacy"
  cp "$LIVE_ROOT/input/First [B000000001].m4b" "$LIVE_ROOT/$root/Legacy/"
done
section Legacy /legacy
section Baseline /baseline com.plexapp.agents.audnexus.baseline
legacy_summary() {
  local section album
  section=$(get "$plex/library/sections" | jq -er --arg name "$1" '.MediaContainer.Directory[] | select(.title==$name).key')
  get "$plex/library/sections/$section/refresh" >/dev/null
  for _ in $(seq 1 60); do
    album=$(get "$plex/library/sections/$section/all?type=10" | jq -r '.MediaContainer.Metadata[0].parentRatingKey // empty')
    if [[ -n $album ]] && show "$album" | jq -ce '.MediaContainer.Metadata[0] | select(.summary=="Legacy summary") | {title,studio,summary,year,Style}'; then
      return
    fi
    sleep 2
  done
  return 1
}
legacy=$(legacy_summary Legacy)
baseline=$(legacy_summary Baseline)
test "$legacy" = "$baseline"
wait_for grep -R -F 'ABP_LEGACY_REQUEST' "$logs"
echo 'The fileless book agrees with Audnexus 1.3.2.'
