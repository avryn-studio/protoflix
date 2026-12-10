#!/bin/sh
# Builds the decoders the Android apps may carry (ADR 0042): Media3's FFmpeg extension (audio), ProtoFlix's own
# video decoder in its place for video (video/: Media3 1.11 only has a stub), their Java part and libffmpegJNI.so, against the same pinned FFmpeg as the server (engine/ffmpeg, ADR 0041). LGPL only: no
# --enable-gpl, no --enable-nonfree, decoders only. Runs on Linux (the NDK does not build FFmpeg on Windows):
#
#   docker run --rm --cpus 2 --memory 2g -v "$PWD:/src" -w /src debian:13-slim sh apps/ffmpeg-audio/build.sh
#
# Writes apps/ffmpeg-audio/out/: java/ (Media3's sources, Apache 2.0) and jniLibs/<abi>/libffmpegJNI.so. Nothing in
# out/ is committed: the build makes it again from what is pinned here.
set -eu

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
# ProtoFlix's FFmpeg (ADR 0041): its version, fingerprint and key are read from the server's build, never copied, so
# a corrective version of FFmpeg reaches the apps with the server. Its filters and patches (HDR tones, VAAPI) are for
# the server's conversions: an audio decoder takes the same source without them.
ENGINE=$ROOT/engine/ffmpeg/build.sh
pinned() { sed -n "s/^$1=\([^ ]*\).*/\1/p" "$ENGINE" | head -n 1; }
FFMPEG_VERSION=$(pinned VERSION)
FFMPEG_SHA256=$(pinned SHA256)
FFMPEG_KEY=$(pinned KEY)
# A branch head instead of a release (engine/ffmpeg/build.sh, 2026-11-27): FFmpeg's forge archive of that commit,
# checked by its pinned sum only (FFmpeg signs only its releases).
FFMPEG_COMMIT=$(pinned FFMPEG_COMMIT)
[ -n "$FFMPEG_VERSION" ] && [ -n "$FFMPEG_SHA256" ] && [ -n "$FFMPEG_KEY" ] || { echo "cannot read the pinned FFmpeg in $ENGINE" >&2; exit 1; }
MEDIA3_VERSION=1.11.1
# Media3's sources (built and shipped) and the NDK (it compiles everything) are checked like FFmpeg: a tag moved or
# a file changed on the way stops the build. Fingerprints taken from the files first downloaded: Media3's on
# 2026-11-10, the NDK r27d's on 2026-12-10 (its SHA-1 first checked against the one its GitHub release publishes).
MEDIA3_SHA256=8fd245561097aad1e274c1cf8b60cc241e8df7b67e15c68b2983ad84e675cf88
NDK=android-ndk-r27d
NDK_SHA256=601246087a682d1944e1e16dd85bc6e49560fe8b6d61255be2829178c8ed15d9
# armeabi-v7a: Android TV boxes run a 32-bit system (the reference TV does).
ABIS="arm64-v8a armeabi-v7a x86_64"
MIN_API=26
# Every library is aligned on 16 KB pages, as Android 15+ phones in 16 KB mode require (cmake flags below).
# What phones lack, and what the extension reads: AC-3, E-AC-3, DTS (and DTS-HD core), TrueHD/MLP, FLAC, ALAC, and
# MPEG-1 Layer II (MP2, the sound of DVB recordings and of many DVDs): Media3 asks for FFmpeg's "mp3" decoder, which
# reads the layer of each frame and decodes Layer II as well.
# AAC: every set has a decoder, but some fail on 5.1 (a Xiaomi TV, 2026-11-20); the TV app tries FFmpeg's before
# asking the server to convert the sound.
AUDIO_DECODERS="ac3 eac3 dca mlp truehd flac alac mp3 aac"
# What phones lack in hardware, decoded in software up to 1080p (measured on the Pixel 9 Pro, ADR 0042): H.264 10 bits,
# HEVC on phones without it, MPEG-2, MPEG-4 Part 2, VC-1. The phone app declares them; the TV app does not.
VIDEO_DECODERS="h264 hevc mpeg2video mpeg4 vc1"
DECODERS="$AUDIO_DECODERS $VIDEO_DECODERS"

HERE=$ROOT/apps/ffmpeg-audio
WORK=${WORK:-/tmp/ffmpeg-audio}
OUT=$HERE/out
JOBS=$(nproc)
mkdir -p "$WORK"
cd "$WORK"

if command -v apt-get >/dev/null && ! command -v cmake >/dev/null; then
	apt-get update -qq >/dev/null
	DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates xz-utils unzip make cmake ninja-build python3 gpg gpgv pkg-config >/dev/null
fi

fetch() { [ -f "$2" ] || curl -fsSL --retry 5 --retry-all-errors --connect-timeout 60 -o "$2" "$1"; }

echo "==> FFmpeg $FFMPEG_VERSION"
if [ -n "$FFMPEG_COMMIT" ]; then
	TAR=ffmpeg-$FFMPEG_VERSION.tar.gz
	SOURCE_URL=https://code.ffmpeg.org/FFmpeg/FFmpeg/archive/$FFMPEG_COMMIT.tar.gz
	fetch "$SOURCE_URL" "$TAR"
	echo "$FFMPEG_SHA256  $TAR" | sha256sum -c - >/dev/null || { echo "unexpected fingerprint for $TAR" >&2; exit 1; }
else
	TAR=ffmpeg-$FFMPEG_VERSION.tar.xz
	SOURCE_URL=https://ffmpeg.org/releases/$TAR
	fetch "$SOURCE_URL" "$TAR"
	fetch "$SOURCE_URL.asc" "$TAR.asc"
	echo "$FFMPEG_SHA256  $TAR" | sha256sum -c - >/dev/null || { echo "unexpected fingerprint for $TAR" >&2; exit 1; }
	KEYRING=$(mktemp)
	gpg --dearmor <"$ROOT/engine/ffmpeg/ffmpeg-devel.asc" >"$KEYRING"
	gpgv --keyring "$KEYRING" --status-fd 1 "$TAR.asc" "$TAR" 2>/dev/null | grep -q "VALIDSIG $FFMPEG_KEY " ||
		{ rm -f "$KEYRING"; echo "bad signature on $TAR" >&2; exit 1; }
	rm -f "$KEYRING"
fi

echo "==> Media3 $MEDIA3_VERSION (decoder_ffmpeg)"
fetch "https://github.com/androidx/media/archive/refs/tags/$MEDIA3_VERSION.tar.gz" "media3-$MEDIA3_VERSION.tar.gz"
echo "$MEDIA3_SHA256  media3-$MEDIA3_VERSION.tar.gz" | sha256sum -c - >/dev/null || { echo "unexpected fingerprint for Media3 $MEDIA3_VERSION" >&2; exit 1; }
rm -rf "media-$MEDIA3_VERSION"
tar -xzf "media3-$MEDIA3_VERSION.tar.gz" "media-$MEDIA3_VERSION/libraries/decoder_ffmpeg"
EXT=$WORK/media-$MEDIA3_VERSION/libraries/decoder_ffmpeg
JNI=$EXT/src/main/jni

echo "==> NDK $NDK"
fetch "https://dl.google.com/android/repository/$NDK-linux.zip" "$NDK.zip"
echo "$NDK_SHA256  $NDK.zip" | sha256sum -c - >/dev/null || { echo "unexpected fingerprint for $NDK" >&2; exit 1; }
[ -d "$NDK" ] || unzip -q "$NDK.zip"
NDK_PATH=$WORK/$NDK

rm -rf "$JNI/ffmpeg"
if [ -n "$FFMPEG_COMMIT" ]; then
	rm -rf ffmpeg
	tar -xzf "$TAR"
	mv ffmpeg "$JNI/ffmpeg"
	# A git tree has no VERSION file: FFmpeg would take the name of its next release.
	echo "$FFMPEG_VERSION" >"$JNI/ffmpeg/VERSION"
else
	tar -xJf "$TAR"
	mv "ffmpeg-$FFMPEG_VERSION" "$JNI/ffmpeg"
fi

# Media3's script was written for FFmpeg 6: FFmpeg 8 has no postproc library left to disable.
sed -i 's/--disable-postproc//' "$JNI/build_ffmpeg.sh"

echo "==> FFmpeg for $ABIS (LGPL, decoders: $DECODERS)"
# Media3's own script, as its README says: it builds FFmpeg static for each ABI into jni/ffmpeg/android-libs.
bash "$JNI/build_ffmpeg.sh" "$EXT/src/main" "$NDK_PATH" linux-x86_64 "$MIN_API" $DECODERS >"$WORK/ffmpeg.log" 2>&1 ||
	{ tail -40 "$WORK/ffmpeg.log" >&2; exit 1; }

# ProtoFlix's video decoder goes into the same library, against the same static FFmpeg.
cp "$HERE/video/ffmpeg_video_jni.cc" "$JNI/"
grep -q ffmpeg_video_jni.cc "$JNI/CMakeLists.txt" || sed -i "s/ffmpeg_jni.cc)/ffmpeg_jni.cc ffmpeg_video_jni.cc)/" "$JNI/CMakeLists.txt"
grep -q ffmpeg_video_jni.cc "$JNI/CMakeLists.txt" || { echo "cannot add the video decoder to $JNI/CMakeLists.txt" >&2; exit 1; }

rm -rf "$OUT"
mkdir -p "$OUT/jniLibs" "$OUT/java"
for ABI in $ABIS; do
	echo "==> libffmpegJNI.so $ABI"
	B=$WORK/jni-$ABI
	rm -rf "$B"
	cmake -S "$JNI" -B "$B" -G Ninja -DCMAKE_BUILD_TYPE=Release \
		-DCMAKE_TOOLCHAIN_FILE="$NDK_PATH/build/cmake/android.toolchain.cmake" -DANDROID_ABI="$ABI" \
		-DANDROID_PLATFORM="android-$MIN_API" \
		-DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON -DCMAKE_SHARED_LINKER_FLAGS="-Wl,-z,max-page-size=16384" \
		>"$WORK/cmake-$ABI.log" 2>&1 || { tail -30 "$WORK/cmake-$ABI.log" >&2; exit 1; }
	cmake --build "$B" -j "$JOBS" >>"$WORK/cmake-$ABI.log" 2>&1 || { tail -30 "$WORK/cmake-$ABI.log" >&2; exit 1; }
	mkdir -p "$OUT/jniLibs/$ABI"
	"$NDK_PATH/toolchains/llvm/prebuilt/linux-x86_64/bin/llvm-strip" -o "$OUT/jniLibs/$ABI/libffmpegJNI.so" "$(find "$B" -name libffmpegJNI.so | head -1)"
done
cp -r "$EXT/src/main/java/." "$OUT/java/"
# Ours in place of Media3's stub renderer, which Media3 loads by that name.
cp "$HERE/video/ExperimentalFfmpegVideoRenderer.java" "$HERE/video/FfmpegVideoDecoder.java" "$OUT/java/androidx/media3/decoder/ffmpeg/"
# The licences that go with what is carried: FFmpeg's (LGPL 2.1 or later) and Media3's (Apache 2.0).
# They also go in the app, for its Licences screen (assets/licenses).
mkdir -p "$OUT/assets/licenses"
cp "$JNI/ffmpeg/COPYING.LGPLv2.1" "$OUT/assets/licenses/ffmpeg.txt"
printf 'FFmpeg %s (LGPL 2.1 or later), the same as the ProtoFlix server (ADR 0041), built with --disable-everything and the decoders %s.\nSources: %s; build: apps/ffmpeg-audio/build.sh in the ProtoFlix repository.\n' \
	"$FFMPEG_VERSION" "$DECODERS" "$SOURCE_URL" >"$OUT/assets/licenses/ffmpeg-build.txt"
ls -la "$OUT"/jniLibs/*
echo "==> done"
