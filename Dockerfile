FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS go-base

FROM go-base AS tools
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends atomicparsley bzip2 autoconf automake libtool nasm xz-utils \
 && rm -rf /var/lib/apt/lists/*
# renovate: datasource=github-releases depName=enzo1982/mp4v2 extractVersion=^v(?<version>.+)$
ARG MP4V2=2.1.4
# Link mp4chaps to the static library so the runtime needs no libmp4v2.
RUN curl -fsSL https://github.com/enzo1982/mp4v2/releases/download/v${MP4V2}/mp4v2-${MP4V2}.tar.bz2 -o mp4v2.tar.bz2 \
 && echo "f4c74e7f3118122e989c6b1f2f34811f6bec86a578a6471428a78b2fb40ed877  mp4v2.tar.bz2" | sha256sum -c - \
 && tar -xjf mp4v2.tar.bz2 \
 && cd mp4v2-${MP4V2} \
 && ./configure --disable-shared \
 && make -j"$(nproc)" && make install
RUN strip /usr/local/bin/mp4chaps
# The tests make MP3 fixtures with ffmpeg.
ARG LAME=4.1
# Only FFmpeg uses the encoder. Omit the CLI and decoder, and link the
# static archive into shared libavcodec with position-independent code.
RUN curl -fsSL https://downloads.sourceforge.net/project/lame/lame/${LAME}/lame-${LAME}.tar.gz -o lame.tar.gz \
 && echo '9e429838b6f7d222c1c8b13aba22adf51a3dbb5e85ef835a1a9dc3d17967bb11  lame.tar.gz' | sha256sum -c - \
 && tar -xzf lame.tar.gz \
 && cd lame-${LAME} \
 && ./configure --disable-shared --disable-frontend --disable-decoder --with-pic \
 && make -j"$(nproc)" && make install

# renovate: datasource=github-tags depName=FFmpeg/FFmpeg extractVersion=^n(?<version>\d+\.\d+(\.\d+)?)$
ARG FFMPEG=9.1
# Disable autodetection to keep the build host's libraries out. abp handles
# network requests itself and only passes local files and pipes to FFmpeg.
# Skip manuals and debug symbols. ffmpeg and ffprobe share the same libraries.
# No capture or playback devices. The tests and encoder probe use lavfi.
# Keep all input decoders. Only AAC, MP3 fixtures and PCM pipes need encoders.
RUN curl -fsSL https://ffmpeg.org/releases/ffmpeg-${FFMPEG}.tar.xz -o ffmpeg.tar.xz \
 && echo '1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433  ffmpeg.tar.xz' | sha256sum -c - \
 && tar -xJf ffmpeg.tar.xz \
 && cd ffmpeg-${FFMPEG} \
 && ./configure --disable-autodetect --disable-network --disable-doc --disable-debug \
      --enable-shared --disable-static \
      --disable-indevs --enable-indev=lavfi --disable-outdevs \
      --disable-encoders --enable-encoder=aac,libmp3lame,pcm_s16le \
      --enable-libmp3lame \
      --extra-cflags=-I/usr/local/include --extra-ldflags=-L/usr/local/lib \
      --pkg-config-flags=--static \
 && if [ "$(uname -m)" = x86_64 ]; then grep -qx '#define HAVE_X86ASM 1' config.h; fi \
 && make -j"$(nproc)" ffmpeg ffprobe \
 && make install-libs && ldconfig \
 && install -s ffmpeg ffprobe /usr/local/bin/ \
 && version="$(ffmpeg -version)" \
 && ! echo "$version" | grep -Ei "nonfree|libfdk[-_]aac" \
 && ffmpeg -L 2>&1 | grep -F "Lesser General Public License"

RUN mkdir -p /notices/ffmpeg /notices/lame /notices/mp4v2 \
 && cp ffmpeg-${FFMPEG}/COPYING.LGPLv2.1 ffmpeg-${FFMPEG}/LICENSE.md ffmpeg-${FFMPEG}/CREDITS /notices/ffmpeg/ \
 && cp lame-${LAME}/COPYING lame-${LAME}/LICENSE /notices/lame/ \
 && cp mp4v2-${MP4V2}/COPYING /notices/mp4v2/ \
 && printf '%s\n' "$FFMPEG" > /notices/ffmpeg/version \
 && printf '%s\n' "$LAME" > /notices/lame/version \
 && printf '%s\n' "$MP4V2" > /notices/mp4v2/version

FROM tools AS speech
ARG TARGETARCH
# renovate: datasource=github-releases depName=Kitware/CMake extractVersion=^v(?<version>.+)$
ARG CMAKE=4.5.2
RUN case "$TARGETARCH" in \
      amd64) arch=x86_64; sha=0a00a79ae6bf9f829d9b88a9b1a770db7a5d6fc188cc18cdec698916ec9c257a ;; \
      arm64) arch=aarch64; sha=293b43e1be5c99147cdbe5eac3b217991df9da70657f45f04bf017d809faf553 ;; \
      *) exit 1 ;; \
    esac \
 && curl -fsSL "https://cmake.org/files/v${CMAKE%.*}/cmake-${CMAKE}-linux-${arch}.tar.gz" -o cmake.tar.gz \
 && echo "$sha  cmake.tar.gz" | sha256sum -c - \
 && tar -xzf cmake.tar.gz --strip-components=1 -C /usr/local

# Keep the tested Parakeet revision until the next stable release includes it.
ARG WHISPER=c331e9c
# Ship one optimized executable with the whisper and ggml libraries linked
# statically. Avoid CPU instructions specific to the machine building the image.
RUN curl -fsSL https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/${WHISPER} -o whisper.tar.gz \
 && echo '9d6f9dbf7e5780c6a13d4c6ada4cf7281e11ae2c8944c8a538fef72a5adcb41c  whisper.tar.gz' | sha256sum -c - \
 && tar -xzf whisper.tar.gz \
 && cd whisper.cpp-${WHISPER} \
 && cmake -S . -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
      -DGGML_NATIVE=OFF \
 && cmake --build build --target parakeet-cli -j"$(nproc)" \
 && install -s build/bin/parakeet-cli /usr/local/bin/

RUN mkdir -p /whisper.cpp-notices \
 && printf '%s\n' "$WHISPER" > /whisper.cpp-notices/version \
 && cp whisper.cpp-${WHISPER}/LICENSE /whisper.cpp-notices/ \
 && find whisper.cpp-${WHISPER} -iname "license*" -type f -exec cp --parents -t /whisper.cpp-notices/ {} +

FROM go-base AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
USER 10001:10001
RUN --mount=type=cache,target=/tmp/go-cache,uid=10001,gid=10001 \
    GOCACHE=/tmp/go-cache go build -tags timetzdata -mod=readonly -trimpath -ldflags="-s -w" -o /tmp/abp ./cmd/abp

USER root
RUN install -m 0755 /tmp/abp /usr/local/bin/abp && rm /tmp/abp && bash tools/go-notices.sh

# Plex runs legacy agents under Python 2.7.
FROM python:2.7.18-slim AS agent-test
WORKDIR /app
COPY plex-agent/Contents ./plex-agent/Contents
COPY plex-agent/tests ./plex-agent/tests
COPY internal/book/testdata/step-3.json ./internal/book/testdata/step-3.json
RUN python -B -m unittest discover -s plex-agent/tests && touch /agent-tested

FROM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS debian
# Parakeet uses ggml's OpenMP runtime.
RUN apt-get update && apt-get install -y --no-install-recommends atomicparsley ca-certificates busybox-static libgomp1 \
 && rm -rf /var/lib/apt/lists/* \
 && test -s /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/bin/abp /usr/local/bin/
COPY --from=tools /usr/local/bin/ffmpeg /usr/local/bin/ffprobe /usr/local/bin/mp4chaps /usr/local/bin/
COPY --from=speech /usr/local/bin/parakeet-cli /usr/local/bin/
COPY --from=tools /notices/ /usr/share/doc/abp/
COPY --from=build /go-notices/ /usr/share/doc/abp/go-modules/
COPY --from=speech /whisper.cpp-notices/ /usr/share/doc/abp/whisper.cpp/
COPY LICENSE THIRD-PARTY.md /usr/share/doc/abp/
COPY --from=tools /usr/local/lib/ /usr/local/lib/
COPY hooks/ /opt/abp/hooks/
COPY tools/rootfs.sh /rootfs.sh
ARG VERSION=local
RUN sh /rootfs.sh

FROM scratch AS runtime
COPY --from=debian /rootfs/ /
ENV PATH=/usr/local/bin:/usr/bin:/bin LD_LIBRARY_PATH=/usr/local/lib LANG=C.UTF-8 \
    HOME=/state ABP_DB=/state/abp.db ABP_ROOT=/work ABP_LISTEN=:8080 \
    ABP_HOOKS=/opt/abp/hooks ABP_SPEECH=parakeet-cli
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["abp"]
CMD ["serve"]

FROM build AS smoke-binary
USER 10001:10001
RUN --mount=type=cache,target=/tmp/go-cache,uid=10001,gid=10001 \
    GOCACHE=/tmp/go-cache go test -tags timetzdata -trimpath -c -o /tmp/smoke ./test/image

FROM runtime AS smoke
COPY --from=smoke-binary /tmp/smoke /smoke
USER 15555:15555
RUN ["sh", "-ec", "ABP_IMAGE_TEST=1 TZ=Atlantic/Canary /smoke -test.v && touch /tmp/smoke-passed"]

FROM build AS test
COPY --from=agent-test /agent-tested /agent-tested
COPY --from=smoke /tmp/smoke-passed /smoke-passed
COPY --from=runtime / /runtime/
ENV HOME=/tmp GOCACHE=/tmp/go-cache PATH=/runtime/usr/local/bin:/runtime/usr/bin:/usr/local/go/bin:/usr/bin:/bin \
    LD_LIBRARY_PATH=/runtime/usr/local/lib LANG=C.UTF-8
USER 10001:10001
RUN --mount=type=cache,target=/tmp/go-cache,uid=10001,gid=10001 \
    ABP_REQUIRE_TOOLS=1 ABP_EXPECT_ENCODER=aac ABP_TEST_BINARY=/runtime/usr/local/bin/abp \
    go test -tags timetzdata -trimpath -mod=readonly ./... -count=1

FROM debian AS debian-sources
WORKDIR /sources
RUN chown _apt /sources \
 && sed -i 's/^Types: deb$/Types: deb-src/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && awk -F '\t' '{print $3 "=" $4}' /rootfs/usr/share/doc/abp/debian.tsv | sort -u > packages \
 && xargs -a packages apt-get source --download-only --only-source

FROM scratch AS sources
COPY --from=debian-sources /sources/ /debian/
COPY --from=build /app/ /abp/
COPY --from=tools /src/ffmpeg.tar.xz /src/mp4v2.tar.bz2 /src/lame.tar.gz /upstream/
COPY --from=speech /src/whisper.tar.gz /upstream/

FROM runtime AS final
