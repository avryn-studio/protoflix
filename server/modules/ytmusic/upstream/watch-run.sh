#!/bin/sh
# Runs the yt-dlp watch for the weekly timer (deploy/systemd/protoflix-ytmusic-watch.*)
# and keeps its report in STATE_FILE, for the mail sent on failure.
#
#   sh watch-run.sh PROGRAM MODULE_DIR STATE_FILE
#
# Exits as the program does: 0 up to date, 1 to review, 2 a source could not
# be read; the unit then fails, and OnFailure= sends the mail.
set -u
PROGRAM=$1 DIR=$2 STATE=$3
"$PROGRAM" -dir "$DIR" > "$STATE.tmp" 2>&1
CODE=$?
printf 'code %d\n' "$CODE" >> "$STATE.tmp"
chmod 0644 "$STATE.tmp" && mv -f "$STATE.tmp" "$STATE"
cat "$STATE"
exit $CODE
