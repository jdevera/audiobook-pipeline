# Plex agent

This is [Audnexus](https://github.com/djdembeck/Audnexus.bundle) 1.3.2, changed to read `audiobook.json` and `author.json`. When a book has an `audiobook.json`, Plex shows the details in it and the agent makes no network requests. For any other book, the agent looks it up on Audnexus.

For books with `audiobook.json`, Plex uses `details.title` by default. Enable **Include subtitle and series in ABP album titles** to append the subtitle and the first series with its position when available. Plex also uses the genres in that file. For authors, the agent uses the optional `sort_name` in `author.json` or the displayed name when it is absent. Preferences prefixed with `AUD:` apply only to Audnexus lookups.

Plex copies the required `details.sort_title` into **Sort Album** regardless of the display preference.

If `audiobook.json` can't be read, the agent logs an error and leaves the book unchanged.

## Install

1. Run `./build.sh`. It writes `dist/Audnexus.bundle`.
2. Copy the bundle to Plex's `Plug-ins` folder and restart Plex.
3. Select *Audnexus Agent* in the settings of a music library.

The bundle has the same identifier as Audnexus, `com.plexapp.agents.audnexus`, so it replaces an installed copy and keeps its matches. To install it next to Audnexus, run `./build.sh --dev` and use `dist/Audnexus Dev.bundle`.

## Development

The changes are in `Contents/Code/abp_book.py`, which `Contents/Code/__init__.py` calls before each search and update. Run the tests with `python3 -B -m unittest discover -s tests`. Plex runs agents in Python 2.7, and the Docker build runs the same tests with that version.

The agent is licensed under [GPL-3.0](LICENSE), like Audnexus.
