#!/bin/sh
# Builds the FFmpeg carried by the packages (engine/ffmpeg, ADR 0041) for one
# architecture, on Debian 12: the oldest glibc served. Kept in a cache named
# after engine/ffmpeg's contents, so a release rebuilds it only when it changed.
#
#   sh deploy/package/ffmpeg.sh <src tree> <arch> <out folder>
#
# Heavy: the build is capped (CPU share, 6 cores at most, nice).
#
# arm64 is cross-compiled in an amd64 container (Debian multiarch, CROSS in
# build.sh): emulated, the same build took over an hour. Its programs are not
# run here; the server's own startup tests try them on the machine.
set -eu
export MSYS_NO_PATHCONV=1
SRC=${1:?usage: ffmpeg.sh <src> <arch> <out>}
ARCH=${2:?usage: ffmpeg.sh <src> <arch> <out>}
OUT=${3:?usage: ffmpeg.sh <src> <arch> <out>}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }

KEY=$(cd "$SRC/engine/ffmpeg" && find . -type f ! -path './bench/*' ! -path './fuzz/*' ! -name watch.sh ! -name '*.md' | LC_ALL=C sort | xargs cat | sha256sum | cut -c1-16)
CACHE=${PROTOFLIX_FFMPEG_CACHE:-$ROOT/dist/.ffmpeg-cache}
IMAGE=$(sh "$SRC/deploy/docker/base-images.sh" ref debian:12) # by digest, as the Dockerfile
mkdir -p "$CACHE/download" "$OUT"
LIBS="libx265-dev libzimg-dev libva-dev libdrm-dev libmp3lame-dev libvorbis-dev libssl-dev zlib1g-dev libass-dev"
PLATFORM=$ARCH
CROSS=""
MULTIARCH=":"
TOOLS="build-essential nasm"
case $ARCH in
amd64) ;;
arm64)
	PLATFORM=amd64
	CROSS=aarch64-linux-gnu
	MULTIARCH="dpkg --add-architecture arm64"
	# pkgconf:arm64 gives aarch64-linux-gnu-pkg-config, without which configure
	# finds no library by pkg-config (dav1d, 2026-11-24).
	TOOLS="build-essential crossbuild-essential-arm64 pkgconf:arm64"
	LIBS=$(for l in $LIBS; do printf '%s:arm64 ' "$l"; done)
	;;
*) echo "architecture inconnue : $ARCH" >&2; exit 1 ;;
esac
if [ ! -f "$CACHE/$KEY-$ARCH.tar" ]; then
	echo "==> FFmpeg $ARCH (Debian 12, quelques minutes)"
	docker run --rm --platform "linux/$PLATFORM" --cpus=6 --cpu-shares=128 -e CROSS="$CROSS" \
		-v "$(host "$SRC/engine/ffmpeg"):/ffmpeg:ro" -v "$(host "$CACHE"):/cache" -v "$(host "$CACHE/download"):/download" "$IMAGE" sh -c "
		set -e
		$MULTIARCH
		apt-get update -qq && apt-get install -y -qq --no-install-recommends \
			$TOOLS pkg-config curl ca-certificates xz-utils bzip2 gnupg gpgv patch patchelf cmake meson ninja-build clang glslang-tools file binutils \
			$LIBS >/dev/null
		mkdir -p /work && cp /download/ffmpeg-* /download/chromaprint-* /download/dav1d-* /download/x264-* /download/nv-codec-headers-* /download/Vulkan-Headers-* /work/ 2>/dev/null || true
		DESTDIR=/root-ffmpeg JOBS=6 nice -n 15 sh /ffmpeg/build.sh /work /opt/ffmpeg >/dev/null
		(cd /work && cp \$(cat SOURCES) /download/)
		VA_DEPS=/work/deps sh /ffmpeg/bundle.sh /root-ffmpeg/opt/ffmpeg /bundle
		mkdir -p /pack/sources && (cd /work && cp \$(cat SOURCES) /pack/sources/)
		mv /bundle /pack/ffmpeg
		tar -C /pack -cf /cache/$KEY-$ARCH.tar ffmpeg sources"
fi
tar -C "$OUT" -xf "$CACHE/$KEY-$ARCH.tar"
echo "FFmpeg $ARCH : $(head -1 "$OUT/ffmpeg/BUNDLED.txt")"
