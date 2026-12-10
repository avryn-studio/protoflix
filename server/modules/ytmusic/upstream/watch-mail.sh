#!/bin/sh
# Mails what the yt-dlp watch found (protoflix-ytmusic-watch-mail.service, run
# on the watch's failure): its report, read back from its state file.
#
#   WATCH_MAIL_TO=address sh watch-mail.sh STATE_FILE
set -eu
STATE=$1
: "${WATCH_MAIL_TO:?WATCH_MAIL_TO is not set}"
case $WATCH_MAIL_TO in *[!A-Za-z0-9.@+_-]*) echo "watch-mail: odd address" >&2; exit 1 ;; esac
code=$(sed -n 's/^code \([0-9]*\)$/\1/p' "$STATE")
case $code in
1) subject="Veille yt-dlp : des corrections YouTube à revoir" ;;
2) subject="Veille yt-dlp : une source n'a pas pu être lue" ;;
*) subject="Veille yt-dlp : échec ($code)" ;;
esac
{
	printf 'To: %s\n' "$WATCH_MAIL_TO"
	printf 'Subject: =?utf-8?B?%s?=\n' "$(printf '[ProtoFlix] %s' "$subject" | base64 | tr -d '\n')"
	printf 'MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: 8bit\n\n'
	echo "La veille hebdomadaire de yt-dlp pour le module YouTube Music a trouvé :"
	echo
	sed '/^code [0-9]*$/d' "$STATE"
	echo
	echo "Que faire : docs/design/youtube-music/README.md, « Suivre yt-dlp »."
	echo "Détail : journalctl -u protoflix-ytmusic-watch, sur le serveur OVH."
} | /usr/sbin/sendmail -t
