#!/bin/sh
# Builds libpfaway.so, the apps' way home through the boxes (ADR 0067), for the ABIs the TV and the phone ship
# (and x86_64 for the emulator; ABIS="arm64-v8a" builds one):
# server/cmd/libpfaway, in Go, with the NDK's clang for cgo (JNI). Writes apps/away/out/jniLibs/<abi>/libpfaway.so,
# which the core module packs. Needs Go and the NDK (ANDROID_NDK_HOME, or the newest under the SDK).
# Runs on Linux, macOS, and Windows' Git Bash.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
SDK=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
if [ -z "${ANDROID_NDK_HOME:-}" ]; then
	for d in "$SDK" "$HOME/Android/Sdk" /c/Android/Sdk "$HOME/Library/Android/sdk"; do
		if [ -n "$d" ] && [ -d "$d/ndk" ]; then
			ANDROID_NDK_HOME="$d/ndk/$(ls "$d/ndk" | sort -V | tail -1)"
			break
		fi
	done
fi
[ -d "${ANDROID_NDK_HOME:-}" ] || { echo "NDK not found: set ANDROID_NDK_HOME" >&2; exit 1; }
case "$(uname -s)" in
	Linux) HOST=linux-x86_64 ;;
	Darwin) HOST=darwin-x86_64 ;;
	*) HOST=windows-x86_64 ;;
esac
BIN="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$HOST/bin"
EXT=""
[ "$HOST" = windows-x86_64 ] && EXT=".cmd"
API=26
OUT="$HERE/out/jniLibs"
mkdir -p "$OUT"
for ABI in ${ABIS:-arm64-v8a armeabi-v7a x86_64}; do
	case $ABI in
		arm64-v8a) GOARCH=arm64; GOARM=; CC="$BIN/aarch64-linux-android$API-clang$EXT" ;;
		armeabi-v7a) GOARCH=arm; GOARM=7; CC="$BIN/armv7a-linux-androideabi$API-clang$EXT" ;;
		x86_64) GOARCH=amd64; GOARM=; CC="$BIN/x86_64-linux-android$API-clang$EXT" ;; # the emulator; release builds leave it out
	esac
	mkdir -p "$OUT/$ABI"
	(cd "$ROOT/server" && CGO_ENABLED=1 GOOS=android GOARCH=$GOARCH GOARM=$GOARM CC="$CC" \
		go build -trimpath -buildmode=c-shared -ldflags "-s -w" -o "$OUT/$ABI/libpfaway.so" ./cmd/libpfaway)
	rm -f "$OUT/$ABI/libpfaway.h"
done
ls -la "$OUT"/*/libpfaway.so
