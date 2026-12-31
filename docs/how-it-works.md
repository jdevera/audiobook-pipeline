# How abp works

`abp` is a Go program that runs FFmpeg for audio, mp4chaps for chapters, AtomicParsley for tags and covers, and `parakeet-cli` from whisper.cpp for speech recognition.

## Stages

Commands accept a stage's number or its name.

| # | Stage | What it does |
|---|---|---|
| 010 | Intake | Copies the source, checks each file and works out the playing order |
| 020 | Transform | Joins or converts the files to one M4B, or keeps the original if it is already one |
| 030 | Gather | Downloads matching editions, chapter lists and covers from Audible and Audnexus |
| 040 | Match | Proposes an edition, details and cover, and waits for approval |
| 050 | Chapters | Listens for each heading, proposes chapter marks, and waits for approval |
| 060 | Ready check | Checks for missing details, chapters outside the book and duplicates |
| 070 | Embed | Writes the tags, chapters and cover, reads them back, and compares the audio with the original |
| 080 | Import | Stages the book in the library, verifies it and renames the finished folder into place |
| 090 | Publish | Checks configured servers, saves the final log and removes the verified book’s working folder |

After Intake, Transform and Gather run in parallel. Gather ranks editions using the duration of playable source files. It looks up chapter lists and covers for up to ten editions across stores, giving an explicit ID priority. Match waits for both stages and checks the verified audio length. It prepares each proposal with your corrections and checks its cover. You can accept any prepared edition directly. If either branch stops for review or fails, the other can finish. Retrying the stopped branch keeps the completed result.

Hooks on Transform or Gather run the two stages in order so the hooks can safely edit the working folder. A pause requested before the fork also keeps them in order. A pause requested while both are running takes effect before Match.

A stage that needs an answer sets the book to `NEEDS YOU` and gives the reason. With `ABP_AUTO_APPROVE`, Match and Chapters continue without approval when they have no doubts.

When file names and edition titles are generic, Chapters can use word timings to find separate part and chapter announcements at the start of each file. By default it listens for 15 seconds and retries with 22 seconds if it finds no heading. It uses pauses to place the marks and separate titles from narration. If the headings fail to account for every file or the numbering breaks, it falls back to comparing the available lists.

When you change something, `abp` runs the affected stages again. It asks for approval again only if the result you approved has changed.

## Files

    ROOT/
      inbox/            books for `abp serve` to process
      working/          one folder per unfinished book
      history/          pipeline records, covers and speech results by book and run
      returned/         moved sources of cancelled books
    LIBRARY/
      Author/
        author.json
        author.jpg
        Year - Title/
          Title.m4b
          cover.jpg
          audiobook.json
          pipeline.log
          extras/       PDFs, EPUBs and other pictures

Import hard-links the finished M4B when the filesystem allows it. ABP copies the audio across filesystems or when hard links are unavailable. Once the verified library folder is in place, Import removes the working name for the finished M4B. If interrupted, Import verifies the recorded library files before completing that step. The cover and log have separate copies.

With no servers configured, Publish skips the scans and finishes after verifying the library files and saving the log. If a server check needs a decision, the working folder stays until Publish finishes.

The working document is `pipeline.json`. After import, SQLite holds the exact library `audiobook.json` bytes. Export them with `abp show BOOK --library-json`.

The working `pipeline.json` records the effective listening settings in `chapter_settings` and any per-book override in `chapter_override`. Saved runs include the settings under `stages.chapters.input.settings`. The working `pipeline.json` contains the candidate editions in `editions`, the source marks in `chapters` and the chosen list in `final_chapters`. The library version keeps the final list. Chapters caches speech recognition results in `gathered/heard.json` in the working folder. These documents have a top-level `version` of 1.

After Publish, ABP saves a phase-by-phase `pipeline.json`, candidate covers and speech results under `history/BOOK/RUN/`. The worker removes these files after 90 days unless you choose Keep this run. The library and database retain the final metadata.

`pipeline.log` has one line per event. The last line shows the book's current state.

`audiobook.json` keeps every series a book belongs to, with its number in each. The M4B tags hold the first one.

## Audio

`abp` decodes the files into one stream and encodes it once, so there are no gaps at the joins. AAC files with the same format are joined without re-encoding. If at least 90% of the playing time is mono, the result is mono.

The encoder is the first of `libfdk_aac`, `aac_at` (macOS) and `aac` that your FFmpeg supports. The Docker image has `aac`.

## Hooks

You can run your own programs before or after any stage. Put them in a folder named after the stage, such as `hooks/040-match/after/`, and point `ABP_HOOKS` at `hooks`. They run in name order. Each one receives the book's working folder, and can continue, ask for approval with a message, or fail.

After a successful Import and during Publish, hooks can inspect the imported book in `ABP_LIBRARY_DIR`. Make audio edits before Import.

The repository includes one hook, which checks the chosen cover for Audible's corner banner.
