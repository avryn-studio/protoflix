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
# own_errors adds what this run cost the disk's kernel error counter to
# <name>.ioerr-own ("<boot id> <count>"): each ATA pass-through command of
# smartctl counts as an I/O error in device/ioerr_cnt (2 or 3 a run, hdparm
# too: Zetta, 2026-12-11). The guardian takes them off, or it would report
# "new I/O errors" after each run.
own_errors() { # name before after
	[ -n "$2" ] && [ -n "$3" ] || return 0
	cost=$(( $3 - $2 ))
	[ "$cost" -gt 0 ] || return 0
	boot=$(cat /proc/sys/kernel/random/boot_id)
	had=0
	if [ -f "$DIR/$1.ioerr-own" ]; then
		read -r b n <"$DIR/$1.ioerr-own" || true
		[ "$b" = "$boot" ] && had=$n
	fi
	t=$(mktemp "$DIR/.$1.own.XXXXXX")
	echo "$boot $(( had + cost ))" >"$t"
	chmod 0644 "$t"
	mv -f "$t" "$DIR/$1.ioerr-own"
}

# read_disk drops the report of one disk; a disk asleep is left asleep.
read_disk() { # dev opt type name
	dev=$1 opt=$2 type=$3 name=$4
	tmp=$(mktemp "$DIR/.$name.XXXXXX")
	args=""
	[ "$opt" = "-d" ] && args="-d $type"
	# -n standby,0: a disk asleep is left asleep, and its last report kept. Without
	# it, this hourly read spun a sleeping disk up each hour (Zetta, 2026-12-11).
	# shellcheck disable=SC2086
	smartctl --json=c -x -n standby,0 $args "$dev" >"$tmp" 2>/dev/null || true
	if grep -q 'Device is in STANDBY mode' "$tmp"; then
		rm -f "$tmp"
		# Seen asleep: the guardian does not call its report stale.
		if [ -f "$DIR/$name.json" ]; then touch "$DIR/$name.json"; fi
		return 0
	fi
	# A USB enclosure often answers only through SAT.
	if ! grep -q '"smart_status"' "$tmp" && [ "$type" != "sat" ]; then
		sat=$(mktemp "$DIR/.$name.sat.XXXXXX")
		smartctl --json=c -x -n standby,0 -d sat "$dev" >"$sat" 2>/dev/null || true
		if grep -q '"smart_status"' "$sat"; then mv -f "$sat" "$tmp"; else rm -f "$sat"; fi
	fi
	chmod 0644 "$tmp"
	mv "$tmp" "$DIR/$name.json"
}

hex() { [ -n "$1" ] && printf '%d' "$1"; }

# "/dev/sda -d sat # /dev/sda [SAT], ATA device"
smartctl --scan | while read -r dev opt type _; do
	case "$dev" in /dev/*) ;; *) continue ;; esac
	name=$(basename "$dev")
	before=$(hex "$(cat "/sys/block/$name/device/ioerr_cnt" 2>/dev/null)") || before=""
	read_disk "$dev" "$opt" "$type" "$name"
	after=$(hex "$(cat "/sys/block/$name/device/ioerr_cnt" 2>/dev/null)") || after=""
	own_errors "$name" "$before" "$after"
done
