<img src="docs/banner.svg" alt="Loose tracks, CD rips and single files converted to one M4B with a cover and chapters" width="100%">

# abp

[![Checks](https://img.shields.io/github/actions/workflow/status/jdevera/audiobook-pipeline/checks.yml?branch=main&label=checks&logo=githubactions&logoColor=white&style=flat-square&labelColor=1f2733)](https://github.com/jdevera/audiobook-pipeline/actions/workflows/checks.yml) [![Release](https://img.shields.io/github/v/release/jdevera/audiobook-pipeline?color=f2a65a&style=flat-square&labelColor=1f2733)](https://github.com/jdevera/audiobook-pipeline/releases/latest) [![Docker image for amd64 and arm64](https://img.shields.io/badge/docker-amd64%20%7C%20arm64-8ac6d0?logo=docker&logoColor=white&style=flat-square&labelColor=1f2733)](https://github.com/jdevera/audiobook-pipeline/pkgs/container/abp) [![Go version](https://img.shields.io/github/go-mod/go-version/jdevera/audiobook-pipeline?color=8ac6d0&logo=go&logoColor=white&style=flat-square&labelColor=1f2733)](go.mod) [![MIT license](https://img.shields.io/github/license/jdevera/audiobook-pipeline?color=9bc995&style=flat-square&labelColor=1f2733)](LICENSE)

[![5/6 Vibes Rising | Vibescale](https://vibescale.github.io/badge-bar/5.svg)](https://vibescale.github.io/#5)

`abp` (audiobook pipeline) converts an audiobook to a single M4B with tags, a cover and chapters, then files it in a library folder. The source can be one file or a folder of them, in MP3, M4B, M4A, AAC, FLAC, Ogg, Opus, WMA or WAV. DRM-protected files aren't supported.

| Source | What `abp` does |
|---|---|
| Separate tracks, or a CD rip split across folders | Works out the order and joins them |
| One file without chapters | Takes the chapter list from Audible and finds each heading in the audio |
| Numbered or misplaced chapters | Renames them and moves the marks to the spoken headings |
| An M4B with poor tags or no cover | Rewrites the tags and cover without re-encoding the audio |

Log for a 45-track book, shortened:

```text
010 INTAKE     done       45 MP3s, 3.1 h, no chapters, cover found
030 GATHER     done       7 editions, 5 covers
020 TRANSFORM  done       joined 45 MP3s, 64k mono, 45 file marks
040 MATCH      NEEDS YOU  these fit equally well: uk (Penguin, 2022), es (Penguin, 2022)
040 MATCH      approved
050 CHAPTERS   NEEDS YOU  45 chapters, 44 moved, 0 doubts
050 CHAPTERS   approved
060 READY      done       ready
070 EMBED      done       18 tags, 45 chapters, cover 1000 px, audio unchanged
080 IMPORT     done       imported KC Davis/2022 - How to Keep House While Drowning
```

Transform and Gather run together after Intake. Match starts when both finish. By default a book stops twice for your approval: once for the edition, details and cover, and once for the chapters. Each proposal lists its doubts, such as a length that differs from the edition or a heading that wasn't heard. You can correct any field before approving, or after the book is in the library.

To place chapters, `abp` listens for the spoken headings. Speech recognition runs locally, with a model of about 670 MB that is downloaded the first time a book needs it. Listening is optional.

`abp` copies the source and leaves the original in place, unless you use `--move` or the inbox. If it is interrupted, it resumes from the stage it was on.

## Try it

You need Docker. The same tag works on x86-64 and ARM64. The download is about 25 MB.

```sh
image=ghcr.io/jdevera/abp:v0.3.1
mkdir -p input work state library      # copy your book to input/Book

abp() {
  docker run --rm --user "$(id -u):$(id -g)" \
    -v "$PWD/input:/input:ro" -v "$PWD/work:/work" \
    -v "$PWD/state:/state" -v "$PWD/library:/library" \
    -e ABP_LIBRARY=/library "$image" "$@"
}

id=$(abp add /input/Book)
abp work                               # runs until the book needs you
abp show "$id"                         # the proposal and its doubts
```

To correct the proposal, set a field and run `abp work` again:

```sh
abp set "$id" edition B002V0Q3UI:us    # an Audible ID and store, or "none"
abp set "$id" narrator "Scott Brick"
abp set "$id" cover /input/cover.jpg
```

Approve the match, check the chapters, then approve those:

```sh
abp approve "$id" match    && abp work
abp chapters "$id"
abp approve "$id" chapters && abp work
```

The book is now in `library/Author/Year - Title/Title.m4b`.

`abp` sends the title, author and Audible ID to Audible and Audnexus to find editions. Set `ABP_STORES` to an empty value to work offline; the book then stops after the files are joined.

## Run it as a service

`abp serve` watches an inbox folder and processes each book placed there. Use the web interface to review books or control the server from another computer through the API. [compose.example.yaml](compose.example.yaml) is a starting point.

`abp` can also tell Plex and Audiobookshelf to scan a new book, and report any difference between what they show and what it wrote. For Plex to show the details you approved, install the agent in [plex-agent/](plex-agent/README.md).

## Use a remote server

Anyone who can reach ABP can read and change books. Keep the server on a trusted network.

Install the CLI with Homebrew.

```sh
brew install jdevera/tap/abp
```

You can also download the CLI from [GitHub releases](https://github.com/jdevera/audiobook-pipeline/releases) for Apple silicon Macs and Linux on ARM64 and x86-64. Check the archive against `SHA256SUMS`, then extract `abp` into a directory on your PATH. For remote commands you only need the CLI.

```sh
abp context add remote https://abp.example.org
abp context use remote
abp ls
```

## Limitations

- Books that aren't on Audible need their details entered by hand, and their chapters too if the files don't match them.
- Chapter headings have been tested in English and Spanish.
- The Plex agent was tested on Plex 1.43.4. Plex has announced that it will remove this type of agent.

## Documentation

- [How it works](docs/how-it-works.md): the stages, files and hooks
- [Reference](docs/reference.md): commands and settings
- [Third-party notices](THIRD-PARTY.md): licences and sources

## Build

Install FFmpeg, mp4chaps, AtomicParsley and [mise](https://mise.jdx.dev), then run:

```sh
mise install
prek install                           # checks files, commit messages and pushes
mise run build                         # writes dist/abp
mise run test
```

`abp` uses [FFmpeg](https://ffmpeg.org), [mp4v2](https://github.com/enzo1982/mp4v2), [AtomicParsley](https://github.com/wez/atomicparsley), [whisper.cpp](https://github.com/ggml-org/whisper.cpp) and NVIDIA's [Parakeet](https://huggingface.co/nvidia/parakeet-tdt-0.6b-v3) model. The Plex agent is based on [Audnexus](https://github.com/djdembeck/Audnexus.bundle).

## License

[MIT](LICENSE). The Plex agent in `plex-agent/` is under [GPL-3.0](plex-agent/LICENSE), like Audnexus.
