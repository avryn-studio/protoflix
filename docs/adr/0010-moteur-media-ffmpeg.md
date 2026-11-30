# ADR 0010 — Moteur média : FFmpeg derrière une interface

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

FFmpeg est le moteur initial (décision du brief). Le brief demande aussi d'évaluer GStreamer et de ne jamais disperser la syntaxe FFmpeg dans le code métier.

## Décision

- `internal/transcoding` définit des types métier (`Plan`, `StreamAction`, `OutputSpec`, `Job`) et une interface `Engine`. Seul `internal/transcoding/ffmpeg` sait traduire un plan en arguments.
- `internal/mediaanalysis` définit une interface `Prober`. Son adaptateur `ffprobe` lit `-print_format json -show_format -show_streams -show_chapters`.
- Les processus sont lancés par `exec.CommandContext`, avec des arguments séparés, sans shell. Les entrées sont limitées par `-protocol_whitelist file,pipe` et les sorties sont écrites dans un répertoire propre à chaque job. La progression est lue via `-progress pipe:1` et stderr est lu en continu, avec un tampon borné.
- **Version cible : branche stable FFmpeg 9.0.x** (sortie annoncée en août 2026 par des sources secondaires, **non confirmée sur ffmpeg.org**), avec la 8.1.x comme minimum toléré. La version et la configuration de compilation (`ffmpeg -buildconf`) sont enregistrées au démarrage et affichées dans le diagnostic.
- **Distribution** : en V1, on n'embarque **aucun binaire FFmpeg**. On utilise celui du système ou de l'image Docker, construite depuis des paquets dont la licence est inventoriée. Une compilation maison redistribuée imposera d'abord un audit de licence (LGPL/GPL, `--enable-nonfree` interdit) et un SBOM.
- **GStreamer** : non retenu en V1. Il sera réévalué seulement si un cas mesuré l'exige, par exemple un pipeline matériel que FFmpeg ne couvre pas.

## Alternatives

- **Liaison `libav*` en cgo** : contrôle plus fin, mais un plantage du décodeur ferait tomber le serveur, la compilation croisée deviendrait plus difficile et le code passerait sous les obligations de la licence LGPL. Le processus enfant isole les fichiers hostiles.
- **GStreamer en parallèle** : deux moteurs à maintenir, ce que le brief déconseille.

## Conséquences

- (+) Isolation des pannes, sandboxing possible (comptes, rlimits, seccomp) et mise à jour de FFmpeg indépendante du serveur.
- (−) Le coût de lancement d'un processus (de l'ordre de dizaines de ms) sera mesuré dans les temps de démarrage de lecture.

## Sources (2026-11-05, à confirmer sur ffmpeg.org)

<https://www.ffmpeg.org/legal.html> ; <https://www.ffmpeg.org/ffmpeg.html> ; softantenna.com (9.0 publiée le 2026-08-04, 9.0.1 le 2026-08-12).
