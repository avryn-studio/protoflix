#!/bin/sh
# Signs the published manifest again, the release unchanged, with a new expiry
# date (audit V1, 8.1): servers believe a newer version only from a manifest
# within its date (updates.ManifestLife, 30 days). The computer that holds the
# release key runs it each week (renew-manifest-task.ps1 registers the task);
# pfclub mails the owners when the manifest is a week from expiring.
#
#   sh deploy/package/renew-manifest.sh
#
# Reads $PROTOFLIX_KEYS/versions.key, never prints it. Fetches latest.json and
# its signature from the site, checks them with the key, signs again, sends
# both back in one go. The apps' manifests (ADR 0063, apps/<platform>.json)
# are renewed the same way, those that are published.
set -eu
export MSYS_NO_PATHCONV=1

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
KEYS=${PROTOFLIX_KEYS:-$HOME/.protoflix/official-repo/keys}
SITE_URL=https://updates.protoflix.club
CHANNEL=stable
# Where to send, outside the repository (audit V1, 10.5): $PUBLISH_HOST and $PUBLISH_SSH_KEY,
# or ~/.protoflix/publish.env setting them.
[ -f "$HOME/.protoflix/publish.env" ] && . "$HOME/.protoflix/publish.env"
HOST=${PUBLISH_HOST:?set PUBLISH_HOST (user@host), or write it in ~/.protoflix/publish.env}
SSH_KEY=${PUBLISH_SSH_KEY:?set PUBLISH_SSH_KEY (the ssh key file), or write it in ~/.protoflix/publish.env}
REMOTE=/srv/protoflix-updates

host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }

[ -f "$KEYS/versions.key" ] || { echo "no release key at $KEYS/versions.key" >&2; exit 1; }
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/$CHANNEL"
curl -fsS "$SITE_URL/$CHANNEL/latest.json" >"$WORK/$CHANNEL/latest.json"
curl -fsS "$SITE_URL/$CHANNEL/latest.json.sig" >"$WORK/$CHANNEL/latest.json.sig"

FILES="$CHANNEL/latest.json $CHANNEL/latest.json.sig"
mkdir -p "$WORK/$CHANNEL/apps"
APPS=""
for P in android-tv android-mobile; do
	if curl -fsS "$SITE_URL/$CHANNEL/apps/$P.json" >"$WORK/$CHANNEL/apps/$P.json" 2>/dev/null; then
		curl -fsS "$SITE_URL/$CHANNEL/apps/$P.json.sig" >"$WORK/$CHANNEL/apps/$P.json.sig"
		APPS="$APPS $P"
		FILES="$FILES $CHANNEL/apps/$P.json $CHANNEL/apps/$P.json.sig"
	fi
done

cd "$ROOT/server"
go run ./cmd/protoflix-release renew -key "$(host "$KEYS")/versions.key" -i "$(host "$WORK/$CHANNEL")/latest.json"
for P in $APPS; do
	go run ./cmd/protoflix-release renew -key "$(host "$KEYS")/versions.key" -app "$P" -i "$(host "$WORK/$CHANNEL/apps")/$P.json"
done
cd "$ROOT"

# shellcheck disable=SC2086
tar -C "$WORK" -cf - $FILES |
	ssh -i "$SSH_KEY" "$HOST" "sudo -u protoflix-updates tar --no-same-owner -x -C $REMOTE"
curl -fsS "$SITE_URL/$CHANNEL/latest.json" | grep '"expires"'
for P in $APPS; do curl -fsS "$SITE_URL/$CHANNEL/apps/$P.json" | grep '"expires"'; done
