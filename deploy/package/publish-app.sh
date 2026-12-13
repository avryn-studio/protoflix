#!/bin/sh
# Publishes one app on the channel (ADR 0063), without a release of the server: servers whose updates
# are on take it, check it, and hand it to their devices.
#
#   sh deploy/package/publish-app.sh tv apps/tv/build/outputs/apk/release 1.1.0
#   sh deploy/package/publish-app.sh mobile apps/mobile-android/build/outputs/apk/release 1.1.0
#   PUBLISH_DRY=1 sh deploy/package/publish-app.sh tv <dir> 1.1.0   # sign only: dist/.publish-app/site
#
# <dir> holds the signed release APK and its output-metadata.json, built from a clean copy with the
# FFmpeg audio decoders (docs/mobile/plan.md). The last argument is the oldest server version the
# build works with: a server older than that shows it, and does not take it.
#
# Needs Go, curl, ssh and node. Reads, outside the repository, $PROTOFLIX_KEYS/versions.key (never
# printed), and the host from $PUBLISH_HOST / $PUBLISH_SSH_KEY or ~/.protoflix/publish.env.
# Order of the upload: the APK first, the manifest and its signature last, so that no server sees a
# build whose file is not there yet. Then the APK goes to the site's files, and site/src/data/apps.json
# is updated: publish the site after (docs/operations/site.md).
set -eu
export MSYS_NO_PATHCONV=1

APP=${1:?usage: publish-app.sh <tv|mobile> <apk dir> <min server version>}
DIR=${2:?usage: publish-app.sh <tv|mobile> <apk dir> <min server version>}
MIN=${3:?usage: publish-app.sh <tv|mobile> <apk dir> <min server version>}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
KEYS=${PROTOFLIX_KEYS:-$HOME/.protoflix/official-repo/keys}
SITE_URL=https://updates.protoflix.club
CHANNEL=stable
REMOTE=/srv/protoflix-updates
FILES=/srv/protoflix-files/applications

case $APP in
tv) PLATFORM=android-tv; APK=tv-release.apk ;;
mobile) PLATFORM=android-mobile; APK=mobile-android-release.apk ;;
*) echo "the app is tv or mobile" >&2; exit 1 ;;
esac
case $MIN in *[!0-9.a-z-]*|"") echo "bad server version $MIN" >&2; exit 1 ;; esac
[ -f "$DIR/$APK" ] || { echo "no $APK in $DIR" >&2; exit 1; }
[ -f "$DIR/output-metadata.json" ] || { echo "no output-metadata.json in $DIR" >&2; exit 1; }
[ -f "$KEYS/versions.key" ] || { echo "no release key at $KEYS/versions.key" >&2; exit 1; }
if [ -z "${PUBLISH_DRY:-}" ]; then
	[ -f "$HOME/.protoflix/publish.env" ] && . "$HOME/.protoflix/publish.env"
	HOST=${PUBLISH_HOST:?set PUBLISH_HOST (user@host), or write it in ~/.protoflix/publish.env}
	SSH_KEY=${PUBLISH_SSH_KEY:?set PUBLISH_SSH_KEY (the ssh key file), or write it in ~/.protoflix/publish.env}
fi

host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }
DIR=$(host "$DIR")

# The apps carry FFmpeg's audio decoders (ADR 0042), as build.sh requires.
unzip -l "$DIR/$APK" 2>/dev/null | grep -q "lib/arm64-v8a/libffmpegJNI.so" ||
	{ echo "$APK has no FFmpeg audio decoders: run apps/ffmpeg-audio/build.sh, then build it again" >&2; exit 1; }
# And the way home through the boxes (ADR 0067), built apart as well.
unzip -l "$DIR/$APK" 2>/dev/null | grep -q "lib/arm64-v8a/libpfaway.so" ||
	{ echo "$APK cannot reach its server away from home: run apps/away/build.sh, then build it again" >&2; exit 1; }

CODE=$(node -e 'const m=require(process.argv[1]);process.stdout.write(String(m.elements[0].versionCode))' "$DIR/output-metadata.json")
NAME=$(node -e 'const m=require(process.argv[1]);process.stdout.write(m.elements[0].versionName)' "$DIR/output-metadata.json")
case $CODE in *[!0-9]*|"") echo "no versionCode in output-metadata.json" >&2; exit 1 ;; esac
case $NAME in *[!0-9.a-z-]*|"") echo "bad versionName $NAME" >&2; exit 1 ;; esac
FILE=ProtoFlix-$APP-$NAME.apk

PUB=$ROOT/dist/.publish-app
rm -rf "$PUB"
mkdir -p "$PUB/site/$CHANNEL/apps/$PLATFORM/$CODE"
cp "$DIR/$APK" "$PUB/site/$CHANNEL/apps/$PLATFORM/$CODE/$FILE"

# The build on the channel now, if any: the new one must be newer (the servers would not take it).
PREV=""
if curl -fsS -o "$PUB/previous.json" "$SITE_URL/$CHANNEL/apps/$PLATFORM.json" 2>/dev/null; then
	PREV="-previous $(host "$PUB")/previous.json"
fi

# Signed with the release key, after checking that the APK is signed by the app's own certificate.
cd "$ROOT/server"
# shellcheck disable=SC2086
go run ./cmd/protoflix-release app-manifest -key "$(host "$KEYS")/versions.key" -platform "$PLATFORM" \
	-apk "$(host "$PUB/site/$CHANNEL/apps/$PLATFORM/$CODE")/$FILE" -metadata "$DIR/output-metadata.json" \
	-min-server "$MIN" -base-url "$SITE_URL/$CHANNEL/apps/$PLATFORM/$CODE" $PREV ${PUBLISH_NOTES:+-notes "$PUBLISH_NOTES"} \
	-o "$(host "$PUB/site/$CHANNEL/apps")/$PLATFORM.json"
cd "$ROOT"

if [ -n "${PUBLISH_DRY:-}" ]; then
	echo "dry run: $PUB/site"
	exit 0
fi

# Send: the APK, then the manifest and its signature.
echo "==> envoi vers $HOST:$REMOTE"
send() { tar -C "$PUB/site" -cf - "$@" | ssh -i "$SSH_KEY" "$HOST" "sudo -u protoflix-updates tar --no-same-owner -x -C $REMOTE"; }
send "$CHANNEL/apps/$PLATFORM/$CODE"
send "$CHANNEL/apps/$PLATFORM.json" "$CHANNEL/apps/$PLATFORM.json.sig"
curl -fsS "$SITE_URL/$CHANNEL/apps/$PLATFORM.json" | grep -q "\"version_code\": $CODE," && echo "published: $PLATFORM $NAME ($CODE)"

# The download page: the file beside the others, then apps.json. The site itself is published apart.
ssh -i "$SSH_KEY" "$HOST" "sudo -u protoflix-updates tee $FILES/$FILE.part > /dev/null && sudo -u protoflix-updates mv $FILES/$FILE.part $FILES/$FILE" <"$PUB/site/$CHANNEL/apps/$PLATFORM/$CODE/$FILE"
node - "$ROOT/site/src/data/apps.json" "$APP" "$FILE" "$NAME" "$PUB/site/$CHANNEL/apps/$PLATFORM.json" <<'EOF'
const fs = require('fs')
const [file, id, apk, version, manifest] = process.argv.slice(2)
const data = JSON.parse(fs.readFileSync(file, 'utf8'))
const m = JSON.parse(fs.readFileSync(manifest, 'utf8'))
const app = data.apps.find((a) => a.id === id)
if (!app) throw new Error(`no app ${id} in ${file}`)
if (app.cert !== m.signer_sha256) throw new Error(`certificate ${m.signer_sha256} is not the page's ${app.cert}`)
Object.assign(app, { file: apk, url: `/fichiers/applications/${apk}`, version, size: m.apk.size, sha256: m.apk.sha256 })
data.built = new Date().toISOString().slice(0, 10)
fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
EOF
echo "site/src/data/apps.json: $APP $NAME — publish the site (docs/operations/site.md)"
