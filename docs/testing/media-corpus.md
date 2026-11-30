# Corpus média de référence et protocole de comparaison

> **État au 2026-11-05 :** le corpus n'existe pas encore. Le script de génération et les manifestes sont planifiés en phase 2 (analyse) et complétés en phases 4 et 5.

## 1. Principes

- **Synthétique d'abord.** Les fixtures sont générées par un script FFmpeg déterministe (sources `lavfi` : `testsrc2`, `smptehdbars`, `mandelbrot`, `sine`, `anoisesrc`…). Elles sont libres de droits par construction, reproductibles et minuscules.
- **Pas de fichiers commerciaux.** Pas d'extraits de films, de séries ou de bandes-annonces, même courts : droits non clairs, redistribution impossible, et le dépôt ne doit rien contenir que ProtoFlix ne pourrait pas livrer. Les visuels TMDB du client web sont déjà limités au développement local (voir `PRODUCT.md`).
- **Fichiers externes libres seulement** pour ce que la synthèse ne couvre pas (vrai contenu HDR, Dolby Vision, sous-titres PGS réels). Il faut une licence explicitement redistribuable (par exemple CC BY ou CC0) notée dans le manifeste, et un stockage hors dépôt si le fichier est volumineux (téléchargement vérifié par somme de contrôle).
- **Court.** 2 à 10 s par fixture pour la CI rapide ; quelques fixtures longues (2 à 5 min) en nocturne pour le seek et la stabilité.
- **Le manifeste fait foi** : le test compare l'analyse et la sortie au manifeste, pas à une capture d'écran.

## 2. Organisation

```text
server/testdata/media/
  generate.sh             # script de génération (FFmpeg épinglé), déterministe
  fixtures/               # sortie générée — non versionnée si volumineuse
  manifests/
    h264-aac-mp4-1080p.yaml
    ...
  external.lock.yaml      # fichiers externes : URL, sha256, licence
```

Le binaire FFmpeg utilisé pour **générer** est épinglé (version et options de compilation notées dans `generate.sh`) : un encodeur différent donne des fichiers différents.

## 3. Format du manifeste

```yaml
id: hevc-main10-hdr10-mkv-2160p
version: 1
description: HEVC Main10 HDR10 2160p dans Matroska, audio E-AC-3 5.1, sous-titres SRT et PGS
origin:
  kind: synthetic            # synthetic | external
  generator: generate.sh#hevc_main10_hdr10
  license: CC0-1.0           # synthétique : produit par le projet
duration_s: 6
expected:
  container: matroska
  streams:
    - { index: 0, type: video, codec: hevc, profile: Main 10, width: 3840, height: 2160,
        pix_fmt: yuv420p10le, color_primaries: bt2020, color_transfer: smpte2084,
        color_space: bt2020nc, hdr: hdr10, fps: "24000/1001" }
    - { index: 1, type: audio, codec: eac3, channels: 6, language: fra }
    - { index: 2, type: subtitle, codec: subrip, language: eng }
    - { index: 3, type: subtitle, codec: hdmv_pgs_subtitle, language: fra }
  chapters: 2
decisions:                   # attentes du moteur de décision, par profil
  conservative@1:
    mode: transcode
    reasons: [video_codec_unsupported, hdr_tonemap_required, video_resolution_exceeds_limit,
              audio_codec_unsupported, container_unsupported]
limits:
  - "Métadonnées HDR10 statiques synthétiques (MaxCLL/MaxFALL arbitraires) : ne valide pas un rendu visuel."
  - "PGS généré : à confirmer — la synthèse de PGS par FFmpeg est à vérifier ; sinon fichier externe."
```

Une fixture dont la génération est impossible ou incertaine porte une limite explicite plutôt qu'un résultat attendu inventé.

## 4. Liste initiale

Priorité P1 = phases 2–3, P2 = phase 4, P3 = phase 5.

| ID | Contenu | Couvre | Prio |
|---|---|---|---|
| `h264-aac-mp4-1080p` | H.264 High 4.1, AAC stéréo, MP4, `faststart` | Direct Play de référence, Range | P1 |
| `h264-aac-mp4-noFaststart` | Idem, `moov` en fin de fichier | Démarrage progressif, Range | P1 |
| `h264-aac-mkv-1080p` | Mêmes flux en Matroska | Remux | P1 |
| `h264-multiaudio-subs-mkv` | 2 pistes audio (fra, eng), SRT interne + SRT externe | Choix de pistes, conversion WebVTT | P1 |
| `h264-chapters-mkv` | Chapitres nommés | Analyse des chapitres | P1 |
| `h264-rotated-mp4` | Métadonnée de rotation 90° | Analyse, rendu | P1 |
| `vp9-opus-webm` | VP9 profil 0, Opus | Direct Play WebM | P1 |
| `av1-opus-mp4` | AV1 Main 8 bits | Profils navigateur | P2 |
| `hevc-main-aac-mp4` | HEVC Main 8 bits | Variabilité navigateur | P2 |
| `hevc-main10-hdr10-mkv-2160p` | Voir manifeste ci-dessus | HDR, tone mapping, incrustation | P2 |
| `hevc-main10-hlg-mkv` | HLG | Distinction HDR10/HLG | P3 |
| `h264-long-gop-mkv` | GOP de 15 s | Segmentation en remux | P2 |
| `mpeg2-interlaced-ts` | MPEG-2 entrelacé, AC-3 | Désentrelacement, transcodage | P2 |
| `aac-51-mp4`, `eac3-51-mkv`, `flac-stereo-mkv` | Variantes audio | Décision audio, downmix | P2 |
| `ass-styled-mkv` | ASS avec styles | Perte de style vs incrustation | P2 |
| `vfr-mp4` | Fréquence variable | Robustesse des timestamps | P2 |
| `truncated-mkv` | Fichier tronqué à 60 % | Erreur `media_unreadable`, pas de crash | P1 |
| `corrupt-header-mp4` | En-tête altéré | Classification d'erreur ffprobe | P1 |
| `zero-byte.mkv`, `not-a-video.mkv` | Cas limites | Scanner, analyse | P1 |
| `unicode-ñame 日本.mkv` | Nom Unicode, espaces | Chemins, normalisation | P1 |
| `long-5min-h264-mkv` | 5 min | Seek, stabilité (nocturne) | P2 |
| Dolby Vision (profils 5, 8.1) | — | **Externe uniquement**, si une source libre est trouvée ; sinon non couvert et indiqué comme tel | P3 |

## 5. Protocole de comparaison Jellyfin / Emby

Objectif : produire des comparaisons **reproductibles et publiables**, pas des arguments commerciaux. Aucune supériorité n'est revendiquée sans ce protocole (brief §1, §17.4 ; `PRODUCT.md`).

### 5.1 Conditions identiques

- **Mêmes fichiers** : le corpus ci-dessus, plus des fichiers longs libres de droits documentés.
- **Même machine serveur** : machine de référence, une solution à la fois, services concurrents arrêtés, même OS, même noyau et même pilote GPU.
- **Mêmes options d'accélération** : même backend matériel activé partout, ou logiciel partout ; configuration exportée et publiée.
- **Mêmes clients** : mêmes navigateurs et versions, même machine cliente ; pour les clients natifs, même appareil.
- **Même réseau** : LAN et profils de liaison distante simulés (débit, latence, pertes) avec un outil de mise en forme du trafic, paramètres publiés.
- **Versions** de Jellyfin, Emby et ProtoFlix notées, avec leurs configurations complètes.
- **Préchauffage et répétitions** : N exécutions par scénario (N à fixer, au moins 10), médiane et P95 publiées, valeurs brutes fournies.

### 5.2 Scénarios

| Scénario | Mesure |
|---|---|
| Lecture Direct Play compatible | Requête de lecture → première image (client) |
| Lecture nécessitant remux | Idem, plus le mode choisi par chaque serveur |
| Lecture nécessitant transcodage (1080p, 2160p HDR → SDR) | Temps jusqu'à la première image, CPU/GPU, vitesse |
| Seek avant et arrière | Délai de repositionnement |
| Lecture longue (≥ 30 min) | Désynchronisation audio/vidéo, interruptions, mémoire |
| Choix de piste audio et de sous-titres (SRT, ASS, PGS) | Mode résultant, exactitude du rendu |
| Interruption réseau puis reprise | Reprise de position, temps de récupération |
| Qualité objective des transcodages | VMAF ou SSIM/PSNR sur des segments alignés, mêmes cibles de débit (outil et version publiés) |
| Taux de réussite | Proportion de scénarios lus sans erreur, par client |

Le mode choisi par chaque serveur (Direct Play, remux, transcodage) est relevé, car un temps de démarrage plus court obtenu par un transcodage inutile n'est pas une victoire.

### 5.3 Publication

- Tous les scénarios exécutés sont publiés, **y compris ceux où ProtoFlix est moins bon**. Choisir les scénarios après coup est interdit : la liste est fixée et versionnée avant l'exécution.
- Le rapport contient : matériel, versions, configurations, scripts, données brutes, méthode statistique et limites connues.
- Toute affirmation publique de supériorité renvoie au rapport et à sa version.
- Les licences d'utilisation d'Emby (logiciel propriétaire) sont à vérifier avant publication de benchmarks.
