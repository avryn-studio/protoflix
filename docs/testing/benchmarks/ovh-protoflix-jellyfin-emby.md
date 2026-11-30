# ProtoFlix, Jellyfin et Emby sur un serveur Intel, 2026-11-09

Serveur OVH : Xeon E-2386G avec iGPU UHD 750, Debian 12. Les trois serveurs sont installés par leurs paquets :
- **ProtoFlix**, à `90f4c38`, avec le FFmpeg 5.1 de Debian ;
- **Jellyfin 12.4**, avec son jellyfin-ffmpeg 8.1 ;
- **Emby 4.10.2**, avec son propre FFmpeg.

Chacun a les mêmes 4 cœurs (`AllowedCPUs=8-11`) et la même priorité (`Nice=10`). Un seul tourne pendant ses mesures, et le cache de pages est vidé avant chaque demande. Le script est `banc_ovh.py`, gardé hors du dépôt.

**Client :** un navigateur qui ne lit que le H.264 8 bits et l'AAC, en 1080p au plus, sans sous-titres. Tous les extraits 4K sont donc convertis et réduits.

**Extraits :** 5 minutes coupées sans réencodage, au milieu de vrais films :
- *tulsa* : 1080p H.264 avec son E-AC-3, à convertir ;
- *heart* : 4K HEVC 8 bits SDR ;
- *interstellar* : 4K HEVC 10 bits HDR10 avec son DTS ;
- *forrest* : 4K HEVC 10 bits HDR10.

**Colonnes :**
- **premier** : de la demande à la fin du premier segment ;
- **t30** : temps pour servir les 30 premières secondes, segment après segment, au plus vite ;
- **cpu30** : secondes de processeur consommées par le service pendant t30, FFmpeg compris ;
- **sauts** : de la demande d'un saut à 30, 50 puis 70 % jusqu'à la fin de son segment.

## Avec l'iGPU (VAAPI)

Emby est absent : sans abonnement Premiere, il n'utilise pas la carte. Jellyfin fait ses tons HDR sur la carte (`tonemap_vaapi`), ProtoFlix sur le processeur.

| Extrait | premier (s) PF · JF | t30 (s) PF · JF | cpu30 (s) PF · JF | sauts (s) PF · JF |
|---|---|---|---|---|
| tulsa | **0,21** · 1,04 | **0,48** · 0,58 | **0,5** · 1,0 | **0,17** · 0,41–0,54 |
| heart | **3,26** · 3,64 | 3,0 · **2,8** | **1,7** · 3,6 | **0,47** · 1,05–1,15 |
| interstellar | 1,59 · **1,28** | 17,3 · **4,8** | 34,3 · **6,3** | **1,59–1,99** · 2,02–2,09 |
| forrest | 1,29 · **1,07** | 13,7 · **3,7** | 25,5 · **3,2** | **1,49–1,74** · 1,57–1,96 |

## Processeur seul

L'iGPU est retiré à ProtoFlix (`InaccessiblePaths=/dev/dri`), et Jellyfin est réglé sur « aucune accélération ».

| Extrait | premier (s) PF · JF · Emby | t30 (s) PF · JF · Emby | cpu30 (s) PF · JF · Emby | sauts (s) PF · JF · Emby |
|---|---|---|---|---|
| tulsa | **0,15** · 0,59 · 1,08 | **0,53** · 0,62 · 3,4 | **0,5** · 1,1 · 10,7 | **0,17** · 0,38–0,56 · 0,91–0,96 |
| heart | **1,51** · 2,92 · 1,72 | 13,8 · 9,6 · **9,4** | 48,2 · 36,4 · **35,0** | **1,88–1,98** · 3,52–3,78 · 2,22–2,31 |
| interstellar | 2,14 · 2,48 · **1,41** | 19,6 · 8,0 · **7,0**\* | 62,5 · 30,5 · **25,0**\* | 2,20–2,85 · 2,75–3,44 · **1,61–2,26** |
| forrest | 1,73 · 2,31 · **1,17** | 16,2 · 7,8 · **6,1**\* | 54,4 · 30,1 · **22,6**\* | 2,39–2,79 · 2,97–3,56 · **1,47–2,27** |

\* Emby ne convertit pas les tons HDR (`format=yuv420p` seulement) : son image HDR sort délavée. Il incruste aussi un sous-titre à chaque conversion, alors qu'aucun n'était demandé, et il réencode la vidéo de *tulsa*, que ProtoFlix et Jellyfin copient.

## Lecture

- **ProtoFlix est devant** au démarrage, dans les sauts et en remux, sur les trois serveurs, avec ou sans iGPU, sauf face à Emby sur le HDR, qu'Emby ne fait pas correctement.
- **ProtoFlix est derrière** en vitesse de conversion :
  - en HDR avec l'iGPU, ses tons sur le processeur le rendent 3,6 fois plus lent que Jellyfin, qui les fait sur la carte ;
  - sur le processeur seul, il est 1,4 fois plus lent en SDR et 2 à 2,4 fois plus lent en HDR.

  Avec 4 cœurs, ProtoFlix tient environ 1,5 à 2 fois le temps réel en 4K HDR vers 1080p : un seul flux à la fois, quand Jellyfin en tient trois ou quatre.

## D'où viennent les écarts (mesuré sur 30 s, 4 cœurs)

| Poste | ProtoFlix | Autre réglage | Gain |
|---|---|---|---|
| x264, SDR 4K vers 1080p à 8 Mb/s | `veryfast` | + `subme=0:rc_lookahead=10`, comme Jellyfin | −18 % de temps, SSIM 0,9456 → 0,9448 |
| Réduction 4K vers 1080p | `scale`, bicubique (1,8 s) | `zscale`, bicubique (0,4 s) | −1,4 s |
| Tons HDR10, 1080p | table `lut3d`, 9 s | `tonemapx` de Jellyfin, 2 s | absent du FFmpeg de Debian |
| Tons HDR10 sur l'iGPU | — | `tonemap_vaapi`, déjà dans le FFmpeg 5.1 de Debian | 30 s de 4K HDR converties en 7,5 s |
| Version de FFmpeg | 5.1 (Debian) | 8.1 (Jellyfin) | −3 à −6 % seulement |

Les débits ne sont pas tout à fait les mêmes. ProtoFlix vise 8 Mb/s, soit 12 avec la carte. Jellyfin et Emby encodent en CRF 23 sous un plafond de 6,4 à 11 Mb/s : ils dépensent moins de bits, et donc moins de temps, sur les scènes faciles. La qualité finale des trois n'a pas été comparée.

## Après correction, même jour

Quatre changements, mesurés chacun ci-dessus :
- les tons HDR10 passent par l'iGPU d'Intel (`procamp_vaapi=b=16`, puis `tonemap_vaapi`) quand le film décrit son écran de mastering ;
- x264 passe en `subme=1` ;
- l'image est réduite par `zscale` ;
- la table de tons travaille en virgule flottante.

Pour la carte, il y a deux précautions :
- `tonemap_vaapi` du FFmpeg 5.1 refuse un film sans métadonnées de mastering : celui-ci garde ses tons sur le processeur ;
- l'encodeur du UHD 750 échoue, ou se bloque, sur une image mappée dont la taille n'est pas un multiple de 16. Les tons sont donc faits à la taille multiple de 16 juste au-dessus, puis l'image est ramenée à sa taille exacte.

**Avec l'iGPU**

| Extrait | premier (s) PF · JF | t30 (s) PF · JF | cpu30 (s) PF · JF | sauts (s) PF · JF |
|---|---|---|---|---|
| tulsa | **0,22** · 1,04 | **0,48** · 0,58 | **0,5** · 1,0 | **0,17–0,22** · 0,41–0,54 |
| heart | **2,01** · 3,64 | 3,0 · **2,8** | **1,8** · 3,6 | **0,47** · 1,05–1,15 |
| interstellar | **0,51** · 1,28 | **4,7** · 4,8 | **2,8** · 6,3 | **0,63–0,98** · 2,02–2,09 |
| forrest | **0,46** · 1,07 | 4,1 · **3,7** | **2,6** · 3,2 | **0,73–0,93** · 1,57–1,96 |

ProtoFlix est maintenant devant ou à égalité partout, à 10 % près en vitesse de conversion sur forrest. Il démarre deux fois plus vite et saute deux fois plus vite que Jellyfin.

**Processeur seul**

| Extrait | premier (s) PF · JF · Emby | t30 (s) PF · JF · Emby | cpu30 (s) PF · JF · Emby | sauts (s) PF · JF · Emby |
|---|---|---|---|---|
| tulsa | **0,15** · 0,59 · 1,08 | **0,53** · 0,62 · 3,4 | **0,5** · 1,1 · 10,7 | **0,17** · 0,38–0,56 · 0,91–0,96 |
| heart | **1,16** · 2,92 · 1,72 | 10,4 · 9,6 · **9,4** | 38,1 · 36,4 · **35,0** | **1,52–1,62** · 3,52–3,78 · 2,22–2,31 |
| interstellar | 1,69 · 2,48 · **1,41** | 15,0 · 8,0 · **7,0**\* | 48,8 · 30,5 · **25,0**\* | 1,79–2,40 · 2,75–3,44 · **1,61–2,26** |
| forrest | 1,38 · 2,31 · **1,17** | 12,6 · 7,8 · **6,1**\* | 42,2 · 30,1 · **22,6**\* | 1,99–2,39 · 2,97–3,56 · **1,47–2,27** |

- **En SDR**, l'écart de vitesse avec Jellyfin passe de 44 % à 9 %.
- **En HDR sur le processeur**, ProtoFlix reste 1,6 à 1,9 fois plus lent que Jellyfin. Jellyfin a son propre filtre de tons optimisé (`tonemapx`), absent du FFmpeg de Debian : la table de ProtoFlix passe par `lut3d`, qui coûte à lui seul environ 7 s par tranche de 30 s en 1080p. Emby ne fait pas de tons du tout.
- **Le démarrage et les sauts** restent meilleurs que ceux de Jellyfin partout.
