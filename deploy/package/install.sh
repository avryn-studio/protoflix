#!/bin/sh
# Installs ProtoFlix from this archive on a Linux system with systemd, for those
# without a Debian package. As root, from the unpacked folder:
#   sudo sh install.sh
#   sudo sh install.sh --remove          (the database stays)
set -eu

BIN=/usr/local/bin/protoflix
SHARE=/usr/local/share/protoflix
FFMPEG=/usr/local/lib/protoflix/ffmpeg
UNIT=/etc/systemd/system/protoflix.service
WORKER_UNIT=/etc/systemd/system/protoflix-worker.service
WORKER_ENV=/etc/protoflix/worker.env
UPDATER=/etc/systemd/system/protoflix-update
ENVFILE=/etc/protoflix/protoflix.env

[ "$(id -u)" = 0 ] || { echo "À lancer en root : sudo sh install.sh" >&2; exit 1; }
[ -d /run/systemd/system ] || { echo "systemd est nécessaire. Sinon, voir l'image Docker." >&2; exit 1; }

if [ "${1:-}" = --remove ]; then
	systemctl disable --now protoflix-update.path 2>/dev/null || true
	systemctl disable protoflix-update-recover.service 2>/dev/null || true
	systemctl disable --now protoflix.service protoflix-worker.service 2>/dev/null || true
	rm -f "$BIN" "$BIN-engine" "$UNIT" "$WORKER_UNIT" "$UPDATER.service" "$UPDATER.path" "$UPDATER-recover.service"
	rm -rf "$SHARE" "$FFMPEG" /var/cache/protoflix-update /var/lib/protoflix-update
	systemctl daemon-reload
	echo "ProtoFlix est retiré. Restent /var/lib/protoflix (base, réglages) et $ENVFILE, à effacer à la main si vous le voulez."
	exit 0
fi

HERE=$(cd "$(dirname "$0")" && pwd)
# ProtoFlix's own FFmpeg comes in this archive (ADR 0041). It needs the
# system's libva, as the graphics drivers do, and its OpenSSL.
if ! "$HERE/ffmpeg/bin/ffmpeg" -hide_banner -version >/dev/null 2>&1; then
	echo "Attention : le FFmpeg de ProtoFlix ne démarre pas ici. Il manque :" >&2
	ldd "$HERE/ffmpeg/bin/ffmpeg" 2>&1 | grep -E "not found|GLIBC" >&2 || true
	echo "Sur Debian ou Ubuntu : apt install libva2 libva-drm2, et libssl3 ou libssl3t64 (glibc 2.36 ou plus, Debian 12, Ubuntu 24.04)." >&2
fi

if ! getent passwd protoflix >/dev/null; then
	NOLOGIN=$(command -v nologin || echo /bin/false)
	useradd --system --user-group --home-dir /var/lib/protoflix --no-create-home --shell "$NOLOGIN" protoflix
fi

for g in video render; do
	getent group "$g" >/dev/null && usermod -a -G "$g" protoflix || true
done

install -d -m 755 "$(dirname "$BIN")" "$SHARE"
install -m 755 "$HERE/protoflix" "$BIN.new" && mv "$BIN.new" "$BIN"
# The small launcher of the engines, of the same build (the server uses it only then).
if [ -f "$HERE/protoflix-engine" ]; then install -m 755 "$HERE/protoflix-engine" "$BIN-engine.new" && mv "$BIN-engine.new" "$BIN-engine"; fi
rm -rf "$SHARE/web" "$SHARE/clients" "$FFMPEG.new"
install -d -m 755 "$(dirname "$FFMPEG")"
cp -r "$HERE/ffmpeg" "$FFMPEG.new" && chmod -R a+rX "$FFMPEG.new" && rm -rf "$FFMPEG" && mv "$FFMPEG.new" "$FFMPEG"
cp -r "$HERE/web" "$SHARE/web"
if [ -d "$HERE/clients" ]; then cp -r "$HERE/clients" "$SHARE/clients"; fi
chmod -R a+rX "$SHARE"
sed "s#^ExecStart=.*#ExecStart=$BIN serve#" "$HERE/protoflix.service" >"$UNIT"
chmod 644 "$UNIT"
sed "s#^ExecStart=.*#ExecStart=$BIN update-apply#" "$HERE/protoflix-update.service" >"$UPDATER.service"
cp "$HERE/protoflix-update.path" "$UPDATER.path"
chmod 644 "$UPDATER.service" "$UPDATER.path"
# An archive from before 2026-12-11 has no recovery unit: the update then
# installs it at the next one.
if [ -f "$HERE/protoflix-update-recover.service" ]; then
	sed "s#^ExecStart=.*#ExecStart=$BIN update-recover#" "$HERE/protoflix-update-recover.service" >"$UPDATER-recover.service"
	chmod 644 "$UPDATER-recover.service"
fi
if [ ! -f "$ENVFILE" ]; then
	install -d -m 755 "$(dirname "$ENVFILE")"
	sed "s#^PROTOFLIX_WEB_DIR=.*#PROTOFLIX_WEB_DIR=$SHARE/web#" "$HERE/protoflix.env" >"$ENVFILE"
fi
chown root:protoflix "$ENVFILE"
chmod 640 "$ENVFILE"
# The remote worker (ADR 0020): installed, enabled by its administrator only.
if [ -f "$HERE/protoflix-worker.service" ]; then
	sed "s#^ExecStart=.*#ExecStart=$BIN worker#" "$HERE/protoflix-worker.service" >"$WORKER_UNIT"
	chmod 644 "$WORKER_UNIT"
	if [ ! -f "$WORKER_ENV" ]; then
		install -m 640 "$HERE/worker.env" "$WORKER_ENV"
		chown root:protoflix "$WORKER_ENV"
	fi
fi

# A machine that only works for another server: the server stays off.
WORKER_ONLY=
if systemctl is-enabled --quiet protoflix-worker.service 2>/dev/null && ! systemctl is-enabled --quiet protoflix.service 2>/dev/null; then
	WORKER_ONLY=1
fi
systemctl daemon-reload
systemctl enable --now protoflix-update.path >/dev/null 2>&1
[ -f "$UPDATER-recover.service" ] && systemctl enable protoflix-update-recover.service >/dev/null 2>&1
if systemctl is-enabled --quiet protoflix-worker.service 2>/dev/null; then
	systemctl restart protoflix-worker.service
fi
if [ -n "$WORKER_ONLY" ]; then
	echo "Le worker ProtoFlix est à jour."
	exit 0
fi
systemctl enable protoflix.service >/dev/null 2>&1
START=$(date "+%Y-%m-%d %H:%M:%S")
systemctl restart protoflix.service

PORT=$(sed -n 's/^PROTOFLIX_HTTP_ADDR=.*:\([0-9]*\)$/\1/p' "$ENVFILE" | head -n 1)
echo "ProtoFlix est installé. Ouvrez http://$(hostname -I 2>/dev/null | cut -d' ' -f1):${PORT:-8097} pour créer le compte administrateur."
# The code the page asks for, written by the server at its start while no
# administrator exists (none on an update).
DATA=$(sed -n 's/^PROTOFLIX_DATA_DIR=//p' "$ENVFILE" | head -n 1)
CODE=${DATA:-/var/lib/protoflix}/setup-code
# Until the server listens (it writes the code before), 30 s at most.
i=0
while [ ! -s "$CODE" ] && [ $i -lt 30 ] && ! journalctl -u protoflix --since "$START" -q 2>/dev/null | grep -q "http listening"; do sleep 1; i=$((i + 1)); done
if [ -s "$CODE" ]; then
	echo "Code demandé par la page : $(cat "$CODE")   (à nouveau : sudo cat $CODE)"
fi
