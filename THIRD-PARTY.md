# Third-party software

| Program or library | Licence | Project |
| --- | --- | --- |
| ffmpeg | LGPL-2.1-or-later | [FFmpeg and ffprobe](https://ffmpeg.org/) |
| lame | LGPL-2.0-or-later | [LAME](https://lame.sourceforge.io/) |
| mp4v2 | MPL-1.1 | [mp4v2 and mp4chaps](https://github.com/enzo1982/mp4v2) |
| atomicparsley | GPL-2.0-or-later, GPL-3.0-or-later and MIT | [AtomicParsley](https://github.com/wez/atomicparsley) |
| whisper.cpp | MIT | [whisper.cpp, GGML and parakeet-cli](https://github.com/ggml-org/whisper.cpp) |
| Lucide icons | ISC | [Lucide](https://lucide.dev/license) |
| busybox-static | GPL-2.0 | [BusyBox](https://busybox.net/) |
| Debian C and C++ libraries | LGPL-2.1-or-later for glibc, GPL-3.0-or-later with the GCC runtime exception for GCC libraries | [glibc](https://www.gnu.org/software/libc/) and [GCC](https://gcc.gnu.org/) |

The image includes the Go and Go module licences in `/usr/share/doc/abp/go-modules`.

`abp` downloads the [NVIDIA speech model](https://huggingface.co/nvidia/parakeet-tdt-0.6b-v3) (CC BY 4.0) from [ggml-org](https://huggingface.co/ggml-org/parakeet-GGUF), which converted it and labels its repository MIT. The model stays outside the image.

The [Plex agent](plex-agent/) is a modified copy of [Audnexus](https://github.com/djdembeck/Audnexus.bundle) under [GPL-3.0](plex-agent/LICENSE). It stays outside the image.

## Lucide icons

Copyright (c) 2026 Lucide Icons and Contributors

Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

In `/usr/share/doc/abp`, see `programs.tsv`, `debian.tsv`, `go-modules/go/version` and `go-modules/versions` for exact versions. Each compiled program has a folder there with its licence. Debian puts each package's terms in `/usr/share/doc/<package>/copyright` and the full texts in `/usr/share/common-licenses`.

For the matching sources, replace `vX.Y.Z` with the release tag. The source image contains the build recipe and application in `/abp`, Debian sources in `/debian` and upstream archives in `/upstream`.

```sh
id=$(docker create ghcr.io/jdevera/abp:vX.Y.Z-sources /unused)
mkdir -p sources
docker cp "$id:/abp" sources/
docker cp "$id:/debian" sources/
docker cp "$id:/upstream" sources/
docker rm "$id"
```
