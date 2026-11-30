# Chaîne Nvidia sur une GTX 1080, 2026-11-07

Ryzen 7 5700G, GeForce GTX 1080, pilote 582.78. **Par le pilote Windows, dans Docker (WSL2)** : pas encore sur un vrai Linux, ni sur une autre carte. Extraits de 30 s : HEVC 10 bits 4K HDR10 et 1080p, **tous deux des mires de synthèse**.

> **Correction.** La première version de cette page présentait l'extrait 4K comme un film réel : c'était une mire de couleurs saturées. Ses tableaux de vitesse restent ci-dessous, à titre de pire cas, mais ils ne disent pas ce que coûte un film. Le HDR et la qualité sont mesurés plus bas sur de vrais films.

## Vitesse, un à la fois

| Chaîne | Vitesse | Processeur |
|---|---|---|
| HEVC 10 bits vers 1080p, tout sur la carte | 4,0× | 1,0 cœur |
| Même chose, x264 veryfast | 2,2× | 5,5 cœurs |
| 4K HDR vers 1080p, décodage carte, tons processeur | 1,2× | 7,9 cœurs |
| 4K HDR vers 1080p, tout processeur sauf l'encodage | 1,2× | 10,2 cœurs |
| 4K HDR vers 1080p, x264 veryfast | 1,1× | 10,9 cœurs |
| 4K vers 4K, sans tons, sur la carte | 2,9× | 1,1 cœur |

Sur cette mire, le mappage de tons sur le processeur limite le HDR, pas la carte.

## HDR sur de vrais films

Trois extraits de films 4K HDR10 et Dolby Vision (3840×1600, base HDR10), réduits en 1920×800, NVENC p7 à 12 Mb/s ou x264 veryfast à 8 Mb/s. Conteneur plafonné à 8 cœurs, en basse priorité : la vitesse de plusieurs flux est bridée par ce plafond.

| Chaîne | Flux | Vitesse de chacun | Processeur |
|---|---|---|---|
| Carte, réduction et tons sur le processeur (avant) | 1 | 1,8× | 6,9 cœurs |
| **Carte, réduction sur la carte, table de tons** | 1 | **3,4×** | 6,0 cœurs |
| Avant | 2 | 0,80× | 7,2 cœurs |
| **Table** | 2 | **1,86×** | 6,9 cœurs |
| **Table** | 3 | **1,28×** | 7,2 cœurs |
| Sans carte, x264, avant | 1 | 1,19× | 7,8 cœurs |
| **Sans carte, x264, table** | 1 | **1,55×** | 7,7 cœurs |

Avant : un seul flux HDR tenait le temps réel sur ce plafond. Avec la table : trois. La limite de 4 encodages de la carte n'est pas atteinte en HDR.

Image de la table de 49 points contre la chaîne qu'elle remplace, avant tout encodage :

| Extrait | Pic du film | PSNR Y/U/V (dB) | SSIM |
|---|---|---|---|
| The Dog Stars | 436 nits | 52,4 / 52,9 / 51,9 | 0,9958 |
| Spider-Man, scène 1 | 705 nits | 49,3 / 51,2 / 49,9 | 0,9951 |
| Spider-Man, scène 2 | 705 nits | 51,5 / 52,0 / 51,8 | 0,9951 |

- L'écart est bien plus petit que la perte de l'encodage (environ 40 dB, ci-dessous). Aucune différence vue sur une image comparée à l'œil, à 33 points.
- Une partie vient de la réduction : la seule réduction sur la carte, avec la chaîne d'origine, donne déjà 51 à 58 dB.
- Sur des aplats, l'écart à la chaîne reste sous 4 niveaux sur 255 (testé). Au-dessus du pic annoncé par le film, la chaîne laissait dépasser le blanc et la table s'y arrête.
- Taille de la table : 33 points laissent certains tons chair à 5 niveaux ; 65 points coûtent 230 ms à chaque démarrage et chaque saut, 49 points 80 ms.
- Elle est faite pour le pic du film, lu à l'analyse sur la première image. Pic inconnu ou HLG : la chaîne d'origine.
- Pas mesuré : la table sur d'autres processeurs, la conversion complète par le serveur sur un vrai film (filtres identiques, lancés à la main).

Une conversion par la carte elle-même reste à essayer : le FFmpeg de Debian n'a de filtre que par OpenCL ou Vulkan, et le pilote Windows sous Docker n'expose ni l'un ni l'autre. Il faut un vrai Linux.

## Plusieurs à la fois

Décodage 4K et encodage 1080p sur la carte, préréglage p5, sans limite de vitesse.

| Nombre | Vitesse de chacun | Processeur |
|---|---|---|
| 1 | 6,4× | 0,7 cœur |
| 2 | 3,4× | 0,8 cœur |
| 3 | 2,3× | 0,8 cœur |
| 4 | 1,7× | 1,1 cœur |
| 6 | 1,1× | 2,4 cœurs |

8 n'a pas été mesuré. La limite retenue est 4, avec le préréglage p7, plus lent : cette limite est déduite, pas mesurée telle quelle.

## Qualité

Extrait de film (Spider-Man, 1920×800 après tons, 20 s), contre la même image non encodée. « Demandé » est le réglage ; « relevé » est le débit mesuré, plus bas parce que le film demande peu et que la mesure déclare une cadence approximative : à lire d'une ligne à l'autre, pas dans l'absolu.

| Encodeur | Demandé | Relevé | SSIM | PSNR (dB) |
|---|---|---|---|---|
| NVENC p5 | 6 Mb/s | 3,6 | 0,9139 | 34,4 |
| NVENC p5 | 8 Mb/s | 4,8 | 0,9459 | 37,3 |
| **NVENC p5** | **12 Mb/s** | 7,2 | 0,9705 | 40,6 |
| NVENC p5 | 16 Mb/s | 9,5 | 0,9797 | 42,7 |
| NVENC p5 | 20 Mb/s | 11,9 | 0,9849 | 44,3 |
| NVENC p7 | 8 Mb/s | 4,9 | 0,9540 | 38,9 |
| NVENC HEVC p5 | 8 Mb/s | 4,8 | 0,9650 | 39,5 |
| x264 veryfast | 8 Mb/s | 4,5 | 0,9574 | 39,0 |
| x264 medium | 8 Mb/s | 4,5 | 0,9678 | 40,8 |

- NVENC p7 à 8 Mb/s vaut x264 veryfast à 8 Mb/s. Le débit de ProtoFlix pour un encodeur matériel, 12 Mb/s en 1080p, vaut à peu près x264 medium à 8 Mb/s, sans le dépasser : la première version de cette page, mesurée sur la mire, disait le contraire.
- Passer de 12 à 20 Mb/s gagne encore 3,7 dB sur ce film : la question du débit 1080p reste ouverte.
- NVENC p7 à 12 Mb/s n'a pas été mesuré : au moins aussi bon que p5.

## Segments

Jusqu'au 2026-11-07, les segments sortis de NVENC duraient 10,4 s au lieu de 2 : une image forcée sans `-forced-idr` ne permet pas d'y couper. Corrigé et testé ; les mesures de vitesse et de qualité ci-dessus n'en dépendent pas de façon notable, mais les sauts sur cette chaîne n'avaient jamais été mesurés avec ces segments.
