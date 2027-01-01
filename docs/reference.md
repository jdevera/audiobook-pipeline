# Reference

## Commands

`BOOK` is an ID, the start of an ID, or part of the title. `STAGE` is a number or name, such as `040` or `match`.

| Command | What it does |
|---|---|
| `abp add PATH [--move] [--pause-after STAGE]` | Queues a book and prints its ID |
| `abp work [--workers N]` | Processes the queue, then exits |
| `abp models download` | Downloads the speech model in advance and prints its path |
| `abp serve` | Processes the queue and inbox continuously, and serves the status page and API |
| `abp status [--log] [--json]` | Shows the worker, automatic work, decisions, stopped books and completed work. Use `abp library` for imported books |
| `abp ls [--all] [--log]` | Lists each book’s state, stage and live progress. `--all` includes imported, replaced and cancelled books. `--log` adds the last log entry |
| `abp show BOOK [--json] [--library-json]` | Shows the proposal, doubts and log |
| `abp review [BOOK] [--all] [--json]` | Asks about the first book waiting for you, or the book you name |
| `abp set BOOK FIELD VALUE` | Corrects a field. `--reset` removes a correction |
| `abp chapters BOOK [--import FILE]` | Prints the chapter list, or replaces it |
| `abp approve BOOK STAGE` | Approves a proposal |
| `abp run BOOK [--from STAGE]` | Queues a book again, from an earlier stage if given |
| `abp pause BOOK --after STAGE` | Stops the book after a stage |
| `abp resume BOOK` | Continues a paused book |
| `abp cancel BOOK [--yes]` | Removes an unfinished book. `--yes` skips the confirmation |
| `abp checkout BOOK DIR` | Copies an unfinished book to a folder for editing |
| `abp checkin DIR` | Returns the edited copy. `abp checkin --discard BOOK` drops it |
| `abp library` | Lists books in the library |
| `abp check [BOOK] [--quick] [--json]` | Compares the library with the database, Plex and Audiobookshelf |
| `abp author ls`, `show ID_OR_NAME`, `set ID_OR_NAME FIELD VALUE` | Lists, shows and corrects authors |
| `abp context ls`, `add`, `use`, `map`, `rm` | Manages connections to other `abp` servers |

`abp add` copies the source. With `--move`, `abp` takes the files and deletes them after the book is published. If you cancel a moved book, its files go to `returned/`.

### Review

Publish records differences between the library and server values and finishes automatically. If a server cannot be reached or cannot find the book, checking again requests another scan.

Run `abp review` in a terminal. For a match, press the key beside an edition to choose it, `e` to paste an Audible ID or link, or `a` to expand all details and return to the differences. Press `o` to open a cover. Editions with the same rank scored equally. For chapters, the screen shows the marks that need checking first. Press `a` to see the rest. Each row gives the start and duration. Pressing `y` accepts the whole list. The editor uses `EDITOR` or `vi`.

Press `p` and enter a chapter number to hear the audio around its mark. If only one chapter needs checking, press Enter to choose it. The clip starts up to three seconds before the mark and lasts up to eight seconds. A remote server sends just the clip. Playback uses `afplay` on macOS and `ffplay` on Linux. The timer estimates the position from when the player starts.

With no terminal or with `--json`, review prints one question and its choices. To answer without a prompt, give the book and the action explicitly. A saved answer queues the book. Run `abp work` for a local queue, or let `abp serve` process it.

```sh
abp review BOOK --json
abp review BOOK --all
abp review BOOK --action yes
abp review BOOK --action set --field narrator --value "Scott Brick"
abp review BOOK --action yes --value B002V0Q3UI:us
abp review BOOK --action edition --value B002V0Q3UI:us
abp review BOOK --action cover --output cover.jpg
abp review BOOK --action cover --value 2 --output edition-2.jpg
abp review BOOK --action artwork --value file:1
abp review BOOK --action artwork --value edition:2
abp review BOOK --action generate --value 2 --preview --output preview.png
abp review BOOK --action generate --value 2
abp review BOOK --action play --mark 3 --output clip.wav
abp review BOOK --action move --mark 3 --value 00:01:04.387
abp review BOOK --action rename --mark 3 --value Introduction
abp review BOOK --action edit --value chapters.txt
abp review BOOK --action edit --value chapters.txt --preview --json
abp review BOOK --action suggest --preview --json --value feedback.json
abp review BOOK --action edit --value chapters.txt --wait
abp review BOOK --action order --value order.txt
```

Saving a chapter edit in the terminal shows the removed and added lines. Choose whether to apply and continue, edit again or discard the draft. For scripts, `--preview` shows the changes without applying them for `move`, `rename` and `edit`. Add `--json` for the two lists. Without `--preview`, these actions apply and approve the edited chapters. Add `--wait` to a queuing action to process the local book or wait for the remote server to report the next question or final status.

Use `artwork` to choose a cover from the files or an edition. When no artwork is available, `generate` creates a 1000 × 1000 PNG from the proposed title and author. Choose a color from 1 to 12 or omit `--value` for a repeatable default. Preview with `--preview --output preview.png` or `--preview --json` for a base64 string. Saving the cover returns the book to Match for approval.

The other answers are `none` for a book outside Audible, `keep` or `replace` for a duplicate, `retry` to try again, and `skip` to leave the book waiting. For `order`, include every playable file once, one path per line.

### Fields

Separate several values with `; `.

```sh
abp set BOOK edition B002V0Q3UI:us
abp set BOOK query "Spin | Robert Charles Wilson"
abp set BOOK series "Discworld #8; Discworld: City Watch #1"
abp set BOOK cover cover.jpg
```

- Details: `title`, `subtitle`, `sort_title`, `series`, `author`, `narrator`, `credits`, `language`, `publisher`, `release_date`, `original_year`, `description`, `genres`, `tags`, `abridged`, `cover`
- `edition`: an Audible product link, an ID and store, or `none` if the book isn't on Audible. A bare ID uses the proposed store or the store in the files.
- `query`: a title and author to search for
- `file_under`: the author whose folder holds the book
- `duplicate`: `keep` or `replace`, when the library already has the recording

Use the ABP author ID from `abp author ls` to distinguish authors with the same name. Author fields are `name`, `bio`, `photo`, `asin` and `other_names`.

### Chapter files

`abp chapters` prints one chapter per line, and `--import` reads the same format:

```text
00:00:00.000 Opening Credits
00:03:52.418 Introduction
```

## Settings

Flags override environment variables. The database must be on a local disk.

| Environment | Flag | Default |
|---|---|---|
| ABP_WORKERS | --workers | 1. Maximum books in progress for `abp work` and `abp serve` |
| ABP_ROOT | --root | ~/.local/state/abp |
| ABP_DB | --db | abp.db under the root |
| ABP_LIBRARY | | unset. Books stop after Embed |
| ABP_UNFINISHED | --unfinished | `.part`, `.partial`, `.crdownload` plus any extra endings |
| ABP_MP4CHAPS | | mp4chaps |
| ABP_ATOMICPARSLEY | | AtomicParsley |
| ABP_STORES | --stores | us,uk,es. If empty, books stop after Transform |
| ABP_MODELS | --models | models beside the database |
| ABP_SPEECH | --speech | parakeet-cli. Set to off to skip listening |
| ABP_SPEECH_MODEL | | unset. A local file overrides the download |
| ABP_AUTO_APPROVE | --auto-approve | empty. For example, match,chapters |
| ABP_HOOKS | --hooks | unset. No hooks |
| ABP_FFMPEG | --ffmpeg | ffmpeg |
| ABP_FFPROBE | --ffprobe | ffprobe |
| ABP_ACTOR | --actor | $USER |
| ABP_MONO_MIN | --mono-min | 64 kbit/s |
| ABP_MONO_MAX | --mono-max | 96 kbit/s |
| ABP_STEREO_MIN | --stereo-min | 64 kbit/s |
| ABP_STEREO_MAX | --stereo-max | 128 kbit/s |
| ABP_MONO_SHARE | --mono-share | 0.90 of playing time |

Set `ABP_WORKERS=2` to let a second book progress while the first is running. Transform and Gather can overlap within each book. Only one conversion can run at once. While a book waits for the conversion slot, Gather can still download its editions and covers. ABP serializes duplicate checks through Import so the next book sees what the previous one installed.

`ABP_UNFINISHED` lists extra file endings that mark a file as incomplete, such as `.tmp`. `abp add` rejects a source with incomplete files, and the inbox waits until they are gone.

### Name credentials

Set `ABP_SETTINGS_FILE` to a TOML file on the machine running ABP. These are the defaults.

```toml
[credentials]
prefixes = ["Dr"]
suffixes = ["LPC", "LCSW", "PhD", "PsyD", "MD"]
```

ABP ignores these titles and qualifications when comparing credits and looking up an author. It keeps the credited spelling. Entries are single words, case insensitive, with optional periods. For example, `PhD` also matches `Ph.D.` and `Dr` matches repeated `Dr.` prefixes. Leave generational suffixes such as `Jr.` out of the list.

`ABP_CREDENTIAL_PREFIXES` and `ABP_CREDENTIAL_SUFFIXES` override their respective lists with comma-separated values. Each list replaces the defaults. Use an empty variable or `[]` in TOML to disable that list. Restart ABP to load changes. Intake records the effective lists in `pipeline.json` and the saved run. Existing library books stay as they are until you edit them.

## Listening

In Chapters, `abp` transcribes a few seconds around each mark and moves the mark to the spoken heading. A book takes a few minutes. When a part and chapter are announced together, ABP checks the intervening pause and proposes a separate mark. Estimated times need review.

In the web review, compare the lists by time or drop the working `book.m4b` onto the player. Local playback uses the browser's file access. Listen starts at the mark and −3 s includes the lead-in. Set start here uses the current playback position. Edits stay in the browser until you approve them.

For optional suggestions, set `ABP_CHAPTER_MODEL_URL` to a chat completions endpoint accepting JSON output, `ABP_CHAPTER_MODEL` to its model name and, if needed, `ABP_CHAPTER_MODEL_KEY_FILE` to a file containing its bearer key. Only an explicit request sends chapter titles, times, transcripts and feedback to the provider. The CLI feedback file accepts a `notes` string, a `mark_notes` object keyed by chapter number and an optional `draft` in chapter list format. The model returns a proposal for review.

Run `abp models check` in the same environment as `abp serve` to check the settings and look for the model in the provider’s catalog. This sends no book data and runs no inference. When the catalog is unavailable, the model remains unverified. Add `--live` to request a suggestion for an invented book. Your provider may charge for that request.

At startup, `abp serve` runs the check without inference. If it fails, the server logs the reason and disables AI chapter suggestions until restart. Listening, playback and manual editing remain available.

The speech model is about 670 MB. It is downloaded the first time a book needs it and saved in `ABP_MODELS`, which is `/state/models` in Docker. To download it in advance, run `abp models download`. To use a model file you already have, set `ABP_SPEECH_MODEL` to its path.

Set `ABP_CHAPTER_CLIP_SECONDS` (5–45, default 15) and `ABP_CHAPTER_TITLE_PAUSE_SECONDS` (0.25–5, default 1.8) to tune how ABP reads headings at file boundaries. If a shorter clip yields no heading, ABP tries up to 22 seconds. The pause separates the title from what follows. These settings apply to the timed check for generic titles.

In Chapters review, open the cog to change these settings for one book. Rerunning replaces the proposal and discards unsaved edits. The worker reuses the audio and follows your usual approval settings. Use `abp set BOOK chapter_settings '{"clip_seconds":15,"title_pause_seconds":1.8}'` or `abp set BOOK chapter_settings --reset` to restore the instance defaults. Both commands rerun Chapters.

If the speech program or the model isn't available, the book stops at Chapters with the reason. `abp run BOOK` tries again.

`ABP_SPEECH=off` turns listening off, and nothing is downloaded. `abp` then uses the chapters already in the files, or Audible's list if its length matches the recording to within two seconds. Otherwise the book gets a single chapter. The book always stops for approval. To listen to it later, turn listening on and run `abp run BOOK --from chapters`.

With `--from STAGE`, the worker uses the saved results of earlier stages and runs from the selected stage onward. The existing approval and pause settings apply. To rerun Chapters without converting the audio again, send `POST /api/v1/run` with `{"ID":"BOOK","Stage":50}` using the full book ID. If the book is running, wait for it to stop first.

## Server

`abp serve` takes each item in `inbox/` as one book, once nothing in it has changed for `ABP_INBOX_QUIET`. It moves the files, as `abp add --move` does.

If copying a book can pause for more than 10 seconds, copy it into a folder whose name starts with `_` in the inbox. Rename the folder when the copy finishes. ABP ignores names starting with `_` or `.`.

| Environment | Flag | Default |
|---|---|---|
| ABP_INBOX_POLL | --inbox-poll | 5s |
| ABP_INBOX_QUIET | --inbox-quiet | 10s |
| ABP_PAUSE_AFTER | --pause-after | no pause |
| ABP_LISTEN | --listen | 127.0.0.1:8080 |

Anyone who can reach the server can read and change books through the API and web interface. Keep the address accessible only to trusted clients.

Use `abp show BOOK --library-json` to print the exact library metadata from SQLite. This works over a remote context and after the saved run expires.

### Docker Compose

[compose.example.yaml](../compose.example.yaml) runs the server. Plex and Audiobookshelf tokens are Compose [secrets](https://docs.docker.com/compose/how-tos/use-secrets/), one file each. To start it:

1. Copy the file to a new folder as `compose.yaml`, and set `user` to the user and group that own your library.
2. Create the folders. The user from step 1 must own them:

   ```sh
   mkdir -p work state library secrets
   ```

3. Run `docker compose up -d`, then put a book in `work/inbox/`.

For Plex or Audiobookshelf, uncomment their settings and secrets, and save each server's token in its file.

## Contexts

A context is an `abp` server that your commands run on. `local` is this computer, and the default.

```sh
abp context add remote https://abp.example.org
abp context map remote /media/books /mnt/books
abp context use remote
abp --context local ls
```

`map` translates a path on this computer to the path on the server.

`--context` takes priority over `ABP_CONTEXT`, which takes priority over `abp context use`. `abp serve` and `abp work` always run locally. The configuration is in `~/.config/abp/config.toml`.

## Sort titles

Match generates a sort title after applying your corrections. It removes leading articles in English, Spanish, French, German, Italian, Portuguese and Dutch using the book language. For standalone books it includes the subtitle. For series it puts the first series and position before the book title, padding whole numbers to three digits. Use `abp set BOOK sort_title VALUE` to override it.

The library sidecar requires `details.sort_title`. Embed writes it to the M4B as `soal`. Publish checks the exact Plex sort title and accepts the approved display title followed by a space or punctuation and additional text. Audiobookshelf uses its own sorting. Run `abp check` to report missing sort titles and invalid chapter lists without modifying books.

## Plex and Audiobookshelf

Set `ABP_PLEX_URL`, `ABP_ABS_URL` or both. Each server has three more settings, shown here for Plex. For Audiobookshelf, use `ABP_ABS_`.

| Environment | Value |
|---|---|
| ABP_PLEX_LIBRARY | The library's name. Default `Audiobooks` |
| ABP_PLEX_PATH | The library folder as the server sees it |
| ABP_PLEX_TOKEN_FILE | A file containing the server's token |

`ABP_PUBLISH_WAIT` is how long to wait for each server, `5m` by default.

In Audiobookshelf, put *Audio file meta tags* last in the library's metadata order. Otherwise it can keep showing old details after a correction.

`abp check` exits with status 1 if it finds a difference, or a folder that isn't in the database. `--quick` skips the audio checksums. The server shows the last report at `/check`.

## Live test

`test/live/run.sh` starts temporary Plex and Audiobookshelf containers and publishes generated books to them. It needs Docker Compose, curl, jq, ffmpeg, and a copy of Audnexus 1.3.2 in `ABP_AGENT_REFERENCE`.

To test another Audiobookshelf version, run `ABP_ABS_VERSION=3.0.1 test/live/run.sh`. The default is the tested 2.x release.
