#!/bin/sh
# The project's TMDB key, for the builds that carry one (ADR 0074): on standard
# output, to be taken by $(…) and never shown. Kept outside the repository, in
# ~/.protoflix/tmdb.key or the file $PROTOFLIX_TMDB_KEY_FILE names. No file: no
# output, and the server built asks its administrator for a key, as before.
set -eu
FILE=${PROTOFLIX_TMDB_KEY_FILE:-$HOME/.protoflix/tmdb.key}
[ -f "$FILE" ] || exit 0
KEY=$(tr -d '\r\n ' <"$FILE")
# A v3 key or a v4 read token: nothing that could leave the -ldflags it goes in.
case $KEY in "" | *[!0-9A-Za-z._-]*) echo "$FILE does not hold a TMDB key" >&2; exit 1 ;; esac
printf %s "$KEY"
