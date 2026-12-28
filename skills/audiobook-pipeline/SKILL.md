---
name: audiobook-pipeline
description: Review an abp book at Match and Chapters, correct proposals and return a checked-out copy.
---

Read the book with `abp show BOOK` and check its ID and context before changing it.

## Match

Compare the edition with the recording, look at the cover and resolve each doubt. Use `abp show BOOK --json` for the source clues and all editions. Check title, length, language, authors, narrator and series. Check each contributor's role.

- Ask for an edition with `abp set BOOK edition ASIN:STORE`, or use `none`.
- Search again with `abp set BOOK query "Title | Author"`.
- Correct a field with `abp set BOOK FIELD VALUE`. Separate list items with `; `.
- Use `abp set BOOK cover FILE` for a replacement image. Use `--reset` to forget a correction.

Run `abp work` for a local queue, or wait for the daemon. Read the new proposal. Then approve with `abp approve BOOK match`.

## Chapters

Read the list with `abp chapters BOOK`. Check the first mark, order, titles and the sound around each doubtful mark. Use `abp checkout BOOK DIR` to work on a copy. Return it with `abp checkin DIR`, or release it with `abp checkin --discard BOOK`.

To replace the list, export it to a file, edit the lines in `HH:MM:SS.mmm Title` format, then use `abp chapters BOOK --import FILE`. Review the new proposal and approve it with `abp approve BOOK chapters` when the marks are right.

## Import and changes

If Ready stops the book, `abp show BOOK` gives the reason. Correct the field and run the queue. For a duplicate, use `abp set BOOK duplicate keep` to keep both recordings or `abp set BOOK duplicate replace` to replace the recording under the old ID.

Use `abp library` to find an imported book. A field, cover or chapter change queues Ready through Import. Review a proposed folder rename before approving Import. Approval keeps the existing folder. Use `abp author show NAME` to check the author's details and `abp author set NAME FIELD VALUE` to correct them.

## Publish

Use `abp check BOOK` to compare files and both servers. Read the differences before accepting them with `abp approve BOOK publish`. If a server was down, use `abp run BOOK` and run the queue again. Use `abp check --quick` for a library review without checksums. The page at `/check` shows the server's last report.
