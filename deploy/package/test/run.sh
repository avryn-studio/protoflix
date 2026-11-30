#!/bin/sh
# Tries the packages in dist/ on blank systems with a real systemd, as a user would:
# install, first account, library, playback, update, removal.
#
#   sh deploy/package/test/run.sh 0.1.0                       # usual systems
#   sh deploy/package/test/run.sh 0.1.0 debian:13
set -u
export MSYS_NO_PATHCONV=1

VERSION=${1:?usage: run.sh <version> [base image...]}
shift
BASES=${*:-debian:13 ubuntu:24.04}
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
host() { if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi; }
DIST=$(host "$ROOT/dist")
HERE=$(host "$ROOT/deploy/package/test")
DEB=protoflix_${VERSION}_amd64.deb
FAILED=""

for BASE in $BASES; do
	NAME=protoflix-try-$(echo "$BASE" | tr ':.' '--')
	echo "=================== $BASE"
	docker build -q --build-arg "BASE=$BASE" -t "$NAME" -f "$HERE/Dockerfile.systemd" "$HERE" >/dev/null || { FAILED="$FAILED $BASE(image)"; continue; }
	docker rm -f "$NAME" >/dev/null 2>&1
	docker run -d --name "$NAME" --cpus=6 --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock \
		-v "$DIST:/dist:ro" -v "$HERE:/t:ro" "$NAME" >/dev/null || { FAILED="$FAILED $BASE(run)"; continue; }
	sleep 3
	on() { docker exec "$NAME" sh -c "$1"; }
	on 'until systemctl is-system-running 2>/dev/null | grep -qE "running|degraded"; do sleep 1; done'

	on "apt-get update -qq && apt-get install -y -qq /dist/$DEB >/tmp/apt.log 2>&1; tail -n 8 /tmp/apt.log | cut -c1-200" || true
	on '/usr/lib/protoflix/ffmpeg/bin/ffmpeg -hide_banner -version | head -n 1 | cut -c1-60'
	if on 'python3 /t/verify.py 8097'; then
		echo "--- mise à jour : même paquet réinstallé, base gardée"
		on "apt-get install -y -qq --reinstall /dist/$DEB >/dev/null 2>&1; sleep 2; systemctl is-active protoflix; ls /var/lib/protoflix/ /var/lib/private/protoflix 2>/dev/null | head -n 6 | tr '\n' ' '; echo"
		echo "--- retrait : la base reste, le service part"
		on "apt-get remove -y -qq protoflix >/dev/null 2>&1; systemctl is-active protoflix; ls -d /var/lib/protoflix /var/lib/private/protoflix 2>/dev/null; id protoflix | cut -c1-40"
		echo "--- purge : tout part, sauf les films"
		on "apt-get purge -y -qq protoflix >/dev/null 2>&1; ls -d /var/lib/protoflix /var/lib/private/protoflix /etc/protoflix 2>/dev/null; id protoflix 2>&1 | cut -c1-40; ls /srv/films | wc -l"
	else
		FAILED="$FAILED $BASE"
		on "journalctl -u protoflix --no-pager -o cat | grep -v 'http request' | tail -n 20 | cut -c1-230"
	fi
	docker rm -f "$NAME" >/dev/null 2>&1
done
echo
if [ -n "$FAILED" ]; then echo "ÉCHECS :$FAILED"; exit 1; fi
echo "Tous les systèmes sont bons."
