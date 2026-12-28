#!/bin/sh
# Publishes a release of the server (ADR 0027, "Publication"), from the last
# commit: packages, the container image as static files, the signed manifest.
#
#   sh deploy/package/publish.sh 0.2.0            # build, sign, then send
#   PUBLISH_DRY=1 sh deploy/package/publish.sh 0.2.0   # build and sign only: dist/site
#
# Needs git, Docker (with buildx), Go and ssh. Reads, outside the repository:
#   $PROTOFLIX_KEYS/versions.key   the release key, certified by the root (keys.json)
#   $PROTOFLIX_KEYS/../updates/keys.json   the root-signed list naming it
# and never prints them. Release notes: $PUBLISH_NOTES (a file), optional.
#
# The order of the upload matters: files first, the manifests and tags of
# the image next, latest.json last, so that no server sees a release whose
# files are not there yet.
set -eu
export MSYS_NO_PATHCONV=1

VERSION=${1:?usage: publish.sh <version>}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
KEYS=${PROTOFLIX_KEYS:-$HOME/.protoflix/official-repo/keys}
LIST=${PROTOFLIX_KEYS_LIST:-$KEYS/../updates/keys.json}
SITE_URL=https://updates.protoflix.club
CHANNEL=stable
IMAGE_REF=updates.protoflix.club/protoflix
# Where to send, outside the repository (audit V1, 10.5): $PUBLISH_HOST and $PUBLISH_SSH_KEY,
# or ~/.protoflix/publish.env setting them.
[ -f "$HOME/.protoflix/publish.env" ] && . "$HOME/.protoflix/publish.env"
HOST=${PUBLISH_HOST:?set PUBLISH_HOST (user@host), or write it in ~/.protoflix/publish.env}
SSH_KEY=${PUBLISH_SSH_KEY:?set PUBLISH_SSH_KEY (the ssh key file), or write it in ~/.protoflix/publish.env}
REMOTE=/srv/protoflix-updates

host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }

[ -f "$KEYS/versions.key" ] || { echo "no release key at $KEYS/versions.key" >&2; exit 1; }
[ -f "$LIST" ] || { echo "no key list at $LIST" >&2; exit 1; }
case $VERSION in *[!0-9.a-z-]*|"") echo "bad version $VERSION" >&2; exit 1 ;; esac
if [ -n "$(git -C "$(host "$ROOT")" status --porcelain -- server web deploy engine)" ]; then
	echo "note: uncommitted changes are not in the release (it is built from HEAD)" >&2
fi

# A published server fetches posters and records by itself (ADR 0074): without
# the project's key, everyone would be asked for one.
if [ -z "$(sh "$ROOT/deploy/package/tmdb-key.sh")" ] && [ "${PUBLISH_WITHOUT_TMDB:-0}" != 1 ]; then
	echo "no TMDB key in ~/.protoflix/tmdb.key (PUBLISH_WITHOUT_TMDB=1 to publish without)" >&2
	exit 1
fi

# 0. The image's bases are pinned; a release is not built on ones that missed a fix.
sh "$ROOT/deploy/docker/base-images.sh" check

# 1. Packages: .deb and .tar.gz, amd64 and arm64, and the FFmpeg sources.
PROTOFLIX_UPDATE_URL=$SITE_URL/$CHANNEL/latest.json PROTOFLIX_UPDATE_KEYS= \
	sh "$ROOT/deploy/package/build.sh" "$VERSION" amd64 arm64
# The Windows setup program, when its FFmpeg is there (ADR 0075). Without it, the
# release is Linux only, as before, and Windows servers are offered nothing.
WINDOWS_FILES=
if [ -n "${PROTOFLIX_WINDOWS_FFMPEG:-}" ]; then
	PROTOFLIX_UPDATE_URL=$SITE_URL/$CHANNEL/latest.json PROTOFLIX_UPDATE_KEYS= PROTOFLIX_WINDOWS_TRIAL= \
		sh "$ROOT/deploy/package/build-windows.sh" "$VERSION"
	WINDOWS_FILES="protoflix-$VERSION-windows-amd64-setup.exe protoflix-$VERSION-windows-ffmpeg-sources.tar"
	for f in $WINDOWS_FILES; do
		[ -f "$ROOT/dist/$f" ] || { echo "$f is missing: not published" >&2; exit 1; }
	done
elif [ -f "$ROOT/dist/protoflix-$VERSION-windows-amd64-setup.exe" ]; then
	# One left by a trial would enter the signed list.
	echo "dist holds a Windows setup program of $VERSION: remove it, or set PROTOFLIX_WINDOWS_FFMPEG" >&2
	exit 1
fi

PUB=$ROOT/dist/.publish
rm -rf "$PUB"
mkdir -p "$PUB/src" "$PUB/ffmpegs" "$PUB/site/$CHANNEL/$VERSION"
git -C "$(host "$ROOT")" archive HEAD | tar -x -C "$PUB/src"
COMMIT=$(git -C "$(host "$ROOT")" rev-parse --short HEAD)

# 2. The image, both architectures, with the packages' FFmpeg (cached).
for ARCH in amd64 arm64; do
	PROTOFLIX_FFMPEG_CACHE="$ROOT/dist/.ffmpeg-cache" sh "$PUB/src/deploy/package/ffmpeg.sh" "$PUB/src" "$ARCH" "$PUB/ffmpeg-$ARCH"
	cp -r "$PUB/ffmpeg-$ARCH/ffmpeg" "$PUB/ffmpegs/$ARCH"
done
echo "==> image"
TMDB_FILE=$PUB/tmdb.key
(umask 077 && sh "$ROOT/deploy/package/tmdb-key.sh" >"$TMDB_FILE")
trap 'rm -f "$TMDB_FILE"' EXIT
docker buildx build --platform linux/amd64,linux/arm64 --provenance=false \
	--build-context ffmpegs="$(host "$PUB/ffmpegs")" \
	--secret id=tmdb,src="$(host "$PUB")/tmdb.key" \
	--build-arg VERSION="$VERSION" --build-arg COMMIT="$COMMIT" \
	--build-arg UPDATE_URL="$SITE_URL/$CHANNEL/latest.json" \
	--label org.opencontainers.image.version="$VERSION" \
	-f "$(host "$PUB/src")/deploy/docker/Dockerfile" \
	--output type=oci,dest="$(host "$PUB")/image.tar" "$(host "$PUB/src")"

cd "$PUB/src/server"
REL="go run ./cmd/protoflix-release"
$REL image -oci "$(host "$PUB")/image.tar" -o "$(host "$PUB/site")" -tags "$VERSION,latest" -digests "$(host "$PUB")/digests.json"

# 3. Files of the release, the list of keys, the signed manifest.
for f in "protoflix_${VERSION}_amd64.deb" "protoflix_${VERSION}_arm64.deb" \
	"protoflix-$VERSION-linux-amd64.tar.gz" "protoflix-$VERSION-linux-arm64.tar.gz" "protoflix-$VERSION-ffmpeg-sources.tar"; do
	cp "$ROOT/dist/$f" "$PUB/site/$CHANNEL/$VERSION/"
done
for f in $WINDOWS_FILES; do
	cp "$ROOT/dist/$f" "$PUB/site/$CHANNEL/$VERSION/"
done
cp "$LIST" "$PUB/site/$CHANNEL/keys.json"
# For hand downloads (audit V1, 8.1): the compose file of this version, and SHA256SUMS signed by
# the release key, checked against deploy/package/release-key.pem (docs/operations/installation.md).
cp "$PUB/src/deploy/docker/compose.yaml" "$PUB/site/$CHANNEL/$VERSION/compose.yaml"
(cd "$PUB/src/server" && go run ./cmd/protoflix-release sums -key "$(host "$KEYS")/versions.key" 	-o "$(host "$PUB/site/$CHANNEL/$VERSION")/SHA256SUMS" 	$(for f in "$PUB/site/$CHANNEL/$VERSION"/*; do printf '%s ' "$(host "$(dirname "$f")")/$(basename "$f")"; done))
NOTES=""
[ -n "${PUBLISH_NOTES:-}" ] && NOTES="-notes $(host "$(dirname "$PUBLISH_NOTES")")/$(basename "$PUBLISH_NOTES")"
# shellcheck disable=SC2086
$REL manifest -key "$(host "$KEYS")/versions.key" -version "$VERSION" -base-url "$SITE_URL/$CHANNEL/$VERSION" \
	-dist "$(host "$ROOT/dist")" -images "$(host "$PUB")/digests.json" -image-ref "$IMAGE_REF" $NOTES \
	-o "$(host "$PUB/site/$CHANNEL")/latest.json"
cd "$ROOT"

if [ -n "${PUBLISH_DRY:-}" ]; then
	echo "dry run: $PUB/site"
	exit 0
fi

# 4. Send: blobs and packages, then image manifests and tags, then latest.json.
echo "==> envoi vers $HOST:$REMOTE"
send() { # <paths under site>, written as the site's own account
	tar -C "$PUB/site" -cf - "$@" | ssh -i "$SSH_KEY" "$HOST" "sudo -u protoflix-updates tar --no-same-owner -x -C $REMOTE"
}
send v2/protoflix/blobs "$CHANNEL/$VERSION"
send v2/protoflix/manifests "$CHANNEL/keys.json"
send "$CHANNEL/latest.json" "$CHANNEL/latest.json.sig"

# 5. Check from outside, as a server would.
curl -fsS "$SITE_URL/$CHANNEL/latest.json" | grep -q "\"version\": \"$VERSION\"" && echo "published: $VERSION"

# 6. The FFmpeg watch on the same server (protoflix-ffmpeg-watch.timer, audit V1 12.3): the pins and
# scripts of this version, and the libraries this release carries. Skipped where it is not installed.
if ssh -i "$SSH_KEY" "$HOST" "test -d /srv/protoflix-watch/protoflix"; then
	git archive HEAD engine/ffmpeg/watch.sh engine/ffmpeg/watch-run.sh engine/ffmpeg/watch-mail.sh engine/ffmpeg/build.sh apps/ffmpeg-audio/build.sh |
		ssh -i "$SSH_KEY" "$HOST" "sudo -u protoflix-updates tar --no-same-owner -x -C /srv/protoflix-watch/protoflix && sudo -u protoflix-updates tar -xzOf $REMOTE/$CHANNEL/$VERSION/protoflix-$VERSION-linux-amd64.tar.gz protoflix-$VERSION-linux-amd64/ffmpeg/BUNDLED.txt | sudo -u protoflix-updates tee /srv/protoflix-watch/BUNDLED.txt > /dev/null" &&
		echo "watch: pins of $VERSION"
fi
