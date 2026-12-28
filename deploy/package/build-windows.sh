#!/bin/sh
# Builds the Windows setup program (ADR 0075), unsigned unless told how to sign:
#   dist/protoflix-<version>-windows-amd64-setup.exe
#
#   sh deploy/package/build.sh 1.5.0 amd64
#   PROTOFLIX_WINDOWS_FFMPEG=/c/pfwin/out sh deploy/package/build-windows.sh 1.5.0
#
# Run in Git Bash, on Windows or not, with Go. The web interface and the apps are
# those of dist/protoflix-<version>-linux-amd64.tar.gz: the same files, built once.
#
# PROTOFLIX_WINDOWS_FFMPEG  what engine/ffmpeg/build-windows.sh installed. Its
#                           sources, in <folder>/sources, are packed beside: the
#                           GPL asks for them, and publish.sh refuses without.
# PROTOFLIX_SIGNTOOL        a command that signs the files given to it (Authenticode).
#                           It also stamps the time, or signatures end with the
#                           certificate: 'signtool sign /fd sha256 /tr <url> /td sha256 /a'
# PROTOFLIX_WINDOWS_TRIAL   1: from the working tree and not the last commit, with the
#                           web and the apps of the archive PROTOFLIX_WINDOWS_WEB names.
#                           Never to be given out.
set -eu
export MSYS_NO_PATHCONV=1
VERSION=${1:?usage: build-windows.sh <version>}
FFMPEG=${PROTOFLIX_WINDOWS_FFMPEG:?PROTOFLIX_WINDOWS_FFMPEG: the folder engine/ffmpeg/build-windows.sh installed}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }

TARBALL=$ROOT/dist/protoflix-$VERSION-linux-amd64.tar.gz
TRIAL=${PROTOFLIX_WINDOWS_TRIAL:-}
[ "$TRIAL" = 1 ] && TARBALL=${PROTOFLIX_WINDOWS_WEB:-$TARBALL}
[ -f "$TARBALL" ] || { echo "$TARBALL is missing: run build.sh $VERSION amd64 first" >&2; exit 1; }
for f in ffmpeg ffprobe; do
	[ -f "$FFMPEG/bin/$f.exe" ] || { echo "$FFMPEG/bin/$f.exe is missing" >&2; exit 1; }
done

WORK=$ROOT/dist/.work-windows
rm -rf "$WORK"
mkdir -p "$WORK/src" "$WORK/linux" "$WORK/app/ffmpeg/bin"
trap 'rm -rf "$WORK"; rm -f "$ROOT"/server/cmd/protoflix*/rsrc_windows_amd64.syso' EXIT
COMMIT=$(git -C "$(host "$ROOT")" rev-parse --short HEAD)
if [ "$TRIAL" = 1 ]; then
	SRC=$ROOT
	COMMIT=$COMMIT-trial
else
	git -C "$(host "$ROOT")" archive HEAD server | tar -x -C "$WORK/src"
	SRC=$WORK/src
fi

echo "==> web and apps"
tar -xzf "$TARBALL" -C "$WORK/linux" --strip-components=1 --wildcards '*/web' '*/clients'
mv "$WORK/linux/web" "$WORK/linux/clients" "$WORK/app/"
cp "$FFMPEG/bin/ffmpeg.exe" "$FFMPEG/bin/ffprobe.exe" "$WORK/app/ffmpeg/bin/"

echo "==> server"
TMDB_KEY=$(sh "$ROOT/deploy/package/tmdb-key.sh")
[ "$TRIAL" = 1 ] && TMDB_KEY= # a trial carries no key
B=protoflix/server/internal/platform/buildinfo
build() { # <command> <output> <what Windows says it is> [linker flags]
	(cd "$SRC/server" && go run ./cmd/protoflix-release windows-resources -version "$VERSION" -about "$3" \
		-icon "$(host "$WORK/app")/protoflix.ico" -o "cmd/$1/rsrc_windows_amd64.syso")
	(cd "$SRC/server" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOFLAGS=-buildvcs=false go build -p 2 -trimpath \
		-ldflags "-s -w ${4:-} -X $B.Version=$VERSION -X $B.UpdateKeys=${PROTOFLIX_UPDATE_KEYS:-} -X $B.UpdateURL=${PROTOFLIX_UPDATE_URL:-} -X $B.UpdateAllowLocal=${PROTOFLIX_UPDATE_ALLOW_LOCAL:-} -X $B.Commit=$COMMIT -X $B.TMDBKey=$TMDB_KEY" \
		-o "$(host "$WORK/app")/$2" "./cmd/$1")
}
build protoflix protoflix.exe "ProtoFlix"
build protoflix-engine protoflix-engine.exe "ProtoFlix engine" # what starts the engines in their container
# A program with a window: none of the console.
build protoflix-setup uninstall.exe "ProtoFlix" "-H windowsgui"
build protoflix-tray protoflix-tray.exe "ProtoFlix" "-H windowsgui"

sign() {
	[ -n "${PROTOFLIX_SIGNTOOL:-}" ] || return 0
	# shellcheck disable=SC2086
	$PROTOFLIX_SIGNTOOL "$@"
}
sign "$(host "$WORK/app")/protoflix.exe" "$(host "$WORK/app")/protoflix-engine.exe" "$(host "$WORK/app")/uninstall.exe" "$(host "$WORK/app")/protoflix-tray.exe" "$(host "$WORK/app")/ffmpeg/bin/ffmpeg.exe" "$(host "$WORK/app")/ffmpeg/bin/ffprobe.exe"

echo "==> setup"
SETUP=protoflix-$VERSION-windows-amd64-setup.exe
# The stub is taken unsigned: a signature covers the whole file, and one in the
# middle of it would mean nothing.
build protoflix-setup ../stub.exe "ProtoFlix" "-H windowsgui"
(cd "$SRC/server" && go run ./cmd/protoflix-release windows-setup -stub "$(host "$WORK")/stub.exe" -dir "$(host "$WORK/app")" -o "$(host "$ROOT/dist")/$SETUP")
sign "$(host "$ROOT/dist")/$SETUP"
[ -n "${PROTOFLIX_SIGNTOOL:-}" ] || echo "note: $SETUP is not signed (PROTOFLIX_SIGNTOOL), Windows will warn about it" >&2
if [ -d "$FFMPEG/sources" ]; then
	tar -C "$FFMPEG/sources" -cf "$ROOT/dist/protoflix-$VERSION-windows-ffmpeg-sources.tar" .
else
	echo "note: no $FFMPEG/sources: this setup program cannot be given out (GPL)" >&2
fi
ls -la "$ROOT/dist/$SETUP"
