#!/bin/sh
# Drops a smartctl --json report of every disk for the ProtoFlix library
# guardian (ADR 0032). SMART needs root (CAP_SYS_RAWIO, CAP_SYS_ADMIN for
# NVMe): this runs as root from protoflix-smart.timer, and ProtoFlix only
# reads the files. Optional: without it, the guardian says SMART is not read.
set -eu
# A folder of root's own, outside the server's: the server's account could otherwise swap the folder
# for one of its own and point root's writes at a disk (audit V1, 10.5). The server reads it with
# PROTOFLIX_SMART_DIR=/var/lib/protoflix-smart.
DIR="${PROTOFLIX_SMART_DIR:-/var/lib/protoflix-smart}"
if ! command -v smartctl >/dev/null 2>&1; then
	echo "protoflix-smart: smartctl not found (apt install smartmontools)" >&2
	exit 0
fi
mkdir -p "$DIR"
# Written only into a real folder owned by root, and by no one else writable.
if [ -L "$DIR" ] || [ "$(stat -c '%u' "$DIR")" != 0 ] || [ -n "$(find "$DIR" -maxdepth 0 -perm /022)" ]; then
	echo "protoflix-smart: $DIR must be a folder of root's that no one else can write" >&2
	exit 1
fi
case "$(stat -c '%u' "$(dirname "$DIR")")" in 0) ;; *)
	echo "protoflix-smart: the parent of $DIR must belong to root" >&2
	exit 1 ;;
esac
chmod 0755 "$DIR"
# "/dev/sda -d sat # /dev/sda [SAT], ATA device"
smartctl --scan | while read -r dev opt type _; do
	case "$dev" in /dev/*) ;; *) continue ;; esac
	name=$(basename "$dev")
	tmp=$(mktemp "$DIR/.$name.XXXXXX")
	args=""
	[ "$opt" = "-d" ] && args="-d $type"
	# shellcheck disable=SC2086
	smartctl --json=c -x $args "$dev" >"$tmp" 2>/dev/null || true
	# A USB enclosure often answers only through SAT.
	if ! grep -q '"smart_status"' "$tmp" && [ "$type" != "sat" ]; then
		sat=$(mktemp "$DIR/.$name.sat.XXXXXX")
		smartctl --json=c -x -d sat "$dev" >"$sat" 2>/dev/null || true
		if grep -q '"smart_status"' "$sat"; then mv -f "$sat" "$tmp"; else rm -f "$sat"; fi
	fi
	chmod 0644 "$tmp"
	mv "$tmp" "$DIR/$name.json"
done
