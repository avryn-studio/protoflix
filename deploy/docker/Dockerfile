# syntax=docker/dockerfile:1
# ProtoFlix server image, with its web interface and ProtoFlix's own FFmpeg
# (engine/ffmpeg, ADR 0041). Build from the repository root:
#   docker build -f deploy/docker/Dockerfile -t protoflix:dev .
#
# One image, two containers (compose.yaml, ADR 0027): "launch" runs the server,
# unprivileged; "update-agent" installs the signed updates it asks for into the
# app volume, as root. It reaches the Docker socket only to replace the server's
# container by a newer signed image (compose.yaml; audit V1, 10.2).
#
# Base images are pinned by digest (audit V1, 8.4): the build of a commit is the
# same each time. deploy/docker/base-images.sh bump takes the latest digest of
# each tag, with Debian's fixes; publish.sh refuses to publish on stale ones.
#
# FFmpeg is GPL (built with x264 and x265). Before distributing this image
# outside your own server, see "FFmpeg" in docs/architecture/risks.md.

# Web and server are built on the machine's own platform, the server
# cross-compiled: an arm64 image is then quick to build (only its last stage
# runs emulated).
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run -s build && rm -rf dist/media

FROM --platform=$BUILDPLATFORM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
# Our FFmpeg has every filter the server asks for, or the build stops here.
COPY engine/ffmpeg/components.sh /engine/ffmpeg/components.sh
RUN go test -count=1 -run '^TestEngineFilters$' ./internal/transcoding/ffmpeg
ARG VERSION=dev
ARG COMMIT=
# The release keys and source (ADR 0027), as deploy/package/build.sh takes
# them: without keys, the image updates only by being pulled again.
ARG UPDATE_KEYS=
ARG UPDATE_URL=
ARG UPDATE_ALLOW_LOCAL=
ARG TARGETARCH
# The project's TMDB key (ADR 0074) comes as a build secret, never an ARG: it
# is then in the binary alone, not in the image's history. None: the server
# asks its administrator for one.
# CGO_ENABLED=0: the SQLite driver is pure Go (ADR 0019), the binary is static.
# protoflix-engine, the small launcher of the engines, is built with the same
# settings: the server uses it only when it reports the same build.
RUN --mount=type=secret,id=tmdb TMDB_KEY=$(cat /run/secrets/tmdb 2>/dev/null || true); \
    for p in protoflix protoflix-engine; do CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X protoflix/server/internal/platform/buildinfo.Version=${VERSION} -X protoflix/server/internal/platform/buildinfo.Commit=${COMMIT} -X protoflix/server/internal/platform/buildinfo.UpdateKeys=${UPDATE_KEYS} -X protoflix/server/internal/platform/buildinfo.UpdateURL=${UPDATE_URL} -X protoflix/server/internal/platform/buildinfo.UpdateAllowLocal=${UPDATE_ALLOW_LOCAL} -X protoflix/server/internal/platform/buildinfo.TMDBKey=${TMDB_KEY}" \
    -o /out/$p ./cmd/$p || exit 1; done

# ProtoFlix's FFmpeg, the very one the packages carry (ADR 0041): built on
# Debian 12, with its libraries beside it, by deploy/package/ffmpeg.sh's steps.
# The same packages as deploy/package/ffmpeg.sh (tools, then libraries): keep
# the two lists alike. dav1d and x264 are built by build.sh (meson, ninja).
FROM debian:12-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c AS ffmpeg
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends  \
      build-essential nasm pkg-config curl ca-certificates xz-utils bzip2 gnupg gpgv patch patchelf  \
      cmake meson ninja-build clang glslang-tools file binutils  \
      libx265-dev libzimg-dev libva-dev libdrm-dev libmp3lame-dev libvorbis-dev libssl-dev zlib1g-dev libass-dev >/dev/null
COPY engine/ffmpeg/ /src/engine/ffmpeg/
ARG JOBS=4
RUN DESTDIR=/root-ffmpeg JOBS=${JOBS} sh /src/engine/ffmpeg/build.sh /work /opt/ffmpeg >/dev/null \
 && VA_DEPS=/work/deps sh /src/engine/ffmpeg/bundle.sh /root-ffmpeg/opt/ffmpeg /bundle

# The bundle by architecture. A release replaces this stage with the
# packages' own, built once and cross-compiled for arm64 (deploy/package/
# ffmpeg.sh): --build-context ffmpegs=<folder with amd64/ and arm64/>.
FROM scratch AS ffmpegs
ARG TARGETARCH
COPY --from=ffmpeg /bundle /${TARGETARCH}

# Debian 13: its VA drivers know the newer Intel graphics, and FFmpeg's
# bundle, built on 12, runs on it. Measured on OVH under Debian 12's Docker
# (2026-11-10): the same speed as 12.
FROM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
# What ProtoFlix's FFmpeg takes from the system (engine/ffmpeg/bundle.sh), the
# VA drivers, Intel (iHD) and AMD (Mesa), for a card handed to the container,
# and fonts for the subtitles drawn on the picture. Intel's from non-free: the
# free build encodes at a fixed quality only (CQP), and the server sets a
# bitrate (OVH's UHD 750, 2026-11-10).
# Intel's driver exists for amd64 only.
# Vulkan (libvulkan1 and Mesa's drivers): FFmpeg opens it at run time for the
# tone filter on the card (tonemap_protoflix_vulkan). Without it, an Intel or
# AMD card handed to the container converts, but tones HDR on the processor:
# 4 to 7 times more processor for a 4K HDR10 film on the laptop's Radeon
# (2026-11-28, engine/ffmpeg/README.md).
ARG TARGETARCH
RUN INTEL=$([ "$TARGETARCH" = amd64 ] && echo intel-media-va-driver-non-free || true) \
 && sed -i 's/^Components: main$/Components: main non-free/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update -qq && apt-get install -y -qq --no-install-recommends \
      ca-certificates libva2 libva-drm2 libdrm2 zlib1g libexpat1 libssl3t64 libstdc++6 libatomic1 \
      $INTEL mesa-va-drivers libvulkan1 mesa-vulkan-drivers fontconfig-config fonts-dejavu-core >/dev/null \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --user-group --uid 1000 --home-dir /var/lib/protoflix --no-create-home --shell /usr/sbin/nologin protoflix \
 && install -d -o protoflix -g protoflix -m 0700 /var/lib/protoflix \
 && install -d -o root -g root -m 0755 /opt/protoflix/app
COPY --from=ffmpegs /${TARGETARCH} /usr/local/lib/protoflix/ffmpeg
COPY --from=build /out/protoflix /out/protoflix-engine /usr/local/bin/
COPY --from=web /src/web/dist /usr/share/protoflix/web
# AUTO_MIGRATE: an upgrade migrates the database at startup, after an
# automatic verified backup in /var/lib/protoflix/backups (ADR 0005).
# CONTAINER: the server knows its launcher and the app volume; it installs
# updates only when compose also sets PROTOFLIX_SELF_UPDATE (the updater runs).
ENV PROTOFLIX_HTTP_ADDR=0.0.0.0:8097 \
    PROTOFLIX_DATA_DIR=/var/lib/protoflix \
    PROTOFLIX_WEB_DIR=/usr/share/protoflix/web \
    PROTOFLIX_AUTO_MIGRATE=true \
    PROTOFLIX_CONTAINER=true
VOLUME ["/var/lib/protoflix", "/opt/protoflix/app"]
EXPOSE 8097
# Numeric, so that the updater reads the account from the image's configuration
# and gives the server's folder to it before the server starts (audit V1, 10.2).
# UID 1000 is the first user of most hosts: it moves to a system account (with
# ContainerUID in internal/updates) in the release AFTER the first one that
# carries this updater, never in the same one, or the old updater would start
# the server on a folder it cannot write.
USER 1000:1000
# Asks the running server (/livez), not just the binary (audit V1, 10.2).
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s CMD ["/usr/local/bin/protoflix", "health"]
ENTRYPOINT ["/usr/local/bin/protoflix"]
CMD ["launch"]
