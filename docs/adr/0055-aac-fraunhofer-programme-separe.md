# ADR 0055 — L'AAC de Fraunhofer, dans un programme séparé

- Statut : abandonné (2026-11-29), après avoir été accepté (2026-11-29), à la demande de l'utilisateur : « Fais le programme séparé ».
- Abandonné parce que, noté par ViSQOL, Fraunhofer fait un peu moins bien que l'`aac` `nmr` de FFmpeg 9.1 sur certains sons, même avec la bande à 20 kHz (`engine/ffmpeg/README.md`). L'utilisateur a choisi d'accélérer notre `aac` à la place (« Accélérer notre aac »). Programme, encodeur et dépendance sont retirés ; le texte qui suit décrit ce qui avait été fait.
- Complète : ADR 0041 (le FFmpeg livré), ADR 0054

## Contexte

Sur l'Intel N100 (2026-11-28), ProtoFlix 0.1.0 démarre plus vite que Jellyfin sur les trois films 4K. Il reste derrière sur Parfaits, où seul le son est converti : 1,97 s contre 1,62 s pour 30 s de film. Jellyfin encode l'AAC avec `libfdk_aac`, l'encodeur de Fraunhofer. Sur un cœur du N100, pour 30 s de 5.1 (`engine/ffmpeg/README.md`) :
- `libfdk_aac` de Jellyfin : 1,06 s ;
- notre `aac` (`nmr`) : 1,76 s.

La licence de libfdk-aac ajoute des conditions que la GPL interdit. Notre FFmpeg est sous GPL (x264, x265) : y lier libfdk-aac donne un binaire que FFmpeg lui-même déclare non redistribuable (`--enable-nonfree`). Jellyfin le fait quand même. L'utilisateur a choisi de ne pas prendre ce risque.

## Décision

**libfdk-aac va dans un programme à lui, `protoflix-fdk-aac`, qui ne contient rien de FFmpeg.** Notre FFmpeg le lance et lui parle par un socket, au moyen d'un encodeur à nous, `fdk_aac_ext`. Deux programmes séparés qui s'échangent des données dans des formats publics, ici du PCM et des trames AAC, ne forment pas une œuvre combinée au sens de la GPL (FAQ de la FSF, « agrégat »).

- **Le programme** (`engine/ffmpeg/fdk/protoflix-fdk-aac.c`) est du code de ProtoFlix, sous sa licence. Il est lié statiquement à libfdk-aac 3.0.0, épinglée par son empreinte (`engine/ffmpeg/build.sh`, archive du dépôt de référence github.com/mstorsjo/fdk-aac). Il n'a besoin que de la libc.
- **L'échange :** une demande par trame, puis une réponse. Le PCM 16 bits entrelacé part dans un sens, une trame AAC revient dans l'autre, à tour de rôle : aucun côté n'attend sur un tampon plein. Au départ, le programme donne la longueur de trame, son délai et l'AudioSpecificConfig du MP4.
- **L'encodeur** (`engine/ffmpeg/codecs/fdk_aac_ext.c`, patch `0021`) est sous LGPL, comme nos filtres. Il cherche le programme à côté de `ffmpeg` (`/proc/self/exe`), ou à l'option `helper`. Si le programme s'arrête, la conversion échoue avec une erreur, jamais par un SIGPIPE.
- **Les mêmes réglages que `libfdk_aac` de FFmpeg par défaut :** AAC-LC, débit constant, « afterburner ». Les débits restent ceux du serveur (`AACBitrateFor`).
- **Le serveur** l'essaie au démarrage, sur 1 s de 5.1 (`Hardware.AACFraunhofer`), et l'utilise jusqu'à 6 canaux. Sinon, ou au-delà, il garde l'`aac` de FFmpeg.
- **La licence de Fraunhofer** demande son texte avec le programme (`fdk-aac-NOTICE.txt`, à côté de `bin/`) et ses sources à disposition : l'archive part avec les sources de FFmpeg de chaque version.

## Conséquences

- Une dépendance de plus, libfdk-aac, pour un gain sur le son seul. La règle « peu de dépendances » s'y plie parce que c'est le seul point où Jellyfin restait devant sur le N100.
- Un processus de plus par conversion qui touche au son, et quelques microsecondes d'échange par trame.
- **Brevets :** la licence de Fraunhofer n'en accorde aucun. Les brevets de l'AAC-LC sont pour la plupart expirés. Ce risque est le même que pour l'`aac` de FFmpeg et pour Jellyfin.
- Le nom « FDK AAC » reste à Fraunhofer : nous ne modifions pas sa bibliothèque.
- Les téléchargements hors ligne (`convert.go`) et la télévision en direct gardent l'`aac` de FFmpeg pour l'instant.
