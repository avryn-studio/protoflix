# FFmpeg de ProtoFlix

Une version de FFmpeg améliorée pour ProtoFlix : une version officielle figée, plus un petit jeu de modifications à nous. Ce dossier en garde les sources. Les règles sont dans l'ADR 0041 : FFmpeg est livré dans chaque version de ProtoFlix, et mis à jour et défait avec le serveur.

## Contenu

- `build.sh` : construit FFmpeg 9.1 (depuis le 2026-11-28 ; avant, la tête de `release/9.0`, commit 76c070a, depuis le 2026-11-27, 9.0.2 depuis le 2026-11-13, 8.1.3 avant), dont l'archive est vérifiée par son empreinte (et sa signature pour une version publiée), avec nos filtres, nos correctifs, et chromaprint, dav1d 1.5.5 (1.5.4 jusqu'au 2026-11-27) et x264 (branche stable de 2025) construits en statique (dépendances dans l'en-tête). La version s'annonce `9.1-protoflix`.
- `components.sh` : les seules parties de FFmpeg construites (étape I). Ce sont celles que le serveur demande, et celles qui lisent ce qu'une bibliothèque de films, de séries et de musique contient.
- `bundle.sh` : fait de cette construction le dossier livré dans les versions de ProtoFlix, avec ses bibliothèques à côté, sauf celles qui restent au système (glibc, libstdc++, libva, libdrm, zlib, expat). `deploy/package/ffmpeg.sh` l'appelle sur Debian 12, avec un cache.
- `filters/vf_tonemap_protoflix.c` et son modèle : le filtre `tonemap_protoflix`. Il convertit du HDR10 (PQ, BT.2020, 4:2:0 en 10 bits, planaire ou P010) en BT.709 8 bits, en une passe, avec la courbe de la table de tons de ProtoFlix.
- `patches/0001` : enregistre le filtre dans FFmpeg.
- `patches/0002` : `tonemap_vaapi` accepte un film HDR10 sans métadonnées de mastering. Il le mappe comme un écran BT.2020 de 1000 nits, au lieu de le refuser.
- `patches/0003` à `0014` : la puce du Pixel 6 (Google Tensor, gs101), repris de Pixel Server (correctifs de 2026-10-12, sauf celui de Vulkan). Ils corrigent les codecs V4L2 du MFC (10 bits, pas des lignes, horodatages, fin de flux, métadonnées HDR10), et ajoutent le filtre `scale_g2d` (taille et HDR10 vers SDR par le G2D) et le décodeur AV1 `av1_bigocean`. Ils se construisent sur tout Linux et ne servent que là où est la puce.
- `patches/0015` : après un saut précis (`-ss` avant `-i`), les images que rien ne référence, avant le point demandé, sont écartées avant le décodeur (étape G, « Les sauts »). La lecture des unités NAL est à part, dans `fftools/protoflix_preroll.h`, pour le fuzzing.
- `patches/0016` (retiré le 2026-11-28) : FFmpeg 9.0 décalait d'un segment le départ d'une playlist HLS de type EVENT lue depuis son début. FFmpeg 9.1 a la correction.
- `fuzz/` : le fuzzing de notre code sous AddressSanitizer (étape I).
- `watch.sh` : la veille des versions de FFmpeg, dav1d, x264 et des bibliothèques jointes.
- `bench/bench.sh` : le banc de mesure de `PLAN.md`.

**Côté serveur :** au démarrage, ProtoFlix essaie le filtre sur quelques images. S'il est là, tout HDR10 converti sur le processeur passe par lui (`Hardware.ToneFilter`), avec le pic du film quand il est connu. Sinon, la table ou la chaîne de filtres servent de repli. La suite de tests du moteur passe avec notre FFmpeg, avec le 7.1 de Debian 13 et avec le 5.1 de Debian 12.

**Distribution :** dans le `.deb`, l'archive et l'image Docker de chaque version (ADR 0041), construit une fois par architecture sur Debian 12.

```sh
ffmpeg -i film.mkv -vf "zscale=w=1920:h=-2:f=bicubic,tonemap_protoflix" ...
```

Options :
- `peak` : pic du film en nits. Par défaut, il est lu dans l'image, ou vaut 1000.
- `simd=0` : n'utilise que le code générique, pour comparer.

## Mesures, 2026-11-09

Serveur OVH : Xeon E-2386G, 4 cœurs, protection « Downfall » active. Les essais tournent dans le chroot Debian 13 de l'utilisateur d'essai. Extraits de films 4K HDR10.

**Qualité face à la table de tons, même image, 6 scènes de 2 films :** SSIM de 0,9992 à 0,9996, PSNR de 60 à 63 dB. La table elle-même s'écarte de la chaîne exacte de 49 à 52 dB : le filtre est plus près de la courbe qu'elle.

**Chaîne complète, 30 s de 4K HDR vers 1080p, x264 veryfast à 8 Mb/s, 4 cœurs, 3 passes :**

| Extrait | Table (ProtoFlix avant) | `tonemapx` de Jellyfin | **`tonemap_protoflix`** |
|---|---|---|---|
| Forrest Gump | 15 s | 10,73 à 10,85 s | **10,58 à 10,65 s** |
| Interstellar | — | 10,13 à 10,22 s | **10,06 à 10,15 s** |

**Filtre seul, 240 images 1080p, étape par étape :**

| Version | 1 cœur | 4 cœurs |
|---|---|---|
| Table (zscale, lut3d en flottants) | — | 2,5 s |
| Vecteurs, lectures groupées AVX2 (*gather*) | 3,6 s | 1,15 s |
| Vecteurs, lectures simples | 2,6 s | 0,86 s |
| Valeurs lues mises en registre directement | 2,44 s | 0,92 s |
| `min` et `max` natifs | 2,15 s | 0,76 s |
| Octets de sortie compactés par `packus` | 1,96 s | 0,70 s |
| **Multiplications-additions fusionnées (FMA), table PQ de 32 Ko** | **1,75 s** | **0,62 s** |
| `tonemapx` de Jellyfin, pour comparer | 1,58 s | 0,60 s |

La version générique, sans AVX2, est passée de 6,4 à 1,7 s sur 4 cœurs.

**Ce qui n'a rien donné, ou a ralenti :**
- **Les lectures groupées d'AVX2** sont plus lentes que des lectures simples quand le microcode contre Downfall (Gather Data Sampling) est chargé, ce qui est le cas de la plupart des Intel de 6e à 11e génération. Sur un processeur non touché (AMD, Intel N100, 12e génération et après), elles pourraient redevenir plus rapides : c'est à essayer.
- **Calculer le gamma** au lieu de le lire, par logarithme et exponentielle ou par polynôme sur la mantisse : au mieux aussi rapide. Le polynôme reste dans la version AVX2, faute de mieux.
- **Faire passer les valeurs ou les indices par la mémoire.**
- **Une table pour le facteur de tons** au lieu d'une division.
- **Les approximations de l'inverse et de la racine.**

**Le profilage a trouvé trois vraies causes :**
- valeurs écrites une à une puis relues en vecteur, qui bloquait la transmission entre écriture et lecture (93 % du temps) ;
- bornes compilées en comparaisons et mélanges ;
- `-ffp-contract=off` de FFmpeg, qui interdisait les FMA.

## Plan, étapes 1 et 2 (2026-11-09)

Mesuré avec `bench/bench.sh`, la marge de qualité étant fixée par `PLAN.md`.

**Étape 1, décodage.** On saute le déblocage du décodeur HEVC sur certaines images. Qualité face au décodage complet, avant encodage, 3 scènes par film :

| Réglage | Forrest Gump | Interstellar | Heart (SDR) | Chaîne Forrest Gump |
|---|---|---|---|---|
| Décodage complet | — | — | — | 10,55 à 10,60 s |
| **`noref`, retenu** | 0,9995 à 0,9998 | 0,99995 à 0,99998 | 0,9994 à 0,9998 | 10,26 à 10,59 s (−1 à −3 %) ; Heart −3 % |
| `bidir` | 0,9982 à 0,9985 | 0,9988 à 0,9997 | **0,99796** (refusé) | 10,05 à 10,14 s (−5 %) |
| `all` | **0,988** à 0,995 (refusé) | — | — | 9,61 à 9,67 s (−9 %) |

Le nombre de fils du décodeur réglé par défaut est le bon : 8 fils ne gagnent que 1 %, dans le bruit de mesure ; 2 fils perdent 7 %.

**Étape 2, réduction fusionnée : abandonnée.** Même une réduction quasi gratuite (`fast_bilinear`, de mauvaise qualité) ne fait gagner aucune milliseconde à la chaîne, de 10,24 à 10,26 s comme avec zscale : la réduction tourne en parallèle des vrais goulets.

**Où va le temps, chaîne complète Forrest Gump, 39 s de processeur en tout :** décodage HEVC 4K ≈ 54 %, x264 ≈ 33 %, réduction et tons ≈ 13 %. Sans carte graphique, il reste peu à gagner : le décodeur de FFmpeg est déjà en assembleur, et x264 est réglé au plus rapide sans perte visible. Les gains suivants sont du côté de l'iGPU (étape 4), de la compilation (étape 5) et de la couverture du filtre (HLG, Dolby Vision).

## Étape 4, iGPU (2026-11-09)

- **Le défaut de l'encodeur Intel**, qui échouait ou bloquait sur une image mappée de taille non multiple de 16, ne se produit plus avec FFmpeg 8.1 et le pilote iHD 25.2 (Debian 13) : extraits entiers passés à 802 et à 1080 lignes. Le détour par une taille alignée reste dans le serveur pour les FFmpeg et pilotes plus anciens.
- **Les tons sur la carte sans métadonnées de mastering** (correctif 0002) : un HDR10 sans métadonnées passe maintenant, mappé comme un écran de 1000 nits. Le serveur le détecte au démarrage, sur un flux sans métadonnées : avec notre FFmpeg, `ToneMapNeedsMastering` devient faux et tous les HDR10 passent par la carte ; avec celui de Debian 13, il reste vrai.

## De bout en bout : ProtoFlix avec son FFmpeg, face à Jellyfin et Emby (2026-11-09)

Serveur OVH (Debian 12), paquet `protoflix-ffmpeg` 8.1.3 pour Debian 12 installé ; le serveur le prend tout seul. Même banc que `docs/testing/benchmarks/ovh-protoflix-jellyfin-emby.md` : 4 cœurs, client H.264 1080p. « Total » = de la demande aux 30 premières secondes servies.

**Avec l'iGPU (Emby n'y a pas droit) :**

| Extrait | Total PF · JF | 1er segment PF · JF | Sauts PF · JF |
|---|---|---|---|
| 1080p H.264 | **0,60** · 1,19 s | **0,12** · 0,59 s | **0,14–0,15** · 0,40–0,54 s |
| 4K SDR | **5,14** · 5,27 s | **2,11** · 2,57 s | **0,42–0,47** · 1,06–1,31 s |
| 4K HDR (Interstellar) | **5,86** · 6,04 s | **0,62** · 1,27 s | **0,63–0,98** · 1,96–2,10 s |
| 4K HDR (Forrest Gump) | **4,32** · 4,55 s | **0,46** · 1,07 s | **0,69–0,88** · 1,84–1,91 s |

**Processeur seul :**

| Extrait | Total PF · JF · Emby | 1er segment PF · JF | Sauts PF · JF |
|---|---|---|---|
| 1080p H.264 | **0,54** · 1,20 · 4,30 s | **0,12** · 0,60 s | **0,14–0,15** · 0,40–0,55 s |
| 4K SDR | **11,2** · 12,3 s · (11,1 s la veille) | **1,12** · 2,66 s | **1,63–1,73** · 3,58–3,88 s |
| 4K HDR (Interstellar) | 10,9 · (10,5 s la veille) · — | **1,17** · (2,48 s) | **1,22–1,82** · (2,75–3,44 s) |
| 4K HDR (Forrest Gump) | **9,6** · 10,2 · *7,4* s | **1,01** · 2,31 s | **1,64–2,02** · 2,95–3,67 s |

- **ProtoFlix est devant au total partout, sauf Interstellar sur le processeur**, où il est à 4 % derrière. Le démarrage et les sauts sont deux fois plus rapides. Sur le processeur, la conversion des 4K HDR passe de 15–19 s (FFmpeg de Debian, table) à 8,6–9,7 s.
- **En débit établi seul, sans le démarrage, Jellyfin reste 9 à 20 % devant sur le processeur en HDR, et environ 10 % sur l'iGPU.** Il encode en CRF 23, soit environ 3,8 Mb/s en SDR, contre 8 Mb/s pour ProtoFlix. Il travaille donc moins, pour une image moins fidèle : SSIM de 0,945, contre 0,986 pour ProtoFlix, mesuré le même jour (`docs/testing/benchmarks/ovh-protoflix-jellyfin-emby.md`).
- *Emby en italique : pas de mappage des tons HDR.*
- **Passes écartées :** quelques passes de Jellyfin et d'Emby ont pris 3 à 10 fois plus de processeur que d'habitude (Interstellar et Heart, de 46 à 128 s). La même chose est arrivée plus tôt à ProtoFlix et à Jellyfin. Le serveur, qui fait aussi tourner la production de Klarvi, en est probablement la cause (fréquence ou charge) ; la valeur de la veille est donnée entre parenthèses.
- **Défaut trouvé en chemin :** `strip --strip-unneeded`, dans le script de paquet, rendait le décodage dix fois plus lent (corrigé).

## FFmpeg intégré aux versions, sur l'iGPU (2026-11-10)

C'est le FFmpeg livré dans chaque version (ADR 0041, `bundle.sh`) : construit sur Debian 12, avec 23 bibliothèques jointes, mais la libva et le pilote iHD de la machine. Essayé sur le serveur OVH (Debian 12, noyau 6.1, iHD 23.1, UHD 750) face au paquet `protoflix-ffmpeg` construit pour Debian 12. Rien n'a été installé : le dossier est resté chez l'utilisateur d'essai.

- **Détection du serveur** (suite du moteur, `TestVAAPIChainOnARealDevice`) : la carte décode, mappe les tons, et n'a pas besoin des métadonnées de mastering, grâce au correctif 0002. Toute la suite du moteur passe.
- **iGPU, 30 s de 4K HDR10 (Forrest Gump) vers 1080p,** décodage, tons et encodage sur la carte : 4,67 à 4,79 s pour le FFmpeg intégré, contre 4,46 à 4,84 s pour le paquet. L'image est identique (SSIM 1,000). En SDR (Heart), 3,87 à 3,93 s contre 3,75 à 3,94 s.
- **Processeur, 10 s de la même 4K HDR10,** `tonemap_protoflix` et x264, 4 cœurs, 5 passes alternées : 4,42 à 4,44 s pour les deux, et le même temps processeur (16,3 s).
- **À part :** le pilote i915 de ce serveur écrit des avertissements sur la mise en veille de l'affichage, qui n'a pas d'écran (`DC state mismatch`). Il en écrivait déjà 413 avec l'ancien paquet : ce n'est pas FFmpeg, et l'encodage n'en souffre pas. Certaines passes ont été 3 à 10 fois plus lentes, pour les deux FFmpeg, comme déjà vu sur ce serveur ; elles sont écartées.

## Dans l'image Docker, sur l'iGPU (2026-11-10)

L'image (`deploy/docker/Dockerfile`) a été essayée sur OVH, avec la carte passée au conteneur (`/dev/dri`, groupe `render`). Docker 20.10 de Debian 12 y a été installé le temps de l'essai, sans toucher au pare-feu, puis retiré.

- **Le pilote Intel doit être `non-free`,** en Debian 12 comme en 13 : la version libre n'encode qu'à qualité fixe (CQP) et refuse le débit cible du serveur, si bien qu'il ne voyait pas la carte. Avec `non-free`, la détection trouve le décodage et les tons sur la carte, sans besoin des métadonnées de mastering (16 s, comme sur l'hôte).
- **Au calme, le conteneur va aussi vite que l'hôte,** en Debian 12 comme en 13 : 30 s de 4K HDR10 en 4,8 s sur la carte, et AAC à 0,16 s pour 10 s de son. L'image reste donc en Debian 13, dont les pilotes connaissent les cartes Intel récentes.
- **Fausse piste, corrigée :** une première série semblait montrer Debian 13 jusqu'à 60 fois plus lent sous Docker (AAC à 11,7 s). En réalité, la suite de tests du moteur tournait en même temps dans d'autres conteneurs. Ils se partagent un même groupe de contrôle (`system.slice`), alors que les essais en chroot passaient par la session SSH (`user.slice`) et gardaient leur part de processeur.

**Les fils d'x264 sur un processeur Intel à deux fils par cœur.** Sur le Xeon E-2386G (6 cœurs, 12 fils), 10 s de 4K HDR vers 1080p prennent :
- 3,6 à 3,9 s avec 6 fils x264, autant que de cœurs ;
- 9 à 17 s avec 9 à 12 fils ;
- 13 à 16 s avec le réglage automatique d'x264, qui en prend 18.

Le temps part dans `x264_8_trellis_coefn`, et ce n'est pas l'AVX-512 : l'interdire ne change rien. L'AMD Ryzen 7 5700G du poste de développement ne connaît pas cet effondrement. Le serveur borne déjà x264 à la moitié des processeurs logiques, 8 au plus (`encodeThreads`, 6 ici) : il n'en a jamais souffert. Seules des commandes FFmpeg lancées à la main sans `-threads` en souffraient, et elles avaient faussé plusieurs mesures « lentes » de ce serveur.

## Étape A : point de départ de la qualité (2026-11-10)

Banc `bench/quality.sh`. Chaque logiciel convertit avec son propre FFmpeg et ses propres arguments, relevés dans son code ou ses journaux, 10 s par scène, vers 1080p. Mesure : VMAF (`vmaf_v0.6.1`) et SSIM, avec un FFmpeg de banc construit par `bench/build-vmaf.sh`, jamais livré.
- **Encodage** : la sortie face à l'image du même logiciel juste avant l'encodage. Cela juge l'encodeur et ses réglages, quelle que soit la courbe de tons.
- **5 % pires** : moyenne des 5 % d'images les plus mauvaises, ce qu'un spectateur remarque.
- Sur les scènes SDR, le total face à la source réduite par spline36 donne les mêmes écarts.

| Scène | Jellyfin : débit, VMAF moyen / 5 % pires | Emby | ProtoFlix (réglage actuel) | ProtoFlix au débit de Jellyfin |
|---|---|---|---|---|
| Forrest Gump, clair (HDR) | 1,6 Mb/s : 94,8 / 86,4 | 1,2 : 92,0 / 84,3 | 4,5 : 98,2 / 92,1 | 1,7 : 95,0 / **79,7** |
| Forrest Gump, peau (HDR) | 1,7 : 90,4 / 87,4 | 1,3 : 88,1 / 85,2 | 4,2 : 95,8 / 93,8 | 1,6 : 90,2 / **83,2** |
| Interstellar, sombre (HDR) | 1,4 : 93,4 / 90,6 | 1,1 : 91,7 / 89,1 | 3,7 : 97,0 / 93,9 | 1,5 : 93,5 / **87,6** |
| Interstellar, aplats (HDR) | 0,9 : 91,0 / 89,0 | 0,7 : 89,8 / 87,5 | 3,5 : 94,9 / 93,2 | 0,9 : 90,8 / **83,3** |
| Heart, eau sombre (SDR) | 1,8 : 90,0 / 84,7 | 1,8 : 87,6 / 81,7 | 8,3 : 96,5 / 94,0 | 2,0 : 89,9 / **82,6** |
| Heart, feu (SDR) | 3,2 : 95,0 / 86,1 | 3,3 : 94,0 / 85,4 | 8,3 : 99,1 / 94,3 | 3,2 : 94,5 / **85,1** |
| Heart, détail (SDR) | 4,3 : 85,4 / 77,9 | 4,1 : 81,9 / 73,4 | 8,2 : 91,5 / 83,2 | 4,4 : 85,3 / **72,0** |

**Ce que ça dit :**
- **Avec ses réglages actuels, ProtoFlix a la meilleure image partout,** mais en dépensant 2 à 4 fois plus de débit que Jellyfin.
- **À débit égal, il fait jeu égal en moyenne, mais ses 5 % pires images perdent 1 à 6 points de VMAF.** Son débit moyen fixe répartit mal les bits : les images difficiles en manquent. Jellyfin, en qualité constante plafonnée (CRF 23), les protège. C'est l'objet de l'étape D.
- **Emby est derrière partout,** et ne mappe pas les tons HDR.
- **À l'œil,** sur l'image du milieu de chaque scène, les écarts sont faibles : ils se concentrent dans les pires images.

**Relevé en chemin :** `-skip_loop_filter noref`, retenu à l'étape 1 du premier plan, n'a jamais été branché dans le serveur.

**Pas encore mesuré :** le son. ViSQOL sera construit depuis ses sources officielles au début de l'étape E.

## Étape D : le réglage d'x264 (2026-11-10)

Banc `bench/ratecontrol.sh`, mêmes 7 scènes, VMAF face à l'image avant encodage. Chaque CRF est comparé au débit moyen fixe réglé sur le débit exact que ce CRF a produit : deux façons de dépenser les mêmes bits.

**À bits égaux, le CRF plafonné gagne sur les pires images** (VMAF moyen / 5 % pires) :

| Scène | CRF 22 plafonné | Débit moyen fixe, même débit |
|---|---|---|
| Forrest, clair, 1,6 Mb/s | 95,1 / 87,4 | 95,3 / 80,6 |
| Forrest, peau, 1,7 | 91,2 / 88,2 | 90,4 / 83,5 |
| Interstellar, sombre, 1,5 | 93,9 / 91,6 | 94,0 / 89,1 |
| Interstellar, aplats, 1,0 | 91,9 / 90,1 | 91,0 / 84,5 |
| Heart, eau sombre, 2,2 | 91,4 / 86,9 | 91,2 / 85,9 |
| Heart, feu, 3,6 | 96,3 / 87,9 | 96,0 / 87,3 |
| Heart, détail, 5,0 | 87,5 / 80,5 | 86,9 / 75,0 |

**Choix du CRF, sous le plafond actuel** (le débit que le serveur donne au client), face au réglage d'avant :
- **CRF 15** ne perd nulle part au-delà du bruit (0,3 point au pire) et gagne jusqu'à 2,4 points sur les pires images, à débit quasi égal.
- **CRF 16** économise 20 % sur certaines scènes, mais perd jusqu'à 0,8 point sur leurs pires images.
- **CRF 18** perd jusqu'à 1,7 point en moyenne. Écarté.

**Réglages fins au CRF 15 :**
- **`subme=4`** gagne sur toutes les scènes, jusqu'à 0,9 point en moyenne et 2,4 sur les pires images. Le `subme=1` d'avant avait été choisi au seul SSIM. Il coûte environ un tiers de plus à x264, soit à peu près 15 % de la conversion (mesuré sur le Ryzen, 4 cœurs bridés).
- **`aq-mode=3`** est mitigé : la moyenne monte un peu, les pires images baissent sur trois scènes (−0,7 sous l'eau), avec plus de débit. Non retenu.

**Retenu, dans le serveur (`codecArgs`) :** `-crf 15 -maxrate D -bufsize 2D`, `subme=4`. Face au réglage d'avant :

| Scène | Avant : VMAF moyen / 5 % pires | Après |
|---|---|---|
| Forrest, clair | 98,2 / 92,3 | 98,4 / 94,3 |
| Forrest, peau | 95,8 / 93,8 | 96,8 / 95,3 |
| Interstellar, sombre | 97,0 / 94,2 | 97,4 / 95,9 |
| Interstellar, aplats | 94,8 / 93,1 | 95,4 / 94,6 |
| Heart, eau sombre | 96,4 / 94,0 | 96,6 / 94,2, à 7,9 Mb/s au lieu de 8,3 |
| Heart, feu | 99,1 / 94,4 | 99,1 / 94,4 |
| Heart, détail | 91,5 / 83,2 | 92,8 / 85,7 |

Les encodeurs matériels (iGPU, Nvidia, Pixel) gardent leur réglage pour l'instant, et les copies hors ligne aussi : elles visent une taille de fichier. Les deux sont à mesurer à part.

**Le serveur OVH n'est pas fiable pour la vitesse.** Il traverse des phases où tout tourne 5 à 8 fois plus lentement, à fréquence normale : 0,32 instruction par cycle au lieu de 2 à 3, et 88 % des cycles à attendre la mémoire, pour peu de défauts de cache. L'iGPU dort pendant ce temps. Le serveur ne charge pas le pilote qui compterait les erreurs de mémoire (EDAC). Les mesures de qualité n'en dépendent pas ; celles de vitesse se font ailleurs, ou en alternance stricte.

### À distance : la taille de l'image sous une limite de débit (2026-11-11)

Banc `bench/distance.sh`, mêmes 7 scènes, x264 réglé comme le serveur (CRF 15 plafonné, `subme=4`). Pour chaque limite du client, chaque taille est encodée avec tout le budget (90 % de la limite), ramenée en 1080p comme le ferait le lecteur, puis notée au VMAF face à la même image 1080p avant encodage. Moyenne des 7 scènes, VMAF moyen / 5 % pires :

| Limite | 1080p | 720p | 540p | 480p | 360p | Choix d'avant |
|---|---|---|---|---|---|---|
| 6 Mb/s | **96,2 / 92,8** | 93,5 / 89,4 | 89,3 / 84,5 | 87,1 / 81,8 | 78,3 / 71,7 | 720p |
| 4 Mb/s | **94,8 / 90,2** | 92,9 / 88,2 | 89,1 / 84,2 | 87,0 / 81,8 | 78,3 / 71,7 | 720p |
| 3 Mb/s | **93,3 / 87,5** | 92,0 / 87,0 | 88,6 / 83,2 | 86,8 / 81,2 | 78,3 / 71,7 | 480p |
| 2 Mb/s | 90,1 / 82,1 | **89,9 / 83,6** | 87,3 / 81,4 | 85,5 / 79,3 | 78,1 / 71,6 | 480p |
| 1,5 Mb/s | 86,7 / 76,4 | **87,5 / 79,7** | 85,8 / 78,9 | 84,1 / 77,3 | 77,4 / 70,1 | 360p |

- **La règle d'avant réduisait l'image bien trop tôt.** Elle demandait 80 % du débit nominal de chaque taille, alors que le CRF plafonné tire bien mieux parti d'un petit budget. À 3 Mb/s, elle donnait du 480p, 6 points sous le 1080p en moyenne, et jusqu'à 11 points de moins sur certaines scènes (Forrest, peau). À 1,5 Mb/s, elle donnait du 360p, 10 points sous le 720p.
- **Nouvelle règle** (`heightForBudget`) : 1080p dès 2,7 Mb/s de budget (limite de 3 Mb/s), 720p dès 1,3 Mb/s, puis 480p et 360p par extrapolation, ces débits n'étant pas mesurés. 1440p et 2160p ne changent pas.
- **Entre 2 et 3 Mb/s**, le 720p garde mieux les scènes difficiles (feu, détail : 3 à 7 points de plus sur les pires images), alors que le 1080p ne gagne que 0,2 point en moyenne. Le 720p est donc choisi.
- **`ref=3` et `me=umh`** ne changent rien, à 0,1 point près. Non retenus.
- Le débit donné à l'image est tout le budget, x264 n'en prenant que ce qu'il lui faut. Une image 1080p coûte environ 1,5 fois plus de calcul que du 720p ; `MaxHeight` borne toujours ce que la machine tient.

## Étape E : le son (2026-11-10)

Extraits de 15 s, 5.1 à 48 kHz, décodés sans perte :
- Interstellar (DTS-HD MA, sans perte) : dialogue en salle de réunion, et couloir avec ambiance ;
- Heart (E-AC-3) : feu, puis scène sous l'eau avec musique et ambiance ;
- Forrest Gump (AAC) : dialogue dans le bus.

**Passage de 5.1 à stéréo** (`bench/downmix.sh`), mesuré selon EBU R128. « Voix » est l'écart entre le canal central, passé seul dans le même mélange, et tous les autres canaux.

| Extrait | Lo/Ro standard : intensité, voix, crête | Voix +3 dB |
|---|---|---|
| Forrest, bus | −29,8 LUFS, +24,5 LU, −18,4 dBTP | −26,8, +27,5, −15,4 |
| Heart, eau | −26,3, −5,9, −8,7 | −25,6, −2,9, −7,1 |
| Heart, feu | −24,4, −13,6, −9,9 | −24,3, −10,6, −7,4 |
| Interstellar, couloir | −29,2, +2,4, −11,5 | −27,2, +5,4, −8,6 |
| Interstellar, dialogue | −34,8, +10,8, −18,4 | −31,7, +13,8, −15,4 |

- **Erreur corrigée le jour même :** le banc mesurait d'abord le `-ac 2` de FFmpeg écrit en FLAC, donc en nombres entiers. FFmpeg baisse alors tout le mélange de 7,7 dB pour ne jamais écrêter : les canaux avant passent à 0,41, le centre et les arrières à 0,29. Mais vers l'AAC, qui reçoit des nombres flottants, il garde les niveaux standard. Le serveur était donc déjà au bon niveau : −30,1 LUFS sur un vrai film du Pixel, avant comme après.
- **Ce qui change vraiment :** le passage se fait explicitement aux niveaux Lo/Ro (ITU-R BS.775), suivi d'un limiteur à −1 dBFS qui compense son propre délai. Avant, rien n'empêchait une somme de dépasser le niveau maximal, que le lecteur aurait écrêtée. Ce n'est le cas d'aucun des extraits mesurés, dont les crêtes restent de 4 à 18 dB en dessous.
- **Seulement quand la source a plus de canaux que la sortie** (`Downmix` de la décision) : une source stéréo n'est pas touchée.
- **Voix +3 dB** fait ressortir les dialogues de 3 LU. C'est un choix de confort, devenu une option du compte le 2026-11-11 : « Voix renforcée », dans la page Compte du web (`voice_boost` des préférences). Le serveur met alors le centre à 1,0 au lieu de 0,707 (`center_mix_level=1`), avec le même limiteur. Elle ne vaut que pour un passage en stéréo : vers une sortie 5.1, le centre garde son canal. Un client qui ne connaît pas l'option ne l'efface pas en renvoyant ses préférences.

**Codecs** (`bench/audio.sh`, ViSQOL en mode audio, sur le mélange Lo/Ro, gauche et droite notées à part puis moyennées ; MOS-LQO, environ 4,7 au mieux) :

| Extrait | AAC `fast` 192 (avant) | AAC `twoloop` 192 | `twoloop` 160 | `twoloop` 128 | Opus 128 | Opus 96 |
|---|---|---|---|---|---|---|
| Forrest, bus | 4,686 | 4,681 | 4,663 | 4,633 | 4,704 | 4,677 |
| Heart, eau | 4,626 | 4,635 | 4,577 | 4,484 | 4,648 | 4,580 |
| Heart, feu | 4,542 | **4,626** | 4,551 | 4,378 | 4,624 | 4,573 |
| Interstellar, couloir | 4,662 | 4,661 | 4,622 | 4,578 | 4,647 | 4,598 |
| Interstellar, dialogue | 4,702 | 4,679 | 4,662 | 4,602 | 4,635 | 4,619 |

- **`twoloop` (le codeur par défaut de FFmpeg) est retenu à 192 kb/s.** Il gagne nettement sur la scène la plus chargée, et fait jeu égal ailleurs. Mesuré au niveau Lo/Ro, celui que reçoit vraiment l'encodeur. Sur le même son baissé de 7,7 dB, `fast` faisait illusion. `twoloop` coûte deux fois plus de calcul, mais 15 s de son passent en 0,5 s sur un cœur.
- **Opus n'apporte rien** face à l'AAC `twoloop` à 192 kb/s, et perd sur le dialogue d'Interstellar. Non retenu.
- **Baisser le débit de l'AAC** coûte vite : à 128 kb/s, jusqu'à −0,25.

## Le filtre de tons, plus vite que `tonemapx` partout (2026-11-11)

Banc `bench/tons.sh` : le filtre seul, sur 120 images 1080p HDR10 gardées brutes en mémoire, avec le temps de lecture retiré. `tonemapx` reçoit les réglages que Jellyfin lui donne. Médiane de 5 à 7 passes alternées.

**Ce qui a payé :**
- **Le gamma d'un bloc d'un seul tenant.** Un diagnostic qui le supprimait divisait le temps par deux. Calculé à la fin du travail de chaque pixel, il attendait le reste ; et avec les 16 registres de l'AVX2, le compilateur débordait sur la pile. Le bloc calcule désormais d'abord la lumière linéaire de ses 32 pixels, puis ses 12 gammas, indépendants les uns des autres. **−26 % en AVX2.**
- **Une version AVX-512** : 16 voies et 32 registres, choisie à l'exécution. Option `avx512=0` pour comparer.
- **Un gamma moins cher** : un polynôme de degré 3 au lieu de 4 (erreur maximale 8,5e-5, soit 0,022 niveau en 8 bits), et l'exposant découpé en flottants au lieu de deux multiplications entières (10 cycles chacune sur Intel).

**Ce qui n'a rien donné :** le gamma lu dans une table (−3 %) ; les indices de table passés par la mémoire au lieu d'extractions (+1 %).

**Image :** AVX2 et AVX-512 donnent la même image au bit près, sur 1920×1080, 1918×1078, 1000×562 et 34×18, en entrée planaire comme en P010. Face à l'ancienne version, le PSNR est de 78,4 dB et 0,09 % des octets diffèrent d'un niveau (le nouveau polynôme). La version générique reste à 72,5 dB de l'AVX2.

| Machine | Extrait, cœurs | Avant | **Maintenant** | `tonemapx` |
|---|---|---|---|---|
| Xeon E-2386G (OVH), AVX2 | Interstellar, 1 | 1186 ms | **863 ms** | 1053 ms |
| | Interstellar, 4 | 351 ms | **268 ms** | 320 ms |
| Xeon E-2386G, AVX-512 | Interstellar, 1 | — | **699 ms** | 1053 ms |
| | Interstellar, 4 | — | **215 ms** | 320 ms |
| Ryzen 7 5700G (PC), AVX2 | Forrest, 1 | 939 ms | **660 ms** | 1003 ms |
| | Forrest, 4 | 371 ms | **248 ms** | 387 ms |
| | Interstellar, 1 | 1485 ms | **893 ms** | 1282 ms |
| | Interstellar, 4 | 392 ms | **250 ms** | 385 ms |

Sur l'Intel, ProtoFlix était derrière `tonemapx` de 8 à 17 %. Il est maintenant devant de 16 à 18 % en AVX2, et de 33 à 34 % en AVX-512. Sur l'AMD, il est devant de 30 à 36 %. Le serveur OVH n'étant pas fiable pour la vitesse, ces mesures sont faites en alternance stricte et au calme.

## Étape B : le HDR gardé vers un écran HDR (2026-11-11)

Avant, un film HDR qu'il fallait convertir, par exemple pour tenir le débit d'une connexion, perdait toujours son HDR, même vers une télé HDR. Maintenant, quand le client a déclaré un écran HDR10 et le HEVC Main 10, le serveur lui envoie du **HEVC Main 10 en HDR10** au lieu d'une image mappée en SDR.

**La chaîne**, sur la carte de bout en bout : `scale_vaapi=…:format=p010`, puis `hevc_vaapi -profile:v main10 -tag:v hvc1`. Rien n'est mappé. Les images gardent leurs repères de couleur (BT.2020, PQ) et leurs métadonnées de mastering et de niveau lumineux, que l'encodeur réécrit dans le flux. Le décodage, la réduction et l'encodage restent sur la carte.

**Contrôles :**
- **Les métadonnées arrivent.** Sur Forrest et Interstellar, le flux produit porte BT.2020, PQ, le mastering display et MaxCLL/MaxFALL de la source, à l'identique. Le test sur l'iGPU les cherche dans les segments HLS eux-mêmes.
- **La détection au démarrage** fait passer un flux HDR10 de x265 par la chaîne exacte de lecture, puis vérifie avec `showinfo` que la sortie dit encore tout cela. Sinon la capacité n'est pas annoncée.
- **L'image ne bouge pas.** Elle est mesurée face à la source réduite en 10 bits par zscale, dans le même signal PQ (presque uniforme pour l'œil) :

| Extrait (20 s) | Débit | PSNR Y | SSIM | Écart de luminance moyen | Vitesse |
|---|---|---|---|---|---|
| Forrest, 4K → 1920×802 | 8 Mb/s | 46,4 dB | 0,9953 | 0,13 / 1023 | 1,9× |
| | 12 Mb/s | 46,6 dB | 0,9960 | 0,13 / 1023 | 2,3× |
| Interstellar, 4K → 1080p | 8 Mb/s | 48,0 dB | 0,9972 | 0,09 / 1023 | 1,7× |
| | 12 Mb/s | 48,1 dB | 0,9974 | 0,09 / 1023 | 1,7× |

Aucune dérive de couleur ou de lumière, et un écart dû à la seule compression. Le HEVC gagne peu de 8 à 12 Mb/s : le débit qu'il reçoit, celui d'un encodeur matériel H.264, est généreux. Le baisser relève de l'étape C.

**Quand ce n'est pas fait :**
- Écran SDR, client sans HEVC 10 bits (Chrome, Firefox), HLG, Dolby Vision profil 5 : les tons sont mappés comme avant.
- Sous-titre image incrusté, ou désentrelacement : l'image doit passer en mémoire, donc les tons sont mappés comme avant.
- Si la carte échoue au lancement, le repli sur le processeur mappe les tons, au lieu d'envoyer en H.264 une image HDR délavée.
- Le Dolby Vision sur base HDR10 part comme cette base.

**Pas encore :** le Pixel n'a pas cette chaîne (Nvidia l'a depuis le 2026-11-23, voir le portable hybride). Le HDR n'est pas non plus gardé sur le processeur seul, car x265 est trop lent en direct. Reste aussi à regarder le résultat sur la télé de référence.

## Étape C : le HEVC de la carte au lieu de son H.264 (2026-11-11)

Banc `bench/hevc.sh` sur l'UHD 750. Chaque scène est faite comme le serveur la fait sur la carte (décodée, réduite en 1080p, tons HDR mappés sur la carte), puis gardée sans perte. Les deux encodeurs partent de cette même image et sont notés au VMAF contre elle : seuls l'encodeur et le débit changent. 12 Mb/s est le débit que le serveur donne à un encodeur matériel en 1080p.

| Scène | H.264 12 Mb/s | **HEVC 12 Mb/s** | HEVC 8 Mb/s | H.264 8 Mb/s |
|---|---|---|---|---|
| Forrest, clair | 99,19 / 96,51 | **99,41 / 97,45** | 99,29 / 96,94 | 99,01 / 95,96 |
| Forrest, peau | 98,73 / 97,33 | **98,98 / 97,80** | 98,65 / 97,35 | 98,33 / 96,85 |
| Interstellar, sombre | 99,10 / 96,93 | **99,25 / 97,49** | 99,09 / 97,08 | 98,80 / 96,23 |
| Interstellar, aplats | 97,09 / 96,06 | **97,33 / 96,22** | 97,08 / 95,97 | 96,65 / 95,33 |
| Heart, eau sombre | 98,07 / 95,22 | **98,40 / 96,06** | 98,04 / 95,52 | 97,44 / 94,30 |
| Heart, feu | 99,56 / 95,88 | **99,70 / 97,28** | 99,61 / 96,73 | 99,40 / 94,96 |
| Heart, détail | 96,02 / 91,94 | **97,64 / 95,44** | 95,85 / 91,99 | 93,47 / 87,97 |

VMAF moyen / moyenne des 5 % pires images. La scène de Tulsa, presque noire, n'est pas retenue.

- **À débit égal**, le HEVC gagne sur chaque scène : de 0,14 à 1,62 point en moyenne, et jusqu'à 3,5 points sur les pires images (Heart, détail).
- **Avec un tiers de débit en moins** (8 contre 12 Mb/s), il égale le H.264 : au pire 0,17 point de moins en moyenne, sous le seuil de 0,5 point des règles du plan, et autant ou mieux sur les pires images.

**Retenu :**
- Le serveur garde son débit et sort du HEVC vers les clients qui le lisent (télé Android, mobile, Safari), pour une meilleure image.
- Sur une connexion limitée, le HEVC n'a plus la pénalité d'un tiers que reçoit l'encodeur matériel H.264 pour choisir la taille de l'image : à 4 Mb/s, l'image reste plus grande.
- Chrome et Firefox gardent le H.264, car leur profil n'a pas le HEVC.
- Le repli sur le processeur reste en H.264 (x264).
- La carte doit avoir fait et relu du HEVC au démarrage (`EncodesHEVC`).

## Étape C sur le Pixel : le HEVC de la puce (2026-11-14)

La puce du Pixel 6 (MFC) encode aussi le HEVC Main en 8 bits. Elle n'encode pas le Main 10 par `hevc_v4l2m2m` : le HDR ne peut donc pas être gardé sur le Pixel par cette voie.

**La méthode, banc `bench/hevc-pixel.sh` :**
- Les 8 scènes de `hevc.sh` sont faites sur la carte d'OVH comme le serveur les fait, puis gardées presque sans perte (x264, CRF 4) pour voyager.
- Le Pixel les encode avec les arguments du serveur (`gs101Codec`), en H.264 et en HEVC, à 12, 8, 6 et 4 Mb/s.
- Elles sont notées au VMAF sur OVH, contre le fichier que la puce a reçu.

**Différence HEVC moins H.264, au même débit :**

| Scène | 12 Mb/s | 8 Mb/s | 6 Mb/s | 4 Mb/s |
|---|---|---|---|---|
| Forrest, clair | +0,50 / +1,42 | +0,61 / +1,89 | +0,70 / +2,22 | +0,89 / +2,76 |
| Forrest, peau | +1,15 / +1,54 | +1,58 / +1,69 | +1,93 / +2,30 | +2,53 / +1,82 |
| Interstellar, sombre | +0,86 / +2,08 | +1,11 / +2,61 | +1,30 / +2,43 | +2,05 / +5,53 |
| Interstellar, aplats | +1,78 / +1,96 | +1,60 / +2,09 | +1,64 / +2,25 | +1,81 / +2,80 |
| Heart, eau sombre | −0,41 / −1,88 | −0,18 / −1,28 | +0,78 / −0,32 | +1,45 / +4,13 |
| Heart, feu | −0,11 / −0,62 | −0,08 / −0,49 | +0,03 / +1,08 | +1,10 / +5,34 |
| Heart, détail | −0,35 / −0,71 | +0,23 / −0,01 | +0,88 / +0,71 | +2,41 / +3,48 |
| Tulsa | +0,83 / +0,96 | +1,21 / +1,54 | +1,32 / +1,72 | +1,38 / +1,94 |

Écart de VMAF moyen / écart sur la moyenne des 5 % pires images. À 12 Mb/s, le H.264 de la puce fait de 94,9 (Heart, détail) à 99,5 de moyenne.

**Ce que ça dit :**
- **À 6 Mb/s et moins,** le HEVC de la puce gagne partout, jusqu'à 5,5 points sur les pires images. Il ne perd qu'une fois, 0,32 point sur les pires images de Heart, eau sombre, à 6 Mb/s.
- **À 8 et 12 Mb/s,** il recule sur le grain de Heart, jusqu'à 1,9 point sur les pires images. Ce n'est pas le cas du HEVC de l'iGPU.
- **Il ne rattrape pas la part de débit en plus** donnée à l'encodeur matériel : le HEVC à 4 Mb/s reste derrière le H.264 à 6 Mb/s sur Heart.

**Retenu :**
- **Sans limite de débit,** le Pixel garde son H.264 à 12 Mb/s en 1080p.
- **Quand le flux est tenu à 6 Mb/s ou moins** (une limite du client, comme une connexion à distance, ou une source de peu de débit), il sort du HEVC vers les clients qui le lisent. C'est le cas où la conversion sert le plus.
- **La pénalité de taille d'image** de l'encodeur matériel reste, en HEVC aussi.
- **Le serveur l'apprend au démarrage** : la puce doit avoir fait et relu du HEVC (`HEVCMaxBitrate` à 6 Mb/s pour le Pixel, sans limite pour l'iGPU).
- **Essayé sur le Pixel :** des segments HLS en fMP4, étiquette `hvc1`, chacun lisible seul avec l'en-tête.

**Relevé en chemin :** la scène de Tulsa de `hevc.sh` partait à 300 s, la fin du film. Elle ne gardait que 7 images, d'où « presque noire ». Elle part maintenant à 120 s.

## Étape F : le HLG dans `tonemap_protoflix` (2026-11-11)

Avant, un film HLG passait par la chaîne de filtres (zscale, tonemap, zscale), et seul le HDR10 profitait du filtre de ProtoFlix. Le filtre lit maintenant le HLG aussi, comme BT.2100 le prévoit pour un écran de 1000 nits :
1. l'inverse de l'OETF HLG, canal par canal, donne la lumière de la scène ;
2. l'OOTF (gamma système 1,2) multiplie les trois canaux par la luminance de la scène à la puissance 0,2 ;
3. le reste est celui du PQ : primaires BT.709, Hable, gamma.

Les deux transformations sont lues dans des tables. Le choix suit chaque image (`trc=auto`), ou l'option `trc=hlg`, que le serveur donne explicitement : un FFmpeg plus ancien refuse cette option, au lieu de prendre l'image pour du PQ.

Banc `bench/hlg.sh` : extraits HLG faits depuis les films HDR10 (conversion exacte en flottants), filtre face à la chaîne actuelle, 5 s en 1080p.

| Extrait | PSNR Y / U / V | SSIM | Luminance moyenne, écart | Filtre, 1 cœur | Chaîne, 1 cœur |
|---|---|---|---|---|---|
| Forrest | 59,8 / 49,0 / 51,3 dB | 0,9989 | +0,03 | 654 ms | 2528 ms |
| Interstellar | 56,4 / 46,7 / 47,8 dB | 0,9987 | +0,13 | 874 ms | 3392 ms |
| Interstellar, aplats | 56,5 / 48,2 / 46,1 dB | 0,9986 | +0,13 | 900 ms | 3391 ms |

- **Même image que la chaîne**, à l'œil comme aux mesures. L'interprétation du HLG par zimg (OOTF comprise) est donc la même.
- **3,8 fois plus vite** sur un cœur.
- **Le PQ ne bouge pas.** Le travail des lignes est construit deux fois, une pour le PQ et une pour le HLG, et le choix se fait une fois par ligne. Une première version testait le HLG dans la boucle : elle coûtait 3,5 % au PQ, et AVX2 et AVX-512 n'étaient plus identiques au bit près. Maintenant, le PQ sort au bit près comme avant et à la même vitesse (691 ms contre 694 ms, 218 contre 226 ms sur 4 cœurs). AVX2 et AVX-512 restent identiques au bit près, en PQ comme en HLG ; la version générique reste à 2 niveaux près.
- **Le serveur** détecte au démarrage si le filtre lit le HLG (`ToneFilterHLG`), puis l'utilise pour le HLG mappé sur le processeur. Sinon, il garde la chaîne.

## Étape F : le pic de chaque scène, mesuré à la volée (2026-11-11)

Jusqu'ici, le blanc de l'image SDR était fixé au pic annoncé par le film (souvent 1000 nits) pour tout le film. Une scène qui ne monte qu'à 200 ou 300 nits sortait donc sombre et terne : c'est la plainte la plus courante sur les conversions HDR vers SDR.

**Option `dynamic=1` de `tonemap_protoflix`, en PQ :**
- **Mesure :** à chaque image, sur un pixel sur seize, le 99,9e centile de la plus forte composante R'G'B'. Un petit reflet ne fixe pas le blanc.
- **Lissage :** en log2 sur 20 images (environ une seconde). À un changement de plan net, quand la moyenne de l'image saute, le pic est pris tel quel.
- **Bornes :** jamais au-dessus du pic annoncé par le film. Jamais au-dessous de `min_peak`, 300 nits par défaut, pour qu'une nuit reste une nuit.

**La référence : libplacebo**, le moteur de rendu de mpv, avec sa propre détection du pic et la même courbe Hable (`bench/peak.sh`, et libplacebo par le FFmpeg de Jellyfin en Vulkan sur l'UHD 750). Le plancher a été choisi face à elle. PSNR Y de nos images face aux siennes, sur 10 s par scène :

| Scène | Pic fixe | Plancher 203 nits | **300 nits** | 400 nits | 500 nits |
|---|---|---|---|---|---|
| Forrest, clair | 24,3 dB | 27,9 | **45,8** | 34,9 | 30,0 |
| Forrest, peau | 24,6 | 32,9 | **41,2** | 32,2 | 29,1 |
| Forrest, fin | 23,8 | 32,7 | **38,3** | 30,9 | 28,0 |
| Interstellar, sombre | 27,6 | 28,5 | **30,3** | 31,4 | 31,4 |
| Interstellar, aplats | 31,1 | 33,2 | **39,3** | 43,4 | 39,2 |
| Interstellar, fin | 30,2 | 28,4 | **29,7** | 34,9 | 38,5 |
| Moyenne | 26,9 | 30,6 | **37,4** | 34,6 | 32,6 |

Avec le pic fixe, notre image est 24 à 31 dB loin de libplacebo, nettement plus sombre (luminance moyenne 10 à 15 % sous la sienne). Avec le pic mesuré et un plancher de 300 nits, elle la rejoint : 37,4 dB en moyenne, jusqu'à 45,8.

**Sur 20 s par scène** (`bench/peak.sh`, pic fixe → pic mesuré) :

| Scène | Pic utilisé (min / médiane / max) | Plus grand saut d'une image à l'autre | Luminance moyenne | Pixels au blanc | Temps, 1 cœur |
|---|---|---|---|---|---|
| Forrest, clair | 300 / 300 / 300 | 0 % | 86,5 → 101,1 | 0 → 0 % | 1967 → 2167 ms |
| Forrest, peau | 300 / 300 / 300 | 0 % | 64,4 → 74,4 | 0 → 0 % | 1961 → 2146 ms |
| Forrest, fin | 300 / 300 / 300 | 0 % | 64,4 → 74,4 | 0 → 0 % | 1971 → 2186 ms |
| Interstellar, sombre | 300 / 300 / 377 | 4,4 % | 59,3 → 68,8 | 0 → 0,06 % | 2613 → 2902 ms |
| Interstellar, aplats | 300 / 300 / 300 | 0 % | 44,9 → 51,6 | 0 → 0 % | 2612 → 2865 ms |
| Interstellar, fin | 300 / 300 / 391 | 6,8 % | 77,2 → 90,5 | 0 → 0,02 % | 2656 → 2881 ms |

- **Ces masters montent rarement au-dessus de 300 nits.** Le pic mesuré reste donc souvent au plancher. Le gain vient surtout de là : le blanc ne se règle plus sur un pic de 1000 nits que le film n'atteint presque jamais.
- **Le pic change sans à-coup**, de 7 % au plus d'une image à l'autre. Aucune respiration n'est visible.
- **Les hautes lumières tiennent** : au plus 0,06 % des pixels partent au blanc.
- **Coût : environ 10 % du filtre.** La mesure se fait sur un seul fil, avant le travail en parallèle. Ça reste bien moins qu'une conversion.
- **Le serveur** détecte au démarrage un filtre qui sait le faire (`ToneFilterDynamic`, même construction que le HLG). Il s'en sert pour le HDR10 mappé sur le processeur, avec le pic du film comme plafond. Le HLG, scène et écran de référence fixés par la norme, et les tons faits par la carte (VAAPI, Pixel) restent comme avant.

## Étape F : le Dolby Vision profil 5 (2026-11-11)

Un film en profil 5 n'a pas d'image BT.2020 : son signal IPT n'a ses vraies couleurs qu'une fois remis en forme par les données RPU de chaque image. Sans elles, il sort vert et violet. Le serveur refusait donc de le convertir (`hdr_tonemap_unavailable`), et il ne se lisait que sur un appareil Dolby Vision.

**`tonemap_protoflix` le remet en forme comme libplacebo** (le moteur de mpv) lit les données de FFmpeg. Pour chaque image :
1. **Les pivots et les coefficients** sont lus du RPU (pivots sur 2^bl_bit_depth, coefficients sur 2^coef_log2_denom).
2. **Chaque composante** prend le morceau de courbe où tombe l'échantillon : un polynôme, ou un MMR, qui combine les trois composantes et leurs produits jusqu'au troisième ordre.
3. **Les matrices :** la matrice du RPU donne L'M'S', le PQ donne la lumière linéaire, puis la matrice LMS → BT.2020 (celle de libplacebo, multipliée par celle du RPU).
4. **La suite** est celle du PQ. Le pic est celui de la source annoncée par le RPU ; avec `dynamic=1`, c'est le pic de chaque image (niveau 1 du RPU), lissé comme en PQ.

La remise en forme est vectorisée : chaque morceau de courbe est calculé pour toutes les voies, et chaque voie garde le sien. C'est 2,5 fois plus rapide qu'un calcul voie par voie, avec la même image au bit près.

**Échantillon :** « Mystery Box Dolby Vision Profile 5 », cité par le wiki de Kodi : 4K à 60 i/s, 99 s, profil 5 niveau 9, source annoncée à 1001 nits. `bench/dovi.sh`.

**Le décodage, seul :** libplacebo décode le profil 5 en PQ BT.2020, sans mappage des tons ; notre chemin PQ, déjà validé, le mappe ; puis on le compare à notre chemin profil 5, au même pic.

| Moment | PSNR Y / U / V | SSIM | Luminance moyenne, nous / libplacebo |
|---|---|---|---|
| 5 s | 49,1 / 46,2 / 46,0 dB | 0,9944 | 136,4 / 136,7 |
| 30 s | 31,0 / 40,2 / 40,0 dB | 0,9812 | 64,5 / 64,7 |
| 60 s | 42,2 / 52,3 / 50,0 dB | 0,9951 | 54,3 / 54,3 |
| 85 s | 52,1 / 50,8 / 50,5 dB | 0,9966 | 116,6 / 116,7 |

- **Même décodage que libplacebo :** la luminance moyenne est à 0,3 niveau près, et à l'œil les images sont identiques.
- **À 30 s, l'écart est plus grand.** De la fumée rouge et jaune très saturée y sort de ce que le BT.709 peut afficher, et chacun l'écrête à sa façon.
- **Face au rendu complet de libplacebo** (sa propre courbe Hable), notre image est environ 5 % plus claire, le même écart qu'en HDR10, qui tient à la normalisation de la courbe et pas au Dolby Vision.
- **Le chemin réel du serveur marche :** le RPU survit à la réduction par zscale et par scale, et au décodage par VAAPI, qui donne la même image au bit près que le décodage logiciel. Réduit par la carte, l'écart est celui d'un autre algorithme de réduction (39 dB en luminance).
- **Coût :** 5,4 s de filtre pour 10 s de 1080p60 sur un cœur, 1,6 fois le chemin PQ (3,3 s).
- **Rien ne bouge ailleurs :** PQ (pic fixe et pic mesuré, AVX2, AVX-512, version générique) et HLG sortent au bit près comme avant.

**Le serveur** sait au démarrage que son filtre fait le profil 5 : aucune image de test ne porte de RPU, donc il le lit dans l'aide du filtre (`ToneFilterDoVi`). Un film en profil 5 est alors converti par ce filtre, même s'il est marqué PQ, avec `trc=dovi`. Sans ce filtre, il reste refusé. Le test `TestDolbyVision5ThroughTheEngine` fait passer le vrai film par le moteur quand `PROTOFLIX_DV5_SAMPLE` le désigne.

## Étape H : arm64, le Pixel compris (2026-11-11)

**Construction croisée** au lieu de l'émulation : `CROSS=aarch64-linux-gnu` dans `build.sh` et `bundle.sh` prend le compilateur arm64 de Debian 12 et les bibliothèques `-dev:arm64` (multiarch). Sur 4 cœurs d'OVH, la construction prend une dizaine de minutes, là où l'émulation prenait plus d'une heure. `bundle.sh` trouve les bibliothèques par les en-têtes ELF (`readelf`), puisque le programme ne tourne pas sur la machine qui construit. `deploy/package/ffmpeg.sh` fait de même dans un conteneur amd64. Le dossier arm64 pèse 55 Mo.

**Sur le Pixel 6, à côté de ProtoFlix, sans le toucher :**
- `scale_g2d`, `tonemap_protoflix`, les codecs V4L2 du MFC et `av1_bigocean` sont là ;
- les trois essais de démarrage du serveur pour la puce passent : G2D, HEVC encodé puis décodé, tons HDR10 sur le G2D ;
- un vrai film 4K HDR10 (HEVC 10 bits), 30 s converties en 1080p SDR par la chaîne du serveur (décodage MFC, `scale_g2d` avec `tonemap=bt2390`, `h264_v4l2m2m` à 8 Mb/s), **donne le même fichier au bit près** qu'avec le FFmpeg de Pixel Server ;
- le temps est le même : 7,6 s contre 8,1 s, puis 8,4 s, pour 30 s de film. Un essai à 20,8 s tombait pendant le début d'une lecture sur la TV, et n'est pas retenu.

**Le Pixel y est passé le 2026-11-11 à 22:46** (`/opt/protoflix-test/ffmpeg`, pour le serveur et pour le service média). Au démarrage, le serveur reconnaît la puce comme avant (`gs101`, tons sur le G2D, décodage), et en plus notre filtre de tons avec le HLG, le pic de chaque scène et le Dolby Vision 5. Le HDR10 reste converti par le G2D. Le filtre de tons sert à ce que le G2D ne sait pas faire.

**Le filtre de tons sur les cœurs ARM** (code générique, sans NEON) : 30 s d'un film 4K HDR10, décodé par le MFC, réduit en 1080p P010 par le G2D, puis converti par `tonemap_protoflix`, prennent 19,1 s, soit 1,6 fois le temps réel ; 20,1 s avec le pic mesuré. Le G2D seul prend 7,6 s. Un flux Dolby Vision 5 ou HLG passe donc, ce que le Pixel ne savait pas faire avant ; plusieurs à la fois demanderont la version NEON.

## Étape H : le filtre de tons sur ARM (2026-11-12)

**Le code générique était huit fois plus lent sur ARM que sur x86** : 21 images 1080p par seconde sur un Cortex-X1 à 2,8 GHz, le gros cœur du Pixel 6, contre environ 180 sur un cœur x86. Ses vecteurs de huit flottants prennent deux registres NEON chacun, et le travail d'un bloc ne tenait plus dans les 32 registres : 6 000 accès à la pile dans la fonction des lignes.

**Trois changements :**
- **Une version NEON à quatre voies,** un registre par vecteur, choisie au démarrage sur ARM. La gamma y est calculée comme en AVX2, sans la table de 256 Ko : les douze puissances de 2^(1/12) tiennent dans trois registres, et une recherche d'octets (`tbl`) les choisit.
- **Le P010 lu en vecteurs** (décalages, chrominance séparée par permutation), pour toutes les versions. Le P010 est ce que donnent le G2D du Pixel et les cartes.
- **Six tranches par fil au lieu d'une,** distribuées à mesure que les fils se libèrent, et la mesure du pic de chaque scène découpée elle aussi, avec un histogramme par tranche additionné ensuite. Sur un processeur à gros et petits cœurs (le Pixel 6 en a 2 X1, 2 A76 et 4 A55), chaque image attendait la tranche d'un petit cœur, 3,5 fois plus lent.

**Sur le Pixel 6**, 300 images 1080p, un gros cœur :

| Entrée | Avant | NEON |
|---|---|---|
| 10 bits planaire | 13,8 s | 8,6 s |
| P010 | 15,6 s | 8,8 s |

**La chaîne du serveur,** 30 s de film 4K HDR10 (décodage MFC, G2D vers 1080p P010, filtre de tons, encodeur MFC) :
- pic fixe : 18,9 s avant, **12 à 13 s** après ;
- pic de chaque scène : 20,4 s avant, **13,4 à 14,7 s** après ;
- G2D seul, pour comparer : 7,7 s.

Les écarts entre essais viennent de la chauffe du téléphone. Un film HLG ou Dolby Vision 5 passe donc à plus de deux fois le temps réel.

**L'image :** NEON s'écarte du code générique de 62 à 74 dB de PSNR (la gamma calculée au lieu de la table, comme en AVX2), en PQ comme en HLG. Le P010 et le 10 bits planaire donnent la même image au bit près. Sur x86 (OVH), l'image ne change pas au bit près, en AVX2 comme en AVX-512 et pic de chaque scène compris. Le P010 y gagne 10 % en AVX-512, et la mesure découpée 12 % sur 4 fils.

## Étape G : le démarrage et les sauts (2026-11-12)

**Où passe le temps** (`bench/startup.sh`, chaîne du serveur, jusqu'au premier segment HLS de 2 s) :
- **Au début du film :**
  - sur OVH, conversion logicielle d'un 4K HDR : 1,2 à 1,4 s ;
  - sur le Pixel, par la puce : 0,65 s, ou 1,0 s avec notre filtre de tons ;
  - une copie sans conversion : 0,1 à 0,4 s.
- **Réduire l'analyse de l'entrée** (`-probesize`, `-analyzeduration`) ne change rien. **Réduire l'anticipation d'x264** (`rc-lookahead`) gagne 5 % : pas retenu, pour une perte de qualité possible.
- **Après un saut, c'est plus long :** 1,4 s au lieu de 0,65 s sur le Pixel. Le démultiplexeur part de l'image-clé d'avant, et toutes les images jusqu'au point demandé sont décodées puis jetées. Les vrais films ont une image-clé toutes les 2 à 10 s, parfois 30 s.

**Le correctif 0015** écarte, pendant ce rattrapage, les images qu'aucune autre ne référence (H.264 : `nal_ref_idc` nul ; HEVC : images non référencées de la plus haute sous-couche, selon le `hvcC`). Il agit dans le démultiplexeur de `ffmpeg`, avant le décodeur, donc aussi pour les décodeurs matériels qui ne lisent pas les en-têtes de tranche (V4L2, la puce du Pixel). L'option `-skip_frame noref` de FFmpeg ne vaut que pour ses décodeurs logiciels.

**L'image ne change pas :** les images après le saut sont identiques au bit près, son compris. C'est vérifié sur 48 images après 10 sauts dans 3 films, en HEVC et en H.264, par le logiciel sur OVH et par la puce du Pixel, ainsi que sur des segments HLS entiers.

**Mesures :**

| | Avant | Après |
|---|---|---|
| Pixel, Interstellar, saut à 30 min, puce + G2D, 1er segment | 1,73 s | 1,25 s |
| Pixel, Interstellar, saut à 50 min, idem | 2,39 s | 1,47 s |
| Pixel, idem avec notre filtre de tons | 1,89 et 2,67 s | 1,48 et 1,77 s |
| OVH, logiciel, 48 images après un saut (Interstellar, Forrest) | 1,4 à 3,0 s | 1,2 à 2,3 s |

- **Images décodées :** de 30 à 55 % de moins en HEVC, de 15 à 20 % en H.264.
- **Sans effet sur certains films :** *The Odyssey* marque toutes ses images comme références (`TRAIL_R`), même celles que rien ne référence. Rien n'y est écarté, et le saut reste à 1,4 s.
- **Pas touché :** les copies sans conversion, qui sautent déjà à l'image-clé (`-noaccurate_seek`), et la lecture d'un film en cours de téléchargement (ADR 0048), qui saute après l'entrée.

**Dans l'interface web, sur le Pixel** (2026-11-13). Interstellar est converti par la puce et lu dans le navigateur. On mesure du clic sur la barre de lecture jusqu'à la reprise de l'image, aller-retour vers le serveur compris, deux sauts à chaque position, en alternant les deux FFmpeg :

| Saut vers | FFmpeg d'avant | Avec le correctif |
|---|---|---|
| 30 min | 2,15 et 2,18 s | 1,72 et 1,68 s |
| 50 min | 2,80 et 2,91 s | 1,84, 1,90 et 1,91 s |
| 1 h 30 | 1,46 s | 1,39 et 1,38 s |

Jusqu'à une seconde de moins, là où l'image-clé est loin du point demandé.

## Étape G, la fin : bibliothèques, lectures groupées, iGPU (2026-11-12)

**dav1d et x264 construits par nous,** en statique, au lieu de ceux de Debian 12 (dav1d 1.0.0, x264 de 2022) :
- **dav1d 1.5.4** (1.5.5 depuis le 2026-11-27), vérifié par la somme publiée avec la version ;
- **x264, branche stable du 2025-06-08** (`b35605ac`) : x264 ne publie pas de versions, la somme est celle de l'archive de code.videolan.org.

Le dossier livré n'a plus `libdav1d` ni `libx264` à côté, et leurs sources partent avec celles de FFmpeg. Il grossit de 5 Mo en amd64 (80 Mo), 2 Mo en arm64 (57 Mo), car x264 y est en 8 et 10 bits.

| Mesure | Avant (Debian 12) | Après |
|---|---|---|
| AV1 4K 10 bits, 10 s, OVH, 1 fil | 1,96 s | 1,84 s |
| AV1 4K, Pixel, 2 gros cœurs | 3,25 s | 3,17 s |
| AV1 1080p, Pixel, 1 gros cœur | 1,67 s | 1,56 s |
| x264, 15 s de 1080p, Pixel, 2 gros cœurs | 24,7 s | 24,5 s |

- **Images identiques** au bit près pour dav1d. Pour x264, même VMAF à 0,02 point près, et la même taille à 0,4 % près.
- **Le gain de vitesse est faible :** 3 à 7 % pour dav1d, à peine 1 % pour x264. Sur OVH, les temps d'x264 n'ont pas pu être pris : un autre projet tournait sur les mêmes cœurs.
- **L'intérêt est ailleurs :** des versions choisies et suivies par nous, avec leurs corrections, sans attendre Debian. Ce suivi devient notre travail (étape I).
- **x265 reste celui de Debian :** il ne sert qu'à fabriquer l'échantillon HDR10 de l'essai de démarrage de l'iGPU.

**Les lectures groupées** (option `gather` du filtre, `-1` par défaut : choix automatique) :

| | Valeur par valeur | Lectures groupées |
|---|---|---|
| Xeon E-2386G, AVX-512, protection Downfall active | 1,19 s | 1,12 s |
| Xeon E-2386G, AVX2 | 1,44 s | 1,98 s |
| Ryzen 7 5700G (non touché par Downfall), AVX2, meilleur de 6 essais | 6,5 s | 7,3 s |

Elles sont donc prises en AVX-512, et laissées en AVX2. La même image dans tous les cas. Le Ryzen a été mesuré dans un conteneur limité à un cœur, sur le poste de développement : les temps y varient beaucoup, c'est le meilleur essai qui compte.

**L'encodage basse consommation de l'iGPU** (`low_power`) n'est pas retenu :
- **Sur l'UHD 750 d'OVH,** il n'accepte qu'une qualité constante, sans contrôle du débit. Ce contrôle demande le micrologiciel HuC, que le noyau de Debian 12 ne charge pas sur cette génération. L'activer, c'est changer un paramètre du noyau et redémarrer, ce qui n'est pas fait sur ce serveur.
- **Là où cet encodeur est le seul** (Intel N100 et puces récentes), FFmpeg le prend déjà de lui-même : rien à forcer.

## Étape I : seulement ce que ProtoFlix utilise (2026-11-13)

**Le recensement.** Le code du serveur a été parcouru pour lister tout ce qu'il demande à FFmpeg : encodeurs, formats de sortie, filtres, protocoles. Aucun argument ne vient de l'utilisateur ni d'un module, seul le chemin du programme se règle. Pour lire, on garde :
- les conteneurs de la liste que le serveur impose déjà aux FFmpeg anciens (`platform/mediaexec/input.go`) ;
- les codecs que ces conteneurs portent, anciens compris (AVI, RealMedia, WMV, sous-titres en image).

`components.sh` tient ces listes. `build.sh` part de `--disable-everything` et s'arrête si un nom ne correspond à rien.

| | Avant | Après |
|---|---|---|
| Décodeurs | 524 | 192 |
| Démultiplexeurs (formats lus) | 358 | 80 |
| Encodeurs | 197 | 27 |
| Formats écrits | 183 | 24 |
| Filtres | 489 | 67 |
| Protocoles | 29 | 8 |
| Périphériques | 8 | 1 (`lavfi`, les images de test) |
| Dossier livré, amd64 | 80 Mo | 57 Mo |
| Dossier livré, arm64 | 57 Mo | 35 Mo |

- **Gardés tels quels :** les analyseurs, les filtres de flux et les décodeurs matériels, petits et insérés par FFmpeg lui-même.
- **Protocoles :** `file`, `pipe`, `fd` pour les fichiers ; `http`, `tcp`, `udp`, `rtp` et `crypto` pour la TV en direct. Partis : FTP, RTMP, MMS, Gopher, Icecast, `tee`, `concat`, `data`…
- **Bibliothèques retirées :** libass, FreeType, Fontconfig, WebP et Opus. Elles ne servaient qu'à des filtres de texte et à des encodeurs que le serveur n'utilise pas. FFmpeg lit lui-même le WebP et l'Opus. Avec elles partent les bibliothèques qu'elles tiraient : HarfBuzz, FriBidi, GLib, PCRE2, PNG, Brotli, Graphite. Il en reste 7 à côté du programme au lieu de 21.

**Les contrôles :**
- **Les suites de tests du moteur** (transcodage, ffprobe, catalogue, espace privé) passent sur OVH avec la version réduite, iGPU compris. Les tests sautés sont les mêmes qu'avec la version complète. Le test Dolby Vision 5 passe aussi sur un vrai film.
- **Toute la bibliothèque du Pixel**, soit 172 fichiers de films, séries, musique et pochettes, est lue par les deux versions. Les flux annoncés et le nombre d'images décodées sur les 5 premières secondes de chaque flux, sous-titres compris, sont identiques.
- **La chaîne de la puce du Pixel** (G2D, tons, encodeur MFC) donne le même fichier au bit près sur un vrai film, son compris.

**Deux manques relevés au passage**, qui existaient déjà avec la version complète :
- **Pas de TLS :** une chaîne de TV en `https` ne peut pas être lue par notre FFmpeg. Il faudrait OpenSSL ou GnuTLS, ou que le serveur lise lui-même le flux et le passe à FFmpeg. Corrigé le 2026-11-14 (« La TV en `https` »).
- **Pas de Nvidia :** nvenc, NVDEC et `scale_cuda` ne sont pas construits, faute des en-têtes `nv-codec-headers`. Une machine Nvidia convertit sur le processeur. Construits depuis le 2026-11-14 (« Nvidia »).

## Étape I : fuzzing et veille (2026-11-13)

**Le fuzzing de notre code**, avec un FFmpeg construit avec `--toolchain=gcc-asan` (AddressSanitizer). Il tourne dans le chroot d'OVH, `/proc` monté le temps des essais :
- **`fuzz/tone.sh`, le filtre de tons :** 2 112 essais, tous passés par le filtre, **aucune erreur mémoire**.
  - 16 tailles d'image, de 1×1 à 1921×803, dont des impaires et des lignes d'un pixel.
  - Des échantillons aléatoires, tous nuls ou tous au maximum, en P010 et en planaire.
  - Les modes PQ, HLG et pic de chaque scène ; le code générique, AVX2, AVX-512, avec et sans lectures groupées ; sur 1 et 4 fils.

  Un premier passage s'était dit propre à tort : la version réduite n'a pas les générateurs d'images employés, et aucun essai n'atteignait le filtre. Le script compte désormais les essais réussis, et affiche les échecs qui ne sont pas des erreurs mémoire.
- **`fuzz/dovi.sh`, les métadonnées Dolby Vision :** 12 images d'un vrai film profil 5, dont des octets ont été changés au hasard, 400 fois, passées par le filtre en mode Dolby Vision. 394 copies ont fait passer au moins une image, 4 549 images en tout : **aucune erreur mémoire**. Ce que l'analyseur RPU de FFmpeg laisse passer arrive à `dovi_map()`, qui borne le nombre de morceaux et les ordres.
- **`fuzz/preroll_fuzz.c`, la lecture des paquets du correctif 0015 :** 20 millions d'entrées, des octets au hasard ou des paquets presque bien formés aux longueurs fausses, chaque tampon alloué à sa taille exacte. Sous AddressSanitizer et UndefinedBehaviorSanitizer : **aucune erreur**. 1,3 % des paquets sont jugés écartables : le chemin qui écarte est bien parcouru, et pas seulement les refus.

Le correctif 0015 a été réécrit pour sortir cette lecture dans `fftools/protoflix_preroll.h`. Avec cette nouvelle écriture, les images après un saut restent les mêmes au bit près (3 films, 9 sauts), et les tests du moteur passent.

**La veille, `watch.sh`.** Elle signale, et sort en code 1 si quelque chose est plus récent :
- une version corrective de FFmpeg dans la même branche, ou une nouvelle branche ;
- une nouvelle version de dav1d ;
- de nouveaux commits sur la branche stable d'x264 ;
- une version plus récente dans Debian 12 des bibliothèques jointes (`BUNDLED.txt`), mises à jour de sécurité comprises.

Le 2026-11-13, elle signale **FFmpeg 9.0.2, une nouvelle branche**. Rien d'autre : les bibliothèques jointes sont à jour. En la faisant tourner, un défaut de `bundle.sh` est apparu : sur une machine multiarch, chaque version était écrite deux fois dans `BUNDLED.txt`. Le nom du paquet garde maintenant son architecture.

## Passage à FFmpeg 9 (2026-11-13)

La base passe de FFmpeg 8.1.3 à **9.0.2**, vérifiée par sa somme et par la signature de FFmpeg. La branche 9.0 a eu deux versions correctives, la condition de l'ADR 0041 pour en changer. La 9.0 ne retire aucune option du programme `ffmpeg` dont le serveur se sert. Le numéro de libavformat change (62 vers 63), sans effet pour nous : nos programmes sont liés en statique.

**Le report des correctifs :**
- **13 des 15 s'appliquent tels quels,** et le filtre de tons se compile sans changement.
- **Deux ont été recalés,** sans changer leur code :
  - le 0004, parce qu'une ligne d'inclusion a bougé dans `v4l2_buffers.c` ;
  - le 0012, parce que la liste des données annexes d'image s'est allongée. Notre type dma-buf se place après le nouveau dernier.
- **Un correctif de plus, le 0016,** pour un défaut que la suite du moteur a trouvé, décrit plus bas.

**Le défaut trouvé : le départ des playlists EVENT.** FFmpeg 9.0 a changé la lecture des playlists HLS de type EVENT, celles qu'écrit le serveur. Il retire du premier horodatage la durée des segments déjà passés, pour placer le départ au début de la liste. Mais il les compte au moment où il lit le premier paquet, et la lecture a souvent déjà ouvert le segment suivant. Une playlist lue depuis son début partait donc à −2 s, une durée de segment, et `ffmpeg` décalait toute l'image d'autant.
- **Ce qui l'a montré :** l'incrustation des sous-titres en image (PGS, VobSub), dont le test relit la sortie HLS du serveur avec FFmpeg pour chercher la boîte rouge à 3 s et à 21 s. Il ne la trouvait plus. L'incrustation elle-même était juste : c'est la relecture qui était décalée.
- **Le serveur** ne relit jamais ses propres playlists. Mais la TV en direct lit celles des fournisseurs, et une chaîne en EVENT aurait eu le même décalage.
- **La correction (0016) :** le décompte part du segment d'où vient vraiment le premier paquet. C'est la même idée que le correctif de FFmpeg, publié après la 9.0 (`f6fa0d3fda`) mais absent de sa branche 9.0. Le 0016 sera retiré quand la base l'aura.

**Les contrôles :**
- **Les suites de tests du moteur** passent sur OVH (transcodage, ffprobe, catalogue, espace privé : 150 réussis), avec les mêmes tests sautés qu'en 8.1.3.
  - Le test Dolby Vision 5 sur un vrai film dépassait son délai : le serveur traversait une de ses phases lentes, 10 à 19 s pour décoder 5 s de 4K, et 8.1.3 échouait de la même façon. Sa commande, passée à la main sans délai, donne ce que le test attend (H.264 1280×720, BT.709). Les images remises en forme sont identiques au bit près entre 8.1.3 et 9.0.2, sur 48 images.
- **Sur le Pixel**, la version arm64 est essayée à côté de celle installée, sans la remplacer :
  - **la puce :** G2D, codecs du MFC et tons du G2D répondent ;
  - **les deux chaînes du serveur** (G2D seul, et G2D avec notre filtre de tons) donnent **une vidéo identique au bit près**, sur 30 s d'un film 4K HDR10 ;
  - **les images après un saut** sont identiques, sur 4 sauts dans *The Odyssey* et 4 dans Interstellar, où le correctif 0015 agit ;
  - **toute la bibliothèque, 174 fichiers,** est lue à l'identique : flux annoncés, et images décodées sur les 5 premières secondes de chaque flux ;
  - **les vitesses ne changent pas :** temps avant le premier segment (copie, G2D, filtre, au début et à 30 min), filtre de tons seul, décodage HEVC logiciel. Les écarts restent sous ceux d'une mesure à l'autre.
- **Le son :** le passage en stéréo est identique au bit près. L'encodeur AAC de FFmpeg 9 donne de légères différences, sans perte de qualité. Mesuré avec ViSQOL (étape E), en `twoloop` à 192 kb/s, le réglage du serveur :

| Extrait | 8.1.3 | 9.0.2 |
|---|---|---|
| Forrest, bus | 4,681 | 4,681 |
| Heart, eau | 4,635 | 4,629 |
| Heart, feu | 4,626 | 4,620 |
| Interstellar, couloir | 4,661 | 4,663 |
| Interstellar, dialogue | 4,679 | 4,681 |

  8.1.3 retrouve exactement les notes de l'étape E. Les écarts de 9.0.2, 0,006 au plus, restent bien sous celui qui sépare 192 de 160 kb/s (0,02 à 0,08) : du bruit.
- **Les tailles** ne changent pas : 57 Mo pour amd64, 35 Mo pour arm64.
- **Le fuzzing du filtre de tons** (`fuzz/tone.sh`) est refait sous AddressSanitizer avec FFmpeg 9 : 2 112 essais, tous passés par le filtre, **aucune erreur mémoire**.

## La TV en `https` (2026-11-14)

Jusqu'ici, notre FFmpeg n'avait aucune bibliothèque TLS : une chaîne en `https` échouait (« Protocol not found »), alors que le serveur la lui passait bien.

**Le choix de l'utilisateur : OpenSSL du système.**
- **Pourquoi celle-là :** `libssl.so.3` est présente sur tous les Linux visés (Debian 12 et 13, Ubuntu 22.04 et après, Fedora…). Elle reste au système, comme libva : aucun fichier de plus à côté du programme, et ses correctifs de sécurité arrivent avec ceux de la distribution.
- **La licence :** FFmpeg n'accepte OpenSSL 3 qu'avec `--enable-version3`. Le FFmpeg livré passe donc de la GPL version 2 ou plus à la **GPL version 3**. ProtoFlix le lance comme un programme à part : sa licence à lui ne change pas.
- **Écartés :**
  - **GnuTLS :** Debian 13 ne l'installe plus d'office (apt 3 est passé à OpenSSL), et sans lui FFmpeg ne démarrerait plus du tout.
  - **Un relais TLS dans le serveur :** il aurait fallu réécrire les adresses des playlists HLS, environ 200 lignes de Go à tenir.

**Ce qui change :**
- **La construction :** `--enable-openssl --enable-version3`, et les protocoles `https` et `tls` (`components.sh`). `build.sh` s'arrête si `https` manque.
- **Le paquet `.deb`** dépend de `libssl3 | libssl3t64`.
- **L'image Docker** installe `libssl3t64`.
- **L'archive** cite OpenSSL dans son message quand FFmpeg ne démarre pas.

**Les essais :**
- **La commande exacte du direct,** sur un flux HLS public en `https` (flux de test de Mux) : 8.1.3 répond « Protocol not found », 9.0.2 avec OpenSSL lit le flux et le découpe en segments (H.264 720p et AAC). Pareil sur le Pixel, en arm64, sous le compte qui lance FFmpeg pour le serveur.
- **Les certificats sont vérifiés :** FFmpeg 9 refuse un certificat auto-signé (« certificate verify failed »), avec les autorités de la machine (`ca-certificates`). Une chaîne dont le certificat est invalide ne se lit donc pas ; c'est voulu.
- **Les suites du moteur** passent, comme avant.
- **Le dossier livré** ne change pas : toujours 7 bibliothèques jointes, 57 Mo en amd64 et 35 Mo en arm64.

## Nvidia : la construction (2026-11-14)

Le serveur sait déjà se servir d'une carte Nvidia (`nvidia.go` : décodage NVDEC, `scale_cuda`, encodeurs `h264_nvenc` et `hevc_nvenc`). Mais notre FFmpeg ne construisait rien de tout cela : une machine Nvidia convertissait sur le processeur.

**Ce qui est construit :**
- **`nv-codec-headers` 11.1.5.4,** des en-têtes seulement, vérifiés par leur somme. FFmpeg ouvre lui-même les bibliothèques du pilote quand une carte est là. Rien n'est lié, rien n'est joint : toujours 7 bibliothèques, 57 Mo en amd64 et 35 Mo en arm64.
- **La branche 11.1** est la plus ancienne que FFmpeg 9 accepte : elle marche avec le plus de pilotes, 470.57 et après sous Linux. Elle a tout ce que le serveur demande (préréglages `p1` à `p7`, `-tune hq`, AQ spatiale).
- **`scale_cuda`** est compilé en PTX par clang (`--enable-cuda-llvm`), sans le kit CUDA de Nvidia. clang ne sert qu'à la construction.
- **`build.sh` s'arrête** s'il manque `h264_nvenc`, `hevc_nvenc`, `scale_cuda` ou le décodage HEVC par NVDEC.

**Sans carte,** FFmpeg refuse proprement (« Cannot load libcuda.so.1 »). Le serveur, qui essaie chaque capacité au démarrage, n'active donc pas Nvidia. Sur OVH, les suites du moteur passent comme avant, et le test Nvidia se saute faute de carte.

**Essayé sur une vraie carte le 2026-11-23** (RTX 3050 d'un portable, ci-dessous) : `TestNvidiaChainOnARealCard` et toute la suite du moteur passent. Il a fallu corriger le confinement, qui empêchait la carte de servir.

## La TV en direct sur la carte et sur la puce (2026-11-14)

Le direct de la Freebox (multiposte, H.264 entrelacé en 1080i ou 576i) est désentrelacé et converti pour les navigateurs (`server/internal/livetv`). Jusqu'ici, seul Nvidia y était essayé, avec deux encodeurs que notre FFmpeg ne construit pas (`h264_qsv`, `h264_amf`). Partout ailleurs, tout se faisait sur le processeur avec x264, y compris sur l'iGPU d'OVH et sur le Pixel.

**Mesuré sur France 2 HD (1440×1080 entrelacé) :**

| Machine, chaîne | Processeur |
|---|---|
| Pixel, logiciel d'avant (décodage, yadif, x264) | 118 s pour 30 s de chaîne, environ 4 cœurs |
| Pixel, puce : décodage MFC, bwdif, G2D, encodage MFC | 179 s pour 180 s, environ 1 cœur |
| OVH, logiciel (bwdif, x264) | 17,2 s pour 20 s |
| OVH, VAAPI : décodage, désentrelacement et encodage sur la carte | 1,2 à 1,8 s pour 20 s |

Les deux tiennent le temps réel. Sur le Pixel, 3 minutes de chaîne sont passées sans perte : 4 500 images, 90 segments.

**Ce qui change dans le serveur :**
- **bwdif remplace yadif.** Sur x86, ils coûtent pareil. Sur ARM, yadif n'a pas de code vectoriel : sur le Pixel, 52 s de processeur pour 30 s de chaîne, contre 22 s avec bwdif. À l'œil, l'image est au moins aussi nette. Le même jour, les films entrelacés convertis passent aussi à bwdif : sur le processeur, sur la puce du Pixel et pour les copies hors ligne. Toute la suite du moteur passe sur OVH avec FFmpeg 9, et la chaîne de la puce sort des images progressives sur le Pixel.
- **L'encodeur est cherché dans cet ordre :** Nvidia, VAAPI sur chaque nœud de rendu, la puce du Pixel, puis les autres. Chacun est essayé sur quelques images au démarrage.
- **Avec VAAPI,** tout reste sur la carte : décodage, `deinterlace_vaapi` (seulement les images entrelacées), encodage.
- **Avec la puce du Pixel :**
  - **le décodage par le MFC** donne les mêmes images que le logiciel, au bit près (477 sur 477) ;
  - **les paramètres du flux** sont remis à chaque image-clé (`dump_extra`). L'encodeur ne les met que dans l'en-tête global, et sans eux un segment TS ne se lit pas seul ;
  - **l'aspect :** l'encodeur n'écrit pas le rapport d'aspect, et le 1440×1080 en pixels 4:3 de la box s'afficherait écrasé. Le G2D le remet en pixels carrés avant l'encodage : 1920×1080, ou 1024×576 pour une chaîne en 576i.
- **Un test à lancer sur place** (`TestLiveChannelHere`) fait passer une vraie chaîne par les arguments du serveur, avec l'encodeur trouvé sur la machine, puis relit les segments. Sur le Pixel, il passe sur France 2 et France 3 en HD, et sur France 2 en SD. Sur OVH, il trouve VAAPI.

**Livré sur le Pixel** le 2026-11-17, avec le serveur 7c1361e.

## Un petit serveur ancien : portable i5 sans AVX, GTX 460M (2026-11-17)

Banc « zetta » : ASUS G73Jw sous Debian 13, noyau 6.12.
- **Processeur :** Core i5 M 480, 2 cœurs, 4 fils, SSE4.2 au plus, sans AVX. 7,6 Go de mémoire.
- **Carte :** GTX 460M (Fermi), pilote 390.

C'est le bas de la gamme qu'un serveur de maison peut encore être.

**Notre FFmpeg 9.0.2 y tourne** sans changement : x264, dav1d et le filtre de tons choisissent leurs routines au démarrage.

**La carte ne sert à rien à ProtoFlix :**
- **Pas d'encodeur :** NVENC n'existe qu'à partir de Kepler. Le serveur l'essaie, échoue proprement et convertit sur le processeur.
- **Pas de NVDEC :** il faut le pilote 470 avec nos en-têtes 11.1 (`cuMemAllocAsync`). Le FFmpeg 7.1 de Debian échoue aussi (`nvcuvid`).
- **Reste VDPAU,** que notre FFmpeg ne construit pas. Il décoderait le H.264 jusqu'au niveau 4.1, le MPEG-2, le VC-1 et le MPEG-4 ASP, sans HEVC ni 4K, c'est-à-dire seulement ce que le processeur décode déjà vite.

**Un défaut trouvé au démarrage, corrigé :** le confinement Landlock n'ouvrait que le dossier `bin` de notre FFmpeg, pas son `lib` voisin. Hors de `/usr`, FFmpeg ne démarrait pas et le serveur refusait toute conversion vidéo. Le Pixel n'était pas touché : son noyau 5.10 n'a pas Landlock.

**Vitesse de la chaîne du serveur sur le processeur** (`bench/vitesse.sh` : x264 comme `codecArgs`, 2 fils, filtre de tons dynamique pour le HDR ; 30 s de chaque film, en fois le temps réel) :

| Source | Décodage seul | Vers 720p | Vers 1080p |
|---|---|---|---|
| Tulsa, 1080p H.264 | 9,0 | **1,29** | 0,62 |
| Heart, 4K HEVC SDR | 1,0 à 1,05 | 0,39 à 0,48 | 0,25 |
| Forrest, 4K HEVC HDR10 | 1,35 | 0,46 | |
| Interstellar, 4K HEVC HDR10 | 1,25 | 0,62 | |

La température est montée à 72 °C, sans ralentissement.

- **Le test de vitesse du démarrage** donne 720p (`softwareMaxHeight`), et c'est juste pour une source 1080p : 1,29× en 720p, alors que le 1080p ne tient pas.
- **Une source 4K HEVC ne peut pas être convertie à temps,** quelle que soit la taille de sortie : la décoder prend déjà presque tout le processeur. Le test de vitesse ne chronomètre que l'encodeur. Le serveur lance donc ces lectures, qui s'arrêtent sans cesse pour charger.
- **Alléger ne suffit pas.** Sans filtre de boucle (`-skip_loop_filter all`), le décodage de Heart passe de 27,9 à 24,4 s pour 30 s. Avec en plus x264 en `superfast`, la conversion en 720p prend 48,5 s, soit 0,62×.
- **VDPAU n'est pas construit.** Avec le FFmpeg de Debian, il décode 30 s de Tulsa pour 2,3 s de processeur au lieu de 11 à 12 s, et la conversion en 720p en prend 19 % de moins. Mais cette carte ne décode ni le HEVC ni la 4K. Il faudrait aussi un serveur X, et ouvrir une connexion au confinement de FFmpeg.

**Ce qui change dans le serveur : il prévient, puis il lance** (choix de l'utilisateur) :
- **Au démarrage,** sans chaîne matérielle, il chronomètre aussi ses décodeurs H.264 et HEVC sur un échantillon qu'il fabrique (`softwareDecode`), en environ 3 s ici. Un échantillon se décode plus vite qu'un film : le facteur 0,6 les ramène aux films mesurés. Ici, il annonce 442 à 450 millions de pixels par seconde en H.264, contre 426 pour Tulsa, et 149 à 151 en HEVC, contre 147 pour Heart.
- **Avant la lecture,** une conversion faite toute sur le processeur reçoit la raison `server_too_slow`, avec la vitesse prévue, quand elle tombe sous le temps réel : décoder la source, puis encoder la sortie, sur les mêmes cœurs. Le web l'affiche sur la page du titre et dans le lecteur ; la TV et le mobile, dans le plan de lecture et sous l'indicateur de chargement.
- **Pendant la lecture,** le heartbeat répond `server_behind` quand le lecteur attend des images que la conversion n'a pas encore faites. C'est la règle du diagnostic des lectures. Le lecteur le dit, au plus toutes les deux minutes sur le web.
- **Essai de bout en bout ici** (serveur jetable, profil Firefox) : Heart 0,64×, Forrest 0,63× et Interstellar 0,47× sont signalés ; Tulsa ne l'est pas. La prévision est un peu optimiste (0,39 à 0,62× mesurés) : elle ne compte ni le filtre de tons ni la mise à l'échelle.

**La prévision compte ensuite toutes les étapes** (2026-11-17) : décodage, mise à l'échelle, tons, encodage, en temps écoulé, additionnés.
- **Au démarrage,** la mise à l'échelle est chronométrée de la 4K 8 bits vers le 720p, sur une image unie : `zscale` coûte pareil quoi qu'elle montre. Les tons le sont sur du 720p 10 bits. Chaque chaîne tourne sur 8 puis 56 images en boucle, deux fois ; seul l'écart du meilleur essai compte, ce qui écarte le démarrage de FFmpeg et ce que la machine fait d'autre.
- **Le HEVC est chronométré en 8 et en 10 bits.** Heart, en 8 bits, se décode 1,5 fois plus vite que les films 10 bits.
- **Une première version se trompait du simple au triple** sur la mise à l'échelle : chronométrée de 1080p 10 bits vers 720p, elle paraissait 3,5 fois plus lente que dans un vrai film (203 contre 660 à 780 millions de pixels par seconde sur le Pixel).
- **Le temps de processeur ne s'additionne pas mieux** que le temps écoulé : sur le Pixel, les étapes ajoutées poussent le travail sur les petits cœurs, où une seconde de processeur fait moins. Sur Heart, le décodage seul occupe déjà 5,6 cœurs sur 8.

Vérifié sur le processeur du Pixel 6 (8 cœurs, sans sa puce vidéo), avec la chaîne du serveur sur 30 s de chaque film, x264 sur 4 fils :

| Film | Mesuré, deux passes | Prévision, trois démarrages |
|---|---|---|
| Les Parfaits Arnaques en famille, 1080p H.264 → 1724×720 | 1,26 à 1,33× | 1,20 à 1,25× |
| Heart, 4K HEVC 8 bits → 1280×534 | 0,76 à 0,89× | 0,79 à 0,85× |
| Forrest, 4K HDR10 → 1280×534 | 0,56 à 0,62× | 0,57 à 0,60× |
| Interstellar, 4K HDR10 → 1280×720 | 0,47 à 0,58× | 0,43 à 0,45× |

**Pas encore vérifié sur zetta machine libre :** un serveur de jeu y tournait, et sa charge a changé pendant les mesures. Sous cette charge, la prévision y était pessimiste : Tulsa 0,88× prévu pour 1,07× mesuré, ce qui afficherait l'avertissement à tort. Le facteur 0,5 de l'encodeur est peut-être un peu bas pour cette machine.

## Les réglages x264 plus rapides, quand le processeur ne suit pas (2026-11-20)

Quand la prévision donne moins de 1,1× avec le réglage habituel (`veryfast`, `subme=4`), le serveur prend le premier réglage plus rapide qui suit : `veryfast` seul, puis `superfast`. Au démarrage, il chronomètre les trois comme le premier. L'avertissement ne paraît plus que si même `superfast` ne suit pas, avec sa vitesse.

**Vitesse**, processeur du Pixel 6 sans sa puce vidéo, toute la chaîne du serveur sur 30 s, x264 sur 4 fils :

| Film | `veryfast`, `subme=4` | `veryfast` | `superfast` | `superfast`, `subme=4` | `ultrafast` |
|---|---|---|---|---|---|
| Parfaits Arnaques, 1080p → 1724×720 | 1,40× | 1,80× | 2,73× | 1,84× | 3,75× |
| Heart, 4K HEVC 8 bits → 1280×534 | 0,93× | 0,96× | 1,08× | 0,94× | 1,12× |
| Forrest, 4K HDR10 → 1280×534 | 0,63× | 0,66× | 0,69× | 0,65× | 0,73× |

Sur la 4K, c'est le décodage qui manque : décoder et filtrer seulement, sans encoder, va à 1,40× (Heart) et 0,82× (Forrest). Un réglage plus rapide n'y gagne que 10 à 15 %, assez pour Heart, pas pour Forrest.

**Qualité**, banc `bench/preset.sh` (OVH), mêmes 7 scènes en 720p, CRF 15 plafonné. Écart au réglage habituel, VMAF moyen / 5 % pires images :

| Plafond | `veryfast` | `superfast` | `ultrafast` |
|---|---|---|---|
| 2 Mb/s, tous au plafond | −0,1 à −0,7 / jusqu'à −3,2 | −0,2 à −2,5 / jusqu'à −7,8 (feu) | jusqu'à −7,1 / −16,6 |
| Débit de la source, jusqu'à 8 Mb/s | −0,1 à −0,4 / jusqu'à −0,9 | −0,4 à +1,4, pour 1,2 à 2,5 fois plus de débit | jusqu'à −1,1 / −2,3 (détail), autant de débit |

- **`veryfast` seul** ne perd presque rien et gagne 29 % sur le 1080p : premier palier.
- **`superfast`** coûte cher sous un petit plafond, mais une image en retard fait attendre le lecteur, ce qui est pire : second palier.
- **`ultrafast`** abîme trop les scènes difficiles (feu, détail) pour quelques pour cent de plus sur la 4K. **`superfast` avec `subme=4`** va à peine plus vite que `veryfast`. Écartés.
- En 1080p au débit de la source, `superfast` dépense 5 à 13 % de bits de plus que le réglage habituel et perd jusqu'à 1,1 point en moyenne.

## Un portable hybride : Ryzen 5 5600H, iGPU Vega et RTX 3050 (2026-11-23)

Le portable de l'utilisateur, démarré sur une clé Ubuntu 26.04 (noyau 7.0, Mesa 26, pilote Nvidia 595.84 en modules ouverts). Le FFmpeg 9.0.2 de ProtoFlix pour amd64, des extraits de 45 s des films du Pixel, coupés sans réencodage. Chaque mesure suit la chaîne exacte que le serveur choisit sur cette machine (décision, puis arguments du moteur). Secteur branché, rien d'autre de lourd.

**Vitesse**, en multiples du temps réel, vers 1080p puis 720p :

| Film | RTX 3050 | iGPU AMD | Processeur seul |
|---|---|---|---|
| Parfaits Arnaques, 1080p H.264 | lu tel quel ; 14,5× en 720p | lu tel quel ; 16,6× | lu tel quel ; 7,0× |
| Heart, 4K SDR | 7,3× / 15,1× | 5,9× / 6,9× | 2,7× / 4,2× |
| Forrest, 4K HDR10 | 6,5× / 13,0× | 3,4× / 4,2× | 2,2× / 3,2× |
| Interstellar, 4K HDR10 | 7,0× / 13,7× | 3,1× / 3,8× | 2,2× / 3,1× |
| Avatar, 4K Dolby Vision | 5,4× / 11,1× | 2,9× / 3,6× | 1,7× / 2,5× |

- **La RTX** décode, réduit et encode sur la carte. En HDR, l'image réduite descend en mémoire pour les tons, puis remonte à l'encodeur.
- **L'iGPU AMD** n'a pas de filtre de tons en VA-API : les tons se font sur le processeur. En HDR, il plafonne vers 3,5× quoi qu'on change (décodage sur le processeur, x264, deux fils de filtres) : la mémoire est partagée entre le processeur et la carte. Rien à gagner là.
- **Le processeur seul** suit partout : ni avertissement, ni réglage x264 plus rapide.
- **Le serveur choisit la RTX** quand son pilote est chargé, l'iGPU AMD sinon. Avec `nouveau` sur la RTX, il prend bien l'iGPU (renderD129), pas la carte sans VA-API.

**Trois défauts trouvés et corrigés en chemin :**
- **Le confinement des moteurs empêchait la carte Nvidia de servir.** Les tests, qui lancent FFmpeg sans confinement, la trouvaient, mais le vrai serveur retombait sur l'iGPU. cuInit échouait (« CUDA_ERROR_OPERATING_SYSTEM ») pour deux raisons :
  - CUDA nomme ses fils dans `/proc/self/task/…/comm`, ouvert avec O_TRUNC, ce que Landlock refusait ;
  - il écoute sur une socket Unix abstraite à son nom (`@cuda-uvmfd-<pid>-…`, SEQPACKET), que le filtre seccomp refusait.

  Avec une carte Nvidia, un moteur reçoit désormais son propre `/proc/<pid>` et les seules sockets Unix SEQPACKET (`sandbox.Policy.OwnProc`, vérifié par la sonde hostile). Les autres lectures de `/proc` que CUDA tente (`cpuinfo`, `mmap_min_addr`, `devices`) ne lui sont pas nécessaires.
- **Le pilote recompilait `scale_cuda` à chaque lecture : 4,4 s.** Le filtre est construit en PTX, que le pilote compile pour la carte puis garde dans `~/.nv/ComputeCache`. Or le dossier personnel d'un moteur est celui de sa conversion, neuf à chaque fois, et un cache partagé en lecture seule est ignoré par le pilote. Le serveur remplit donc un cache au démarrage, à partir d'une image qu'il dessine (aucun fichier lu). Chaque conversion sur la carte en reçoit une copie à elle (5,7 Mo) : ce qu'un fichier hostile y ferait écrire n'atteint aucune autre lecture.
- **La carte endormie ajoute 1,6 s.** Sur un portable, la RTX s'éteint 5 s après sa dernière utilisation (D3cold) ; la réveiller prend 1,8 s, et elle reste ensuite éveillée 10 à 20 s. La prévision du plan, que la page d'un film demande avant le bouton Lecture, la réveille désormais en arrière-plan : au plus une fois toutes les 5 s, et seulement pour une conversion sur la carte.

**Premier segment, mesuré par l'API du vrai serveur** (session créée, puis premier segment lu), carte endormie avant chaque essai :

| Film | Avant | Cache CUDA | Cache, et réveil par la page 3 s avant |
|---|---|---|---|
| Heart, 4K SDR → 1080p | 6,46 s | 2,22 s | 0,72 s |
| Forrest, 4K HDR10 → 1080p | | 2,31 s | 0,77 s |
| Avatar, 4K Dolby Vision → 1080p | | 2,52 s | 1,02 s |

Avec un réveil 1 s seulement avant : 1,31 s. Seul le site demande la prévision à l'ouverture d'une page ; les applications TV et mobile ne la demandent pas encore.

**Un faux défaut :** le tout premier passage après le chargement du pilote est lent (6,1× au lieu de 14,5× sur Parfaits Arnaques), puis plus jamais.

### Étapes B et C sur la RTX : HEVC en sortie, HDR10 gardé

La chaîne Nvidia fait maintenant ce que l'iGPU faisait déjà :
- **le HDR10 gardé** vers un écran HDR : `scale_cuda=…:format=p010le`, puis `hevc_nvenc -profile:v main10 -tag:v hvc1`, l'image restant sur la carte ;
- **le HEVC en sortie** vers un client qui le lit, au même débit que le H.264.

Au démarrage, le serveur s'en assure :
- la carte fait du HEVC, en 8 et en 10 bits, puis le relit ;
- un flux HDR10 de x265 traverse la chaîne exacte de lecture ;
- la sortie dit encore BT.2020, PQ, son mastering display et MaxCLL.

`hevc_nvenc` réécrit ces métadonnées sans rien de plus. Par l'API du vrai serveur :
- une TV HDR reçoit pour Forrest du HEVC Main 10 en 1920×802, avec mastering display et MaxCLL ;
- une TV SDR qui lit le HEVC reçoit pour Heart du HEVC Main.

**Qualité**, banc `bench/hevc-nvidia.sh` : chaque scène est faite comme le serveur la fait sur la carte, puis gardée sans perte ; les deux encodeurs de la carte partent de cette même image, avec les réglages du serveur (p7, hq, AQ spatiale, VBR). VMAF moyen / moyenne des 5 % pires images :

| Scène (10 s) | H.264 12 Mb/s | **HEVC 12 Mb/s** | HEVC 8 Mb/s | H.264 8 Mb/s | HEVC 4 Mb/s | H.264 4 Mb/s |
|---|---|---|---|---|---|---|
| Heart, a | 96,78 / 95,43 | **96,90 / 95,59** | 96,27 / 94,66 | 95,99 / 94,54 | 94,80 / 92,50 | 94,20 / 91,52 |
| Heart, b | 96,48 / 94,22 | **96,71 / 95,49** | 96,02 / 93,64 | 95,55 / 91,25 | 94,46 / 88,96 | 93,41 / 83,85 |
| Heart, c | 97,06 / 89,03 | **97,78 / 93,34** | 95,55 / 87,25 | 93,82 / 78,24 | 88,46 / 71,89 | 84,90 / 62,13 |
| Forrest, a | 97,29 / 96,47 | **97,66 / 96,95** | 97,26 / 96,46 | 96,97 / 96,09 | 96,17 / 95,04 | 95,83 / 94,82 |
| Forrest, b | 99,75 / 97,44 | **99,75 / 97,01** | 99,58 / 96,51 | 99,60 / 96,88 | 98,50 / 94,30 | 98,56 / 95,04 |
| Interstellar, a | 98,77 / 96,95 | **98,89 / 97,06** | 98,68 / 96,66 | 98,57 / 96,78 | 97,91 / 95,58 | 97,45 / 95,31 |
| Interstellar, b | 97,72 / 96,66 | **97,81 / 96,65** | 97,67 / 96,66 | 97,67 / 96,63 | 97,12 / 95,90 | 96,79 / 95,40 |
| Avatar | 99,08 / 95,65 | **99,10 / 95,57** | 98,66 / 94,50 | 98,41 / 94,68 | 96,83 / 91,84 | 95,19 / 90,45 |
| Parfaits Arnaques (1080p) | 97,24 / 94,61 | **97,05 / 94,57** | 96,39 / 93,59 | 96,59 / 93,89 | 94,95 / 91,64 | 94,45 / 90,67 |

- **À débit égal**, le HEVC gagne ou fait jeu égal : de −0,19 (Parfaits Arnaques) à +0,72 point en moyenne. Sur les pires images, il gagne jusqu'à 4,3 points (Heart, c), au pire 0,4 de moins (Forrest, b).
- **Plus le débit baisse, plus il gagne** : à 4 Mb/s, jusqu'à 3,6 points en moyenne et 9,8 sur les pires images (Heart, c).
- **Avec un tiers de débit en moins**, il égale le H.264 sur 6 scènes sur 9, à 0,5 point près. Il reste derrière sur les scènes les plus difficiles (Heart, c : −1,5), moins nettement que sur l'UHD 750.
- **Retenu**, comme pour l'iGPU : le débit ne change pas, et le serveur sort du HEVC vers les clients qui le lisent. Chrome et Firefox gardent le H.264.
- **Méthode** : les extraits, coupés sans réencodage, ont des horodatages irréguliers. VMAF apparie donc les images par leur rang (`setpts=N/TB`), sans quoi il les décalait (VMAF vers 80, pires images à 0).

### Étape C sur l'iGPU AMD : son HEVC ne vaut que sous 6 Mb/s

Même banc (`bench/hevc-card.sh`, `CARD=vaapi`), sur l'iGPU Vega du Ryzen 5 5600H (VCN 2.0, Mesa 26), avec x264 réglé comme le serveur pour repère. VMAF moyen / 5 % pires images :

| Scène | H.264 12 | HEVC 12 | HEVC 8 | H.264 8 | HEVC 4 | H.264 4 | x264 8 | x264 4 |
|---|---|---|---|---|---|---|---|---|
| Heart, a | **96,88 / 95,61** | 96,50 / 94,32 | 95,58 / 93,93 | 95,95 / 94,56 | 93,93 / 91,06 | 93,74 / 91,02 | 95,15 / 92,52 | 93,27 / 89,72 |
| Heart, b | **96,62 / 95,02** | 96,35 / 94,53 | 95,34 / 93,72 | 95,63 / 92,71 | 93,59 / 88,57 | 93,09 / 85,43 | 94,78 / 90,69 | 92,68 / 84,21 |
| Heart, c | 95,60 / 89,30 | **96,23 / 90,49** | 92,83 / 84,80 | 91,33 / 82,06 | 84,09 / 71,17 | 79,61 / 64,20 | 91,50 / 72,10 | 82,31 / 57,54 |
| Forrest, a | **97,59 / 96,98** | 97,20 / 96,50 | 96,28 / 95,41 | 96,94 / 96,18 | 94,50 / 93,32 | 95,04 / 92,43 | 95,93 / 95,02 | 95,19 / 93,77 |
| Forrest, b | **99,49 / 95,84** | 99,37 / 95,57 | 98,58 / 94,11 | 98,64 / 93,89 | 96,21 / 88,99 | 95,71 / 88,41 | 99,19 / 95,92 | 97,44 / 91,73 |
| Interstellar, a | **98,72 / 96,70** | 98,52 / 96,23 | 98,03 / 95,33 | 98,31 / 96,17 | 96,56 / 93,15 | 96,50 / 93,39 | 97,95 / 95,66 | 96,76 / 93,97 |
| Interstellar, b | **97,82 / 96,95** | 97,52 / 96,52 | 97,13 / 95,87 | 97,46 / 96,31 | 96,14 / 93,60 | 96,31 / 93,61 | 96,67 / 95,42 | 96,25 / 94,74 |
| Avatar | **99,27 / 96,18** | 99,05 / 95,20 | 98,63 / 94,16 | 98,47 / 94,32 | 96,33 / 90,72 | 94,28 / 87,53 | 97,81 / 93,73 | 94,33 / 89,67 |
| Parfaits Arnaques | **97,63 / 95,79** | 97,29 / 95,64 | 96,59 / 94,26 | 96,94 / 94,89 | 95,05 / 92,15 | 94,96 / 90,91 | 95,73 / 92,97 | 93,74 / 89,15 |

- **À 12 Mb/s, le débit du serveur, le HEVC d'AMD perd** sur 8 scènes sur 9 : de 0,1 à 0,5 point en moyenne, jusqu'à 1,3 sur les pires images. À 8 Mb/s, c'est partagé.
- **À 4 Mb/s, il gagne** sur la plupart des scènes : jusqu'à 4,5 points en moyenne et 7 sur les pires images (Heart, c), 2 sur Avatar.
- **Retenu**, comme pour la puce du Pixel : sur une carte AMD (pilote `amdgpu`), le HEVC n'est pris que si le flux est tenu à 6 Mb/s ou moins (`HEVCMaxBitrate`). Le HDR10 gardé reste en HEVC, seul moyen de le garder.
- **L'encodeur H.264 d'AMD fait mieux que x264** réglé comme le serveur, à débit égal, sur 8 scènes sur 9.
- **Défaut trouvé en chemin :** son HEVC sortait avec 8 lignes de trop. Une hauteur qui n'est pas un multiple de 16 est arrondie à 16 dans les en-têtes du pilote, mais à 8 dans ceux de FFmpeg : 1920×802 se décodait en 1920×810. Le serveur le détecte au démarrage (`HEVCHeight16`). Sur une telle carte, il encode alors le HEVC à la hauteur arrondie à 16 vers le bas : 802 devient 800, 1080 devient 1072.
- **Méthode :** le FFmpeg de notation (8.1) lisait ces flux à 810 lignes. Chaque encodage est donc décodé d'abord par le FFmpeg de ProtoFlix.

### Face à Jellyfin et Emby, sur le portable (2026-11-23)

Le banc de `docs/testing/benchmarks/ovh-protoflix-jellyfin-emby.md`, refait sur le portable : Jellyfin 12.4 et Emby 4.10.2 installés par leurs paquets officiels, ProtoFlix en service systemd, un seul à la fois. Le client est le même navigateur, qui ne lit que du H.264 8 bits et de l'AAC en 1080p au plus. Les extraits font 2 minutes. Deux passes à l'identique.

Ce que montre la première série :
- **ProtoFlix est devant au démarrage et dans les sauts** partout. Sur l'iGPU AMD et sur le processeur, Jellyfin met 4 à 8 s par saut, ProtoFlix 0,8 à 2,3 s.
- **En HDR, Jellyfin fait les tons sur la carte** (`tonemap_cuda` sur la RTX), là où ProtoFlix les faisait sur le processeur. Sur la RTX, il dépensait 6 à 20 fois moins de processeur.
- **En mode « AMD », Jellyfin mappait ses tons avec l'OpenCL… de la RTX.** Sa chaîne décode et encode sur l'iGPU, mais `tonemap_opencl` prend le premier appareil OpenCL. Or l'iGPU n'en avait pas : Mesa ne le propose qu'avec `mesa-opencl-icd` et `RUSTICL_ENABLE=radeonsi`. Ses chiffres HDR « AMD » profitent donc de la carte Nvidia. Sur une machine AMD seule, il lui faudrait l'OpenCL de Mesa.
- **En vitesse pure, Jellyfin va plus vite parce qu'il en fait moins** :
  - NVENC en préréglage p1 contre p7 pour ProtoFlix ;
  - sur le processeur, x264 en CRF 23 avec `subme=0`, contre CRF 15 et `subme=4` ;
  - Emby, lui, ne mappe pas les tons HDR.

### Les tons sur la RTX : `tonemap_protoflix_cuda`

Le filtre de tons de ProtoFlix, porté sur la carte. Il prend du P010 réduit par `scale_cuda` et rend du NV12 que NVENC encode directement : l'image ne quitte plus la carte.
- **Les mêmes calculs, à partir des mêmes tables**, envoyées une fois sur la carte. clang compile le filtre en PTX sans la bibliothèque mathématique de Nvidia.
- **Le même pic de scène :**
  - la carte compte l'échantillon de chaque image dans un histogramme de 1024 cases ;
  - le serveur le relit et lisse le pic comme le filtre du processeur.
- **HDR10 et HLG.** Le Dolby Vision profil 5 restait au filtre du processeur, jusqu'à son portage (plus bas).
- **Au démarrage**, le serveur vérifie le filtre sur un flux 10 bits fait par la carte, par la chaîne exacte de lecture (`Hardware.ToneFilterCUDA`). Son module est mis dans le cache CUDA avec celui de `scale_cuda`.

**Même image** que le filtre du processeur : 50 à 52 dB de PSNR, le minimum restant au-dessus de 50 dB sur toutes les images (Forrest et Interstellar, 10 s chacun).

**Deux minutes de 4K HDR10 vers 1080p**, chaîne du serveur, RTX 3050 :

| Film | Tons sur le processeur | Tons sur la carte |
|---|---|---|
| Forrest | 14,1 s, 47,7 s de processeur | 13,9 s, 3,7 s de processeur |
| Interstellar | 19,9 s, 67,5 s de processeur | 19,6 s, 4,9 s de processeur |

La durée ne change pas : c'est NVENC en p7 qui limite, pas les tons.

**Par l'API du vrai serveur**, ProtoFlix · Jellyfin :

| Extrait | Premier segment | Processeur sur 30 s | Sauts |
|---|---|---|---|
| Interstellar HDR | **0,81 s** (1,01 avant) · 0,76–3,56 s | 2,8 s (14,6 avant) · 1,6 s | **0,91–0,99 s** (1,15–1,2 avant) · 0,4–1,3 s |
| Forrest HDR | **0,66–0,71 s** (0,81 avant) · 0,65 s | 0,7–0,8 s (10 avant) · 0,5–0,7 s | **0,76–0,87 s** (0,9–1,0 avant) · 0,3–1,0 s |

Jellyfin servait encore ses 30 premières secondes 2,5 fois plus vite (1,1–1,4 s contre 2,6–3,7 s), grâce à son préréglage p1. Avec p4, c'est rattrapé : voir les réglages de NVENC plus bas.

### Plusieurs conversions à la fois

N conversions de 2 minutes en même temps, avec la chaîne du serveur, 4K vers 1080p. Vitesse de chacune, en multiples du temps réel :

| Carte | 1 | 2 | 3 | 4 | 6 |
|---|---|---|---|---|---|
| RTX, HDR10 (tons sur la carte) | 8,6× | 4,4× | | 2,2× | **4 sur 6 échouent** : mémoire de la carte épuisée |
| RTX, SDR | 9,0× | 4,5× | | 2,3× | 1,5× |
| iGPU AMD, HDR10 | 3,9× | 2,5× | 1,6× | 1,18× | |
| iGPU AMD, SDR | 6,0× | 3,0× | 2,0× | 1,46× | |

- **Sur la RTX, NVENC se partage** : environ 8,7 fois le temps réel en tout, en p7 (21 fois en p4 : voir les réglages de NVENC). Ses 4 Go ne tiennent pas 6 décodages 4K HDR. La limite du serveur, 4 conversions à la fois, tient avec 2,2× chacune ; une carte de 2 Go en tiendrait moins.
- **Sur l'iGPU AMD, c'est le processeur qui limite en HDR.** Les tons y coûtent 22 s de processeur par minute de film en 1080p, contre 1,5 s pour tout le reste de la chaîne. Quatre conversions HDR à la fois tiennent de justesse.

**Essayé et écarté : les tons en OpenCL sur l'iGPU AMD** (2026-11-24). Le filtre de tons a été porté en OpenCL, comme en CUDA, puis passé par l'OpenCL de Mesa (rusticl, `mesa-opencl-icd`).
- **Pourquoi par la mémoire :** FFmpeg ne partage aucune image entre VA-API et OpenCL sur une carte AMD. Chaque image fait donc l'aller-retour par la mémoire, comme chez Jellyfin.
- **La même image** que le filtre du processeur : 67 dB de PSNR.
- **Moitié moins de processeur**, 12,4 s au lieu de 24 s par minute de film.
- **Mais plus lent :**
  - seul : 20,2 s au lieu de 14,6 s par minute de film ;
  - à 4 à la fois : 0,95 fois le temps réel chacune, contre 1,20 sur le processeur ;
  - à 3 : 1,34 contre 1,64.
- **Pourquoi :** les copies de rusticl et l'attente de chaque image coûtent plus que ce que les tons font gagner.
- **Abandonné**, et OpenCL n'entre pas dans le FFmpeg de ProtoFlix : une dépendance de moins, et rien à installer de plus pour l'utilisateur.

### Les réglages de NVENC : p4, sans AQ spatiale (2026-11-24)

**Le banc.** `bench/encoder-settings.sh` sur la RTX 3050 :
- les 9 scènes de 10 s de l'étape A, préparées comme le fait le serveur sur la carte (1080p, tons compris) et gardées sans perte ;
- chaque réglage part de cette même image, sous la même limite de débit ;
- la mesure : VMAF moyen et moyenne des 5 % d'images les pires.

Le serveur faisait p7, `tune hq`, VBR, avec l'AQ spatiale.

**Ce qui a été mesuré :**
- **L'AQ spatiale fait perdre des points partout :**
  - de 0,2 à 0,6 point de VMAF moyen sur chaque scène, autant sur les pires images, en H.264 comme en HEVC ;
  - VMAF ne voit pas tout ce que vise l'AQ (les aplats), mais il n'y a pas eu de dégradé visible sans elle sur ces scènes.
- **p4 vaut p7** une fois l'AQ retirée :
  - à 0,1 point près en moyenne, à 12 et à 4 Mb/s ;
  - 25 à 40 % d'images par seconde en plus (155–180 contre 100–150).
- **p1, le réglage de Jellyfin :**
  - à 12 Mb/s, il vaut p4 ;
  - à 4 Mb/s, il perd 2 à 6 points sur les pires images dans six scènes sur neuf ;
  - il ne gagne que sur heart-c, la scène la plus dure : 73,9 contre 67,5.
- **Sans effet mesurable :** l'avance (`rc-lookahead`), l'AQ temporelle, les B-frames de référence, et `tune hq` à p4, qui est déjà la valeur par défaut.
- **En HEVC à 6 Mb/s,** p4 sans AQ fait mieux que l'ancien réglage :
  - de +0,1 à +0,8 en moyenne sur chaque scène ;
  - 10 à 40 % plus vite ;
  - une seule exception : forrest-b, −0,3 sur les pires images.

**Retenu :** p4, `tune hq`, VBR, sans AQ spatiale, pour le H.264 et le HEVC (`nvidiaCodec`). Les tableaux complets sont dans `/opt/pf/es-nvenc*.txt` sur le banc. Le HDR10 gardé (main10) n'a pas été mesuré ainsi ; il prend le même réglage.

**Dans le serveur**, mesuré avec `banc_portable.py` et `conc.sh`. Deux passages identiques pour chaque version.

Démarrage et sauts, p7 → p4 :

| Extrait | Premier segment | 30 premières secondes | Processeur sur 30 s | Sauts |
|---|---|---|---|---|
| Heart SDR | 2,22 → **2,01 s** | 3,1 → **1,27 s** | 2,3 → 1,7 s | 0,86 → **0,66 s** |
| Interstellar HDR | 0,81 → **0,56 s** | 3,74 → **1,72 s** | 2,8 → 2,0 s | 0,93 → **0,71 s** |
| Forrest HDR | 0,66 → **0,51 s** | 2,61 → **1,42 s** | 0,7 → 0,6 s | 0,80 → **0,63 s** |

Les 30 premières secondes arrivent maintenant aussi vite que chez Jellyfin (1,1–1,4 s).

**Le premier segment de Heart, 2 s au lieu de 0,5 : c'est le réveil de la carte** (2026-11-24). En dehors du serveur, jusqu'au deuxième segment HLS écrit, avec les commandes du serveur :

| Essai | Premier segment |
|---|---|
| Heart, son EAC3 vers AAC 5.1, premier essai de la série | 2,03 s |
| Heart, même commande, plus loin dans la série | 0,46 s |
| Heart sans son, ou son copié | 0,45 s |
| Forrest, après 15 s de repos (RTX en `suspended`) | 2,09 s |
| Heart juste après | 0,46 s |

- **La RTX dort** (D3cold) 5 s après usage, et son réveil coûte 1,6 s. Dans le banc, Heart est la première conversion faite sur la carte : Parfaits ne fait que copier sa vidéo.
- **Le site réveille la carte** à l'ouverture de la page d'un titre (`Service.Preview`). Le banc ne l'ouvre pas.
- **Rien à corriger dans FFmpeg.** Les applications TV et mobile doivent demander la prévision du plan à l'ouverture d'une page, comme le site (Reste à faire).

Plusieurs conversions de 2 minutes, 4K vers 1080p à 8 Mb/s. Vitesse de chacune, en multiples du temps réel, p7 → p4 :

| | 1 | 2 | 4 | 6 |
|---|---|---|---|---|
| SDR | 9,0 → **20,9×** | 4,5 → **10,5×** | 2,3 → **5,3×** | 1,5 → **3,6×** |
| HDR10, tons sur la carte | 8,7 → **18,3×** | 4,4 → **9,2×** | 2,2 → **4,7×** | 3 sur 6 échouent : mémoire de la carte |

- **NVENC limitait toute la chaîne.** p4 fait plus que doubler ce qu'il produit, environ 21 fois le temps réel en tout au lieu de 9.
- **La limite reste la mémoire de la carte** en 4K HDR : les 4 Go ne tiennent pas 6 décodages, même si l'encodeur suivrait. La limite de 4 conversions à la fois (`nvidiaMaxEncodes`) reste donc ; chacune va maintenant à 4,7× le temps réel au lieu de 2,2×.

### L'encodeur de l'iGPU AMD : on garde son réglage par défaut (2026-11-24)

Même banc, H.264 à 4 Mb/s, Mesa 26.0 (radeonsi, Renoir).

**Ce qui ne s'applique pas :**
- QVBR : le pilote n'offre que VBR, CBR et CQP ;
- les B-frames (`-bf 2`) : sans effet, le flux est identique.

**`-compression_level`, le niveau de qualité :**
- **niveau 0** : c'est le défaut ;
- **niveau 1** : à éviter, il gâche l'image (heart-b : 29 sur les pires images, contre 85) ;
- **niveaux 2 et 3** : identiques entre eux et proches du défaut ;
- **niveaux 4 à 7** : identiques entre eux ;
  - +0,1 à +0,5 point de VMAF moyen ;
  - sur les pires images, de −1,1 à +1,6 ;
  - mais 15 à 37 % plus lents (127–167 images/s contre 178–228).

**Retenu :** le défaut. Le gain est petit, et la vitesse compte plus ici, où plusieurs conversions se partagent l'encodeur (voir plus haut).

### Les tons en Vulkan sur l'iGPU AMD : essais (2026-11-24)

Essayé avec le FFmpeg d'Ubuntu (Vulkan, libplacebo) et RADV (Mesa 26.0, Renoir), sur Forrest 4K HDR10.

**Le chemin :**
- **Décodage VA-API, puis Vulkan :** l'image passe bien sans copie (`hwmap`). Mais libplacebo refuse sa disposition en mémoire (`VK_ERROR_INVALID_DRM_FORMAT_MODIFIER_PLANE_LAYOUT_EXT`).
- **Décodage Vulkan, puis VA-API pour l'encodage :** le fichier sort vide, sans erreur.
- **Tout en Vulkan** (décodage, filtres, `h264_vulkan`) : fonctionne.

**Ce qui coûte**, pour 30 s de film :

| Étape | Temps | Processeur |
|---|---|---|
| décodage Vulkan seul | 4,35 s | 0,9 s |
| décodage VA-API seul | 4,02 s | 0,8 s |
| + `scale_vulkan` vers 1080p + un filtre simple | 4,48 s | 1,5 s |
| + libplacebo (tons, 4K vers 1080p), même allégé | 14,8 s | 2,3 s |
| chaîne du serveur (tons sur le processeur) | ≈ 7,8 s | ≈ 12,5 s |

- **libplacebo est trop lent ici,** deux fois plus que le processeur, quels que soient ses réglages.
- **Un filtre simple en 1080p, après la mise à l'échelle, ne coûte presque rien.** Notre filtre de tons, une table par pixel comme en CUDA, devrait s'en approcher.
- **À 4 à la fois,** la chaîne Vulkan (décodage, 1080p, filtre simple) tient 1,9 fois le temps réel chacune, contre 1,18 pour la chaîne HDR du serveur.
- **`h264_vulkan` vaut `h264_vaapi` :** de +0,06 à +0,16 de VMAF au même débit, sur 3 scènes à 4 Mb/s. C'est le même encodeur matériel.

### `tonemap_protoflix_vulkan` : les tons sur la carte AMD (2026-11-24)

Construit d'après ces essais.

**Le filtre** (`filters/vf_tonemap_protoflix_vulkan.c`, `filters/vulkan/*.comp.glsl`, correctif 0018) :
- celui de CUDA, en Vulkan : P010 en entrée, NV12 BT.709 en sortie ;
- les mêmes tables, envoyées une fois sur la carte ;
- le pic de chaque scène compté sur la carte (1024 cases), puis lissé comme sur le processeur ;
- PQ et HLG. Le Dolby Vision profil 5 restait au filtre du processeur, jusqu'à son portage (plus bas).

**La construction :**
- les en-têtes de Khronos seulement, Vulkan-Headers 1.4.335 : ceux de Debian 12 sont trop vieux pour FFmpeg 9 ;
- les shaders compilés en SPIR-V par le glslang de Debian 12 (`glslang-tools`) : aucun compilateur dans FFmpeg ;
- FFmpeg charge lui-même `libvulkan.so.1` à l'exécution ;
- les décodeurs Vulkan en shaders (APV, DPX, FFV1, ProRes) sont retirés : glslang 12 ne les compile pas, et aucune vidéothèque n'en a besoin.

**Dans le serveur** (`ffmpeg/vulkan.go`) :
- au démarrage, sur la machine VA-API, la chaîne entière est essayée sur un flux 10 bits fait par la carte, en H.264 et en HEVC : décodage Vulkan, `scale_vulkan`, notre filtre, `h264_vulkan` ou `hevc_vulkan`. C'est `Hardware.ToneFilterVulkan` ;
- une conversion qui fait des tons passe alors par Vulkan de bout en bout. Toutes les autres restent en VA-API ;
- la carte est ouverte par son nœud DRM (`vulkan=vk@dr`), pas par l'ordre de Vulkan, où la RTX vient d'abord.

**Corrigé en route :** un plantage à la toute fin d'un film, pas avec `-t`. `scale_vulkan` était libéré avant notre filtre, et ses images, encore tenues par nos exécutions, revenaient à un contexte détruit. Le filtre garde maintenant une référence au contexte de ses images d'entrée jusqu'à la libération de ses exécutions.

**L'image :** à 50–52 dB de PSNR de celle du filtre du processeur, à partir de la même image réduite (Forrest, Interstellar, Avatar).

**Les clés :** une IDR toutes les 2 s, en H.264 comme en HEVC. Le HEVC de Vulkan sort à sa taille : il n'a pas le défaut de hauteur de VA-API.

**La vitesse**, Forrest HDR10 4K vers 1080p à 8 Mb/s, 2 minutes :

| | VA-API + tons sur le processeur | Vulkan |
|---|---|---|
| Seule | 30,1 s (4,0×), processeur 50 s | **22,7 s (5,3×), processeur 3,4 s** |
| 4 à la fois | 1,18× chacune | **1,32× chacune**, processeur 18 s en tout |
| 6 à la fois | | 0,88× chacune |

- Notre filtre ajoute 2 s aux 20,7 s de la chaîne Vulkan sans tons.
- Désormais, c'est le bloc vidéo de la carte qui limite, comme pour le SDR en VA-API (1,46× à 4).

**Dans le serveur, confiné**, sur 30 s de lecture (`banc_portable.py`, mode AMD, deux passages identiques) :

| Extrait | Processeur | 30 premières secondes | Premier segment | Sauts |
|---|---|---|---|---|
| Interstellar HDR | 17–21 → **3,5 s** | 8,9–17 → **6,9 s** | 0,91–1,46 → **0,71 s** | 1,16–1,26 → **0,93–1,11 s** |
| Forrest HDR | 11,4 → **0,9 s** | 6,9 → **5,1 s** | 0,71 → **0,61 s** | 0,80–1,10 → **0,65–0,98 s** |

Le confinement n'a rien demandé de plus : le chargeur Vulkan et RADV lisent `/usr` et `/sys`, déjà ouverts. Le cache de shaders de Mesa, dans le dossier personnel, est refusé : il travaille sans.

**Sur la machine :** il faut `libvulkan1` et les pilotes Vulkan de Mesa. Sinon, ou avec un Mesa dont RADV ne décode pas encore la vidéo d'office, l'essai du démarrage échoue et les tons restent sur le processeur.

**Ce que coûte le chemin du processeur**, décomposé (2026-11-24). Forrest 4K HDR10, 60 s, décodé et réduit en 1920×802 par VA-API, sortie vers `-f null` :

| Chaîne après `scale_vaapi` | Durée | Processeur |
|---|---|---|
| rien (l'image reste sur la carte) | 7,5 s | 1,4 s |
| `hwdownload` en P010 | 8,2 s | 4,1 s |
| `hwdownload` en NV12, puis `hwupload` | 10,1 s | 3,9 s |
| `hwdownload`, `tonemap_protoflix` dynamique | 9,9 s | 24,7 s |
| … puis `format=nv12` | 10,1 s | 25,6 s |
| … puis `hwupload` | 11,3 s | 23,5 s |

Avec l'encodage `h264_vaapi`, il faut 23,7 s de processeur avec les tons, contre 12,7 s pour une simple conversion P010 vers NV12 par swscale.
- Le filtre prend à lui seul environ 21 s de processeur par minute de film, soit environ 10 ns par pixel sur un Zen 3 en AVX2.
- `perf` : 76 % dans `tonemap_rows_avx2` et 5 % dans `measure_slice`, sans instruction dominante (tables en `vpermps`, FMA, conversions). C'est du calcul déjà vectorisé : il n'y a plus grand-chose à gagner sans changer l'image.
- La conversion vers NV12 après le filtre ne coûte que 0,9 s par minute.

### Le Dolby Vision profil 5 sur les cartes, en CUDA et en Vulkan (2026-11-24)

C'était le dernier cas toujours laissé au processeur, et le plus lourd : du 4K à 60 i/s. Sur le portable, 30 s de « Mystery Box » DV5 vers 1080p coûtaient 58 s de processeur sur le chemin de l'AMD, et passaient tout juste en temps réel (1,26×).

**Ce qui a changé :**
- **La lecture du RPU** passe dans un en-tête commun, `filters/vf_tonemap_protoflix_dovi.h` (`DoviMap`, `tonemap_protoflix_dovi_map`). Les trois filtres calculent donc la même chose. Le filtre du processeur sort au bit près la même image qu'avant, vérifié par `framemd5` en DV5, HDR10 et DV8.
- **Les filtres CUDA et Vulkan** reçoivent la `DoviMap` de chaque image :
  - en CUDA, copiée dans l'ordre du flux ;
  - en Vulkan, dans un tampon de pool par image, donné à l'exécution qui le lit ;
  - le noyau refait la remise en forme du processeur, polynôme ou MMR par morceau de courbe, puis L'M'S', PQ et LMS vers BT.2020 ;
  - le pic est celui du RPU (niveau 1, lissé) : rien n'est mesuré sur la carte.
- **Le serveur** lit dans l'aide du filtre de la carte qu'il remet en forme le profil 5 (`Hardware.CardToneDoVi`), comme pour celui du processeur.

**L'image**, face au filtre du processeur, depuis la même image réduite (PSNR Y / U / V) :

| Moment | Vulkan (AMD) | CUDA (RTX) |
|---|---|---|
| 5 s | 49,4 / 50,2 / 51,6 dB | 49,4 / 51,4 / 52,8 dB |
| 30 s | 47,5 / 50,5 / 47,9 dB | 46,8 / 50,6 / 48,9 dB |
| 60 s | 48,9 / 50,4 / 45,8 dB | 48,9 / 50,5 / 45,9 dB |
| 85 s | 50,0 / 53,1 / 53,2 dB | 50,0 / 53,2 / 53,2 dB |

**La vitesse**, 30 s de DV5 4K60 vers 1080p, encodage vers `-f null` :

| | Tons sur le processeur | Sur la carte |
|---|---|---|
| AMD (VA-API, puis Vulkan) | 24,2 s, processeur 58 s | **19,0 s, processeur 2,7 s** |
| RTX | 10,4 s, processeur 47,7 s | **5,8 s, processeur 2,1 s** |

**Dans le serveur, confiné** (`banc_dv.py`, deux passages identiques, avant → après) :

| | Processeur sur 30 s | 30 premières secondes | Premier segment | Sauts |
|---|---|---|---|---|
| RTX | 43,6 → **2,4 s** | 7,8 → **4,8 s** | 2,6 → **0,8 s** | 1,2–1,4 → **0,85–1,07 s** |
| AMD | 54,9 → **3,6 s** | 22,0 → **17,4 s** | 1,8 → **1,5 s** | 1,8–2,4 → **1,5–2,0 s** |

- **Le premier passage** sur la RTX a mis 2,28 s à son premier segment : c'est le réveil de la carte (voir plus haut).
- **Sur l'iGPU AMD,** c'est désormais le décodage 4K60 qui limite.

### Les réductions d'image des cartes (2026-11-24)

**Le banc** (`bench/card-scalers.sh`) :
- chaque scène est décodée une fois, puis réduite par le processeur avec le Lanczos de zscale : c'est la référence ;
- les réducteurs des cartes sont comparés à cette référence, à la même taille (VMAF, PSNR Y) ;
- en SDR seulement, sans les tons ;
- 5 s par scène, 3 tailles.

| Réduction | Heart A | Heart C | Parfaits (1916×800 H.264) |
|---|---|---|---|
| zscale bicubique (processeur, serveur) | 98,5–99,1 | 99,3–99,9 | 99,0–99,1 |
| `scale_vaapi` (`hq` = `fast`) | 98,3–98,8 | 99,2–99,7 | 98,2–98,5 |
| `scale_cuda` par défaut (= bicubique, celui du serveur) | 95,8–96,2 | 96,7–98,3 | 96,6–96,7 |
| `scale_cuda` bilinéaire | 94,9–95,6 | 95,7–97,4 | 95,9–96,2 |
| `scale_cuda` Lanczos | **99,4–99,5** | **99,9–99,98** | **99,4** |
| `scale_vulkan` (bilinéaire) | 98,1–98,8 | 99,2–99,8 | **69,4–76,2** |

Ces chiffres sont des VMAF, sur trois tailles : 1920, 1280 et 854 de large. Le PSNR de toutes les réductions CUDA plafonne vers 47 dB : un petit écart constant, sans perte de détail.

**NVENC passe au Lanczos.** Le gain tient après l'encodage, mesuré après `h264_nvenc` p4 aux débits du serveur : 8 Mb/s en 1080p, 4 Mb/s en 720p, 1,5 Mb/s en 480p.

| Scène | Taille | Bicubique, VMAF moyen / 5 % pires | Lanczos |
|---|---|---|---|
| Heart A | 1920×800 | 94,3 / 91,9 | **96,8 / 94,9** |
| Heart A | 1280×534 | 94,5 / 91,7 | **97,1 / 94,9** |
| Heart A | 854×356 | 93,8 / 90,5 | **96,6 / 93,0** |
| Heart C | 1920×800 | 93,4 / 86,7 | **95,8 / 89,7** |
| Heart C | 1280×534 | 93,1 / 86,1 | **95,8 / 89,6** |
| Heart C | 854×356 | 91,5 / 85,3 | **94,4 / 87,9** |
| Interstellar HDR10, tons sur la carte | 1920×802 | 94,0 / 93,3 | **97,4 / 96,7** |
| Interstellar HDR10 | 1280×536 | 93,0 / 92,5 | **97,3 / 96,8** |
| Interstellar HDR10 | 854×358 | 92,0 / 91,0 | **97,1 / 96,0** |

- **La référence** de ce second tableau est un spline36, pour ne pas avantager le Lanczos. Avec une référence Lanczos, les écarts étaient les mêmes, à 0,3 point près.
- **Le coût :** 4 conversions HDR à la fois passent de 4,73 à 4,44 fois le temps réel chacune (−6 %). Une conversion seule ne change pas de vitesse mesurable.
- **Retenu :** `interp_algo=lanczos` partout où le serveur réduit sur une carte Nvidia (`nvidiaScale`).

**`scale_vulkan` faussait toute image dont la taille n'est pas alignée** : c'est Parfaits, 1916 de large.
- **La cause :** son shader rapporte le recadrage à la taille de l'image (`in->width`), mais l'échantillonneur lit en coordonnées de la texture, allouée à la taille alignée du décodeur. L'image sort étirée, décalée de 1,5 pixel sur Parfaits en 720p.
- **Correctif 0019 :** le recadrage est rapporté à la taille réelle de la texture (`textureSize`).

PSNR Y face à zscale spline36, 10 bits HEVC :

| Source → sortie | Avant | Correctif 0019 |
|---|---|---|
| 3840×1600 → 1920×800 | 57,9 dB | 57,9 dB |
| 3836×1596 → 1920×798 | 31,2 dB | **56,8 dB** |
| 3840×1596 → 1920×798 | 32,5 dB | **57,9 dB** |
| 3836×1600 → 1920×800 | 35,8 dB | **56,8 dB** |
| 3836×1600 → 1280×534 | 35,7 dB | **50,1 dB** |
| Parfaits 1916×800 → 1280×534 (H.264) | 38,8 dB | **55,9 dB** |

- **Pourquoi c'est important :** la chaîne Vulkan des tons HDR passe par `scale_vulkan`, et beaucoup de films 4K sont recadrés à des tailles non alignées. Le décodage Vulkan, lui, est exact au bit près.
- **Le correctif reste à proposer à FFmpeg.**

**La construction des paquets** (`deploy/package/ffmpeg.sh`, Docker Debian 12, 6 cœurs, 2026-11-24) passe, avec le Dolby Vision sur les cartes :
- en amd64, en 6 min 32 s ;
- en arm64, compilée de façon croisée, en 6 min 9 s. Le programme arm64 n'est pas lancé ici : les essais du démarrage du serveur le vérifient sur la machine. Les en-têtes Vulkan figurent parmi les sources livrées. Aucune bibliothèque Vulkan n'est emportée.

**Pas essayé :** Intel.
- Son pilote Vulkan décode et encode aussi, et l'essai du démarrage déciderait de même.
- Mais là où `tonemap_vaapi` fait les tons, le serveur le garde. Vulkan ne prend que les conversions dont les tons iraient sinon au processeur.

## Un premier segment d'1 s (2026-11-27)

**Le principe :** le lecteur montre l'image dès que le premier segment HLS est écrit. Avec des segments de 2 s, il faut d'abord produire ces 2 s, au démarrage comme après chaque saut. Le serveur demande donc :
- un premier segment d'1 s (`-hls_init_time 1`) ;
- des images-clés à 0 et 1 s, puis toutes les 2 s (`keyFrames`).

Les segments font alors 1, 1, puis 2 s : la grille de 2 s reste alignée.

**Le correctif 0020 :** FFmpeg n'applique `hls_init_time` qu'à une liste bornée (`hls_list_size` > 0), et le serveur écrit une liste EVENT sans limite. Le correctif termine le premier segment d'une liste sans limite à `hls_init_time`, puis revient à la grille de `hls_time`. Un FFmpeg sans le correctif fait des segments de 2 s comme avant.

**Mesures** (`bench/first-segment.sh`, OVH, 4 cœurs, conversion par le processeur 4K vers 1080p comme le serveur, trois passages à chaque fois, à 10 ms près) :

| Cas | Segments de 2 s | Premier segment d'1 s |
|---|---|---|
| Forrest HDR10, début | 1,24–1,32 s | **1,25–1,27 s** (correctif absent : sans effet) |
| Interstellar HDR10, début | 1,26 s | **0,83 s** |
| Interstellar HDR10, saut à 150 s | 1,65–1,66 s | **1,21–1,23 s** |
| Heart SDR, début | 1,37–1,38 s | **0,89–0,90 s** |
| Heart SDR, saut à 150 s | 1,80 s | **1,28–1,29 s** |

**Sur le Pixel 6**, par la puce : Interstellar 4K HDR10 vers 1080p, décodage MFC, tons et réduction par le G2D, encodage MFC à 8 Mb/s. FFmpeg arm64 des paquets, avec le correctif. Trois passages, le premier à froid :

| Cas | Segments de 2 s | Premier segment d'1 s |
|---|---|---|
| Début | 0,73–0,89 s | **0,55–0,62 s** |
| Saut à 30 min | 0,92–1,11 s | **0,69–0,74 s** |

**Deux conversions sur la puce à la fois**, comme pendant le compte à rebours qui prépare l'épisode suivant. L'épisode en cours (A) et le suivant (B), Interstellar 4K HDR10 avec la même chaîne :

| | Mesure |
|---|---|
| B seule, premier segment | 1,26–1,30 s |
| B à côté de A, premier segment | 2,14 s |
| A seule | 4× le temps réel |
| A pendant que B démarre | 1,6× le temps réel |

B démarre 0,9 s plus tard, mais pendant le compte à rebours de 5 s. A reste au-dessus du temps réel : l'épisode en cours ne s'arrête pas.

- **Le gain :**
  - sur le processeur d'OVH, de 0,43 à 0,51 s de moins avant la première image, au démarrage et à chaque saut ;
  - sur la puce du Pixel, environ 0,2 s, car elle encode bien plus vite.
- **Le coût :** une image-clé de plus à 1 s, et une requête de plus.
- **La ligne Forrest** a été mesurée avant le correctif : `hls_init_time` y est ignoré.

## Lire dans le navigateur : WebCodecs et WebGPU, prototype (2026-11-27)

**La question.** Une extension Chrome ne peut pas ajouter de codec : aucune API ne le permet depuis la fin de NPAPI, de PPAPI et de Native Client. Mais la page peut décoder elle-même :
- avec WebCodecs, par le décodeur matériel de la machine ;
- puis faire nos tons en WebGPU, pour lire sans conversion du serveur la 4K HDR10, et le Dolby Vision 5 qu'aucun navigateur ne lit.

Prototype : `bench/webcodecs/`.

**La machine :** le PC de développement.
- GTX 1080, pilote 32.0.15.8278, Ryzen 7 5700G ;
- Chrome 158 sous Windows, écran SDR ;
- extraits fMP4 de 20 s, copiés sans réencodage.

**1. Le décodage : aucun obstacle.** Toutes les images décodées puis jetées, `prefer-hardware` :

| Extrait | Codec | Images/s | Temps réel |
|---|---|---|---|
| Forrest 3840×1604 HDR10 | `hvc1.2.4.L150.90` | 292 | 12,2× |
| Interstellar 3840×2160 HDR10 | `hvc1.2.4.L150.90` | 238 | 9,9× |
| Heart 3840×1600 SDR | Main 8 bits | 262 | 10,9× |
| Mystery Box 3840×2160 60 i/s DV5 | `hvc1.2.4.L153.90` | 235 | 3,9× |

- **Première image** en 19 à 74 ms.
- **Aucun décodeur HEVC logiciel :** `prefer-software` est refusé. Sans HEVC matériel, rien.
- **Les images 10 bits ont `format: null`** : elles restent sur la carte, et `copyTo` est impossible. Les images 8 bits sortent en NV12.
- **Les couleurs :** Chrome lit bien PQ/BT.2020 en HDR10. Le DV5 est étiqueté BT.709 SDR, ce qui est faux : son image est en IPT.
- **Pas de remplacement :** un `colorSpace` donné au décodeur ne change pas l'étiquette des images.

**2. WebGPU ne donne pas les valeurs brutes.** `importExternalTexture` convertit l'image lui-même. Sur un point de Forrest à 92 nits, le modèle simple (PQ → nits/203 → BT.709 → sRGB) attendait 0,55, et WebGPU a donné 0,70 :
- **en HDR10,** Chrome applique sa propre conversion vers le SDR. Les valeurs sont comprimées sous 1 (0,698 à 0,760 quand le code passe de 458 à 529). Le PQ ne se retrouve pas ;
- **en DV5,** étiqueté SDR, WebGPU reçoit une image en **8 bits**, avec des valeurs multiples de 1/255. Tout ce qui sort de la gamme BT.709 est écrêté. Retrouver les codes IPT d'origine en inversant la matrice BT.709 se trompe de 1 à 4 codes en moyenne, et jusqu'à 43 ;
- **la conclusion :** rien, dans Chrome, ne donne les plans d'une image 10 bits décodée par la carte. Le DV5 ne peut pas être remis en forme dans le navigateur. Il reste au serveur, qui le fait désormais sur sa carte.

**3. Les tons de Chrome face aux nôtres**, même première image, écran SDR. Luminance moyenne sur 255 :

| Image | `<video>` de Chrome | Chrome par WebGPU | `tonemap_protoflix` (`peak=1000:dynamic=1`) |
|---|---|---|---|
| Interstellar | 40,5 | 108,9 (délavée) | 56,4 |
| Forrest | 40,8 | 130,4 (délavée) | 62,2 |

- **Par WebGPU,** l'image est délavée : laiteuse, sans contraste.
- **Par `<video>`,** Chrome fait de vrais tons, mais un tiers plus sombres que les nôtres : les costumes sombres de Forrest sont bouchés, alors que les nôtres gardent le détail dans les ombres. Le choix du site se confirme donc : le HDR10 n'est envoyé tel quel qu'à un écran HDR, et la conversion du serveur passe avant celle de Chrome sur un écran SDR.
- **La fluidité :** `<video>` lit la 4K HDR10 sans à-coup, 365 images en 15 s, 0 perdue.

**Ce qu'on en garde :**
- **Pas de lecteur WebCodecs + WebGPU dans le site :** il ne ferait ni mieux que le serveur pour les tons, ni le DV5.
- **Le son :** le décoder en WebAssembly (DTS, TrueHD, E-AC-3) reste faisable, mais le gain est petit. Le serveur ne fait alors que réencoder le son, ce qui coûte peu.
- **Piste possible :** une option « laisser le navigateur faire le HDR », pour un serveur chargé. L'image serait plus sombre, mais sans conversion.
- **Pour une application Windows (Store) :** Media Foundation et D3D11 donnent les surfaces décodées en 10 bits. Nos shaders (portés en HLSL) y feraient les tons et le DV5 sur la machine du client, ce que le navigateur ne permet pas.

## Veille de sécurité : dav1d 1.5.5, FFmpeg 9.0.3 en préparation (2026-11-27)

`watch.sh` signalait dav1d 1.5.5 et FFmpeg 9.1. Ce qu'on a regardé :

- **FFmpeg 9.0.2 porte déjà tous les CVE** listés par la page de sécurité de FFmpeg pour la branche 9.0 et pour master (CVE-2025-59733, 59734, 63757 ; CVE-2026-8461, 12706, 30997, 30998, 30999, 66038, 70629, 70631) : chaque commit de correction est un ancêtre de `n9.0.2`.
- **Mais la branche `release/9.0` a 1 004 commits depuis 9.0.2,** dont environ 200 touchent ce que nous livrons. Ce sont surtout des fichiers piégés rejetés :
  - `http` : CR et LF refusés dans le nom d'hôte et la cible CONNECT, cookies limités à leur domaine ;
  - `mov` : bornes des boîtes iloc, ipco et tfra ;
  - HEVC : tuiles que VAAPI ne peut pas tenir ;
  - sous-titres PGS ;
  - Matroska, MPEG-TS.
- **Son fichier `RELEASE` annonce 9.0.3 depuis ce matin,** mais l'archive signée n'est pas encore publiée.
- **Nos 20 correctifs s'appliquent sur la tête de `release/9.0`,** sauf deux morceaux de 0016 : FFmpeg y a retiré `input_reuse`. Le correctif a été repris pour la future 9.0.3. Il ne s'applique plus à 9.0.2 : il changera avec la base. Le correctif amont qui rendrait 0016 inutile (f6fa0d3fda) n'est que dans 9.1.
- **Les bibliothèques Debian jointes** (lame, numactl, libogg, libvorbis, x265, zimg) sont à jour, sans problème ouvert dans le suivi de sécurité de Debian pour bookworm. OpenSSL est celui du système.
- **Le chroot de construction n'a pas `bookworm-security`** dans ses sources : `watch.sh` n'y voit donc pas les mises à jour de sécurité. Les paquets (`deploy/package/ffmpeg.sh`) se construisent eux sur `debian:12-slim`, qui l'a.
- **`watch.sh` signale désormais la version annoncée par la branche** (« 9.0.3 en préparation »), quelques jours avant l'archive.

**dav1d 1.5.4 → 1.5.5.** Il corrige une lecture hors limites dans l'assembleur AVX-512 du filtre SGR en haute profondeur (l'AV1 10 bits sur un processeur AVX-512, comme le Xeon d'OVH), ainsi que des plantages et des fuites sur erreur. Les images décodées sont identiques au bit près (framemd5 des extraits AV1 10 bits Interstellar 1080p et 4K).

Vitesse sur OVH : Xeon E-2386G, 3 décodages de l'extrait de 10 s par mesure, 3 passes alternées, charge de fond de Klarvi de 1,6 environ :

| Extrait | Fils | dav1d 1.5.4 | dav1d 1.5.5 |
|---|---|---|---|
| 4K 10 bits | auto | 2,82 / 2,82 / 2,83 s | 2,81 / 2,80 / 2,84 s |
| 4K 10 bits | 4 | 3,52 / 3,49 / 3,47 s | 3,44 / 3,62 / 3,44 s |
| 1080p 10 bits | auto | 0,82 / 0,81 / 0,81 s | 0,80 / 0,80 / 0,80 s |
| 1080p 10 bits | 4 | 1,00 / 0,98 / 0,99 s | 1,00 / 0,96 / 0,97 s |

Même vitesse sur le Xeon, à 1 ou 2 % près, dans le bruit.

Sur le Pixel 6 (FFmpeg de `/opt/protoflix-test/ffmpeg` face au même avec dav1d 1.5.5, aucune lecture en cours, fils automatiques, un décodage par mesure, 6 passes alternées, temps triés) :

| Extrait | dav1d 1.5.4 | dav1d 1.5.5 |
|---|---|---|
| 4K 10 bits | 3,26 3,38 3,42 3,46 3,54 3,62 s | 3,35 3,38 3,39 3,40 3,41 3,51 s |
| 1080p 10 bits | 1,13 1,27 1,48 1,56 3,05 3,58 s | 1,18 1,24 2,96 3,29 3,32 3,57 s |

- **En 4K :** même vitesse (médiane 3,44 s contre 3,40 s).
- **En 1080p :** deux groupes, vers 1,2 s et vers 3,2 s, avec les deux versions. Le travail tombe selon les passes sur les gros ou les petits cœurs. Aucun écart entre les versions ne s'en dégage.
- **Images identiques au bit près** sur le Pixel aussi.
- **Déploiement :** le FFmpeg du Pixel n'est pas remplacé pour dav1d seul, car la lecture hors limites corrigée ne touche que l'AVX-512. dav1d 1.5.5 partira avec FFmpeg 9.0.3.

## La tête de `release/9.0` sans attendre l'archive de 9.0.3 (2026-11-27)

Le choix de l'utilisateur : prendre les corrections tout de suite, plutôt que d'attendre l'archive signée.

**La source.** Le commit `76c070aa057b590b75343e848f8b98b03c496572`, tête de `release/9.0` le 2026-11-27 (le même sur GitHub et sur code.ffmpeg.org) :
- l'archive vient de la forge de FFmpeg (`code.ffmpeg.org/FFmpeg/FFmpeg/archive/<commit>.tar.gz`). Deux téléchargements ont donné la même somme, qui est épinglée ;
- ses 10 426 fichiers ont été vérifiés un à un : chacun a la même empreinte git que l'arbre du commit ;
- **il n'y a pas de signature :** FFmpeg ne signe que ses archives de version ;
- la version s'annonce `9.0.3-dev-76c070a-protoflix`, par un fichier `VERSION` que `build.sh` écrit. Sans lui, un arbre git prend le nom de `RELEASE`, soit 9.0.3, ce qui serait faux ;
- `watch.sh` compte ce commit comme 9.0.3 et dira quand l'archive signée sortira.

**Le 0016 repris** pour cette base : il s'applique avec nos 19 autres correctifs, sans décalage.

**Les sources livrées.** `build.sh` écrit la liste des archives qu'il a prises (`SOURCES`), et les paquets (`deploy/package/ffmpeg.sh`) copient celles-là. Ils copiaient jusque-là tout ce qui était en cache, y compris les anciennes versions, et une source en `.tar.gz` leur aurait échappé.

**Les mêmes images.** Les sorties de 9.0.2 et de la branche, mêmes correctifs, comparées par framemd5 dans le chroot d'OVH :

| Essai | Résultat |
|---|---|
| Décodage H.264 (Tulsa), HEVC 10 bits (Forrest), HEVC 8 bits (Heart), DV5 (Mystery Box), AV1 4K | identique |
| Son DTS, E-AC-3, AAC décodé | identique |
| Saut à 300 s (H.264) et à 120 s (HEVC), correctif 0015 | identique |
| `tonemap_protoflix` HDR10 (`dynamic=1`) et DV5 | identique |
| x264 veryfast, 4 fils | identique |
| Encodeur AAC | identique avec `+bitexact`. Sans lui, 4 paquets sur 939 diffèrent, un tous les 256 : FFmpeg y inscrit son nom de version (Lavc63.1.102 → 63.1.103) |
| HLS fMP4 EVENT, `hls_init_time 1` (correctif 0020) | mêmes durées (1,001 / 1,001 / 2,002 s…), 11 segments. Les fichiers ne diffèrent que par ce nom de version et par le son |

Sur le Pixel 6, aucune lecture en cours, Forrest Gump 4K HDR10 à 600 s :

| Essai | Résultat |
|---|---|
| Décodage logiciel, décodage par le MFC, `scale_g2d` | identique |
| `tonemap_protoflix` en NEON | identique |
| AAC (`+bitexact`) | identique |
| Chaîne du serveur : MFC → `scale_g2d` (1920×802, bt2390) → `h264_v4l2m2m` 6 Mb/s, 10 s | mêmes 240 images, mêmes 7 381 559 octets, même framemd5. 2,52 / 2,51 s avec 9.0.2, 2,55 / 2,53 s avec la branche |

L'avertissement Matroska « Unsupported encoding type » ne sort plus avec la branche. L'erreur du MFC au premier paquet après un saut (« capture: driver decode error ») sort avec les deux.

**La vitesse sur OVH** (Xeon E-2386G, 5 passes alternées, temps triés) :

| Essai | 9.0.2 | Branche |
|---|---|---|
| Décodage HEVC 8 bits 4K, 20 s | 3,31 3,33 3,33 3,33 3,36 s | 3,33 3,35 3,38 3,38 3,41 s |
| Forrest 4K HDR10 → 1080p, `tonemap_protoflix`, sans encodage, 10 s | 2,241 2,245 2,249 2,262 2,274 s | 2,219 2,239 2,252 2,255 2,303 s |
| La même chose avec x264 veryfast, 8 fils | 7,91 9,89 14,75 16,97 18,69 s | 14,53 14,57 15,88 22,43 23,57 s |

- **Même vitesse** pour le décodage, la réduction et les tons.
- **La chaîne avec x264 ne se mesure pas ce soir :** elle varie du simple au triple avec les deux versions, et le temps processeur lui-même aussi (de 39 à 70 s). Le Xeon est partagé avec Klarvi, et ses fils se disputent avec les nôtres. x264 est le même commit dans les deux versions, et ses images sont identiques.

**Sur le Pixel depuis le 2026-11-28 à 03:55** (accord de l'utilisateur) : `/opt/protoflix-test/ffmpeg` est cette construction, échangée par deux renommages, sans redémarrage. L'ancien dossier (9.0.2) est `ffmpeg.avant-9.0.3dev`. Vérifié sous `protoflix-media` : `-version`, `scale_g2d`, `tonemap_protoflix`, `h264_v4l2m2m` (2 s de mire en 720p, 10,2×), https.

`bundle.sh` lisait la version d'une construction croisée avec un motif qui refusait `-dev-<commit>` : la première ligne de `BUNDLED.txt` restait vide (« FFmpeg:  for aarch64-linux-gnu »). Corrigé. Celle du Pixel a été complétée à la main.

## FFmpeg 9.1 à l'essai : un meilleur AAC (2026-11-28)

FFmpeg 9.1 est sorti le 2026-11-20 (archive signée, clé de FFmpeg vérifiée). Ce qui nous concerne :
- **L'encodeur AAC est très retravaillé.** Il a une nouvelle méthode, `nmr` (noise-to-mask ratio, treillis des facteurs d'échelle), qui devient celle par défaut.
- **Le correctif de l'HLS en EVENT** y est : notre correctif 0016 n'a plus lieu d'être.

Construit à côté de la version installée, dans le chroot d'OVH et pour le Pixel, sans rien remplacer. Copie d'essai dans le scratchpad, hors du dépôt.

**Ce qu'il a fallu adapter :**
- **0012** (le dma-buf du G2D) : 9.1 ajoute deux types de données annexes en fin de liste. Notre type passe après eux.
- **0016** : retiré.
- **`components.sh`** : le démultiplexeur `asf_o` n'existe plus, `asf` reste. La construction refusait le nom inconnu, comme prévu.
- **`tonemap_protoflix_vulkan`** : l'API Vulkan interne de FFmpeg a changé.
  - Les tampons des pools sont des AVRefStruct : `ff_vk_exec_move_dep_refstruct` remplace `ff_vk_exec_add_dep_buf`.
  - `ff_vk_exec_discard` remplace `ff_vk_exec_discard_deps`. Elle ne doit servir qu'à une exécution démarrée et pas encore soumise : le filtre démarre donc l'exécution lui-même avant tout ce qui peut échouer, et ne l'abandonne plus après un échec de la soumission.
- Les autres 18 correctifs et le filtre CUDA passent tels quels.
- Le dossier pour amd64 fait 61 Mo au lieu de 57, celui pour arm64 37 Mo au lieu de 35.

**Les images, contre notre 9.0.3-dev-76c070a (framemd5) :**

| Essai | Résultat |
|---|---|
| OVH : décodage H.264, HEVC 8 et 10 bits, DV5, AV1 ; DTS et AAC ; sauts à 300 et 120 s ; x264 | identique |
| OVH : `tonemap_protoflix` (HDR10 en 4K, en P010) | identique |
| OVH : `tonemap_protoflix_vulkan` sur lavapipe (le Vulkan logiciel de Mesa 22.3, installé dans le chroot pour l'essai), HDR10 et DV5, sans réduction | identique |
| OVH : réduction 4K → 1080p par swscale | différente : PSNR 59,9 dB (Y 64,2). Invisible : c'est le réducteur de FFmpeg qui a changé, pas notre filtre |
| OVH : décodage E-AC-3 | différent : l'écart culmine à −98 dBFS (−120 dB en moyenne), pour un son à −33 dB. Un arrondi |
| OVH : HLS | mêmes durées (1,001, 1,001, 2,002…), 11 segments. Les octets diffèrent par l'AAC |
| Pixel : décodage logiciel, MFC, `scale_g2d` (1920×802, bt2390), tons en NEON | identique, 3 fois de suite |
| Pixel : chaîne du serveur MFC → `scale_g2d` → `h264_v4l2m2m` 6 Mb/s, 10 s | mêmes 240 images (même framemd5), 7 383 789 octets au lieu de 7 383 788. 2,60 / 2,58 s contre 2,56 / 2,59 s |

Un premier essai sur le Pixel annonçait des différences au MFC : le banc hachait aussi les messages d'erreur (« capture: driver decode error »), qui contiennent des adresses mémoire. Sans eux, tout est identique.

**L'AAC, noté par ViSQOL** (5 extraits de 15 s, comme à l'étape E). La référence est cette fois le mélange stéréo du serveur lui-même (Lo/Ro et limiteur, `aresample` puis `alimiter`), gardé en flottants. Les versions essayées encodent seulement ; le décodage et les conversions passent par la version complète 8.1.3 d'OVH, la même pour tous. Taille : le fichier de 15 s, en octets.

| Extrait | 9.0 `twoloop` 192 (aujourd'hui) | 9.1 `twoloop` 192 | 9.1 `nmr` 192 | 9.1 `nmr` 160 | 9.1 `nmr` 128 | 9.0 `twoloop` 128 |
|---|---|---|---|---|---|---|
| Forrest, bus | 4,686 (373 059) | 4,704 (391 976) | **4,708** (364 901) | 4,703 | 4,680 | 4,624 |
| Heart, eau | 4,622 (372 167) | 4,639 (403 574) | **4,635** (364 138) | 4,580 | 4,433 | 4,463 |
| Heart, feu | 4,629 (374 837) | 4,638 (415 009) | **4,636** (364 574) | 4,492 | 4,303 | 4,374 |
| Interstellar, couloir | 4,655 (368 374) | 4,658 (388 469) | **4,679** (364 982) | 4,652 | 4,634 | 4,572 |
| Interstellar, dialogue | 4,684 (377 515) | 4,687 (377 128) | **4,714** (365 041) | 4,708 | 4,701 | 4,596 |

`nmr` à la vitesse 2 et 4 (`-aac_nmr_speed`) : à 0,008 au plus de la vitesse 0 (4,706, 4,632, 4,636, 4,666, 4,712 en vitesse 2 ; 4,705, 4,630, 4,628, 4,672, 4,710 en vitesse 4).

- **`nmr` à 192 kb/s bat le réglage d'aujourd'hui sur les 5 extraits**, de +0,007 à +0,030, et tient son débit : 194,6 kb/s pour 192 demandés, contre 196 à 201 kb/s pour `twoloop` en 9.0.
- **`twoloop` en 9.1 dépasse son débit** : jusqu'à 221 kb/s pour 192 demandés (Heart, feu). Ses notes montent d'autant, mais ce débit compte contre la limite du client.
- **Baisser le débit coûte toujours sur Heart :** `nmr` à 160 kb/s rejoint le réglage d'aujourd'hui sur les dialogues, mais perd 0,04 et 0,14 sur les deux scènes de Heart. Le débit reste à 192 kb/s.
- **Le serveur passe `-aac_coder twoloop`** (étape E, où c'était la méthode par défaut) : il se priverait du gain. Il suffit de ne plus rien passer, et chaque FFmpeg prend sa méthode par défaut : `twoloop` jusqu'en 9.0, `nmr` en 9.1.

**La vitesse de l'AAC** (192 kb/s, un fil, 3 passes, temps réel de l'encodage seul) :

| Machine | 9.0 `twoloop` | 9.1 `twoloop` | 9.1 `nmr` | 9.1 `nmr` vitesse 4 |
|---|---|---|---|---|
| OVH, Xeon E-2386G, cœur 4 (75 s de son, les 5 extraits) | 1,449 1,446 1,435 s | 1,93 1,90 1,91 s | 1,218 1,230 1,230 s | 0,984 0,991 1,007 s |
| Pixel, cœur 7 (X1), 60 s de Forrest | 2,065 2,067 2,066 s | 2,265 2,263 2,262 s | 2,043 2,038 2,045 s | 1,441 1,445 1,440 s |
| Pixel, cœur 4 (A76) | 2,896 2,879 2,886 s | 3,190 3,194 3,193 s | 2,752 2,746 2,755 s | 2,028 2,027 2,025 s |
| Pixel, cœur 0 (A55) | 11,53 11,50 11,57 s | 13,01 12,96 12,92 s | 10,65 10,60 10,61 s | 7,98 7,97 7,99 s |

`nmr` est aussi rapide ou plus rapide que le réglage d'aujourd'hui, partout : même sur un petit cœur du Pixel, 60 s de son passent en 10,6 s.

**En 5.1 à 384 kb/s** (la sortie 5.1 du serveur) : les mêmes extraits, gardés en 5.1. Chaque canal est noté à part sauf le LFE (avant gauche, avant droite, centre, arrière gauche, arrière droite), puis les cinq notes sont moyennées. Temps : un fil, sur OVH.

| Extrait | 9.0 `twoloop` | 9.1 `nmr` |
|---|---|---|
| Forrest, bus | 4,611 (4,469 4,500 4,623 4,732 4,732), 726 011 o, 705 ms | **4,708** (4,693 4,690 4,693 4,732 4,732), 725 730 o, 639 ms |
| Heart, eau | 4,559 (4,538 4,513 4,506 4,617 4,621), 726 061 o, 635 ms | **4,602** (4,603 4,530 4,521 4,670 4,687), 725 413 o, 642 ms |
| Heart, feu | 4,411 (4,426 4,348 4,503 4,370 4,409), 727 319 o, 615 ms | **4,499** (4,534 4,392 4,431 4,565 4,571), 725 518 o, 629 ms |
| Interstellar, couloir | 4,618 (4,518 4,506 4,641 4,725 4,702), 724 605 o, 812 ms | **4,679** (4,642 4,614 4,688 4,726 4,725), 725 620 o, 652 ms |
| Interstellar, dialogue | 4,664 (4,510 4,656 4,689 4,731 4,732), 724 595 o, 791 ms | **4,706** (4,653 4,702 4,711 4,731 4,732), 725 848 o, 644 ms |

- **`nmr` gagne nettement en 5.1 :** de +0,04 à +0,10, à taille égale.
- **Il ne perd que sur un canal :** le centre de la scène du feu, 4,431 contre 4,503.

**Fait le 2026-11-28 avec l'accord de l'utilisateur** (c4f80c8) :
- **La base :** 9.1.
- **Le serveur :** il ne passe plus `-aac_coder twoloop`, et chaque FFmpeg prend sa méthode par défaut.
- **Les décodeurs des applications (ADR 0042) :** reconstruits en 9.1 sur OVH. Leurs tailles : arm64 4 694 528 octets, armv7 4 042 276, x86_64 5 074 032. Ils sont posés dans `apps/ffmpeg-audio/out`, qui n'est pas suivi par git.
- **Sur la TV de référence (KONKA/HYUNDAI, Realtek), app 0.2.7, le 2026-11-28 vers 7 h 37, en muet :** Interstellar (DTS 5.1) est décodé par FFmpeg 9.1 dans l'app : piste de sortie PCM 16 bits, 5.1 (masque 0x3F), 48 kHz, aucun décodeur audio de la TV ouvert, 0 sous-alimentation. L'AC3 (Imitation Game) reste au décodeur de la TV, l'Opus de la musique au décodeur d'Android. TrueHD, MPEG-2 et H.264 10 bits pas essayés : aucun fichier TrueHD sur le Pixel.
- **Sur le Pixel 9 Pro, app mobile debug du 2026-11-28 08:12 (167d9b7, même `libffmpegJNI.so` arm64 que ci-dessus), vers 8 h 15, en muet :** quatre extraits de 30 s faits par le FFmpeg complet 8.1.3 d'OVH, posés le temps de l'essai dans « Ma bibliothèque » du compte Admin de test, puis retirés. Le serveur les donne tous en lecture directe (`direct_play`, fichier copié), et chacun va au bout (29,99 à 30,02 s) sans erreur ni repli `TooSlow` :

  | Extrait | Ce que décode l'app | Ce que décode Android |
  |---|---|---|
  | H.264 1080p + TrueHD 5.1 (Matroska) | le TrueHD, aucun décodeur de son d'Android ouvert | l'image (`c2.exynos.h264.decoder`) |
  | H.264 1080p + DTS 5.1, 1,5 Mb/s (Matroska) | le DTS : piste de sortie PCM 16 bits, 5.1 (masque 0x3F), 48 kHz | l'image (`c2.exynos.h264.decoder`) |
  | MPEG-2 576p 6 Mb/s + AC-3 (MPEG-TS) | l'image MPEG-2 (aucun décodeur vidéo d'Android ouvert) | l'AC-3 (`c2.dolby.eac3.decoder.ac3`) |
  | H.264 10 bits 1080p + AAC (Matroska) | l'image 10 bits (aucun décodeur vidéo d'Android ouvert) | l'AAC (`c2.android.aac.decoder`) |

  Avant cela, l'app plantait à chaque lecture (`getBackBufferDurationUs not implemented`) : la délégation Kotlin `by` de `StartHold` (f18cc0a) ne transmettait pas les méthodes par défaut de `LoadControl`. Rien à voir avec FFmpeg ; corrigé par la session mobile (167d9b7).
- **Les tests :** ceux de `internal/transcoding/...` passent. Trois échouaient déjà sur HEAD avec le FFmpeg de ce PC : `TestPreviewsOfAnUnreadableFileAreNotAskedAgain`, `TestExtractSubtitleRefusals` et `TestToneTableInAConversion`.
- **Sur le Pixel depuis le 2026-11-28 à 07:52** (accord de l'utilisateur) : `/opt/protoflix-test/ffmpeg` est 9.1, échangé par deux renommages, sans redémarrage, aucune lecture en cours. L'ancien dossier (9.0.3-dev-76c070a) est `ffmpeg.avant-9.1`. Vérifié sous `protoflix-media` : `-version`, `scale_g2d`, `tonemap_protoflix`, `h264_v4l2m2m` et `hevc_v4l2m2m` présents, 2 s de mire 720p encodées par le MFC, 3 s d'AAC encodées, `nmr` méthode par défaut. Le serveur installé (05:22) passe encore `-aac_coder twoloop` : le Pixel garde l'ancienne méthode AAC jusqu'au prochain serveur. À 07:53, le serveur ae2d3bf l'a remplacé (accord de l'utilisateur) : il ne passe plus `-aac_coder`, donc le Pixel encode en `nmr`.

## Un banc pour d'autres machines (2026-11-28)

Pour mesurer des processeurs que nous n'avons pas (Intel N100, AMD Zen 4 et Zen 5 à AVX-512), sur les machines d'un collègue de l'utilisateur : un Intel N100 et un mini PC Ryzen 7840HS (Radeon 780M) sous Linux, un Ryzen 9 9000 X3D sous Windows (WSL 2, processeur seul).

**Le kit** (`bench/kit`) : `assembler.sh` fait `protoflix-banc.tar.gz` (321 Mo), à décompresser et lancer (`./lancer.sh`, `LISEZMOI.txt` pour le collègue, `WINDOWS.txt` pour WSL). Il n'installe rien et n'envoie rien ; les mesures vont dans un fichier à renvoyer. Il contient :
- notre FFmpeg 9.1 pour amd64 (`out-91-amd64`) ;
- `banc.test`, construit depuis `server/internal/transcoding/ffmpeg/banc_test.go` : la détection du serveur sur la machine (`Engine.Hardware`), puis sa décision (`playback.Decide`, profil `web-chromium@1`, 1080p puis 720p) et les arguments de son moteur, chronométrés jusqu'au bout. Avec la carte, puis processeur seul ;
- quatre mires de 30 s avec du grain, faites par le FFmpeg complet d'OVH, sans aucun film : 4K HEVC Main 10 HDR10 (PQ, BT.2020, mastering 1000 nits, E-AC-3 5.1), 4K HEVC Main 10 HLG (AAC stéréo), 4K HEVC 8 bits (AC-3 5.1), 1080p H.264 (DTS 5.1). Pas d'AV1 : ce FFmpeg complet n'a pas d'encodeur AV1 logiciel. Le HDR10 et le HLG ont été remuxés avec `-color_trc` et `-color_primaries` : sans, le Matroska ne les portait pas et le serveur les aurait pris pour du SDR.

Le script mesure aussi :
- le décodage seul ;
- le filtre de tons sur 480 images 1080p en mémoire (sans SIMD, AVX2, AVX-512, lectures groupées ou non, 1 fil et tous) ;
- l'AAC `nmr` face à `twoloop` ;
- sur un processeur à AVX-512 : x264 avec et sans (`-x264-params asm=<liste sans AVX512>`, les fils du serveur), et FFmpeg lui-même avec et sans (`-cpuflags -avx512-avx512icl`, décodage HEVC 4K et réduction) ;
- s'il y a une carte, `tonemap_protoflix_vulkan` face au processeur (PSNR et temps) ;
- chaque conversion du serveur deux fois, et la fréquence des cœurs avant et après ;
- plusieurs spectateurs : la conversion HDR10 4K vers 1080p lancée 1, 2, 3, 4… fois ensemble (`BANC_PARALLEL`), jusqu'à ce que la plus lente passe sous le temps réel.

**Essai du kit sur OVH**, Xeon E-2386G limité à 2 cœurs (`taskset -c 4-5`, Klarvi à côté), donc pas une mesure de cette machine entière :

| Mesure | Temps |
|---|---|
| Décodage seul, 30 s : H.264 1080p / HEVC 4K 10 bits / HEVC 4K 8 bits | 2,99 / 7,87 / 5,76 s |
| Tons, 480 images, 1 fil : sans SIMD / AVX2 / AVX2 lectures groupées / AVX-512 / AVX-512 lectures groupées | 12,44 / 3,35 / 4,80 / 2,74 / 2,54 s |
| Tons, 480 images, 2 fils : AVX2 / AVX2 groupées / AVX-512 / AVX-512 groupées | 1,97 / 2,76 / 1,69 / 1,56 s |
| AAC 30 s 5.1 vers stéréo 192 kb/s, 1 cœur : `nmr` / `twoloop` | 0,46 / 0,65 s |
| Conversion du serveur, HDR10 4K vers 1080p (x264, `tonemap_protoflix`) | 25,5 s, 1,18× |
| HDR10 4K vers 720p / HEVC 4K SDR vers 1080p / vers 720p | 2,21× / 2,58× / 2,65× |
| H.264 1080p DTS vers 720p | 3,11× (en 1080p, l'image est copiée, seul le son est converti) |

Sur ce Xeon, touché par Downfall, les lectures groupées coûtent 43 % en AVX2 et font gagner 7 % en AVX-512. C'est ce que le N100 et les Ryzen diront ailleurs.

Second passage du kit complet, mêmes 2 cœurs, 2026-11-28 vers 10 h :
- **x264 1080p veryfast sur 2 fils :** 10,47 s avec AVX-512, 11,46 s en AVX2 seul (−9 %).
- **FFmpeg lui-même (décodage HEVC 4K et réduction) :** 9,56 s avec et sans AVX-512, aucun gain.
- **HLG 4K vers 1080p :** 1,53× puis 1,39× ; vers 720p 2,15×.
- **Les deux passages de HDR10 4K vers 1080p** donnent 1,16× puis 1,67× : OVH n'est pas fiable pour la vitesse, avec Klarvi à côté (voir plus haut). Sur une machine au calme, les deux passages devraient concorder.
- **Deux spectateurs sur 2 cœurs :** 0,28× chacun, contre 1,58× seul. Les fils du serveur (x264 sur 2, décodage et filtres en plus) se marchent dessus quand deux conversions se partagent 2 cœurs : ce test n'a de sens que sur une machine entière.

## Le portable, le N100 et Docker face à Jellyfin et Emby (2026-11-28)

> **Attention, mesures client faussées** (constaté le 2026-11-28 au soir). Les extraits de 2 min (`banc-films`) avaient été découpés en flux depuis le Pixel, et leur conteneur annonçait la durée du film entier : 8 528 s pour Forrest. Conséquences :
> - les « sauts » tombaient au-delà de la fin de l'extrait, pour les trois serveurs ;
> - ProtoFlix déduisait un débit d'origine minuscule et encodait à 1 Mb/s.
>
> Les colonnes premier, t30, cpu30 et sauts des tableaux `banc_portable.py` qui suivent, portable et N100, ne comparent donc pas à armes égales. Les extraits sont refaits (`-map 0 -c copy`, durées de 121 à 129 s), et les mesures reprises plus bas, dans « N100, extraits corrigés ». Les mesures FFmpeg seules (kit, `gap.sh`, `vklp.sh`, qualité face à libplacebo) ne sont pas touchées.

Le même script de client (`banc_portable.py`) pour les trois serveurs : un navigateur qui ne lit que H.264 et AAC jusqu'en 1080p. Chaque 4K est donc convertie. Pour chaque extrait de 2 min, cache de pages vidé :
- **premier :** de la demande à la fin du premier segment ;
- **t30 :** les 30 premières secondes de vidéo, demandées à la suite aussi vite que servies ;
- **cpu30 :** les secondes de processeur du service, FFmpeg compris, pendant t30 ;
- **sauts :** la moyenne de trois sauts, à 30, 50 et 70 %.

Moyenne de deux passages. Extraits : Parfaits 1080p H.264, Heart 4K SDR, Interstellar et Forrest 4K HDR10. ProtoFlix construit sur d906ba9d, notre FFmpeg 9.1.

### Le portable (Ryzen 5 5600H, RTX 3050, Ubuntu 26.04 live), en natif

| | premier (s) | t30 (s) | cpu30 (s) |
|---|---|---|---|
| ProtoFlix, RTX | 0,21 à 1,92 | 1,12 à 1,92 | 0,6 à 2,2 |
| Jellyfin 12.4, RTX | 0,57 à 3,13 | 0,51 à 1,38 | 0,7 à 1,6 |
| ProtoFlix, Radeon (VA-API, tons Vulkan) | 0,21 à 0,58 | 1,10 à 7,01 | 1,3 à 5,3 |
| Jellyfin, Radeon | 1080p seul ; les trois 4K en erreur 500 | | |
| ProtoFlix, processeur seul | 0,21 à 1,32 | 1,10 à 13,80 | 1,3 à 110 |
| Jellyfin, processeur seul | 0,60 à 3,47 | 0,52 à 10,76 | 0,8 à 122 |
| Emby 4.10.2, processeur seul | 0,49 à 1,97 | 0,79 à 9,62 | 1,0 à 100 |

- **ProtoFlix démarre plus vite partout.** Son premier segment est de 1,5 à 3 fois plus rapide que celui de Jellyfin.
- **En débit pur (t30), Jellyfin sert plus vite sur le processeur seul et sur la RTX.** ProtoFlix encode plus lentement et mieux : preset et débit plus hauts. Lire à 1× n'en demande pas tant, mais c'est à regarder.
- **Sur la Radeon, Jellyfin échoue sur les 4K** : son filtre de tons OpenCL n'a pas d'OpenCL Mesa, comme le 2026-11-23.

### Docker face au natif, sur le même portable

Notre binaire monté dans l'image `protoflix:local` (Debian 13), carte AMD donnée par `--device /dev/dri`. CPU compté sur le cgroup du conteneur.
- **Processeur seul :** à 1 % du natif sur les quatre extraits (t30 11,06 contre 10,93 s pour Forrest).
- **Radeon, image sans Vulkan :** la détection ne trouve pas `tone_filter_vulkan`, et les tons HDR passent au processeur. cpu30 13,1 s au lieu de 1,9 s pour Forrest, 23,1 s au lieu de 5,3 s pour Interstellar.
- **Radeon, image avec `libvulkan1` et `mesa-vulkan-drivers`** (+105 Mo, 602 → 707 Mo) : exactement le natif (1,9 et 5,4 s). C'est fait dans `deploy/docker/Dockerfile` (c0060e99).
- La RTX n'est pas essayée sous Docker : il faudrait le NVIDIA Container Toolkit sur la clé.

### L'Intel N100 d'un collègue (Ubuntu 26.04, 4 cœurs, iHD 26.1, noyau 7.0)

Le kit complet, au calme :
- **Décodage seul, 30 s :** H.264 1080p 2,48 s, HEVC 4K 10 bits 7,40 s, HEVC 4K 8 bits 5,49 s.
- **Filtre de tons du processeur, 480 images :** sans SIMD 14,64 s, AVX2 9,83 s sur 1 fil, 3,33 s sur 4. Les lectures groupées coûtent 3 % : le N100 n'est pas touché par Downfall, mais elles n'y gagnent rien non plus.
- **AAC, 30 s de 5.1 :** nmr 0,70 s, twoloop 1,01 s.
- **Avec la carte :** HDR10 4K → 1080p 4,5×, SDR 4K 4,9×, H.264 → 720p 10,6×. Le HLG passe ses tons au processeur : 2,2×.
- **Processeur seul :** HDR10 4K → 1080p 2,2×, HLG 2,1×, SDR 2,5×. La détection plafonne à 720p au premier passage et à 1080p au second : elle est à la limite.
- **Plusieurs spectateurs, HDR10 4K → 1080p :** avec la carte, 4 ensemble à 1,16× chacun, 5 à 0,93×. Processeur seul, 1 à 1,57×, 2 à 0,83×.
- **Vulkan (après `mesa-vulkan-drivers`) :** notre filtre donne la même image que le processeur (PSNR 82 dB). Sur 48 images, il prend 0,84 à 0,99 s contre 0,40 s : l'envoi à la carte domine.

**Le HDR10 sortait noir.** Sur ce N100, `tonemap_vaapi` réussit mais rend chaque image noire : luminance moyenne 16, 6 Ko pour 2 s à 12 Mb/s. La détection ne vérifiait que la réussite de la commande, et le serveur y choisissait cette chaîne. Les 4,5× du kit plus haut sont ceux d'une image noire.
- **Correction (c0060e99) :** la détection rapatrie l'image de ses tons et exige une luminance moyenne au-dessus de 32. Sinon, les tons vont au processeur.
- **Sur le N100 :** HDR10 4K → 1080p à 2,28×, image juste.
- **Sur l'UHD 750 d'OVH :** `tonemap_vaapi` reste choisi (5,8×).

**Une chaîne de tons Vulkan pour Intel**, à l'essai, avec `hwmap` ajouté à notre FFmpeg (c0060e99) :
- **Vulkan de bout en bout :** le pilote ANV de Mesa n'ouvre son décodage et son encodage vidéo qu'avec `ANV_DEBUG=video-decode,video-encode`. Son encodeur n'accepte alors que la qualité constante (CQP), pas le débit cible du serveur : inutilisable.
- **VA-API → Vulkan → VA-API par `hwmap` :** sur le N100, l'image revenue à VA-API est fausse (PSNR 31 dB face au processeur, à chaque essai). Sur la Radeon, elle rate 1 à 5 images sur 480, un essai sur deux. À écarter.
- **VA-API → `hwmap` vers Vulkan → tons → `hwdownload` → `hwupload` VA-API → `h264_vaapi` :** sur le N100, Forrest 20 s en 6,1 s (3,3×), 3,9 s de processeur, PSNR 42,6 dB face au processeur, jamais sous 42, sur trois essais. C'est la chaîne à mettre dans le serveur pour Intel : plus rapide que le processeur (2,28×), avec notre courbe, et pour le HLG aussi.
- Sur la Radeon, Vulkan de bout en bout reste meilleur (44,6 dB, 4,1 s contre 4,6 s pour la chaîne mixte).

**Face à Jellyfin et Emby sur le N100.** Ils tournent sans root, en services de l'utilisateur. Le compte ne peut pas cacher la carte à un serveur : ProtoFlix n'y est mesuré qu'avec la carte, et son processeur seul vient du kit.

| | premier (s) | t30 (s) | cpu30 (s) |
|---|---|---|---|
| ProtoFlix, carte, détection corrigée | 0,31 à 0,74 | 1,64 à 12,77 | 1,9 à 29,9 |
| Jellyfin, QSV basse conso., OpenCL Intel | 0,79 à 1,54 | 0,89 à 5,12 | 1,4 à 8,1 |
| Jellyfin, processeur seul | 0,66 à 4,83 | 0,81 à 17,48 | 1,1 à 68,5 |
| Emby, processeur seul | 0,71 à 2,58 | 1,23 à 15,82 | 1,5 à 59,4 (Forrest : un passage en erreur 500) |

- **Jellyfin sur Intel** a demandé de compléter son installation sans root. Son FFmpeg complet vient du `.deb` `jellyfin-ffmpeg8`, avec ses bibliothèques Ubuntu et le runtime OpenCL d'Intel, décompressés dans le compte. Il faut aussi l'encodeur basse consommation, comme le conseille son guide pour le N100. Sans OpenCL, chaque conversion en carte échoue au démarrage.
- **Son HDR10 en QSV passe aussi par `tonemap_vaapi`,** et sort noir ici (luminance 16). Mais il a chargé l'iHD 26.1 du système, pas l'iHD 26.3.5 de son paquet, que je n'ai pas pu lui faire prendre sans root. Ses 3,77 s de t30 sur Forrest sont donc ceux d'une image noire, et on ne sait pas si son vrai paquet en sort une.
- **ProtoFlix sur HDR10, avec la détection corrigée :** les tons passent au processeur. t30 10,2 s sur Forrest et 12,8 s sur Interstellar, contre 5,0 et 5,9 s avec l'image noire. La chaîne Vulkan pour Intel ci-dessus devrait ramener ces temps vers la moitié.
- **Sur le SDR 4K (Heart),** ProtoFlix sert en 3,83 s et Jellyfin en QSV en 3,23 s. Le premier segment de ProtoFlix est trois fois plus rapide : 0,31 contre 1,04 s.

### La chaîne Vulkan pour Intel, dans le serveur (2026-11-28)

`Hardware.ToneFilterVulkanVAAPI`, essayé au démarrage seulement là où Vulkan de bout en bout ne passe pas :
- VA-API décode et réduit en 10 bits ;
- `hwmap` passe l'image à Vulkan, où `tonemap_protoflix_vulkan` fait les tons ;
- `hwdownload` puis `hwupload` rendent l'image à VA-API, qui l'encode.

L'essai de démarrage vérifie aussi que l'image sortie n'est pas noire. Il faut un FFmpeg avec `hwmap` : avec celui déjà livré, la détection retombe sur les tons du processeur, comme avant.

Mesures avec notre FFmpeg 9.1 et `hwmap` (`out-91h-amd64`), 30 s par extrait, deux passages :

| | HDR10 4K → 1080p | HDR10 → 720p | HLG 4K → 1080p | HLG → 720p |
|---|---|---|---|---|
| N100, avant (tons sur le processeur) | 2,28× | | 2,17× | 3,86× |
| N100, chaîne Vulkan | **3,82×** | **5,81×** | **3,28×** | **5,74×** |
| UHD 750 d'OVH, avant | 5,79× (`tonemap_vaapi`) | | 1,39 à 1,53× | |
| UHD 750 d'OVH, chaîne Vulkan pour le HLG | 5,85× (`tonemap_vaapi`, gardé) | | **3,09×** | |

**L'image :** même encodeur et même débit (h264_vaapi, 12 Mb/s), 10 s, face à notre filtre sur le processeur en pleine définition :

| | tons Vulkan | tons processeur |
|---|---|---|
| Mire HDR10 | 23,371 dB | 23,372 dB |
| Mire HLG | 23,981 dB | 23,981 dB |
| Interstellar | 39,994 dB | 39,995 dB |

Identique à 0,001 dB près. Les mires sont basses parce que leur bruit ne passe pas à 12 Mb/s, pour l'une comme pour l'autre chaîne.

### N100 : plusieurs spectateurs avec la chaîne Vulkan, et le pilote Intel (2026-11-28)

**Plusieurs spectateurs, 4K → 1080p, chaîne VA-API → Vulkan → VA-API :**
- HDR10 : n=1 3,79×, n=2 2,31×, n=3 1,52×, n=4 1,15×, n=5 0,93× ;
- HLG : n=1 3,31×, n=2 2,30×, n=3 1,55×, n=4 1,17×, n=5 0,93×.

C'est la même capacité que l'ancienne chaîne `tonemap_vaapi` (4 à 1,16×), mais avec une image juste. Le moteur vidéo de la carte est la limite, pas les tons.

**Le pilote Intel est en cause.** L'iHD 26.1.2 d'Ubuntu 26.04 rend `tonemap_vaapi` noir et ne propose pas le décodage AV1 de la puce. L'iHD 26.3.5 que Jellyfin livre fait les deux. Essai : notre FFmpeg avec la libva 2.24.1 de Debian et ce pilote, chargés par `LD_LIBRARY_PATH` et `LIBVA_DRIVERS_PATH`. La libva de Jellyfin, elle, ne cherche les pilotes que dans son propre dossier d'installation.
- **`tonemap_vaapi` :** luminance moyenne 60, au lieu de 16 (noir).
- **AV1 4K 10 bits, 10 s (Interstellar) :** la carte décode en 0,92 s, avec 0,3 s de processeur. dav1d sur 4 cœurs met 3,03 s, avec 7,0 s de processeur.
- **Ce que livrent les autres :** Jellyfin, dans `jellyfin-ffmpeg8` (222 Mo), iHD, i965, radeonsi, libva et QSV ; l'OpenCL d'Intel reste au système, et sans lui, chaque conversion en carte échoue. Emby (917 Mo) livre tout, sa libc et l'OpenCL d'Intel compris. Notre FFmpeg pèse 61 Mo, sans aucun pilote.

### N100 : l'encodeur basse consommation, et ce que coûtent nos tons sur sa carte (2026-11-28, soir)

Toujours notre FFmpeg avec `hwmap`, la libva 2.24.1 et l'iHD 26.3.5. Forrest 4K HDR10, 30 s, réduit en 1920×802, tout sur la carte.

**Où va le temps, chaîne `tonemap_vaapi` :**

| | |
|---|---|
| Décodage seul | 13,2× |
| + réduction | 12,7× |
| + `tonemap_vaapi` | 9,3× |
| + alignement à 16 (816 puis 802, comme le serveur) | 8,0× |
| + H.264 encodeur complet (par défaut dans FFmpeg) | 3,9× |
| + H.264 **encodeur basse consommation** (`-low_power 1`) | **6,5×** |

L'encodeur complet calcule sur les mêmes cœurs graphiques que les tons. Le basse consommation (VDEnc) a son propre bloc : c'est lui que Jellyfin prend sur le N100.

**Plusieurs spectateurs, même chaîne, 12 Mb/s :**
- **basse consommation :** n=1 6,01×, n=2 3,25×, n=3 2,20×, n=4 1,65×, n=5 1,32×, **n=6 1,10×**, n=7 0,95× ;
- **complet :** n=1 3,90×, n=2 2,26×, n=3 1,48×, **n=4 1,11×**, n=5 0,88×.

**L'image des deux encodeurs à débit égal,** 15 s en 1080p à partir des mêmes images sans perte :

| | H.264 8 Mb/s | H.264 12 Mb/s | HEVC 6 Mb/s |
|---|---|---|---|
| Interstellar, basse consommation | 42,90 dB, SSIM 0,9908 | 43,00 dB, 0,9914 | 43,17 dB, 0,9929 |
| Interstellar, complet | 43,09 dB, 0,9926 | 43,19 dB, 0,9932 | 43,13 dB, 0,9926 |
| Heart (grain), basse consommation | 27,12 dB, 0,9025 | 27,17 dB, 0,9111 | 27,11 dB, 0,8996 |
| Heart, complet | 27,13 dB, 0,9037 | 27,18 dB, 0,9113 | 27,13 dB, 0,9022 |

Environ 0,2 dB de moins pour l'encodeur basse consommation, et le HEVC à 6 Mb/s vaut le H.264 à 12. Le serveur prend maintenant le basse consommation là où la carte l'accepte au débit cible (`Hardware.LowPower`, `LowPowerHEVC`).

**Notre courbe sur la carte, avec l'encodeur basse consommation :**
- `tonemap_vaapi` (la courbe d'Intel) : 6,18× ;
- notre filtre Vulkan, retour par la mémoire : 3,11× (3,17× sans le pic par scène) ;
- notre filtre sur le processeur, 4 cœurs : 2,82×.

Le coût de notre chaîne Vulkan, pas à pas :
- réduction et passage à Vulkan : 10,6× ;
- + notre filtre : **5,0×** ;
- + retour en mémoire en NV12 : 3,7×.

Pour comparer, VA-API rapatrie lui-même une image réduite à 8,1× en NV12 et 6,2× en P010. Le filtre lit 6 tables au hasard par pixel, dans 600 Ko : rapide sur Nvidia, cher sur les 24 cœurs du N100. Les tables PQ et gamma sont remplacées par leur calcul (`tonemap_protoflix_map.comp.glsl`) : à mesurer.

**Le pilote Intel 26.3.5 sur le N100** propose aussi :
- le décodage MPEG-2, VC-1, VP8, VP9 et AV1 ;
- l'encodage VP9, en basse consommation seulement, mais pas l'encodage AV1 ;
- `deinterlace_vaapi`.

Le serveur ne décode encore sur la carte que H.264, HEVC et maintenant AV1. Notre FFmpeg n'a pas `overlay_vaapi`, qui incrusterait les sous-titres sur la carte.

### N100 : notre courbe sur la carte sans copie, face à Jellyfin (2026-11-28, nuit)

**Le shader allégé.** Les tables PQ (8 193 valeurs) et gamma (65 537) sont remplacées par leur calcul (`tonemap_protoflix_map.comp.glsl`) :
- notre filtre seul passe de 5,0× à **6,8×** ;
- la chaîne avec copie, de 3,1× à **4,6×**.

**Le pic mesuré sans attendre la carte :** chaque image prend la mesure de la précédente, deux tampons alternés (`vf_tonemap_protoflix_vulkan.c`). Le gain est faible, 4,56× → 4,64×, et l'image reste celle du processeur à 49 à 51 dB, minimum 48,6, sans écart aux changements de plan.

**Sans la copie (`vaapi_out=1`).** Notre filtre prend ses images de sortie dans un lot VA-API vu par Vulkan, et `hwmap=derive_device=vaapi` rend à l'encodeur ces mêmes surfaces. Trois écueils, réglés en chemin :
- le périphérique Vulkan du filtre n'existe qu'après la configuration standard : on la garde et on ne remplace que le lot de sortie ;
- un lot Vulkan dérivé de VA-API n'a pas les fonctions de verrouillage d'image : on en donne de vides ;
- le passage de VA-API à Vulkan demande l'accès lecture-écriture, pas le « direct ».

Forrest 4K HDR10 → 1080p, 30 s, encodeur basse consommation à 12 Mb/s :

| | Vitesse | PSNR face à notre filtre processeur |
|---|---|---|
| `tonemap_vaapi` d'Intel | 6,04× | 27,4 dB |
| Notre filtre Vulkan, avec copie | 4,66× | 39,6 dB |
| **Notre filtre Vulkan, sans copie** | **6,22×** | **39,6 dB** (identique au bit près) |

Le 30-11, ces 39,6 dB n'ont pas été retrouvés : la même mesure refaite donne 46,80 dB, et avant encodage le filtre Vulkan est identique au filtre processeur à 0,01 dB près (« Les tons dans l'unité de libplacebo », plus bas).

**Qui est le plus proche de libplacebo** (Hable, pic mesuré, 8 s par scène, PSNR Y) :

| Scène | `tonemap_vaapi` (Jellyfin sur la carte) | `tonemapx` (Jellyfin processeur) | **ProtoFlix** |
|---|---|---|---|
| Forrest, 30 s | 28,7 dB | 36,7 | **47,1** |
| Forrest, 80 s | 27,9 | 35,9 | **45,6** |
| Interstellar, 15 s | 32,7 | 34,3 | **36,5** |
| Interstellar, 70 s | 34,6 | **37,6** | 33,0 |

Luminance moyenne, pour Forrest à 30 s : libplacebo 64,9 ; Intel 56,2, trop sombre ; Jellyfin processeur 61,7 ; ProtoFlix 65,6.

**Le serveur sur le N100** : notre FFmpeg avec son pilote (ADR 0054), l'encodeur basse consommation, et notre courbe sur la carte sans copie. Elle est préférée à `tonemap_vaapi` là où elle marche. Même client `banc_portable.py`, deux passages, face à Jellyfin 12.4 en QSV avec son pilote 26.3.5 et à Emby 4.10.2 sur le processeur :

| | premier (s) | t30 (s) | cpu30 (s) | sauts (s) |
|---|---|---|---|---|
| **ProtoFlix**, Forrest 4K HDR10 | **0,47** | 4,20 | **3,5** | 1,81 |
| Jellyfin, Forrest | 1,24 | **3,60** | 4,9 | **1,15** |
| Emby (processeur), Forrest | 1,81 | 10,81 | 39,9 | 3,19 |
| **ProtoFlix**, Interstellar 4K HDR10 | **0,52** | 5,60 | **7,5** | 1,07 |
| Jellyfin, Interstellar | 1,56 | **4,80** | 8,3 | **0,87** |
| Emby, Interstellar | 2,10 | 13,07 | 49,8 | 1,03 |
| **ProtoFlix**, Heart 4K SDR | **0,32** | 3,83 | **4,5** | 1,52 |
| Jellyfin, Heart | 1,05 | **3,25** | 5,0 | **1,08** |
| Emby, Heart | 2,58 | 15,82 | 59,4 | 1,27 |
| **ProtoFlix**, Parfaits 1080p (vidéo copiée, son converti) | **0,32** | 1,61 | 1,9 | 0,50 |
| Jellyfin, Parfaits | 0,91 | **0,79** | **1,3** | **0,46** |
| Emby, Parfaits | 0,71 | 1,23 | 1,5 | 0,44 |

- **ProtoFlix gagne** sur le premier segment (2 à 3 fois plus tôt), sur le processeur pour la 4K et sur l'image : la courbe, et le son 5.1 entier en AAC 6 canaux.
- **Jellyfin gagne encore** sur le débit brut (t30 14 à 15 % plus court en 4K) et sur les sauts en 4K (0,9 à 1,2 s contre 1,1 à 1,8 s).
- **Le démarrage de FFmpeg n'y est pour rien :** 0,55 s pour la première seconde de film avec nos tons comme avec ceux d'Intel, 0,46 s sans tons. L'ouverture de VA-API et Vulkan prend 0,05 s.
- **Mires du kit avec ce serveur :** HDR10 4,55× (les tons d'Intel donnaient 4,52×), HLG 4,10× au lieu de 3,28×, SDR 4,89×.

### N100, extraits corrigés : face à Jellyfin et Emby (2026-11-28, nuit)

Mêmes conditions que plus haut, mais avec les extraits refaits (durées justes) et des données neuves pour les trois serveurs. ProtoFlix sur d87d812c, avec notre FFmpeg 9.1 et son pilote Intel (`out-91l`) ; Jellyfin 12.4 en QSV, avec son FFmpeg 8.1.3 complet et son pilote 26.3.5 ; Emby 4.10.2 sur le processeur, sans abonnement. Deux passages.

| | premier (s) | t30 (s) | cpu30 (s) | saut (s) |
|---|---|---|---|---|
| **ProtoFlix**, Forrest 4K HDR10 | **0,47** | 4,21 | **3,6** | **0,57** |
| Jellyfin QSV, Forrest | 1,21 | **3,60** | 4,8 | 2,77 |
| Jellyfin processeur, Forrest | 3,85 | 14,45 | 56,9 | 10,75 |
| Emby processeur, Forrest | 1,79 | 11,19 | 42,0 | 8,25 |
| **ProtoFlix**, Interstellar 4K HDR10 | **0,54** | 5,57 | **7,9** | **0,62** |
| Jellyfin QSV, Interstellar | 1,50 | **4,83** | 8,3 | 3,39 |
| Emby, Interstellar | 2,09 | 13,39 | 52,0 | 8,55 |
| **ProtoFlix**, Heart 4K SDR | **0,32** | 3,83 | **4,6** | **0,34** |
| Jellyfin QSV, Heart | 1,02 | **3,23** | 5,0 | 2,33 |
| Emby, Heart | 2,55 | 15,86 | 60,3 | 10,63 |
| **ProtoFlix**, Parfaits 1080p (son seul converti) | **0,32** | 1,64 | 1,9 | **0,34** |
| Jellyfin QSV, Parfaits | 0,80 | **0,82** | **1,5** | 0,70 |
| Emby, Parfaits | 0,70 | 1,25 | 1,5 | 1,12 |

**Ce que chaque serveur envoie** (30 premières secondes ; référence libplacebo pour le HDR, la source réduite au lanczos pour le SDR). Mesuré le 28-11 avec d87d812c, **avant le changement d'unité des tons** (« Les tons dans l'unité de libplacebo », 30-11) : les dB de Forrest et d'Interstellar ne valent que pour l'ancienne courbe, et n'ont pas été remesurés depuis.

| | ProtoFlix | Jellyfin QSV |
|---|---|---|
| Forrest (source 3,5 Mb/s) | **37,4 dB, SSIM 0,973, 4,0 Mb/s** | 26,2 dB, SSIM 0,894, 9,1 Mb/s |
| Interstellar (source 5,4 Mb/s) | **34,3 dB, SSIM 0,980, 5,9 Mb/s** | 31,0 dB, SSIM 0,976, 9,9 Mb/s |
| Heart (source 15,6 Mb/s) | 40,5 dB, SSIM 0,977, 12,8 Mb/s | 40,5 dB, SSIM 0,976, 12,7 Mb/s |

ProtoFlix règle sa vidéo au plus au débit de la source, puisque monter n'ajouterait rien. Ce débit est celui du fichier entier, son compris (3,5 et 5,4 Mb/s), car le Matroska ne donne pas celui de la vidéo seule. Les débits du tableau sont ceux du flux servi : le son s'y ajoute (copié sur Forrest, AAC 5.1 à 640 kb/s sur Interstellar), d'où 4,0 et 5,9 Mb/s. Jellyfin envoie 2,5 fois la source sur Forrest.

**Le débit brut (t30), où Jellyfin mène encore en 4K : son t30 est 13 à 16 % plus court que le nôtre.** Ce n'est plus notre chaîne : sur Forrest à 4 Mb/s, l'encodeur basse consommation, `h264_vaapi` :

| | Vitesse |
|---|---|
| Nos tons, pic par scène | 6,48× |
| Nos tons, pic fixe | 6,93× |
| `tonemap_vaapi` d'Intel | 5,77× |
| Aucun ton, la limite de la carte | 6,44× |

Les réglages de l'encodeur (`-compression_level` 1, 4 ou 7, `-async_depth 4`) ne changent rien : 5,86 à 6,50×, même image.

**L'écart de t30, trouvé (2026-11-28, nuit).** Il tient d'abord à la mesure : t30 part du premier segment reçu. Jellyfin met 1,2 s à le livrer, nous 0,5 s, et il a donc déjà converti davantage quand le chronomètre démarre. Depuis la demande (premier + t30), 30 s de film sont disponibles :

| | ProtoFlix | Jellyfin QSV |
|---|---|---|
| Forrest 4K HDR10 | **4,68 s** | 4,81 s |
| Interstellar 4K HDR10 | **6,11 s** | 6,33 s |
| Heart 4K SDR | **4,15 s** | 4,25 s |
| Parfaits 1080p, son seul converti | 1,96 s | **1,62 s** |

FFmpeg seul, 30 s de Forrest vers HLS :
- **Commande du serveur ProtoFlix :** 4,61 s.
- **Mêmes réglages, aucun effet :** sans `-readrate` 4,59 s ; sortie `-f null` 4,58 s ; segments TS de 3 s 4,60 s ; `-extra_hw_frames 24` 4,62 s ; `-g 48` 4,61 s ; sans le son 4,61 s ; 8 Mb/s 4,59 s ; `-threads 1` 4,60 s ; `-filter_threads 1` 4,57 s ; `-bf 0` et `-compression_level 7` 4,66 s (aucune image B dans tous les cas).
- **Commande de Jellyfin :** 4,35 s.

Avec le FFmpeg de Jellyfin et la même chaîne (`tonemap_vaapi`), seul l'encodeur changeant :

| | Durée |
|---|---|
| `h264_qsv`, basse consommation, `-preset veryfast` | 4,30 s |
| `h264_qsv`, `-preset medium` | 4,68 s |
| `h264_vaapi`, basse consommation | 4,54 s |
| Sans encodage | 3,09 s |

Les 5 à 7 % qui restent viennent de QSV (oneVPL), qui pilote le même bloc VDEnc un peu plus efficacement en « veryfast ». Notre FFmpeg le livre désormais (libvpl et le runtime `libmfx-gen` d'Intel, ADR 0054) : mesures dans « N100 : QSV dans notre FFmpeg », plus bas.

**Parfaits** (vidéo copiée, AC-3 5.1 converti), 30 s de son sur un cœur :

| | Durée |
|---|---|
| Notre `aac` `nmr`, 6 canaux à 384 kb/s | 1,76 s |
| Notre `aac` `twoloop` | 4,16 s |
| Notre `aac` `fast` | 0,87 s |
| `libfdk_aac` de Jellyfin, 6 canaux à 640 kb/s | 1,06 s |
| Décodage AC-3 seul | 0,13 s |

`libfdk_aac` n'est pas compatible avec la GPL et ne peut pas entrer dans notre FFmpeg. Le nôtre tourne à 17 fois le temps réel.

**Plusieurs spectateurs, chaîne finale :**
- 4K HDR10 → 1080p, 4 Mb/s, nos tons sur la carte : n=1 6,50×, n=2 3,41×, n=3 2,28×, n=4 1,71×, **n=5 1,34×, n=6 1,11×**, n=7 0,96× ;
- 4K SDR → 1080p, 12 Mb/s : 7,15× ; 3,50× ; 2,35× ; 1,78× ; **1,41× ; 1,16×** ; 0,99× ;
- 1080p H.264 → 720p, 4 Mb/s : 13,54× seul, **10 à 1,42× chacun**.

Le serveur accepte maintenant 5 conversions à la fois sur une carte qui a l'encodeur basse consommation (`vaapiMaxEncodesLowPower`), 4 sinon. Le nombre total de lectures suit : 5 + 2.

**L'entrelacé sur la carte** (`deinterlace_vaapi=rate=frame:auto=1`, `Hardware.DeinterlaceCard`). Extrait 1080i H.264 de 20 s, fait depuis Heart progressif, qui sert de référence :

| | Vitesse | Processeur | PSNR |
|---|---|---|---|
| **Carte** (décodage, désentrelacement, réduction 720p, encodage) | **9,06×** | **2,0 s** | 28,69 dB |
| Avant : `bwdif` sur le processeur | 5,54× | 11,1 s | 28,69 dB |

**MPEG-2 et VP9 décodés par la carte** (échantillons embarqués, comme l'AV1) :
- MPEG-2 576i (DVD) → 720p : 15,4×, au lieu de 13,9× avec le décodage et `bwdif` sur le processeur ;
- VP9 1080p → 720p : 13,7×, au lieu de 2,2× sur le processeur seul.

### N100 : QSV dans notre FFmpeg (2026-11-28, nuit)

Notre FFmpeg 9.1 avec libvpl 2.17.0 et `vpl-gpu-rt` 26.3.5 (`out-91q`, 114 Mo contre 104 sans QSV : `libmfx-gen` 10 Mo, libvpl 0,4 Mo). Seul l'encodage passe à QSV : décodage, réduction et tons restent à VA-API et Vulkan, puis `hwmap=derive_device=qsv`. `h264_qsv` basse consommation, `-preset veryfast`, `-maxrate` au débit + 1 (VBR), `-forced_idr 1`.

**Après notre filtre sans copie,** `hwmap` refuse les surfaces : « Unsupported formats for hwmap: from vulkan (vaapi) to qsv ». Celles que notre filtre écrit (`vaapi_out`) gardent les images Vulkan derrière celles de VA-API. `hwmap=derive_device=qsv` directement depuis Vulkan rate aussi (`-38`), et `mode=read` ne change rien. Ce qui marche : passer par `scale_vaapi=format=nv12` (corrigé le 2026-11-30 : à taille et format égaux, il ne copie rien, il fixe seulement le format VA-API du lien ; `format=vaapi` le remplace, voir « N100 : la chaîne Intel sur la carte, profilée »), qui rend des surfaces propres à VA-API, avant `hwmap` vers QSV (`qsvFiltersFor`, `qsv.go`). La détection du serveur essaie cette chaîne au démarrage et laisse VA-API si elle rate.

Forrest 4K HDR10 → 1080p à 4 Mb/s, et Heart 4K SDR → 1080p, 30 s, meilleur de trois :

| | `h264_vaapi` | `h264_qsv` |
|---|---|---|
| Nos tons sur la carte, sans copie | 4,63 s (6,49×) | 4,67 s (6,43×), avec la copie |
| `tonemap_vaapi` d'Intel | 4,48 s (6,70×) | 4,50 s (6,66×) |
| SDR 4K, réduction seule | 4,12 s (7,28×) | **3,78 s (7,94×)** |

Image (nos tons, face au filtre du processeur) : 38,35 dB à 4 081 kb/s en VA-API, 38,36 dB à 4 039 kb/s en QSV.

Seul, QSV ne gagne qu'en SDR (+9 %). À plusieurs, il gagne partout, chaque conversion :

| Spectateurs | HDR10 VA-API | HDR10 QSV | SDR VA-API | SDR QSV |
|---|---|---|---|---|
| 4 | | 1,86× | | |
| 5 | 1,40× | **1,49×** | | |
| 6 | 1,16× | **1,24×** | 1,20× | **1,30×** |
| 7 | 1,00× | **1,06×** | 1,01× | **1,10×** |
| 8 | | 0,93× | 0,90× | 0,96× |

Avec QSV, le N100 tient 7 conversions 4K → 1080p au-dessus du temps réel, contre 6 avec VA-API. Le serveur en garde 5 à la fois (`vaapiMaxEncodesLowPower`) : la marge reste pour les sauts et les sous-titres.

**Le Dolby Vision 5 en bloc uniforme : plus lent, écarté.** Les coefficients de remise en forme passaient d'un tampon de stockage à un bloc uniforme, que les cartes Intel lisent par leur cache de constantes. Sur le N100, DV5 4K, 20 s, meilleur de trois, même image au bit près (PSNR infini entre les deux) :

| | Tampon de stockage (gardé) | Bloc uniforme |
|---|---|---|
| → 1080p | **13,75 s (1,45×)** | 15,74 s (1,27×) |
| → 2160p | **32,18 s (0,62×)** | 40,16 s (0,50×) |

Chaque pixel choisit son morceau de courbe : les lectures divergent entre voies, ce que le cache de constantes sert une à une. Le changement est retiré.

**Le banc lançait ses conversions sans les variables des pilotes.** `banc_test.go` démarrait FFmpeg avec l'environnement de l'utilisateur, sans `LIBVA_DRIVERS_PATH` ni `ONEVPL_SEARCH_PATH` : la détection voyait notre pilote et QSV, mais les conversions du banc prenaient l'iHD 26.1 d'Ubuntu, et QSV ne trouvait pas son runtime (« Error creating a MFX session: -9 »). Les lectures du serveur n'étaient pas touchées : elles passent par `environment()`. Le banc fait de même maintenant. Ses passages précédents sur le N100 tournaient donc sur le pilote d'Ubuntu ; les mesures FFmpeg seules (`qsvtest2.sh`, `vaviewers.sh`, `dvtest.sh`) avaient leurs variables.

**Toutes les chaînes du serveur avec QSV** (banc corrigé, `out-91q`, 1080p à 12 Mb/s, son converti compris, un passage). Détection : notre pilote, basse consommation en H.264 et HEVC, QSV, notre filtre sur la carte sans copie, désentrelacement sur la carte, 5 conversions à la fois.

| Extrait | Avant (`h264_vaapi`, pilote d'Ubuntu) | QSV, notre pilote |
|---|---|---|
| DV5 4K | 1,51× | 1,46× |
| HDR10 4K | 4,55× | **4,82×** |
| HLG 4K | 4,27× | **4,91×** |
| 1080i H.264 (désentrelacé) | 7,03× | **7,81×** |
| MPEG-2 576i | 14,5× | 14,0× |
| SDR 4K | 4,88× | **5,23×** |

Le H.264 1080p (seul le DTS est converti) et le VP9 (seulement remis dans un autre conteneur) ne passent pas par l'encodeur.

**La version 0.1.0 sur le N100** (`protoflix-0.1.0-linux-amd64.tar.gz` tel qu'il sera publié, commit f65d6c2a, son FFmpeg et son pilote, service sans confinement faute de root). Même client `banc_portable.py`, un passage, face aux mesures de Jellyfin QSV plus haut :

| | premier (s) | t30 (s) | depuis la demande (s) | saut (s) | Jellyfin, depuis la demande (s) |
|---|---|---|---|---|---|
| Forrest 4K HDR10 | **0,42** | 4,33 | **4,75** | 0,49 à 0,64 | 4,81 |
| Interstellar 4K HDR10 | **0,52** | 4,97 | **5,49** | 0,58 | 6,33 |
| Heart 4K SDR | **0,32** | 3,43 | **3,75** | 0,32 | 4,25 |
| Parfaits 1080p (son seul) | **0,28** | 1,69 | 1,97 | 0,33 | **1,62** |

Avec QSV, 30 s de film sont prêtes plus tôt que chez Jellyfin sur les trois films 4K, et chaque saut reste sous 0,65 s (Jellyfin : 0,70 à 3,39 s). Seul Parfaits, où seul le son est converti, reste derrière : notre `aac` à 640 kb/s contre `libfdk_aac`, qui ne peut pas entrer dans un FFmpeg GPL.

### Le portable sur le processeur seul : la 0.1.0 face à Jellyfin et Emby (2026-11-29)

Ryzen 5 5600H (6 cœurs, 12 fils), Ubuntu 26.04 live, cartes cachées aux trois serveurs (`InaccessiblePaths`). Jellyfin 12.4 et Emby 4.10.2 par leurs paquets, ProtoFlix 0.1.0 par son archive publiée. `banc_portable.py`, extraits de 2 min recopiés avant (`-map 0 -c copy` : ils gardaient la durée du film entier, 8528 s pour Forrest), bibliothèques relues. Deux passages, moyenne ; le saut est le pire des trois.

| Extrait | Premier segment PF · JF · Emby | 30 premières s PF · JF · Emby | Processeur PF · JF · Emby | Pire saut PF · JF · Emby |
|---|---|---|---|---|
| Parfaits, 1080p, son AC-3 5.1 converti | **0,22** · 0,58 · 0,49 s | 1,16 · **0,50** · 0,83 s | 1,3 · 0,9 · 1,0 s | **0,28** · 0,61 · 0,96 s |
| Heart, 4K SDR | **1,00** · 2,08 · 1,26 s | 10,2 · 6,1 · **6,1** s | 96 · 68 · 61 s | **1,09** · 5,6 · 5,3 s |
| Interstellar, 4K HDR10 | **1,16** · 2,95 · 1,59 s | 12,1 · 8,6 · **7,7** s | 102 · 97 · 76 s | **1,57** · 7,4 · 6,5 s |
| Forrest, 4K HDR10 | **1,02** · 2,27 · 1,19 s | 10,0 · 7,0 · **6,1** s | 83 · 77 · 61 s | **1,66** · 7,1 · 6,1 s |

ProtoFlix démarre 2 à 3 fois plus vite et saute 4 à 5 fois plus vite. Mais une fois lancé, il met 40 à 70 % de temps en plus que Jellyfin à servir les 30 premières secondes, et le temps total jusqu'aux 30 s est plus long (Heart : 11,2 s contre 8,2 s). Emby ne mappe pas les tons HDR.

**D'où vient l'écart :** la commande de ProtoFlix refaite à la main, vidéo seule, 30 s de Heart, chaque passe après une passe d'échauffement :

| Commande | Durée |
|---|---|
| ProtoFlix 0.1.0 tel quel (CRF 15, `subme=4`, 6 fils) | 13,95 s |
| … 12 fils | 12,40 s |
| … fils au choix d'x264 | 12,29 s |
| … `subme=1`, 6 fils | 9,45 s |
| … `scale` (swscale) au lieu de `zscale` | 14,07 s |
| Décodage et réduction seuls, sans encodage | 5,56 s |
| Les réglages x264 de Jellyfin (CRF 23, `subme=0`, `me_range=16`, `rc_lookahead=10`), notre FFmpeg | 7,82 s |
| Jellyfin, son FFmpeg, sa commande | 8,10 s |

- **L'écart vient entièrement des réglages d'x264.** Avec ceux de Jellyfin, notre FFmpeg va même un peu plus vite que le sien. Ni les tons, ni la réduction, ni le décodage n'y sont pour quelque chose.
- **`subme=4` coûte 4,5 s sur 14** : c'est le choix de qualité de l'étape D.
- **6 fils au lieu de 12 coûtent 11 %** sur ce Ryzen. La limite protège le Xeon d'OVH de l'effondrement d'x264 (plus haut), que les Ryzen ne connaissent pas.
- **Le son seul :** Jellyfin encode avec `libfdk_aac`. Son FFmpeg est construit avec `--enable-gpl --enable-libfdk-aac` (`-buildconf` sur ce portable). C'est l'objet de l'ADR 0055.

**Les fils d'x264, changés (2026-11-29, l'accord de l'utilisateur) :** un fil par cœur sur Intel, ce qui ne change rien sur le Xeon d'OVH (6), et tous les fils ailleurs, 16 au plus. Avant, c'était la moitié des fils, 8 au plus. Sur ce portable, x264 passe de 6 à 12 fils. Le même banc, serveur de l'arbre de travail, FFmpeg de la 0.1.0, deux passages :

| Extrait | 30 premières s, 0.1.0 (6 fils) | 12 fils |
|---|---|---|
| Heart, 4K SDR | 10,2 s | **9,8 s** |
| Interstellar, 4K HDR10 | 12,1 s | **11,3 s** |
| Forrest, 4K HDR10 | 10,0 s | **9,2 s** |

Démarrage, sauts et son seul ne changent pas. Le gain, 4 à 8 %, est plus faible qu'en vidéo seule : le serveur convertit aussi le son. Reste à vérifier sur le N100, sur le processeur, où x264 passe de 2 fils à 4 (4 cœurs, sans hyperthreading).

**Le réglage plus léger d'x264 quand plusieurs conversions tournent (2026-11-29, l'accord de l'utilisateur) :** seule sur le processeur, une conversion garde `subme=4`. À côté d'une autre, elle prend le premier réglage plus rapide (`subme` de `veryfast`, le 2). 60 s de Heart, 4K SDR vers 1080p, 12 fils chacune, sur ce portable :

| À la fois | `subme=4` | réglage plus léger |
|---|---|---|
| 1 | 2,49 fois le temps réel | 2,86 |
| 2 | 1,26 fois chacune | **1,46** |
| 3 | 0,83 fois chacune | 0,96 |

Le réglage plus léger gagne 15 %. Deux conversions 4K tiennent largement le temps réel ; trois, ni l'un ni l'autre.

**Où passe le temps avant x264** (30 s de 4K, tous les fils, meilleur de trois) : le décodage HEVC prend 4,6 s, la réduction en 1080p 0,9 s de plus (zscale ; swscale 0,6 s), les tons 0,5 s de plus. Le décodage pèse le plus.

**L'AAC de Fraunhofer, dans `protoflix-fdk-aac` (ADR 0055) :** notre FFmpeg avec `fdk_aac_ext`, construit par `deploy/package/ffmpeg.sh` (Debian 12, 45 min, dont le pilote Intel). 30 s de Parfaits, AC-3 5.1 vers AAC 5.1 à 640 kb/s, un cœur : `aac` (`nmr`) 1,31 s, **`fdk_aac_ext` 0,80 s**. Dans le serveur (arbre de travail, 12 fils, deux passages) :

| Extrait | Premier segment, `aac` · Fraunhofer · Jellyfin | 30 premières s, `aac` · Fraunhofer · Jellyfin |
|---|---|---|
| Parfaits (son seul) | 0,22 · **0,17** · 0,58 s | 1,16 · 0,70 · **0,50** s |
| Heart, 4K SDR | 0,94 · 0,97 · 2,08 s | 9,8 · 9,7 · 6,1 s |
| Interstellar, 4K HDR10 | 1,19 · 1,17 · 2,95 s | 11,3 · 11,1 · 8,6 s |
| Forrest, 4K HDR10 | 1,00 · 0,97 · 2,27 s | 9,2 · 9,1 · 7,0 s |

Du démarrage aux 30 premières secondes, Parfaits prend 0,87 s avec Fraunhofer, contre 1,08 s pour Jellyfin. Le serveur l'a choisi tout seul (`"aac_fraunhofer":true`).

**Mais la qualité du son, notée par ViSQOL** (les 5 extraits de 15 s de l'étape E ; en 5.1 chaque canal sauf le LFE, en stéréo gauche et droite ; encodés sur le portable, décodés et notés avec le FFmpeg de Jellyfin et le ViSQOL d'OVH) :

| Extrait | `aac` `nmr` 5.1 640 · 384 · stéréo 192 | Fraunhofer, sa bande par défaut | **Fraunhofer, bande à 20 kHz** |
|---|---|---|---|
| Forrest, bus | 4,726 · 4,708 · 4,707 | 4,725 · 4,691 · 4,708 | 4,726 · 4,688 · **4,710** |
| Heart, eau | **4,702** · **4,602** · 4,636 | 4,651 · 4,529 · 4,535 | 4,690 · 4,596 · **4,640** |
| Heart, feu | **4,693** · **4,499** · **4,636** | 4,585 · 4,390 · 4,402 | 4,669 · 4,471 · 4,617 |
| Interstellar, couloir | 4,701 · **4,679** · 4,679 | 4,719 · 4,671 · 4,703 | **4,718** · 4,660 · **4,702** |
| Interstellar, dialogue | 4,715 · 4,706 · 4,714 | 4,727 · 4,721 · 4,723 | **4,725** · **4,721** · **4,722** |
| Moyenne | 4,707 · 4,639 · 4,674 | 4,681 · 4,600 · 4,614 | 4,706 · 4,627 · 4,678 |

- **Par défaut, Fraunhofer coupe les aigus trop bas** et perd jusqu'à 0,23 sur Heart (le feu, en stéréo). C'est le réglage de Jellyfin. Les notes de `libfdk_aac` de Jellyfin et celles de notre programme sont les mêmes au millième près, sur les deux extraits de Heart.
- **Avec la bande à 20 kHz** (`protoflix-fdk-aac`, `AACENC_BANDWIDTH`) : jeu égal en moyenne à 640 kb/s et en stéréo, meilleur sur Interstellar, mais toujours 0,02 de moins sur le feu de Heart. À 384 kb/s en 5.1, il reste derrière sur 4 extraits sur 5.

**Décision (l'utilisateur, 2026-11-29) : pas de Fraunhofer, notre `aac` accéléré à la place.** Programme, encodeur et libfdk-aac sont retirés de la construction (ADR 0055, abandonnée).

**Notre `aac` `nmr`, profilé** (FFmpeg 9.1 réduit à l'AAC, avec ses symboles, sur le portable ; `perf`, 60 s de Parfaits en 5.1 à 640 kb/s, un cœur, 2,41 s) :
- coût d'une bande à un facteur d'échelle (`quantize_and_encode_band_cost_*`) : 48 %, dont 28,5 % pour le livre des grandes valeurs (ESC) ;
- une étape du treillis des facteurs d'échelle (`nmr_trellis_step_c`) : 23 % ;
- le reste : moins de 4 % par fonction.

**Le treillis en vecteurs** (`codecs/aacenc_trellis_protoflix.c`, patch `0021`) : l'indice du coût d'arête ne dépend que de l'écart entre deux candidats, si bien que les candidats passent 8 par 8 (AVX2) ou 4 par 4 (SSE2), en gardant l'ordre des comparaisons. Même résultat au bit près sur 3 millions de cas aléatoires, égalités comprises. Seule, l'étape va 1,4 fois plus vite en SSE2 et 3,6 fois en AVX2 (la version à 8 voies compilée pour SSE2 était 10 fois plus lente : GCC coupe mal les vecteurs de 256 bits). Dans l'encodeur, 60 s :

| | FFmpeg 9.1 | Treillis en vecteurs |
|---|---|---|
| 5.1, 640 kb/s | 2,41 s | **2,17 s** |
| Stéréo, 192 kb/s | 0,85 s | **0,78 s** |

Les fichiers sont identiques à l'octet près (même MD5, `-fflags +bitexact`), à 640 et 384 kb/s en 5.1 et en stéréo. Sur ARM, rien ne change encore : pas mesuré.

**Les courbes de coût des bandes sur plusieurs fils** (patch `0022`, l'accord de l'utilisateur : « Oui, vas-y »). Dans `nmr_setup_channel`, la passe 1 calcule, pour chaque bande, le coût de chaque facteur d'échelle candidat (`nmr_band_curve`), et la passe 2 l'affine autour du choix. Ce calcul est la plus grosse part de l'encodeur.
- **Chaque bande ne lit que ses coefficients et n'écrit que ses propres cases** du cache (indexé par la bande) et ses lignes. Le seul tampon partagé, `s->qcoefs`, devient local au calcul de coût.
- **L'ordre et la numérotation des bandes restent ceux d'origine.** La passe 1 décide d'abord, dans l'ordre, quelles bandes ont une courbe : c'est le cas exactement quand leur premier candidat trouve un livre de codes, `find_min_book(maxval, lo) > 0`, le premier test de `nmr_band_curve`. Les courbes se calculent ensuite en parallèle.
- **Jusqu'à 4 fils** (`avpriv_slicethread`), un par processeur par défaut. Le CLI de FFmpeg met les fils des encodeurs en automatique. L'encodeur déclare `FF_CODEC_CAP_AUTO_THREADS`, sans quoi libavcodec ramène `thread_count` à 1.

**Même sortie à l'octet près :** 136 fichiers sur 136 ont le même MD5 que FFmpeg 9.1 tel quel, avec 1, 2 et 4 fils et en automatique. Les cas essayés :
- les 5 extraits de l'étape E et 60 s de Parfaits ;
- en 5.1 à 640, 384 et 256 kb/s, et en stéréo à 192 et 128 kb/s ;
- stéréo à 44,1 kHz, mono à 64 kb/s, et VBR (`-q:a 2`).

60 s, portable (Ryzen 5 5600H) :

| | FFmpeg 9.1 | Treillis en vecteurs | + 2 fils | + 4 fils | + automatique (4) |
|---|---|---|---|---|---|
| 5.1, 640 kb/s | 2,41 s | 2,23 s | 1,80 s | 1,59 s | **1,54 s** |
| Stéréo, 192 kb/s | 0,85 s | 0,79 s | 0,66 s | 0,59 s | **0,58 s** |

36 % de moins en 5.1, 31 % en stéréo. 30 s de 5.1 prennent maintenant environ 0,77 s, autant que `libfdk_aac` de Jellyfin sur le N100 (1,06 s sur un cœur, une machine plus lente). Ce qui reste sur le fil principal, c'est surtout le treillis lui-même (une programmation dynamique, d'une bande à la suivante) et l'analyse psychoacoustique.

**Le coût d'une bande, quand seul le coût est demandé** (patch `0023`, à la question de l'utilisateur : « ça vaudrait quand même le coup d'optimiser le coût de la bande ? »). Les courbes demandent le coût sans flux de bits ni coefficients en sortie (`pb` et `out` nuls). Pour les livres non signés, un chemin à part fait les mêmes opérations flottantes, sur les mêmes opérandes, dans le même ordre, et rien d'autre :
- **il lit les valeurs quantifiées elles-mêmes :** dans le livre 11, la valeur 16 est l'échappement (le 64,0 de la table), et une valeur est non nulle exactement quand son code l'est ;
- **le calcul de l'échappement est fait d'avance pour toute la bande,** en vecteurs : le flottant de `quant()` (`sqrt`, multiplication, `sqrt`, plus l'arrondi). `sqrtps` arrondit comme `sqrtss`, et la conversion en entier ne se fait que pour un vrai échappement.

Les tests du chemin d'encodage, coefficient par coefficient, empêchaient le compilateur de bien optimiser la boucle. Le même chemin pour les livres signés n'a rien donné de mesurable (0,62 contre 0,64 s en stéréo) : non retenu.

**Même sortie à l'octet près :** 136 fichiers sur 136, les mêmes cas que plus haut. 60 s, portable :

| | FFmpeg 9.1 | + treillis + fils (`0021`, `0022`) | **+ coût seul (`0023`)** |
|---|---|---|---|
| 5.1, 640 kb/s, 1 fil | 2,41 s | 2,23 s | **1,79 s** |
| 5.1, 640 kb/s, automatique | 2,41 s | 1,54 s | **1,35 s** |
| Stéréo, 192 kb/s, 1 fil | 0,85 s | 0,79 s | **0,64 s** |
| Stéréo, 192 kb/s, automatique | 0,85 s | 0,58 s | **0,50 s** |

Sur un seul fil, l'encodeur fait 26 % de travail en moins ; avec les fils, il va 44 % plus vite en 5.1 et 41 % en stéréo.

**Construit et essayé dans le serveur** (`deploy/package/ffmpeg.sh`, Debian 12, patchs `0021` à `0023`). Le FFmpeg construit donne les mêmes octets que celui de la 0.1.0 (60 s de Parfaits en 5.1 à 640 kb/s et en stéréo à 192 kb/s, même MD5) et encode les 60 s de 5.1 en 1,49 s au lieu de 2,50. Le banc du portable, processeur seul, serveur de `main`, deux passages :

| Extrait | Premier segment, 0.1.0 · maintenant · Jellyfin | 30 premières s, 0.1.0 · maintenant · Jellyfin |
|---|---|---|
| Parfaits (son seul) | 0,22 · **0,16** · 0,58 s | 1,16 · 0,70 · **0,50** s |
| Heart, 4K SDR | 1,00 · 1,01 · 2,08 s | 10,2 · 9,8 · 6,1 s |
| Interstellar, 4K HDR10 | 1,16 · 1,2 · 2,95 s | 12,1 · 11,3 · 8,6 s |
| Forrest, 4K HDR10 | 1,02 · 1,00 · 2,27 s | 10,0 · 9,3 · 7,0 s |

Le son seul va aussi vite qu'avec Fraunhofer (0,70 s), sans rien changer au son. Du démarrage aux 30 premières secondes, Parfaits prend 0,86 s, contre 1,08 s pour Jellyfin.

**Où reste le temps, et un treillis élagué : écarté** (2026-11-29, portable, 60 s de Parfaits en 5.1 à 640 kb/s). Selon le nombre de fils : 1,78 s avec 1, 1,55 s avec 2, 1,39 s avec 4, 1,35 s avec 6. Les fils ne gagnent que 24 % : le fil principal porte 42 % des échantillons de `perf`, les 7 fils des courbes 7 à 10 % chacun. Sur le fil principal : le treillis (`nmr_trellis_step_avx2`) 24 %, les courbes qu'il prend lui aussi 27 %, `nmr_solve` 8 %, le modèle psychoacoustique 8 %. Le reste de la trame est séquentiel par nature : le réservoir de bits (`fill_level`) et le lambda commun passent d'un élément au suivant, et le treillis refait 20 à 30 bissections de lambda par canal et par trame, de quelques microsecondes chacune, trop courtes pour un autre fil.

Essai : parcourir les écarts de facteur d'échelle du plus petit au plus grand, et s'arrêter dès que `min(dpp) + lambda × bits` (avec l'enveloppe inférieure des bits, la table n'étant pas monotone) dépasse le meilleur de chaque voie. Même sortie à l'octet près (136 fichiers sur 136), mais plus lent :

| Meilleur de 5 | Avant | Treillis élagué |
|---|---|---|
| 5.1, 640 kb/s, automatique | **1,36 s** | 1,70 s |
| 5.1, 640 kb/s, 1 fil | **1,77 s** | 2,12 s |
| 5.1, 384 kb/s | **1,37 s** | 1,62 s |
| Stéréo, 192 kb/s | **0,51 s** | 0,62 s |
| Stéréo, 128 kb/s | **0,46 s** | 0,53 s |

La borne coupe peu (le plus petit `dpp` est souvent loin du candidat), et la boucle, branchue, perd ce que le parcours complet en vecteurs gagnait. Retiré.

**Deux blocs de candidats par passage sur k** (deux chaînes de comparaisons indépendantes au lieu d'une ; les k en plus ne lisent que des cases à +∞) : même sortie (136 sur 136), aucun gain (5.1 à 640 kb/s : 1,360 s contre 1,363 ; stéréo à 192 : 0,509 contre 0,505). Le processeur recouvrait déjà les blocs successifs. Retiré.

**La part séquentielle borne l'encodeur.** Avec 1, 2, 4 et 6 fils (1,78, 1,55, 1,39, 1,35 s), la part parallèle, environ 0,55 s sur un fil, se partage presque idéalement : la répartition entre fils coûte peu. Il reste environ 1,23 s sur le fil principal (treillis, bissections de lambda, modèle psychoacoustique), chaque canal partant de l'état laissé par le précédent.

**Le réglage `aac_nmr_speed`** (fenêtre de la passe fine plus étroite ; 60 s de 5.1 à 640 kb/s, meilleur de trois) : 0 (le nôtre) 1,346 s, 1 1,261 s, 2 1,236 s, 3 1,218 s, 4 1,190 s. Au plus 12 %, en cherchant moins bien : non retenu.

Sur le N100, 30 s de son 5.1 de Heart : notre `aac` 1,73 s (2,76 s de processeur), `libfdk_aac` 0,99 s (1,14 s).

**Six patchs de plus, même son à l'octet** (`0025` à `0030`, 2026-11-29, travail d'un agent, revu et mesuré de nouveau ici) :
- `0025` : toute la passe avant de `nmr_solve` en un seul appel vectoriel (`nmr_trellis_fwd`, AVX2 et SSE2), au lieu d'un appel par bande. Les tampons s'échangent au lieu d'être recopiés, les nœuds sont calculés en vecteurs, et la chaîne de dépendance passe par `min`. Le fichier `codecs/aacenc_trellis_protoflix.c` change avec lui.
- `0026` : chaque canal d'une paire garde son spectre pow34. La passe fine reprend les candidats déjà calculés par la passe grossière, et les courbes fines des deux canaux partent en un seul lot. Le cache de quantification ne sert plus aux courbes, et `qenergy` n'est plus calculé quand personne ne le lit.
- `0027` : la TNS recalculait la fenêtre de Hann, en cosinus, à chaque appel de `ff_lpc_calc_ref_coefs_f` : les poids sont gardés (`lpc.c`).
- `0028` : une réserve de fils propre à l'encodeur remplace `avpriv_slicethread`. La fin d'un lot se compte en tâches, et un fil sans travail attend 15 µs en tournant avant de s'endormir (le choix de l'utilisateur, contre aucune attente).
- `0029` : à un même lambda, les deux treillis d'une paire tournent sur deux fils.
- `0030` : décision de fenêtre, MDCT et première partie du modèle psychoacoustique, canal par canal sur les fils (plus de 2 canaux).

Contrôle : 136 fichiers sur 136 identiques à FFmpeg 9.1 d'origine (`exact.sh`, tous les nombres de fils). Portable, 60 s, meilleur de 5 :

| | Avant (`0021` à `0023`) | Après | Sans l'attente de 15 µs |
|---|---|---|---|
| 5.1, 640 kb/s | 1,349 s (2,41 s de processeur) | **0,796 s** (2,56 s) | 0,904 s (2,11 s) |
| 5.1, 640 kb/s, 1 fil | 1,786 s | **1,404 s** | 1,405 s |
| 5.1, 384 kb/s | 1,335 s | **0,807 s** | 0,889 s |
| Stéréo, 192 kb/s | 0,501 s | **0,318 s** | 0,353 s |
| Stéréo, 128 kb/s | 0,442 s | **0,286 s** | 0,307 s |

Écartés par l'agent : l'attente active dans `slicethread` de libavutil (elle toucherait tous les codecs) ; la TNS en parallèle (`s->lpc` est commun) ; la seconde partie du psy en parallèle (`min_snr` commun et gardé d'une trame à l'autre) ; recouvrir un élément avec le suivant (les décisions stéréo lisent ce que le solve précédent a calculé).

**Sur le N100**, construit par `deploy/package/ffmpeg.sh` : même son (MD5 identiques sur 30 s de Heart et de Parfaits). 30 s de 5.1 à 640 kb/s : Heart de 1,72 à **1,07-1,11 s**, Parfaits de 1,58-1,59 à **1,03-1,04 s**, contre 1,05-1,08 s pour `libfdk_aac`. Notre AAC va aussi vite que fdk. Dans le serveur, deux passages du banc, aucune conversion en erreur :

| Extrait | premier · t30 · total (s), avant | maintenant | Jellyfin QSV, total |
|---|---|---|---|
| Parfaits (son seul) | 0,27 · 1,49 · 1,76 | **0,22-0,23 · 0,93-0,94 · 1,15-1,17** | 1,45-1,87 |
| Heart 4K SDR | 0,32 · 3,49 · 3,81 | 0,32 · 3,45-3,49 · 3,77-3,81 | 4,25 |
| Interstellar 4K HDR10 | 0,50 · 5,03 · 5,53 | 0,49-0,52 · 5,00-5,01 · 5,49-5,53 | 6,37 |
| Forrest 4K HDR10 | 0,47 · 3,60 · 4,07 | 0,45-0,46 · 3,60-3,67 · 4,06-4,12 | 4,80 |

Le son seul passe devant Jellyfin. Le prix, sur le N100 : l'attente des fils. Le processeur pendant t30 monte là où le son 5.1 est converti, Heart de 5,9 à 7,8 s et Interstellar de 8,5 à 11,0 s ; Forrest (son copié) ne bouge pas. Soit environ 2 s de processeur de plus par 30 s de son 5.1, ou 7 % d'un cœur en lecture au temps réel.

**La réduction 4K → 1080p : zscale ou swscale ?** (portable, notre FFmpeg 9.1). Chaque réduction seule, face à zscale en spline36 (l'idéal de l'étape A), sur 10 s, et son temps pour 30 s, décodage compris (meilleur de trois) :

| Réduction | Heart (SDR), 2 scènes : PSNR Y · SSIM · 30 s | Forrest (HDR10, 10 bits) : PSNR Y · SSIM · 30 s |
|---|---|---|
| zscale bicubique (le serveur) | 59,6 / 59,7 dB · 0,99947 / 0,99953 · 5,34 / 5,54 s | 66,7 dB · 0,99992 · 5,63 s |
| swscale bicubique | 58,3 / 58,2 · 0,99909 / 0,99912 · 5,23 / 5,28 | 66,9 · 0,99988 · 5,50 |
| swscale bicubique, `accurate_rnd+full_chroma_int` | **61,2 / 61,1 · 0,99962 / 0,99966** · 5,26 / 5,29 | 66,9 · 0,99988 · 5,53 |
| swscale spline | 57,3 / 57,2 · 0,99873 / 0,99872 · 5,93 / 5,89 | 68,3 · 0,99989 · 6,24 |
| swscale lanczos | 58,6 / 58,6 · 0,99908 / 0,99912 · 5,70 / 5,70 | 68,1 · 0,99989 · 5,76 |

- **Dans FFmpeg 9.1, swscale répartit son travail sur plusieurs fils** : il ne va plus 4 fois moins vite que zscale, comme le dit le commentaire de `softScale` (mesuré avec un FFmpeg plus ancien).
- **En mode précis, swscale est plus proche de l'idéal en SDR, et un peu plus rapide.** Mais de bout en bout, avec x264 tel que le serveur le lance (30 s de Heart, trois passes) : 12,66 s contre 12,77 s, moins de 1 %. Non retenu : trop peu, et un FFmpeg du système plus ancien en serait ralenti.

**Ce que coûtent vraiment la réduction et les tons, et le filtre « réduction 2:1 + tons » d'un seul tenant** (portable, 30 s de Forrest 4K HDR10 vers 802 lignes). Les filtres seuls, sur 8 images décodées rejouées par `loop` (le décodage ne compte presque plus), sur 720 images :

| Filtres | Un fil de filtre : durée, processeur | Fils automatiques : durée, processeur |
|---|---|---|
| `loop` seul (la base) | 1,19 s, 5,4 s | 1,12 s, 5,0 s |
| + zscale | 2,71 s, 6,7 s | 2,02 s, 13,9 s |
| + zscale + nos tons | 6,67 s, 10,4 s | 2,76 s, 19,6 s |
| + swscale précis | 3,66 s, 7,8 s | 1,91 s, 11,7 s |
| + swscale précis + nos tons | 7,67 s, 11,5 s | 2,71 s, 18,7 s |

Sur un fil, zscale coûte 1,5 s pour 30 s de 4K, et nos tons 4,0 s. Dans la chaîne complète du serveur, cela fait environ 5,5 s sur les quelque 100 s de processeur d'une conversion. Un filtre d'un seul tenant n'en ferait gagner qu'une partie : **1 à 2 % du processeur au plus. Non entrepris** (plusieurs jours de travail pour ce gain).

**Les fils du décodeur et des filtres.** Le décodage et les filtres seuls, 30 s, sans x264 :
- tout automatique (le serveur) : 6,6 s, 61 s de processeur ;
- décodeur 6 fils, filtres 2 : 6,7 s, 39 s ;
- décodeur 4 fils, filtres 2 : 7,2 s, 33 s.

Dans la chaîne complète (x264 sur 12 fils, `subme=4`, 8 Mb/s), une passe chacune :

| Décodeur, filtres | Seule : durée, processeur | 2 à la fois, chacune | 3 à la fois, chacune |
|---|---|---|---|
| automatique (le serveur) | 10,58 s, 111 s | 1,45 × le temps réel | 0,94 × |
| 6 fils, 2 fils | 10,27 s, 106 s | 1,46 × | 0,97 × |
| 4 fils, 2 fils | 10,49 s, 100 s | 1,48 × | 0,97 × |
| 6 fils, 4 fils | 10,40 s, 107 s | 1,46 × | 0,96 × |

Les fils en trop brûlent du processeur dans le décodeur et les filtres, mais x264 aurait occupé ces cœurs de toute façon. De bout en bout, le gain est de 1 à 3 %, au niveau du bruit d'une seule passe. À confirmer par des passes répétées, et sur une autre machine, avant de changer le serveur.

**Confirmé par des passes répétées** (5 tours, les trois réglages en alternance stricte dans chaque tour) :

| Décodeur, filtres | Seule : durée (médiane, plage), processeur | 3 à la fois (médiane, plage) |
|---|---|---|
| automatique | 10,73 s (10,42-10,84), 115 s | 32,23 s (32,02-32,40) |
| 6 fils, 2 fils | **10,25 s** (10,13-10,34), 108 s | 31,05 s (30,71-31,19) |
| 4 fils, 2 fils | 10,41 s (10,29-10,59), 103 s | **30,92 s** (30,64-30,97) |

Les plages ne se chevauchent pas. **Retenu dans le serveur :** quand la vidéo est décodée par le processeur, le décodeur prend la moitié des processeurs logiques (de 2 à 6), et les filtres 2 fils (`-threads`, `-filter_threads`). Reste à vérifier sur le N100 (4 cœurs : 2 fils de décodeur).

**L'analyse du fichier par FFmpeg, bornée ?** Le serveur la laisse par défaut : jusqu'à 5 Mo ou 5 s de média lus avant le premier encodage. Premier segment, fichier froid, trois passes :
- avec `-analyzeduration 0 -probesize 64k`, sur le son seul, 265 → 230 ms, et 230 → 194 ms après un saut ;
- mais une image 4K ne tient pas dans 64 ko, et la chaîne vidéo doit lire la première. Avec `-probesize 1M`, le gain disparaît dans le bruit sur les quatre extraits, et la sortie de Heart change (framemd5).

**Non retenu.** Lancer FFmpeg lui-même ne coûte que 8 à 17 ms (`-version`).

**Le premier segment guetté toutes les 5 ms au lieu de 50.** À 50 ms, un démarrage ou un saut attendait 25 ms en moyenne pour rien.

**Les deux changements dans le serveur** (fils bornés et guet à 5 ms ; le banc du portable, processeur seul, deux passages, comparés à ceux de l'AAC accéléré) :

| Extrait | Premier segment | 30 premières s | Processeur | Pire saut |
|---|---|---|---|---|
| Forrest, 4K HDR10 | 0,995 → **0,875 s** | 9,34 → **9,09 s** | 99,5 → **94,0 s** | 1,70 → **1,51 s** |
| Interstellar, 4K HDR10 | 1,215 → **1,065 s** | 11,63 → **11,19 s** | 123,5 → **117,3 s** | 1,65 → **1,45 s** |
| Heart, 4K SDR | 1,010 → **0,925 s** | 9,84 → **9,55 s** | 106,0 → **102,6 s** | 1,12 → **1,04 s** |
| Parfaits, son seul | 0,160 → 0,155 s | 0,69 s | 1,4 s | 0,23 → **0,21 s** |

**Essayé, sans gain :**
- **L'encodeur AAC sur plus de 4 fils** (60 s de 5.1, deux passes) : 1,36 s avec 4, 6 ou 8 fils, et le processeur monte (2,1 → 2,7 s). C'est la partie séquentielle qui limite maintenant : le treillis, puis l'analyse psychoacoustique. On garde 4.
- **Les fils d'x264 et le premier segment** (Forrest 4K HDR10, fichier froid, trois passes) :

  | Fils d'x264 | Départ | Après un saut à 60 s |
  |---|---|---|
  | 12 | 1045-1117 ms | 1669-1771 ms |
  | 8 | 992-1006 | 1622-1719 |
  | 6 | 1063-1070 | 1689-1808 |
  | 4 | 1025-1076 | 1702-1738 |

  Au niveau du bruit : on garde les fils actuels.
- **Ce que coûte un saut :** environ 0,65 s de plus qu'un départ, en 4K sur le processeur.
- **Repartir de l'image clé précédente au lieu de la cible** (essayé à la demande de l'utilisateur, « Oui, essaie » ; non retenu). Le serveur le fait déjà pour la vidéo copiée (`firstFrame`, `alignAudio`). Pour une conversion, il fallait borner l'avance à 3 s : au-delà, on reverrait trop de film. Les images clés tombent à :
  - Heart : 0,5 à 1,1 s avant les cibles ;
  - Interstellar : 3,4 à 3,7 s ;
  - Forrest : 2,8 à 8,3 s.

  Un saut de Forrest à 64,44 s (image clé à 61,64 s), premier segment, fichier froid, quatre passes : 1218-1290 ms pour le saut précis, **1176-1209 ms** depuis l'image clé, soit 70 ms seulement. Le son et l'image restent calés dans les deux cas (vidéo à 0,083 s, son à 0). Le patch `0015` saute déjà, pendant un saut précis, les images que rien ne référence : décoder jusqu'à la cible coûte peu. Les 0,65 s viennent d'ailleurs : la lecture à froid à cet endroit du fichier, la recherche dans le Matroska. La sonde `firstFrame` coûte 11 à 23 ms fichier chaud (145 ms froid, mais FFmpeg relit ensuite ces données depuis le cache). Dans le serveur, deux passages : Heart 0,98 → 0,87 s en moyenne, Interstellar inchangé, Forrest plus lent à 50 % (1,06 → 1,53 s, non expliqué). Pour 70 ms, revoir jusqu'à 3 s de film ne vaut pas la peine.
- **Où passe le temps d'un saut, dans le serveur** (chronométrage provisoire de `Manager.Start`, non gardé ; banc du portable, processeur seul) :
  - arrêter l'ancienne conversion et effacer son dossier : 24 à 47 ms en 4K, 2 ms pour le son seul ;
  - lancer FFmpeg : moins de 1 ms (67 ms quand la vidéo est copiée : la sonde `firstFrame`) ;
  - le reste, 0,86 à 1,47 s, se passe dans FFmpeg.

  Presque tout l'arrêt, c'est la fin du processus tué (sa mémoire libérée), pas l'effacement. Les 0,65 s d'écart avec un départ tiennent surtout au contenu : un départ commence sur des images simples, un saut tombe en pleine scène.
- **Retenu : l'ancienne conversion finie en arrière-plan.** Lors d'un saut, son dossier est effacé derrière, et, quand aucune carte n'y travaillait (copie, ou tout sur le processeur), la fin du processus aussi. Sur une carte, on l'attend toujours : ses sessions d'encodage sont comptées. Sauts moyens, trois passages contre deux : Forrest 1,295 → **1,273 s**, Heart 0,982 → **0,958 s**, Interstellar 1,427 → **1,348 s**, son seul 0,210 → 0,209 s.
- **La sonde `firstFrame` avec l'analyse bornée** (`-analyzeduration 0 -probesize 32k`, fichier froid, 3 sauts par extrait). En 4K, rien ne change : environ 145 ms dans les deux cas. Sur Parfaits (H.264), elle passe de 192-231 ms à 152-170 ms, mais l'instant de décodage du premier paquet change (36 240 → 36 280 ms) : sans l'analyse, FFmpeg ne reconstruit pas les instants de décodage du H.264 de la même façon. Le calage du son sur l'image en dépend. **Non retenu.**

### Le portable sur ses cartes, face à Jellyfin (2026-11-29)

Le serveur de `main` (fils bornés, guet à 5 ms, AAC accéléré, son FFmpeg) et Jellyfin 12.4, sur la RTX 3050 (NVENC) puis sur l'iGPU Vega (VA-API). Emby n'a pas les cartes sans abonnement. `banc_portable.py`, deux passages, moyenne :

| Carte, extrait | Premier segment PF · JF | 30 premières s PF · JF | Saut moyen PF · JF |
|---|---|---|---|
| RTX, Parfaits (son seul) | **0,15** · 0,60 s | 0,70 · **0,56** s | **0,21** · 0,48 s |
| RTX, Heart 4K SDR | **1,92** · 2,17 s | 1,40 · **1,16** s | **0,52** · 0,80 s |
| RTX, Interstellar 4K HDR10 | **0,46** · 0,76 s | 1,98 · **1,46** s | **0,64** · 0,96 s |
| RTX, Forrest 4K HDR10 | **0,49** · 0,66 s | 1,52 · **1,07** s | **0,63** · 0,85 s |
| Vega, Parfaits | **0,15** · 0,59 s | 0,69 · **0,56** s | **0,22** · 0,46 s |
| Vega, Heart | **0,38** s · erreur 500 | 4,85 s · — | **0,48** s · — |
| Vega, Interstellar | **0,55** s · erreur 500 | 7,04 s · — | **0,88** s · — |
| Vega, Forrest | **0,44** s · erreur 500 | 5,32 s · — | **0,72** s · — |

- **Sur l'iGPU AMD, Jellyfin échoue sur les trois films 4K** (erreur 500 à chaque requête, aux deux passages) ; ProtoFlix les sert.
- **Le premier segment de Heart sur la RTX (1,9 et 2,2 s) est le réveil de la carte** (plus haut, 2026-11-24) : elle passe en premier après le son seul.
- **Sur la RTX, Jellyfin sert les 30 premières secondes plus vite.** Sa commande (son journal) : NVDEC, `scale_cuda`, `tonemap_cuda`, NVENC en **p1**, le son de Forrest copié comme chez nous.

**Où passe le temps sur la RTX** (30 s de Forrest, les étapes ajoutées une à une, la carte réveillée) :

| Étape | Temps cumulé |
|---|---|
| Décodage NVDEC | 1,49 s |
| + `scale_cuda` | 1,65 s |
| + nos tons CUDA | 1,67 s |
| + NVENC p4, 12 Mb/s | 2,02 s |

Le décodage va aussi vite chez Jellyfin (1,47 à 1,51 s, avec ou sans `-extra_hw_frames`, `-hwaccel_flags +unsafe_output` ou `-threads 1`). C'est NVENC en p4 qui ajoute 0,35 s. Par préréglage, trois passes : p1 1,74-1,75 s, p2 1,72-1,75 s, p3 1,76-1,79 s, p4 2,00-2,03 s.

**La qualité de p3 et p2 face à p4** (`bench/encoder-settings.sh` sur la RTX, 8 scènes de 10 s préparées comme le serveur et gardées sans perte, H.264, VBR, `tune hq` ; VMAF du FFmpeg de banc d'OVH, copié sur le portable). VMAF moyen / moyenne des 5 % pires :

| Scène | 12 Mb/s : p4 · p3 · p2 | 4 Mb/s : p4 · p3 · p2 |
|---|---|---|
| heart-a | 97,40/96,10 · 97,45/96,08 · 97,37/95,39 | 95,19/92,59 · 94,84/90,12 · 94,34/86,05 |
| heart-b | 97,21/96,16 · 97,30/96,13 · 97,27/95,69 | 94,71/88,27 · 94,53/88,90 · 94,25/88,16 |
| heart-c | 97,81/92,65 · 98,13/93,61 · 98,47/95,47 | 86,71/66,95 · 88,06/71,74 · 88,36/74,06 |
| forrest-a | 97,82/97,03 · 97,87/97,21 · 97,83/97,03 | 96,58/95,31 · 96,51/94,55 · 96,07/91,90 |
| forrest-b | 99,74/97,03 · 99,75/96,68 · 99,72/96,59 | 98,41/93,87 · 98,15/92,73 · 97,79/91,70 |
| inter-a | 98,91/97,08 · 98,93/97,14 · 98,86/96,89 | 97,81/95,36 · 97,64/94,57 · 97,03/92,37 |
| inter-b | 97,90/96,88 · 97,91/96,91 · 97,87/96,76 | 97,15/95,74 · 97,07/95,44 · 96,66/93,66 |
| parfaits | 97,92/96,03 · 97,99/96,24 · 97,92/96,16 | 95,98/92,73 · 96,19/93,30 · 96,04/92,56 |

- **À 12 Mb/s, p3 vaut p4** : moyenne au même niveau ou mieux, et 5 % pires à 0,35 près, voire mieux (heart-c +1). p2 perd 0,5 à 0,7 sur les pires images de deux scènes.
- **À 4 Mb/s, p3 perd** 0,8 à 2,5 sur les pires images de quatre scènes ; il ne gagne que sur heart-c, la plus dure.

**Retenu (2026-11-29) : p3 en H.264 à partir de 12 Mb/s, p4 en dessous, et p4 en HEVC (non mesuré).** La chaîne de la RTX en est 12 % plus rapide au débit du 1080p (1,77 contre 2,01 s pour 30 s de Forrest).

**Ce qui sépare encore la RTX de Jellyfin** (30 s de Forrest 4K HDR10, chaîne du serveur avec un seul fil de décodeur, une chose changée à la fois, meilleur de trois) :

| Commande | Durée |
|---|---|
| ProtoFlix (le serveur) | 1,73 s |
| … réduction bilinéaire au lieu de « lanczos » | 1,62 s |
| … réduction bicubique | 1,65 s |
| … tons sans le pic dynamique | 1,69 s |
| … NVENC p1 | 1,70 s |
| … `-hwaccel_flags +unsafe_output` | 1,71 s |
| Décodage NVDEC seul | 1,47 s |
| Jellyfin, sa commande (son FFmpeg) | **1,60 s** |

Les 8 % d'écart sont nos choix d'image : la réduction « lanczos » (0,11 s, et 2,4 à 5 points de VMAF de plus, plus haut), le pic de chaque scène (0,04 s), p3 (0,03 s). Dans `scale_cuda`, ce « lanczos » est un filtre à 4 points évalué à la position fractionnaire : en 2:1, elle vaut toujours 0,5, et le coût est celui des 16 lectures de texture par pixel. Une réécriture (deux passes séparables, ou fondue dans nos tons CUDA) ne rapporterait que 3 à 6 % à une conversion seule, déjà à 17 fois le temps réel, et aucune conversion de plus : à plusieurs, c'est NVDEC qui sature (une conversion occupe 53 à 58 % du calcul). Non entreprise.

### La mémoire de la RTX par conversion, et le mode hybride (2026-11-29)

La RTX 3050 du portable a 4 Go. Une conversion 4K HDR10 vers 1080p (Forrest, 12 Mb/s), pic de `memory.used` au-dessus de la carte au repos, échantillonné toutes les 100 ms :

| Montage | Mémoire de la carte | Processeur pour 30 s |
|---|---|---|
| A : tout sur la carte (le serveur) | **803 Mo** | 6,9 s |
| B : la carte décode et encode, le processeur réduit et fait les tons | 569 Mo | 15,8 s |
| C : la carte décode et réduit, le processeur fait les tons | 795 Mo | 12,5 s |
| D : le processeur décode, réduit et fait les tons, la carte encode | **157 Mo** | (décodage 4K compris) |
| A, 2 à la fois | 1 578 Mo | |
| A, 4 à la fois | 3 166 Mo | |

Étape par étape, montage A (10 s) :

| Étape | Mémoire de la carte |
|---|---|
| Contexte CUDA seul | 78 Mo |
| NVENC seul, 1080p depuis la mémoire | 157 Mo |
| Décodage NVDEC 4K HEVC 10 bits | **653 Mo** (635 Mo avec les images téléchargées) |
| + `scale_cuda` | 673 Mo |
| + tons CUDA | 711 Mo |
| + NVENC | 799 Mo |

Ce sont les surfaces de NVDEC qui pèsent (environ 23 images 4K en 10 bits, 25 Mo chacune) : ni `-extra_hw_frames 0` ni le téléchargement des images n'y changent rien. Le mode hybride utile est donc D : décodé par le processeur, encodé par la carte.

(Lancé dans une unité systemd sans `HOME`, FFmpeg recompile notre filtre de tons CUDA à chaque fois, environ 6 s. Le serveur garde son propre cache, `cudacache.go`.)

**Retenu : le mode hybride, en option** (`PROTOFLIX_TRANSCODE_HYBRID=true`, éteint par défaut ; à la demande de l'utilisateur). Quand la carte tient déjà son maximum de conversions, la suivante est décodée, réduite et tonemappée par le processeur, puis encodée par la carte, au lieu d'être refusée. Ce mode accepte au plus un quart des processeurs logiques en conversions de ce genre, et un saut dans l'une d'elles la garde ainsi. Six lectures 4K HDR10 à la fois sur la RTX, 3 comptes (2 conversions au plus par compte), chacune servant 30 s au plus vite :

| | Lectures servies | Pic de mémoire de la carte | Durée pour 30 s, chacune |
|---|---|---|---|
| Option éteinte | 4 (les 2 autres : 503, serveur occupé) | 3 638 Mo | 5,7 à 7,8 s |
| Option allumée | **6** | 3 683 Mo | 4,3 à 17,6 s sur la carte, **24,4 et 28,9 s** en hybride |

Les deux hybrides tiennent tout juste le temps réel sur ce Ryzen 5 5600H (6 cœurs), et ralentissent les conversions de la carte, qui restent bien au-dessus. Sur un processeur plus faible, ils ne le tiendraient pas : l'option reste éteinte par défaut.

### Tout ce que coûte une lecture, sur le portable (2026-11-29)

`bench/banc_portable.py` avec son relevé des ressources (de la requête aux 30 premières secondes servies, toutes les 100 ms), serveur de `main` (NVENC p3, fils bornés, AAC accéléré), Jellyfin 12.4, Emby 4.10.2 ; deux passages, moyenne. Processeur : secondes du service, FFmpeg compris. Mémoire : pic au-dessus de l'avant-requête, **cache des fichiers compris** (`memory.current` du cgroup). Flux : octets reçus par seconde de film.

| Chaîne, extrait | Serveur | 1er segment | 30 premières s | Saut moyen | Processeur | Mémoire + | Flux | Carte |
|---|---|---|---|---|---|---|---|---|
| Processeur, Parfaits | PF | **0,15 s** | 0,69 s | **0,21 s** | 1,6 s | 37 Mo | 6,9 Mb/s | |
| | JF | 0,59 | **0,57** | 0,46 | 1,6 | 81 | 8,6 | |
| | Emby | 0,51 | 0,83 | 0,75 | 1,6 | 36 | 7,5 | |
| Processeur, Heart 4K SDR | PF | **0,94** | 9,78 | **0,98** | 111 s | 606 | 9,1 | |
| | JF | 2,12 | 6,73 | 4,58 | 92 | 728 | 3,2 | |
| | Emby | 1,33 | **6,26** | 4,28 | **75** | 696 | 2,9 | |
| Processeur, Interstellar 4K HDR10 | PF | **1,16** | 11,86 | **1,39** | 132 | 938 | 6,2 | |
| | JF | 2,97 | 9,79 | 6,18 | 132 | 1 191 | 3,3 | |
| | Emby | 1,67 | **8,01** | 5,53 | **94** | 1 124 | 2,3 | |
| Processeur, Forrest 4K HDR10 | PF | **0,89** | 9,43 | **1,35** | 104 | 758 | 4,1 | |
| | JF | 2,54 | 7,60 | 5,65 | 105 | 1 004 | 2,9 | |
| | Emby | 1,31 | **6,48** | 5,00 | **76** | 944 | 2,5 | |
| RTX, Heart | PF | **0,38** | 1,35 | **0,48** | 2,8 | 297 | 13,3 | calcul 39 %, enc. 52 %, déc. 66 %, 481 Mo |
| | JF | 0,67 | **1,17** | 0,78 | 2,4 | 152 | 13,7 | 16 %, 44 %, 65 %, 427 Mo |
| RTX, Interstellar | PF | **0,49** | 1,98 | **0,67** | 3,3 | 332 | 6,2 | 58 %, 76 %, 60 %, 986 Mo |
| | JF | 0,76 | **1,46** | 0,96 | 2,4 | 158 | 11,2 | 39 %, 50 %, 70 %, 826 Mo |
| RTX, Forrest | PF | **0,48** | 1,52 | **0,62** | 1,1 | 329 | 4,1 | 53 %, 70 %, 56 %, 841 Mo |
| | JF | 0,66 | **1,12** | 0,82 | 1,1 | 144 | 10,0 | 36 %, 46 %, 64 %, 687 Mo |
| iGPU AMD, Heart | PF | **0,38** | 4,82 | **0,48** | 4,2 | 252 | 13,0 | occupation 24 %, VRAM 44 Mo, GTT 370 Mo |
| iGPU AMD, Interstellar | PF | **0,59** | 7,02 | **0,97** | 5,5 | 294 | 6,3 | 42 %, 80 Mo, 966 Mo |
| iGPU AMD, Forrest | PF | **0,44** | 5,29 | **0,73** | 1,8 | 296 | 4,1 | 38 %, 85 Mo, 726 Mo |
| iGPU AMD, les trois 4K | JF | erreur 500 aux deux passages | | | | | | |

- **Démarrage et sauts : ProtoFlix devant partout**, souvent de 2 à 5 fois.
- **Sur le processeur, Emby va le plus vite et consomme le moins** : il ne mappe pas les tons HDR et envoie le flux le plus pauvre (2,3 à 2,9 Mb/s). ProtoFlix et Jellyfin consomment autant, mais sur les films 4K ProtoFlix envoie 1,4 à 2,8 fois le débit de Jellyfin (1,6 à 3,1 fois celui d'Emby) pour une meilleure image (étapes A et D). Sur Parfaits, où seul le son est converti, il envoie moins : 6,9 Mb/s contre 8,6 et 7,5.
- **Sur la RTX, Jellyfin finit les 30 s plus vite** : c'est surtout la réduction Lanczos de ProtoFlix (+0,16 s pour 30 s, pour 2,4 à 5 points de VMAF de plus, plus haut). Jellyfin envoie 10 à 11 Mb/s quand la source n'en fait que 3,5 à 5,4 (Forrest, Interstellar) ; ProtoFlix s'arrête au débit de la source.
- **La mémoire de ProtoFlix sur les cartes** (+297 à +332 Mo, contre +144 à +158 pour Jellyfin) compte le cache des fichiers que sa lecture anticipée (ADR 0029) remplit : à séparer de la vraie mémoire (relevé suivant).
- **Les disques n'y figurent pas :** sur la clé live, les films sont en mémoire (0 octet lu). À mesurer sur une machine à vrais disques.

**La mémoire des programmes, à part du cache des fichiers** (`memory.stat` du cgroup : `anon` et `file`, pic au-dessus de l'avant-requête ; un passage) :

| Chaîne, extrait | ProtoFlix : programmes · cache | Jellyfin : programmes · cache |
|---|---|---|
| RTX, Parfaits | 14 · 22 Mo | 52 · 27 Mo |
| RTX, Heart | **231** · 62 | 91 · 54 |
| RTX, Interstellar | **289** · 36 | 100 · 47 |
| RTX, Forrest | **294** · 29 | 101 · 41 |
| Processeur, Parfaits | 14 · 23 | 49 · 27 |
| Processeur, Heart | 573 · 29 | 716 · 13 |
| Processeur, Interstellar | 914 · 22 | 1 176 · 12 |
| Processeur, Forrest | 741 · 13 | 989 · 11 |

Sur le processeur, ProtoFlix prend moins de mémoire que Jellyfin. **Sur la RTX, sa chaîne en prend 2,5 à 3 fois plus** ; le cache des fichiers n'y est presque pour rien. Piste : Jellyfin passe `-threads 1` au décodeur quand la carte décode, ProtoFlix laisse FFmpeg ouvrir un contexte de décodage par fil (à mesurer).

**Mesuré, et retenu : un seul fil de décodeur quand la carte décode.** Les chaînes du serveur (telles que `Args` les écrit), 30 s de Forrest 4K HDR10, mémoire maximale de FFmpeg (`maxrss`) et durée, trois passes en alternance :

| Chaîne | Fils au choix de FFmpeg | `-threads 1` |
|---|---|---|
| RTX (NVDEC, `scale_cuda`, tons CUDA, NVENC) | 468 Mo, 1,75-1,87 s (une passe à 3,58 s) | **249 Mo**, 1,69-1,71 s |
| iGPU Vega (Vulkan de bout en bout) | 331-338 Mo, 5,79-5,80 s | **111-112 Mo**, 5,67-5,70 s |

Chaque fil gardait son propre contexte de décodage, pour rien. Le serveur passe maintenant `-threads 1` dès que le décodage passe par `-hwaccel`. Dans le serveur (banc du portable, un passage), la mémoire des programmes pendant une conversion 4K passe de 231-294 Mo à **74-92 Mo** sur la RTX (Jellyfin : 91-101 Mo), et à **54-67 Mo** sur l'iGPU. Le premier segment y gagne quelques centièmes (RTX : 0,34-0,45 s au lieu de 0,38-0,49).

**La mémoire de la carte aussi, et donc le nombre de conversions qu'elle tient** (RTX 3050 4 Go, chaîne du serveur, 30 s de 4K HDR10, pic de `memory.used`) :

| Décodeur | 1 conversion | 4 à la fois | 5 à la fois | 6 à la fois |
|---|---|---|---|---|
| Fils au choix (avant) | 799 Mo | 3 188 Mo | erreurs | erreurs |
| `-threads 1` | **539 Mo** (Forrest), 630 Mo (Interstellar) | 2 148 Mo | 2 684 Mo | 3 242 Mo (6 Forrest), 3 574 Mo (3 + 3) |

Hors du serveur, 6 conversions mélangées passent. Dans le serveur, la sixième manquait de mémoire juste après son premier segment, deux fois sur trois : la carte culminait à 3,75 Go, et le serveur prend aussi la sienne. Cette lecture restait bloquée, sans un mot dans le journal.

**Retenu :**
- **le nombre de conversions sur une carte Nvidia, d'après sa mémoire** (`nvidia-smi`) : 650 Mo chacune, 400 Mo de marge, de 2 à 6 (`nvidiaEncodesFor`) ; 4 si la mémoire est inconnue. La RTX 3050 de 4 Go en prend 5, au lieu des 4 fixes d'avant ;
- **une conversion qui s'arrête d'elle-même en erreur est écrite dans le journal**, avec sa commande et la fin de la sortie de FFmpeg.

Six lectures 4K HDR10 (Forrest et Interstellar en alternance), 3 comptes :

| | Lectures servies | Pic de la carte | Durée pour 30 s, chacune |
|---|---|---|---|
| Hybride allumé, 3 essais | **6 sur 6** à chaque fois (5 sur la carte, 1 en hybride) | 3 474-3 492 Mo | 7,0 à 11,1 s sur la carte, **11,8 à 12,0 s en hybride** |
| Hybride éteint | 5, la sixième refusée proprement (503) | 3 150 Mo | 6,1 à 9,5 s |

La conversion hybride tient maintenant 2,5 fois le temps réel (24 à 29 s pour 30 s avant le fil de décodeur unique et les fils bornés).

**Sur l'iGPU Vega, la mémoire du système que prend une conversion** (Interstellar 4K HDR10, 30 s, chaîne du serveur en Vulkan de bout en bout, un seul fil de décodeur ; trois passes). `MemAvailable` baisse de **546, 563 et 546 Mo** ; la GTT de l'amdgpu monte de 660, 664 et 636 Mo, la VRAM de 91 Mo, quand le processus seul n'en garde que 112 (`maxrss`). Sur l'iGPU, ce sont les surfaces de Vulkan, prises dans la RAM (GTT), qui pèsent : le fil de décodeur unique n'y change presque rien. Compter environ 560 Mo de RAM par conversion 4K HDR10 sur l'iGPU.

Étape par étape (10 s d'Interstellar, un seul fil de décodeur ; pic au-dessus du repos) : décodage Vulkan seul, GTT +585 Mo, VRAM +86 Mo, `maxrss` 116 Mo ; + `scale_vulkan`, +628 Mo ; + nos tons, +596 Mo ; + `h264_vulkan` (la chaîne du serveur), +658 Mo, VRAM +94 Mo, `maxrss` 121 Mo. Presque tout vient des surfaces du décodeur. Non poursuivi : la RAM n'est pas la priorité (l'utilisateur).

### N100 : le confinement des moteurs perdait QSV (2026-11-29)

Sur le N100, `main` restait 16 à 19 % derrière Jellyfin QSV en t30, alors que la 0.1.0 (lancée sans confinement) le battait. **Les chaînes vidéo, seules, sont à égalité :** 30 s de Heart 4K SDR → 1080p, vidéo seule, meilleur de trois, Jellyfin 3,73-3,76 s avec son FFmpeg et sa commande, nous 3,68-3,77 s ; décodage seul 1,97 s contre 1,93 s.

La commande du serveur, relevée par `ps` pendant un passage du banc, encodait en `h264_vaapi`, et la détection disait `"encoder_qsv":false`. Cause : `protoflix module-exec`, qui confine FFmpeg, remplaçait tout l'environnement par `HOME`, `TMPDIR` et `PROTOFLIX_MODULE_FD`. FFmpeg perdait `LIBVA_DRIVERS_PATH` et `ONEVPL_SEARCH_PATH` : libva prenait l'iHD 26.1 d'Ubuntu au lieu du nôtre, et oneVPL ne trouvait pas son runtime (« Error creating a MFX session: -9 »). Le test de QSV ratait, le serveur restait en VA-API.

Commandes complètes du serveur sur 30 s de Heart (vidéo, son 5.1 et HLS), meilleur de trois, temps processeur de ce passage :

| | Durée | Processeur |
|---|---|---|
| ProtoFlix, la commande du serveur (`h264_vaapi`) | 4,04 s | 6,02 s |
| sans le son | 4,21 s | 3,04 s |
| son copié | 4,18 s | 3,06 s |
| sans `-readrate` | 4,03 s | 6,17 s |
| segments TS de 3 s (comme Jellyfin) | 4,03 s | 6,07 s |
| **`h264_qsv`** | **3,69 s** | 5,77 s |
| `h264_qsv`, sans le son | 3,73 s | 3,07 s |
| son seul, notre `aac` 5.1 à 640 kb/s | 1,73 s | 2,76 s |
| Jellyfin, sa commande (`h264_qsv`, `libfdk_aac`, TS de 3 s) | 3,76 s | 4,79 s |
| son seul, `libfdk_aac` 5.1 à 640 kb/s | 0,99 s | 1,14 s |

Le son tourne à côté de la vidéo et ne change pas la durée ; il coûte 2,8 s de processeur contre 1,1 s pour fdk. `-readrate` et le conteneur ne changent rien.

**Corrigé :** un moteur (`--engine`) garde ces deux variables, vérifiées par `mediaexec.VADriversEnv` comme le fait le service média : seuls les pilotes à côté du programme et ceux de la distribution passent, et rien d'autre de l'appelant (`enter_linux.go`, `TestEngineKeepsItsDrivers`, passé sur le N100). Le serveur choisit de nouveau QSV et notre pilote. Banc complet, deux passages, mêmes extraits :

| | premier (s) | t30 (s) | depuis la demande (s) | sauts (s) | Jellyfin QSV, depuis la demande (s) |
|---|---|---|---|---|---|
| Heart 4K SDR | **0,31-0,32** | 3,47-3,49 (avant 3,84) | **3,79-3,81** | 0,27-0,33 | 4,32 |
| Interstellar 4K HDR10 | **0,52** | 5,02 (avant 5,45) | **5,54** | 0,63-0,65 | 6,50 |
| Forrest 4K HDR10 | **0,49** | 4,27-4,28 | **4,76-4,77** | 0,51-0,65 | 4,80 |
| Parfaits 1080p (son seul) | **0,27** | 1,49 | 1,76 | 0,30-0,33 | **1,66** |

Processeur pendant t30 : Heart 5,9 s, Interstellar 8,5 s, Forrest 3,8 s (son copié), Parfaits 2,4 s. Mémoire des programmes au pic : 19 à 113 Mo. Forrest utilisait déjà QSV : son plafond est notre filtre de tons à pic dynamique, plus coûteux que `tonemap_vaapi` d'Intel mais meilleur (plus haut). Il reste un retard, Parfaits, où seul le son est converti : c'est la vitesse de notre `aac` face à fdk.

**Le disque aussi, sans root.** Le service utilisateur n'a pas de contrôleur `io`, donc pas d'`io.stat`. `banc_portable.py` additionne alors `read_bytes` (`/proc/<pid>/io`) de chaque processus du groupe, relevé toutes les 100 ms (un processus qui s'arrête perd au plus ses 100 dernières ms). Le cache des extraits est vidé avant chaque demande (`posix_fadvise`), donc ce sont de vraies lectures, sur un SSD SATA (AirDisk 512 Go). Contrôle : Heart fait 226 Mo pour 122 s, soit 56 Mo pour 30 s ; le banc mesure 58,8 et 58,4 Mo selon le passage (58,6 Mo en moyenne, tableau ci-dessous).

Les deux serveurs l'un après l'autre, deux passages chacun (`run_disque.sh`), de la demande à la fin des 30 premières secondes :

| | ProtoFlix : premier · t30 · total | Jellyfin QSV : premier · t30 · total | Sauts, ProtoFlix · Jellyfin | Disque lu (Mo, Mo/s), ProtoFlix · Jellyfin | Mémoire des programmes, ProtoFlix · Jellyfin | Débit du flux (Mb/s), ProtoFlix · Jellyfin |
|---|---|---|---|---|---|---|
| Heart 4K SDR | **0,30-0,32** · 3,46-3,48 · **3,78** | 1,00-1,04 · 3,21-3,26 · 4,25 | **0,27-0,33** · 1,03-3,04 s | 58,6 (15,5) · 65,4 (15,3) | **67-68** · 157-158 Mo | 13,6 · 14,0 |
| Interstellar 4K HDR10 | **0,51-0,53** · 5,00-5,01 · **5,52** | 1,50-1,52 · 4,86-4,87 · 6,37 | **0,63-0,65** · 1,54-4,29 s | 23,6 (4,2) · 26,1 (4,1) | **111-113** · 270 Mo | 6,4 · 10,9 |
| Forrest 4K HDR10 | **0,49** · 4,34 · 4,83 | 1,20-1,21 · 3,58-3,60 · **4,80** | **0,51-0,65** · 1,14-3,66 s | 16,2 (3,4) · 17,5 (3,6) | **97-99** · 250-252 Mo | 4,2 · 9,9 |
| Parfaits 1080p (son seul) | **0,26-0,28** · 1,49 · 1,76 | 0,70-0,96 · 0,75-0,91 · **1,45-1,87** | **0,30-0,33** · 0,33-1,02 s | 23,0 (13,0) · 27,6-28,9 (15,4-19,0) | **19-20** · 24 Mo | 6,9 · 8,6 |

**N100 : la chaîne HDR étape par étape, et une image d'avance pour nos tons** (2026-11-29). 30 s de Forrest 4K HDR10, notre FFmpeg, meilleur de trois, durée cumulée :

| Étape | Durée |
|---|---|
| Décodage seul | 2,02 s |
| + réduction (`scale_vaapi` en P010) | 2,18 s |
| + import dans Vulkan (`hwmap`) | 2,54 s |
| + nos tons, pic fixe | 3,60 s |
| + nos tons, pic dynamique | 4,10 s |
| + attente de la carte à chaque image (`vaapi_out`, retour à VA-API) | 4,54 s |
| chaîne complète, `h264_vaapi` | 4,53 s |
| chaîne complète, `h264_qsv` (avec la copie `scale_vaapi=format=nv12`) | 4,59 s |
| `tonemap_vaapi` d'Intel + `h264_qsv`, comme Jellyfin | 4,45 s |

L'encodeur tourne à côté et ne coûte presque rien. Seule, la chaîne de Jellyfin n'est pas plus rapide : l'écart sur Forrest vient de nos tons. Leurs 2,36 s se répartissent ainsi : l'import de chaque surface 0,36 s, le calcul 1,06 s (9 puissances par pixel), la mesure du pic 0,5 s, et l'attente 0,45 s. Repère : `scale_vulkan`, qui lit toute la 4K pour la réduire, ne coûte que 0,07 s de plus que l'import seul.

**L'attente :** avec `vaapi_out`, le filtre attendait la carte après chaque image avant de la rendre, et le décodage de l'image suivante ne pouvait pas avancer. Maintenant il garde l'image écrite et la rend une fois la suivante lancée sur la carte ; la dernière sort à la fin du flux (`request_frame`). Mêmes images, MD5 image par image identiques (240 sur 240, Forrest et Interstellar, 10 s). Chaîne du serveur avec QSV, 30 s, meilleur de cinq, en alternance :

| | Avant | Une image d'avance |
|---|---|---|
| Forrest 4K HDR10 | 4,56 s | **4,23 s** (−7 %) |
| Interstellar 4K HDR10 | 5,54 s | **5,38 s** (−3 %) |

Fusionner la mesure et les tons dans une seule soumission serait pire : lire la mesure de l'image précédente obligerait alors à attendre ses tons.

**L'import, gardé (patch `0024`).** FFmpeg importait chaque surface VA-API dans Vulkan à chaque image : export DMA-BUF, `vkCreateImage`, import de la mémoire, liaison, sémaphore, puis destruction au démappage. `vulkan_map_from_vaapi` garde maintenant l'image de chaque surface, avec une clé : le contexte de surfaces source, l'identifiant, les drapeaux, et le format, le pas et le modificateur du tampon. Au retour de la surface, il remet l'état d'un import neuf (disposition `UNDEFINED`, famille `EXTERNAL`). La synchronisation par fichier de sync DMA-BUF reste faite à chaque image. Les images gardées sont libérées avec le contexte de trames. Mêmes images (MD5 image par image, 240 sur 240). Chaîne du serveur avec QSV, 30 s, meilleur de cinq, face à la version à une image d'avance :

| | Une image d'avance | + import gardé |
|---|---|---|
| Forrest 4K HDR10 | 4,29 s | **3,92 s** (−8,5 %) |
| Interstellar 4K HDR10 | 5,38 s | 5,35 s |

Dans le serveur (un passage du banc, aucune conversion en erreur, sauts de 0,27 à 0,64 s), Forrest passe de 4,34 à **3,60 s** en t30, autant que Jellyfin (3,58 à 3,60 s) avec un flux deux fois plus léger. Depuis la demande, il faut **4,07 s** pour 30 s de film, contre 4,80 s chez Jellyfin. Heart 3,49 s et Interstellar 5,03 s ne bougent pas : leur limite est ailleurs.

**Le débit pur, à armes égales.** Le t30 du banc part de la fin du premier segment. Jellyfin met une seconde à le servir, et son FFmpeg a déjà encodé d'avance pendant ce temps : son t30 en est flatté. À armes égales, chaque serveur avec sa propre commande complète (vidéo, son, HLS), seule, sur 30 s, meilleur de trois (`bench/fair_n100.py`). Pour ProtoFlix, la commande relevée dans le serveur (QSV, une image d'avance, import gardé) ; pour Jellyfin 12.4, celle de son journal (QSV, `tonemap_vaapi`, `libfdk_aac`) :

| | ProtoFlix | Jellyfin |
|---|---|---|
| Heart 4K SDR | **3,68 s** | 3,72 s |
| Interstellar 4K HDR10 | **5,38 s** | 5,67 s |
| Forrest 4K HDR10 | **3,95 s** | 4,28 s |

Sur le N100, ProtoFlix convertit maintenant aussi vite que Jellyfin ou plus vite, sur les trois films 4K, avec nos tons à pic dynamique et notre débit qui suit l'image.

Pic du service entier (avec le cache des fichiers) : ProtoFlix 86 à 520 Mo, Jellyfin 247 à 1 123 Mo. Processeur pendant t30 : à peu près le même (Heart 5,8-5,9 s contre 4,8-5,3, Interstellar 8,5-8,6 contre 8,3-8,8). Forrest reste à égalité, avec un flux deux fois plus léger que celui de Jellyfin (notre débit suit l'image).

**N100 : où va le processeur avec le nouvel AAC** (`bench/cpusplit_n100.py`, commande du serveur pour 30 s de Heart, meilleur de trois) :

| | Avant l'AAC (`0021` à `0023`) | Avec `0025` à `0030` |
|---|---|---|
| Vidéo seule (QSV, HLS) | 3,00 s | 3,00 s |
| Son seul (AAC 5.1, 640 kb/s) | 2,78 s (1,75 s de durée) | 3,02 s (1,08 s) |
| Les deux | 5,76 s | **7,80 s** |

Jellyfin, sa commande complète : 4,79 s, dont environ 1,2 s pour `libfdk_aac` ; sa vidéo seule environ 3,6 s, la nôtre 3,00 s. Le surplus vient des fils AAC (`0028` à `0030`), qui disputent les 4 cœurs à la vidéo.

Essai écarté : mettre les fils au repos en fin de trame quand la précédente s'était fait attendre (un patch `0031`, même son, 136 sur 136). Il n'a rien changé : 7,85 s contre 7,76. Dans la commande complète, FFmpeg envoie le son par rafales, et les trames ne se font pas attendre.

**Ce qui marche : un seul fil pour le son quand la vidéo est convertie** (`bench/athreads_n100.py`, même commande, meilleur de trois) :

| Fils de l'AAC | Commande complète : durée · processeur | Son seul : durée · processeur |
|---|---|---|
| au choix de l'encodeur | 3,68 s · 7,88 s | 1,08 s · 3,08 s |
| 4 | 3,68 s · 7,76 s | 1,08 s · 3,05 s |
| 3 | 3,69 s · 7,19 s | 1,10 s · 2,64 s |
| 2 | 3,69 s · 5,78 s | 1,23 s · 2,25 s |
| 1 | 3,69 s · **4,71 s** | 1,63 s · 1,82 s |

Quand la vidéo est convertie, c'est elle qui donne le rythme : la durée ne bouge pas, et le processeur descend à 4,71 s, sous les 4,79 s de Jellyfin. Le serveur ajoute donc `-threads:a 1` quand il convertit aussi la vidéo (`Args`, `ffmpeg.go`). Quand il la copie (Parfaits), le son est ce que le client attend, et l'AAC garde tous ses fils.

**Le N100 avec le serveur de `main` (0597ada4 : nouvel AAC, son sur un fil quand la vidéo est convertie)**, banc complet, deux passages, aucune conversion en erreur. Premier segment · t30 · total, sauts, processeur pendant t30, mémoire des programmes :
- Parfaits (son seul) : 0,22-0,23 · 0,93-0,94 · **1,15-1,17 s**, sauts 0,27-0,28 s, 2,5-2,6 s, 19 Mo.
- Heart 4K SDR : 0,30-0,32 · 3,44-3,45 · **3,74-3,77 s**, sauts 0,27-0,33 s, **4,4-4,5 s** (Jellyfin 4,8-5,3), 68 Mo.
- Interstellar 4K HDR10 : 0,52 · 5,00-5,03 · **5,52-5,55 s**, sauts 0,63-0,65 s, **6,9-7,0 s** (Jellyfin 8,3-8,8), 113 Mo.
- Forrest 4K HDR10 : 0,47 · 3,60 · **4,07 s**, sauts 0,49-0,62 s, **3,7 s** (Jellyfin 4,7-4,9), 98-99 Mo.

Disque lu : 23,2 · 58,1-58,2 · 23,8 · 16,2 Mo.

**À armes égales, avec le processeur et la mémoire** (`bench/fair_n100.py`). Chaque commande complète seule, 30 s, meilleur de trois. Chaque passage tourne dans un enfant à part : `ru_maxrss` y est le pic de cette commande seule.

| | ProtoFlix : durée · processeur · mémoire | Jellyfin 12.4 |
|---|---|---|
| Heart 4K SDR | **3,68 s · 4,53 s · 96 Mo** | 3,73 s · 5,09 s · 197 Mo |
| Interstellar 4K HDR10 | **5,39 s · 6,66 s · 182 Mo** | 5,67 s · 8,92 s · 369 Mo |
| Forrest 4K HDR10 | **3,94 s · 3,47 s · 169 Mo** | 4,26 s · 4,98 s · 337 Mo |

Sur le N100, ProtoFlix est devant partout, à armes égales : plus rapide, moins de processeur, la moitié de la mémoire.

**x264 sur le N100**, seul, 6 s de Heart déjà en 1080p (sans perte), 4 fils, trois passages en alternance : `subme=4` 4,10-4,11 s, `subme=3:trellis=1:me=dia` **3,88-3,92 s**, soit 5 % plus vite.

### Le processeur seul, à VMAF égal (2026-11-29)

Travail d'un agent sur le portable (Ryzen 5 5600H), banc `bench/cpu_vmaf.py`. Qualité : 12 scènes de 10 s, 3 par extrait de `/opt/pf/banc-films`, préparées comme le serveur et gardées sans perte (FFV1), `vmaf_v0.6.1` du FFmpeg de banc (`/opt/pf/banc-vmaf`). Les 12 scènes sont toutes à leur plafond de débit avec le réglage actuel : seul compte le rendement de x264 à débit fixe. Durées : commande complète du serveur, 30 s, médiane de 5, en alternance.

| Réglage (CRF 15, plafond) | Débit | ΔVMAF moyen / 5 % pires | Pire scène | Heart · Forrest · Interstellar · Parfaits |
|---|---|---|---|---|
| `subme=4` (actuel) | — | — | — | 10,54 · 9,82 · 11,69 · 6,48 s |
| `subme=3:trellis=1:me=dia` | +1,5 % | **+0,44 / +1,07** | +0,17 / −0,28 | **−5,3 % · −3,5 % · −3,2 % · −9,7 %** |
| `subme=3:trellis=1` | +1,2 % | +0,45 / +1,20 | +0,16 / +0,15 | −2,8 % · −3,1 % · −1,5 % · −5,7 % |
| `subme=2:trellis=1` | +0,9 % | +0,27 / +0,52 | −0,02 / −0,40 | −7 % · −7 % |
| `subme=2:trellis=1:me=dia` | +0,6 % | +0,24 / +0,31 | −0,02 / −1,47 | −10 % · −10 % |
| `subme=2` (veryfast seul) | −0,4 % | −0,24 / −0,54 | −0,45 / −1,30 | 9,32 · 9,13 s |
| les réglages de Jellyfin à CRF 15 | | −1,00 / −1,80 | jusqu'à −2,4 / −4,3 | |

Durées absolues de `subme=3:trellis=1:me=dia` (même banc, 30 s, commande complète du serveur, médiane de 5) : Heart 9,98 s (105 s de processeur), Forrest 9,48 s (93 s), Interstellar 11,32 s (115 s), Parfaits 5,85 s (54,7 s). Jellyfin 12.4, sur la même machine et dans son propre serveur, sert les 30 premières secondes de Heart en 6,73 s (t30 du banc, section « Tout ce que coûte une lecture, sur le portable »).

**Face à l'encodage de Jellyfin, scène par scène** (`bench/jfq.py`, portable). Mesure de l'étape A : chaque logiciel est noté contre sa propre image juste avant l'encodage. Pour Jellyfin, c'est son FFmpeg (`scale`, `tonemapx` en HDR, gardé sans perte), puis son x264 tel que dans son journal : `veryfast`, CRF 23, son plafond (11,36 Mb/s pour Heart, 8,39 pour Forrest, 8,78 pour Interstellar), `subme=0:me_range=16:rc_lookahead=10:me=hex`, une image clé toutes les 3 s. Pour ProtoFlix, ce sont les résultats du banc ci-dessus (CRF 15, notre plafond). Mêmes 9 scènes de 10 s, `vmaf_v0.6.1`. Parfaits n'y est pas : les deux serveurs en copient la vidéo. Débit fait (kb/s), VMAF moyen / 5 % pires :

| Scène | Jellyfin | ProtoFlix, réglage actuel | ProtoFlix, `subme=3:trellis=1:me=dia` |
|---|---|---|---|
| heart-10 | 1 883 · 88,77 / 85,48 | 7 684 · 94,97 / 92,45 | 7 967 · **95,38 / 92,99** |
| heart-50 | 6 172 · 92,63 / 85,87 | 8 473 · 95,79 / 82,73 | 8 583 · **96,73 / 86,29** |
| heart-90 | 2 518 · 90,80 / 84,05 | 7 720 · 98,57 / 93,85 | 8 029 · **98,77 / 94,46** |
| forrest-10 | 1 680 · 89,91 / 86,32 | 3 660 · 96,39 / 93,61 | 3 687 · **96,67 / 94,44** |
| forrest-50 | 1 699 · 92,02 / 84,51 | 3 739 · 97,70 / 92,39 | 3 749 · **98,02 / 93,18** |
| forrest-90 | 1 488 · 89,94 / 85,88 | 3 666 · 96,23 / 92,77 | 3 731 · **96,69 / 93,65** |
| inter-10 | 2 546 · 94,75 / 90,54 | 3 704 · 98,15 / 94,43 | 3 730 · **98,51 / 95,24** |
| inter-50 | 961 · 92,03 / 89,81 | 3 509 · 96,19 / 95,38 | 3 572 · **96,36 / 95,10** |
| inter-90 | 1 590 · 92,67 / 89,37 | 3 602 · 96,39 / 93,44 | 3 652 · **96,83 / 94,48** |

Avec `me=dia`, ProtoFlix passe au-dessus de Jellyfin sur chaque scène, en moyenne comme sur les pires images. Le réglage actuel, lui, passait sous Jellyfin sur les pires images de heart-50 (82,73 contre 85,87). Notre débit est plus élevé : il suit l'image, et s'arrête à celui de la source. C'est la condition que l'utilisateur avait posée à `me=dia` : retenu.

`trellis=1` rend +0,5 en moyenne et +1,3 sur les pires images à débit égal : de quoi retirer un cran de `subme`, et la plupart de son coût. Écartés : `subme=1`, `rc-lookahead` 5 ou 20, `mbtree=0`, `8x8dct=0`, `b-adapt=0`, `partitions=i8x8,i4x4` (chacun perd ailleurs) ; `aq-mode` 0 ou 2 et `psy=0`, que VMAF ne sait pas juger (aplats, bandes). Le partage des fils (6 au décodeur, 2 aux filtres, 12 à x264) est déjà le bon ; notre décodeur HEVC est 8 à 10 % plus rapide que celui de Jellyfin ; swscale en mode précis ne gagne rien sur zscale. L'avance de Jellyfin vient de `subme=0` : impossible à rattraper sans perdre en image. Choix de l'utilisateur : `subme=3:trellis=1:me=dia`, à condition que l'image reste meilleure que celle de Jellyfin (tableau ci-dessous). **Retenu dans le serveur** (`x264Settings[0]`, 2026-11-29). Sur le N100 : 5 % plus vite (plus bas). Sur le Xeon d'OVH, cœurs 4 et 5 seulement, 6 s de Heart en 1080p sans perte, x264 à 2 fils : mesures inutilisables. Au premier essai (décodeur sans limite), `subme=4` prenait 35-38 s et le nouveau réglage 33, 188 et 195 s. Au second (décodeur sur 1 fil), `subme=4` prenait 107-132 s et le nouveau 46-50 s. La production de Klarvi tourne sur cette machine (charge 1,4 à 2,5), et elle n'est pas fiable pour la vitesse : rien n'y montre le nouveau réglage plus lent. Le Pixel 6 n'est pas mesuré : sa prévision au démarrage (`softwareMaxHeight`) chronomètre le réglage tel qu'il est, et prend un réglage plus rapide s'il ne suit pas.

### La RTX à armes égales (2026-11-29)

Chaque commande complète seule, 30 s, médiane de 5, en alternance (`bench/fair_rtx.py`) ; ProtoFlix avec le nouvel AAC, Jellyfin 12.4 avec la sienne (`p1`, `scale_cuda` bilinéaire, `tonemap_cuda`, `libfdk_aac`) :

| | ProtoFlix | Jellyfin |
|---|---|---|
| Heart 4K SDR | 1,73 s (2,58 s de processeur) | **1,60 s** (1,40 s) |
| Interstellar 4K HDR10 | 2,43 s (3,64 s) | **1,99 s** (1,65 s) |
| Forrest 4K HDR10 | 1,94 s (0,72 s) | **1,60 s** (0,62 s) |

Étape par étape (médiane de 3), Forrest · Interstellar : décodage NVDEC 1,45 · 1,82 s ; + Lanczos 1,62 · 2,02 (bilinéaire 1,52 · 1,89) ; + nos tons à pic dynamique 1,64 · 2,06 ; chaîne du serveur en `p4` **1,94 · 2,48** ; en `p3` 1,74 · 2,15 ; en `p1` 1,71 · 2,15. L'écart vient de `p4`, que le serveur prend sous 12 Mb/s parce que `p3` y perd 0,8 à 2,5 points sur les pires images (plus haut) ; nos films HDR partent à 3,5 et 5,4 Mb/s, le débit de leur source. Options de NVENC en `p4` sans effet sur la durée : `-surfaces 32`, `-delay 0`, `-async_depth 8`, `-refs 1`, `-b_ref_mode disabled`, `-multipass disabled` ; `-bf 0` 1,85 s. En `p3` : `-multipass qres` 2,13 s, `fullres` 1,96 s, `-rc-lookahead 20` 1,83 s, `-bf 3` 1,76 s.

**`p3` avec une avance ne remplace pas `p4`** (`encoder-settings.sh`, les 8 scènes qui ont choisi `p4`, 4 Mb/s, VMAF moyen / 5 % pires). `p3 -rc-lookahead 20` égale ou dépasse `p4` sur six scènes (heart-c +1,5 / +4,4). Mais sur heart-a, il perd 1,78 point sur les pires images (95,10 / 90,81 contre 95,19 / 92,59), et 0,37 sur inter-b. Avec `-rc-lookahead 32`, heart-a perd encore 1,16. Le serveur garde `p4` sous 12 Mb/s : l'écart restant avec Jellyfin sur la RTX est le prix de l'image à bas débit.

### N100 : combien de spectateurs à la fois (2026-11-29)

`bench/multi_n100.py`. Chaque serveur avec sa commande complète (vidéo, son, HLS ; ProtoFlix de `main` 0597ada4, Jellyfin 12.4 en QSV), n copies lancées ensemble sur 30 s du même film 4K, de 3 en montant, jusqu'à ce que la plus lente passe sous le temps réel. Entre deux paliers, attente du processeur sous 60 °C. Vitesse de la plus lente · processeur de toutes · mémoire prise au système (`MemAvailable`) · température du processeur (`x86_pkg_temp`) au départ → au pic · fréquence moyenne des cœurs :

| Film, spectateurs | ProtoFlix | Jellyfin |
|---|---|---|
| Heart 4K SDR, 3 | 2,74× · 19,1 s · 831 Mo · 45 → 61 °C · 1 359 MHz | 2,75× · 19,6 s · 1 279 Mo · 60 → 63 °C · 957 MHz |
| Heart, 5 | 1,66× · 33,2 s · 1 406 Mo · 56 → 63 °C | 1,66× · 32,3 s · 2 118 Mo · 56 → 66 °C |
| Heart, 8 | **1,04×** · 54,9 s · 2 241 Mo · 59 → 70 °C | **1,03×** · 50,8 s · 3 455 Mo · 62 → 69 °C |
| Heart, 9 | 0,92× | 0,92× |
| Interstellar 4K HDR10, 3 | 1,87× · 29,0 s · 1 425 Mo · 61 → 64 °C | 1,78× · 27,9 s · 2 676 Mo · 57 → 66 °C |
| Interstellar, 5 | **1,12×** · 49,1 s · 2 331 Mo · 55 → 68 °C | **1,08×** · 47,8 s · 4 487 Mo · 59 → 69 °C |
| Interstellar, 6 | 0,93× | 0,90× |
| Forrest 4K HDR10, 3 | 2,55× · 12,7 s · 1 215 Mo · 62 → 68 °C | 2,45× · 14,9 s · 2 372 Mo · 58 → 66 °C |
| Forrest, 5 | 1,54× · 21,1 s · 2 040 Mo · 52 → 69 °C | 1,47× · 25,4 s · 3 937 Mo · 59 → 69 °C |
| Forrest, 7 | **1,10×** · 28,7 s · 2 886 Mo · 56 → 71 °C | **1,05×** · 36,5 s · 5 531 Mo · 60 → 73 °C · 810 MHz |
| Forrest, 8 | 0,96× | 0,92× |

Autant de spectateurs que Jellyfin au-dessus du temps réel (8 en SDR, 5 sur Interstellar, 7 sur Forrest), un peu plus vite à chaque palier, avec environ la moitié de la mémoire (et sur Forrest, un cinquième de processeur en moins) : la limite commune est le moteur vidéo de la carte Intel. Le processeur reste entre 61 et 71 °C au pic, et la fréquence ne baisse pas avec la charge : pas de freinage thermique.

### Pixel 6 : ProtoFlix face au Jellyfin modifié de l'utilisateur (2026-11-29)

Travail d'un agent, en lecture seule côté Jellyfin et `protoflix-test`. Le FFmpeg de chaque serveur est lancé à part sur les extraits du banc, 30 s, `-f null`, en alternance, médiane de 5. Notre commande vient de la ligne `ARGS` du banc du serveur, compilé pour arm64 (MFC, `scale_g2d`, `h264_v4l2m2m`). Celle de Jellyfin vient de son enveloppe `/usr/lib/pixel-server/video/jellyfin-ffmpeg`, un script qui réécrit la commande et note les deux versions dans `/var/log/pixel-server/jellyfin-ffmpeg.log` : on a repris les arguments de vrais films du même genre. Ses débits sont calculés depuis son code (`GetVideoBitrateParamValue`, plafond de 20 Mb/s du correctif 0005), pas relevés. Personne ne regardait. Processeur de 52 à 54 °C au départ de chaque passe.

| Extrait | ProtoFlix : durée · processeur · mémoire | Jellyfin |
|---|---|---|
| Forrest 4K HDR10 (notre son copié ; Jellyfin le convertit en stéréo 256k) | 5,97 s · **4,12 s** · 498 Mo | 6,00 s · 8,12 s · 511 Mo |
| Heart 4K SDR (nous : AAC 5.1 640k ; Jellyfin : stéréo 256k `fast`) | 6,69 s · 8,59 s · 320 Mo | 6,79 s · **8,25 s** · 329 Mo |
| Interstellar 4K HDR10 (idem) | 7,85 s · 13,52 s · 662 Mo | 7,84 s · **11,79 s** · 671 Mo |
| Parfaits 1080p (image copiée, son seul) | 3,00 s · 3,67 s · 38 Mo | **0,64 s · 1,12 s** · 46 Mo |

La durée est la même : le MFC donne le rythme. Pour l'image seule (Forrest), la nôtre coûte deux fois moins de processeur. Notre son, lui, coûte cher sur ARM. 30 s de 5.1 à 640 kb/s prennent 3,0 à 3,3 s (3,4 à 5,5 s de processeur) avec notre AAC sur un fil, contre 0,9 à 1,2 s pour Jellyfin en 5.1 (`-aac_coder fast`) et 0,5 à 0,7 s en stéréo 256k. Sur le Pixel, `-aac_coder fast` de notre FFmpeg fait 1,11 s, et twoloop 8,86 s. Nos accélérations de l'AAC (le treillis vectorisé) ne sont branchées que sur x86 : sur ARM, c'est le C générique. Leur portage en NEON est en cours. Le gros cœur X1 monte à 64-68 °C pendant nos passes, contre 58-60 °C pour Jellyfin.

### Le portable à armes égales, et combien de spectateurs (2026-11-30, nuit)

`bench/fair_laptop.py` sur le Ryzen 5 5600H (RTX 3050 4 Go, Radeon Vega). La commande complète de chaque serveur : la nôtre est la ligne `ARGS` de `banc-main.test` (main de 21:42, AAC `0025` à `0030`, x264 `subme=3:trellis=1:me=dia`) ; celle de Jellyfin 12.4 vient de son journal, sa sortie HLS remplacée par `-f null`. 30 s de chaque film 4K, seule (médiane de 3), puis n copies ensemble, de 2 en montant, jusqu'à ce que la plus lente passe sous le temps réel. Avant chaque passe, attente de Tctl sous 60 °C. Jellyfin n'a pas de commande relevée sur la Radeon.

Seule : durée · processeur · mémoire de la commande (· mémoire de la carte pour la RTX) :

| Chemin, film | ProtoFlix | Jellyfin |
|---|---|---|
| Processeur, Heart 4K SDR | 9,85 s · 102 s · 582 Mo | **7,46 s** · 80 s · 707 Mo |
| Processeur, Interstellar 4K HDR10 | 11,74 s · 120 s · 925 Mo | **10,90 s** · 113 s · 1 172 Mo |
| Processeur, Forrest 4K HDR10 | 9,59 s · 93 s · 752 Mo | **8,77 s** · 90 s · 979 Mo |
| RTX, Heart | 1,82 s · 1,77 s · 253 Mo · **367 Mo** | **1,73 s** · 1,53 s · 231 Mo · 431 Mo |
| RTX, Interstellar | 2,53 s · 2,20 s · 342 Mo · **670 Mo** | **2,12 s** · 1,85 s · 269 Mo · 826 Mo |
| RTX, Forrest | 2,02 s · 0,76 s · 290 Mo · **579 Mo** | **1,69 s** · 0,70 s · 239 Mo · 685 Mo |
| Radeon, Heart | 5,17 s · 2,4 s · 54 Mo | — |
| Radeon, Interstellar | 7,47 s · 3,1 s · 64 Mo | — |
| Radeon, Forrest | 5,67 s · 0,79 s · 52 Mo | — |

Spectateurs au-dessus du temps réel (vitesse de la plus lente au dernier palier tenu) :

| Chemin, film | ProtoFlix | Jellyfin |
|---|---|---|
| Processeur, Heart | 3 (1,04×) | **4** (1,03×) |
| Processeur, Interstellar | 2 (1,32×) | 2 (1,46×) |
| Processeur, Forrest | 3 (1,09×) | 3 (1,21×) |
| RTX, Heart | 8 (2,33×), dernier palier essayé | 8 (2,59×) |
| RTX, Interstellar | **5** (2,58×) ; à 6, deux échouent | 4 (4,15×) ; à 5, toutes échouent |
| RTX, Forrest | **6** (2,75×) ; à 7, cinq échouent | 5 (4,16×) ; à 6, six échouent |
| Radeon, Heart · Interstellar · Forrest | 5 (1,19×) · 4 (1,01×) · 5 (1,08×) | — |

- **Sur la RTX, la limite est la mémoire de la carte** (4 Go), pas l'encodeur : nos conversions en prennent 15 à 19 % de moins que celles de Jellyfin, ce qui donne un spectateur de plus sur les deux films HDR. Chaque conversion seule reste plus lente (`p4` et Lanczos, plus haut).
- **Moins de surfaces NVENC n'y change rien** : Interstellar, 30 s seules, `-surfaces 8` ou `4` contre le défaut, 666 à 690 Mo de carte dans tous les cas, 2,45 à 2,57 s, même image (MD5 de chaque image). La mémoire va au décodeur 4K et au contexte CUDA.
- **Sur le processeur, l'écart est le prix de l'image.** Jellyfin encode à CRF 23 avec `subme=0:rc_lookahead=10:me=hex` ; nous à CRF 15 plafonné, `subme=3:trellis=1`. Avec ses réglages, même à CRF 15, x264 perd 1,00 point de VMAF en moyenne et 1,80 sur les 5 % pires (plus haut). Les autres pistes (fils, zscale contre swscale, décodeur) ne gagnent rien au-delà du bruit. Nous prenons 18 à 23 % de mémoire de moins.
- **Températures.** Sur le processeur seul, Tctl monte à 90-91 °C pour les deux serveurs, dès une conversion : le 5600H tourne à sa limite. Sur la RTX, la carte passe de 47-53 °C à 60-61 °C à 8 conversions, Tctl reste sous 69 °C. Sur la Radeon, Tctl reste sous 55 °C (49-50 °C sur Heart et Forrest).

### N100 : L'Odyssée en IMAX, HDR10 et Dolby Vision (2026-11-30, nuit)

`bench/banc_portable.py`, deux passes par serveur, ProtoFlix de `main` (21:42) avec notre FFmpeg, Jellyfin 12.4 en QSV. Les deux extraits (120 s à partir de 1 h) sont pour ProtoFlix deux versions d'un même titre, jouées chacune par son `version_id`. Premier segment · 30 s prêtes · trois sauts · processeur · mémoire des programmes · débit du flux · processeur au départ → au pic :

| Extrait | ProtoFlix | Jellyfin |
|---|---|---|
| HDR10 IMAX, 20 Mb/s, AAC 5.1 | **0,48-0,49 s** · 4,68-4,76 s · **0,61-1,08 s** · **4,8-4,9 s** · **111-114 Mo** · 13,2 Mb/s · 45-49 → 46-53 °C | 1,41 s · **4,39-4,43 s** · 1,35-4,37 s · 6,4-6,7 s · 217 Mo · 13,1 Mb/s · 45-47 → 51-52 °C |
| Dolby Vision 8.1 + HDR10+, 6,4 Mb/s, E-AC-3 5.1 | **0,50-0,51 s** · 4,90-4,91 s · **0,65-0,88 s** · **7,0 s** · **114-116 Mo** · 7,6 Mb/s · 49 → 56-58 °C | 1,50-1,51 s · **4,74-4,75 s** · 1,54-4,36 s · 9,8 s · 265 Mo · 11,1 Mb/s · 45-48 → 51-53 °C |

L'image démarre trois fois plus vite, les sauts deux à cinq fois plus vite, avec 28 % de processeur et la moitié de la mémoire en moins. Les 30 s prêtes du banc avantagent Jellyfin, qui encode en avance pendant sa seconde de démarrage (plus haut).

**À armes égales** (`bench/fair_ody_n100.py`) : la commande complète de chaque serveur (vidéo, son, HLS) seule sur 30 s, médiane de 5 en alternance, puis n copies ensemble jusqu'à ce que la plus lente passe sous le temps réel. Entre deux passes, attente du processeur sous 60 °C. Durée · processeur · mémoire de la commande · processeur au départ → au pic, puis spectateurs (vitesse de la plus lente · processeur de toutes · mémoire prise au système · températures) :

| | ProtoFlix | Jellyfin |
|---|---|---|
| HDR10 IMAX, seule | **5,11 s** · **4,11 s** · **182 Mo** · 52 → 58 °C | 5,28 s · 5,02 s · 314 Mo · 49 → 58 °C |
| HDR10, spectateurs | **6**, tout juste (1,00× · 25,4 s · 2 554 Mo · 60 → 68 °C) ; à 5 : 1,20× · 21,2 s · 2 135 Mo | 5 (1,15× · 25,1 s · 3 925 Mo · 60 → 69 °C) ; à 6 : 0,91× |
| Dolby Vision 8.1, seule | **5,31 s** · **6,42 s** · **184 Mo** · 55 → 64 °C | 5,65 s · 8,14 s · 363 Mo · 51 → 63 °C |
| Dolby Vision, spectateurs | 5 (**1,15×** · 40,5 s · **2 374 Mo** · 56 → 71 °C) ; à 6 : 0,96× | 5 (1,08× · 44,3 s · 4 440 Mo · 58 → 69 °C) ; à 6 : 0,89× |

Seule, chaque conversion est 3 à 6 % plus rapide, prend 18 à 21 % de processeur en moins, et moitié moins de mémoire. En HDR10, le N100 tient un spectateur de plus que Jellyfin, tout juste. Au même nombre de spectateurs, nous prenons environ 45 % de mémoire en moins, pour les mêmes températures.

Le pic annoncé par ces deux fichiers est de 97 nits (MaxCLL), et il est vrai : le Y le plus haut de l'extrait, mesuré une image par seconde, est le code 505 sur 1023, soit environ 100 nits. La courbe garde donc un pic de 100 nits : l'image reste celle de la source.

### Pixel 6 : l'AAC en NEON (2026-11-30, nuit)

Travail d'un agent, sur le Pixel en lecture seule pour Jellyfin et `protoflix-test`, personne ne regardait. FFmpeg 9.1 minimal (l'AAC seul), compilé de façon croisée et statique avec le GCC 12.2 de Debian 12, comme `ffmpeg.sh`. 30 s de Heart (E-AC-3 décodé en WAV), médiane de 3, refroidissement à 48 °C ou moins avant chaque passe. Durée / processeur :

| | 9.1 d'origine | `0021`-`0030` | + treillis NEON | + `0031` | + `0032` | `fast` chez nous | `fast` Jellyfin 8.1.3 |
|---|---|---|---|---|---|---|---|
| 5.1 640k, 1 fil | 3,33 / 3,48 s | 2,83 / 2,98 | 1,81 / 1,96 | **1,66 / 1,80** | 1,66 / 1,79 | 0,95 / 1,12 | 1,04 / 1,20 |
| 5.1 640k, fils automatiques | 3,30 / 3,45 | **9,35 / 16,98** | 5,17 / 10,86 | 4,46-5,03 / 9,1-10,2 | **1,22 / 3,34** | 0,95 / 1,10 | 1,04 / 1,19 |
| stéréo 192k, 1 fil | 1,24 / 1,32 | 1,09 / 1,19 | 0,73 / 0,82 | **0,68 / 0,79** | 0,68 / 0,77 | 0,41 / 0,53 | 0,45 / 0,57 |
| stéréo 192k, automatiques | 1,26 / 1,34 | **3,71 / 6,61** | 2,00 / 3,69 | 1,54-1,73 / 2,8-3,2 | **0,51 / 1,28** | 0,45 / 0,56 | 0,43 / 0,53 |

- **Le treillis en NEON** (`codecs/aacenc_trellis_protoflix.c`, 4 voies) prend `vminnmq_f32` sur la chaîne de dépendance. Ce n'est pas `_mm_min_ps` au bit près, mais la sortie n'en dépend pas (la justification est dans le fichier). La variante exacte au bit près (comparaison et mélange) est 13 % plus lente de bout en bout. Le code x86 compilé est identique octet pour octet.
- **`0031`** : le coût seul des livres par paires (7 à 11, échappement compris) en NEON, 8 coefficients à la fois, les sommes dans le même ordre. 8 % de bout en bout ; aucun écart sur 2 millions de bandes au hasard.
- **`0032`** corrige un défaut grave des fils de `0028` sur les processeurs à cœurs inégaux : le planificateur posait les fils d'aide, inactifs entre deux lots, sur les A55, et le fil principal les attendait à chaque lot (trois fois plus lent qu'un seul fil). Les fils d'aide évitent maintenant les cœurs dont la `cpu_capacity` de Linux vaut au plus la moitié de la plus forte (A55 160, A76 498, X1 1024). Si les capacités sont égales ou absentes (x86), rien ne change. Le serveur laisse les fils automatiques au son quand l'image est copiée : sans `0032`, le son seul serait devenu trois fois plus lent sur le Pixel.
- **Même son à l'octet** : 136 fichiers sur 136 (`exact.sh`, 1, 2, 4 fils et automatique), sur le Pixel, à chaque étape ; toutes les sorties ont les MD5 de 9.1 d'origine.
- **Ce qui reste** (profil sur le X1, après `0031`) : l'échappement 24 %, la passe avant du treillis 20 %, puis les livres signés et par quatre, environ 16 % ensemble. Essayés et écartés : deux chaînes de comparaison (0,5 % plus lent), 8 voies en vecteurs de GCC (2 à 3 fois plus lent), les livres par quatre en NEON (plus lents que le C).
- **Températures** : repos 44-45 °C, départ des passes 47-49 °C, pic 59-63 °C sur un fil et avec `0032`, 50-54 °C seulement avec le défaut (les cœurs attendaient à basse fréquence).
- **La construction de production n'auto-vectorise pas** : avec GCC 12, le `configure` de FFmpeg ajoute `-fno-tree-vectorize`. La boucle de `0023` reste donc scalaire dans les programmes livrés, sur x86 aussi ; les mesures du portable, faites avec un GCC plus récent, peuvent s'en écarter.

### Le portable avec L'Odyssée, tous les chemins (2026-11-30, nuit)

`bench/banc_portable.py` sur les six extraits, deux passes par serveur et par chemin (`run_ody.sh` : processeur seul, RTX, Radeon ; ProtoFlix de `main` de 21:42, Jellyfin 12.4, Emby 4.10 sur le processeur seul). Sur la Radeon, Jellyfin répond 500 sur tous les extraits 4K, comme avant. Chaque case donne : premier segment · 30 s prêtes · trois sauts · processeur · mémoire des programmes · débit du flux. Quand les deux passes diffèrent, l'écart est donné.

| Chemin, extrait | ProtoFlix | Jellyfin | Emby |
|---|---|---|---|
| Processeur, Odyssée HDR10 | **1,09-1,17 s** · 14,2 s · **1,5-2,8 s** · 161 s · **796 Mo** · 9,1 Mb/s | 3,29-3,38 s · 10,9-11,1 s · 3,4-10,9 s · 155 s · 1 113 Mo · 4,7 Mb/s | 1,74-1,79 s · **9,5-9,7 s** · 2,9-9,5 s · 118 s · 1 091 Mo · 4,4 Mb/s |
| Processeur, Odyssée DV | **1,29-1,34 s** · 13,5 s · **1,6-2,3 s** · 149 s · **927 Mo** · 7,6 Mb/s | 3,58-3,70 s · 10,3-10,4 s · 3,3-9,4 s · 149 s · 1 227-1 239 Mo · 5,2 Mb/s | 1,89-1,95 s · **9,1-9,3 s** · 2,9-8,3 s · 111 s · 1 150 Mo · 4,5 Mb/s |
| RTX, Odyssée HDR10 | **0,41-0,44 s** · 1,90 s · **0,54-0,88 s** · 0,9-1,0 s · **89-90 Mo** · 13,0 Mb/s | 0,76-0,86 s · **1,50-1,58 s** · 0,41-1,52 s · 1,2-1,3 s · 104-109 Mo · 13,6 Mb/s | — |
| RTX, Odyssée DV | **0,48 s** · 1,97 s · **0,61-0,77 s** · 2,1 s · **89-90 Mo** · 7,4 Mb/s | 0,85-0,86 s · **1,65 s** · 0,32-1,42 s · 2,1-2,3 s · 109-118 Mo · 10,9 Mb/s | — |
| Radeon, Odyssée HDR10 · DV | 0,45 s · 6,8 s · 0,71-1,6 s · 1,3 s · 66 Mo · 12,9 Mb/s ; DV : 0,45 s · 6,9 s · 0,80-1,27 s · 3,0 s · 70 Mo · 7,4 Mb/s | erreur 500 | — |
| Processeur, Parfaits 1080p (son seul) | **0,13 s** · **0,44-0,49 s** · **0,19 s** · 1,8-2,1 s · 13-14 Mo | 0,45-0,69 s · 0,49-0,50 s · 0,21-0,71 s · 1,3-1,8 s · 43-54 Mo | 0,37-0,59 s · 0,82-0,83 s · 0,46-1,01 s · 1,3-1,8 s · 8-14 Mo |

- **L'image démarre plus vite partout** : 2,7 à 3,1 fois plus vite que Jellyfin sur le processeur seul, 1,7 à 2,1 fois sur la RTX, et 1,4 à 1,6 fois plus vite qu'Emby. Les sauts sont deux à cinq fois plus courts sur le processeur seul. Nous y prenons 24 à 28 % de mémoire de moins que Jellyfin, 19 à 27 % de moins qu'Emby.
- **Sur le processeur seul, Jellyfin et Emby ont leurs 30 s plus tôt**, parce qu'ils encodent deux fois moins de débit (4,4 à 5,2 Mb/s, CRF 23) que nous (7,6 à 9,1 Mb/s, CRF 15 plafonné).
- **Parfaits** (image copiée, son converti) : nos 30 s sont maintenant prêtes avant celles de Jellyfin (0,44-0,49 s contre 0,49-0,50 s), avec le nouvel AAC et `-threads:a`. Le premier segment arrive en 0,13 s contre 0,45-0,69 s.
- **Températures** : Tctl monte à 90-91 °C pour les trois serveurs sur le processeur seul, et reste sous 65 °C sur la RTX et sous 48 °C sur la Radeon pour L'Odyssée.

### Les tons dans l'unité de libplacebo (2026-11-30, nuit)

Travail d'un agent, revu et mesuré de nouveau ici. Sur Interstellar à 70 s, notre courbe était derrière celle de Jellyfin face à libplacebo (33,0 dB contre 37,6). **Le pic mesuré n'y est pour rien** : notre filtre trouve 311 nits, libplacebo presque autant, et ni le lissage ni le centile ne changent le résultat. **La cause est l'unité de la courbe** : libplacebo évalue Hable en unités de 203 nits (le blanc de référence de BT.2408), nous en unités de 100 nits, comme `zscale npl=100`. À pic égal, notre image sortait plus claire. Le plancher de 300 nits cachait cet écart dans les scènes dont le pic est plus bas (Forrest).

**La correction :**
- avec `dynamic=1`, la table PQ est mise à l'échelle une fois au démarrage, et le blanc vaut `hable(pic / 203)` : aucune opération de plus par pixel ;
- `min_peak` passe de 300 à 225 nits : à 220, Forrest 110 s et 118 s perdent 0,1 à 0,2 dB ; 225 ne fait perdre aucune scène ;
- le HLG garde son unité de 100 nits, et le pic fixe (sans `dynamic`) ne change pas au bit près.

Elle est dans les trois filtres : processeur, CUDA et Vulkan. Sur la carte, le shader reçoit l'échelle de la PQ par une constante poussée.

16 scènes de 8 s, banc `~/cmp/tons-agent` sur le N100 : libplacebo 7 par Vulkan, Hable, `contrast_recovery=0`, `gamut_mode=clip`, sa propre détection du pic. Chaque case : PSNR Y face à libplacebo (calculé sur l'erreur moyenne des 8 s) · luminance moyenne · pic médian. Les chiffres « après » sont refaits ici avec le FFmpeg de production (`ffmpeg.sh`) et retombent sur ceux de l'agent :

| Scène | Avant | **Après** | Jellyfin `tonemapx` | Luminance de libplacebo |
|---|---|---|---|---|
| Forrest 10 s | 45,03 · 77,4 · 300 | **48,85** · 76,0 · 225 | 35,69 · 72,5 | 76,4 |
| Forrest 30 s | 47,13 · 65,6 · 300 | **49,30** · 64,6 · 225 | 36,71 · 61,7 | 64,9 |
| Forrest 55 s | 43,95 · 91,1 · 300 | **50,95** · 89,6 · 225 | 34,95 · 85,4 | 89,7 |
| Forrest 80 s | 45,64 · 75,5 · 300 | **51,28** · 74,1 · 225 | 35,91 · 70,8 | 74,5 |
| Forrest 110 s (sombre) | 47,35 · 51,8 · 300 | **47,98** · 51,2 · 225 | 38,80 · 49,2 | 51,4 |
| Forrest 118 s (sombre) | 47,07 · 57,7 · 300 | **47,37** · 57,0 · 225 | 37,56 · 54,6 | 57,3 |
| Interstellar 3 s | 38,19 · 70,8 · 300 | **41,73** · 70,1 · 225 | 32,07 · 67,0 | 71,0 |
| Interstellar 15 s | 36,49 · 76,0 · 300 | **49,36** · 73,5 · 274 | 34,35 · 71,9 | 73,6 |
| Interstellar 35 s | 38,93 · 70,4 · 300 | **42,63** · 70,0 · 225 | 33,44 · 66,7 | 69,5 |
| Interstellar 50 s | 39,35 · 70,4 · 300 | **39,93** · 69,8 · 225 | 33,20 · 66,6 | 69,8 |
| **Interstellar 70 s** | 33,01 · 76,1 · 311 | **50,40** · 72,0 · 311 | 37,56 · 72,4 | 72,0 |
| Interstellar 100 s (clair) | 36,30 · 88,2 · 300 | **47,09** · 86,1 · 256 | 32,59 · 83,5 | 86,4 |
| Interstellar 110 s (clair) | 37,37 · 91,1 · 300 | **38,75** · 91,1 · 226 | 31,22 · 86,3 | 90,5 |
| L'Odyssée 20 s (sombre) | 48,60 · 41,0 · 300 | **49,14** · 40,3 · 225 | 40,53 · 38,9 | 40,7 |
| L'Odyssée 60 s | 46,98 · 57,8 · 300 | **50,47** · 56,7 · 225 | 38,45 · 54,3 | 57,0 |
| L'Odyssée 100 s | 44,67 · 81,7 · 300 | **51,54** · 80,2 · 225 | 35,92 · 76,6 | 80,4 |

**Le bilan :**
- aucune scène ne perd : le plus petit gain est de 0,3 dB ;
- nous sommes devant le `tonemapx` de Jellyfin (son filtre processeur) partout, de 6,7 dB (Interstellar 50 s) à 16,0 dB (Forrest 55 s) ;
- la luminance moyenne tombe à 1,1 niveau de celle de libplacebo, au plus.

**Ce qui reste :** Interstellar 50 s et 110 s restent vers 39 dB sur l'erreur moyenne : quelques images y tombent à 31-35 dB (42,5 et 44,5 dB en moyenne des images, plus bas). Probablement parce que libplacebo applique la courbe à la luminance, et nous à la composante la plus forte, et aussi à cause de la gamme de couleurs.

**Le filtre CUDA** (RTX 3050 du portable) suit le filtre processeur à 3 niveaux près sur une rampe de gris, avec `dynamic=1` comme avec un pic fixe. C'était déjà le cas avant la correction.

**Un écart de couleurs qui venait de la mesure, pas des filtres.** Sur des images unies 1080p (codes 10 bits Y/U/V, `peak=1000`), avec `hwdownload,format=nv12,format=yuv420p` après le filtre pour carte :

| Entrée Y/U/V | Processeur | CUDA (RTX) | Vulkan (N100) |
|---|---|---|---|
| 502/512/600 | 95/137/210 | 111/127/208 | 111/127/208 |
| 502/600/512 | 110/190/121 | 114/190/117 | 114/190/117 |
| 502/512/707 (rouge très saturé) | 66/127/238 | 86/114/236 | — |

- Un calcul indépendant en double précision, fait à partir des formules, retombe sur les valeurs du processeur. Sur le gris neutre, les trois concordent à 1 ou 2 près ; l'écart grandit avec la saturation.
- **La cause** (trouvée par un agent) : la NV12 que le filtre Vulkan écrit vaut exactement 95/137/210, comme le processeur, sur Intel comme sur lavapipe. Les filtres pour carte ne déclarent que leur format de pixels (`FILTER_SINGLE_PIXFMT`). Leur lien de sortie garde donc l'espace de couleur de l'entrée (`bt2020nc`), alors que les images sont étiquetées BT.709. La conversion logicielle qui suit (`auto_scale`) passe alors de BT.709 à BT.2020 et fausse les couleurs. Le filtre processeur, lui, déclare BT.709 et la plage limitée.
- **Les images servies n'étaient pas touchées.** Dans le serveur, le filtre pour carte va directement à l'encodeur, sans conversion. La sortie réelle est étiquetée `bt709/bt709/bt709/tv`, sur la RTX (NVENC), sur le N100 (`h264_vaapi`, avec ou sans copie) et sur le processeur. Seuls nos bancs, qui convertissent par logiciel après le filtre (`ev.sh`, `tonecheck.sh`), étaient faussés.
- **Le correctif** : les filtres Vulkan et CUDA déclarent maintenant leur sortie en BT.709 et en plage limitée (`query_formats`), comme le filtre processeur. Avec la même conversion après `hwdownload`, ils rendent alors exactement les valeurs du processeur : sur 7 couleurs unies pour Vulkan (Intel et lavapipe), sur les 3 lignes du tableau et le gris pour CUDA. La durée de la chaîne du serveur ne change pas :
  - N100, Forrest 60 s, `h264_vaapi` basse consommation : 8,58 à 8,69 s avant, 8,58 à 8,61 s après ;
  - RTX, Interstellar 30 s : 2,48 à 2,51 s avant, 2,47 à 2,52 s après.

**Vulkan face à libplacebo, les 16 scènes** (`tonecheck.sh`, PSNR Y). Trois versions du filtre Vulkan sont mesurées :
- avant, avec le défaut des étiquettes ;
- A, le correctif seul : unité de 100 nits, plancher de 300 ;
- B, le correctif avec le changement d'unité, ce qui est livré.

Le filtre processeur est le même dans les trois constructions.

| Scène | Processeur | Vulkan avant | Vulkan A | **Vulkan B** |
|---|---|---|---|---|
| Forrest 10 s | 48,86 | 41,70 | 45,03 | **48,86** |
| Forrest 30 s | 49,46 | 43,57 | 47,31 | **49,47** |
| Forrest 55 s | 51,12 | 43,31 | 43,96 | **51,13** |
| Forrest 80 s | 51,36 | 41,84 | 45,70 | **51,36** |
| Forrest 110 s | 48,00 | 41,49 | 47,38 | **48,00** |
| Forrest 118 s | 47,50 | 40,35 | 47,10 | **47,50** |
| Interstellar 3 s | 42,38 | 38,18 | 39,49 | **42,38** |
| Interstellar 15 s | 49,41 | 41,35 | 36,55 | **49,40** |
| Interstellar 35 s | 43,48 | 41,99 | 40,45 | **43,48** |
| Interstellar 50 s | 42,46 | 39,58 | 39,91 | **42,46** |
| Interstellar 70 s | 50,40 | 43,19 | 33,02 | **50,39** |
| Interstellar 100 s | 47,82 | 37,82 | 37,17 | **47,82** |
| Interstellar 110 s | 44,53 | 37,78 | 38,20 | **44,53** |
| L'Odyssée 20 s | 50,37 | 40,96 | 49,21 | **50,37** |
| L'Odyssée 60 s | 50,54 | 42,98 | 47,00 | **50,54** |
| L'Odyssée 100 s | 51,70 | 43,75 | 44,74 | **51,70** |

Vulkan B rend l'image du processeur à 0,01 dB près sur chaque scène, avec la même luminance moyenne et les mêmes pics. Ce tableau donne la moyenne des PSNR de chaque image, comme FFmpeg l'affiche. Le tableau plus haut donne le PSNR de l'erreur moyenne, plus sévère quand quelques images s'écartent : même construction, mêmes images (les sorties « après » et « processeur » sont identiques, `~/cmp/tons-agent/data/*/ev`), seul le calcul change. L'écart est faible sauf sur Interstellar 50 s (39,93 contre 42,46) et 110 s (38,75 contre 44,53), où certaines images tombent à 31-35 dB. Comptée ainsi, notre avance sur Jellyfin va de 9,1 dB (Interstellar 50 s) à 16,2 dB (Forrest 55 s). Le HLG et le Dolby Vision 5 n'ont été mesurés ni sur Vulkan ni sur CUDA.

**Les 39,6 dB du tableau du 28-11** (Vulkan face au processeur, après encodage) n'ont pas été retrouvés. La même mesure refaite (Forrest 30 s, `h264_vaapi` basse consommation à 12 Mb/s, avec et sans copie) donne 46,80 dB en Y (U 52,55, V 52,25), avant comme après le correctif, au bit près. Ce chiffre est limité par la comparaison de deux encodages matériels, pas par les filtres : avant encodage, Vulkan et processeur sont identiques (ci-dessus).

### Pixel 6 : les tampons du décodeur MFC, et Jellyfin sans son enveloppe (2026-11-30, nuit)

Travail d'un agent, sur le FFmpeg déployé (`/opt/protoflix-test`, 9.1-protoflix). Chaque commande est lancée seule, sur 30 s, en alternance, médiane de 3. Avant chaque passe, l'agent vérifiait que ni Jellyfin, ni une lecture, ni un autre essai ne tournait. Le Pixel est resté chaud pendant la seconde moitié des séries : 70 à 80 °C au départ, à cause d'un autre agent.

**Les tampons de capture du décodeur.** FFmpeg réserve 20 tampons de capture pour `hevc_v4l2m2m`. Chacun garde une image décodée entière : 25 Mo en 4K P010, 12 Mo en 8 bits. Avec la commande du serveur, son compris (durée · processeur · mémoire de pointe) :

| Extrait | 20 tampons (avant) | 10 tampons | 8 tampons |
|---|---|---|---|
| Interstellar 4K HDR10 | 7,79 s · 13,3 s · 662 Mo | 7,67 s · 13,3 s · **424 Mo** | 7,62 s · 13,3 s · 377 Mo |
| Heart 4K SDR | 6,54 s · 8,49 s · 320 Mo | 6,55 s · 8,52 s · **232 Mo** | 6,55 s · 8,51 s · 214 Mo |
| Forrest 4K HDR10 | 5,92 s · 4,16 s · 498 Mo | — | 5,82 s · 3,86 s · 285 Mo |
| L'Odyssée 4K HDR10 | 6,37 s · 5,33 s · 663 Mo | — | 6,35 s · 5,51 s · 376 Mo |
| L'Odyssée 4K DV 8.1 | 7,31 s · 10,7 s · 662 Mo | 7,26 s · 10,7 s · **425 Mo** | 7,20 s · 10,6 s · 377 Mo |

- **La mémoire est vraiment rendue.** Ces tampons ne comptent presque pas dans le cgroup, mais `MemAvailable` baisse d'autant : Interstellar prend 679 Mo à 20 tampons, 414 Mo à 10, 357 Mo à 8. Les températures ne changent pas.
- **Le démarrage gagne 50 à 200 ms.** Mesuré avec le vrai serveur et un client HLS, binaire déployé contre `main` avec 8 tampons, premier segment puis saut :
  - Interstellar : 0,71 → 0,70 s, et 1,11 → 0,89 s ;
  - Heart : 0,65 → 0,55 s, et 0,93 → 0,87 s ;
  - L'Odyssée : 0,76 → 0,61 s, et 1,92 → 1,71 s ;
  - Dolby Vision : 0,77 → 0,56 s, et 1,16 → 1,02 s.

  Le binaire de `main` est plus récent que celui déployé : tout l'écart ne vient pas forcément des tampons.
- **Même image** : les 720 images décodées puis passées au G2D (`framemd5`) sont identiques à 20, 8 et 6 tampons, sur les 5 extraits 4K.
- **Les limites** :
  - à 4 tampons, le HEVC bloque ;
  - à 6, Heart et Forrest ralentissent (6,81 s contre 5,91 s) ;
  - en H.264 (Parfaits 1080p, 5 références), 6 et 8 bloquent dès le départ, alors que 12 et 16 passent ;
  - en 4K HEVC, 8 et 10 passent 50 départs sur 50 chacun, plus 36 lectures dans le serveur.
- **Ce que fait le serveur** (`gs101DecodeBuffers`, `hardware.go`) : **10 tampons**, seulement pour du HEVC au-dessus de 1080p sur le MFC. Les niveaux HEVC limitent une image 4K à 6 références, et nos films en gardent 5. Tout le reste ne change pas : H.264, images plus petites, taille inconnue (un plan enregistré avant ce changement), et les autres machines.

**Jellyfin sans son enveloppe.** Les commandes « avant » de l'enveloppe modifiée de l'utilisateur ont été lancées avec le FFmpeg de Jellyfin, sans la réécriture : décodage, mise à l'échelle et tons sur le processeur (`tonemapx`), encodage au MFC, son en stéréo 256k. L'agent a aussi lancé le réglage par défaut de Jellyfin, sans accélération (libx264 `veryfast`, CRF 23)  ; ses options x264 viennent du souvenir qu'a l'agent du code de Jellyfin, non vérifié. Durée · processeur · mémoire (vitesse) :

| Extrait (30 s) | ProtoFlix | Jellyfin en V4L2 | Jellyfin sans accélération |
|---|---|---|---|
| Interstellar | 7,7 s · 13,5 s · 662 Mo (3,9×) | 40,5 s · 201 s · 721 Mo (0,74×) | 53,2 s · 280 s · 933 Mo (0,56×) |
| Heart | 6,6 s · 8,6 s · 320 Mo (4,5×) | 36,2 s · 230 s · 394 Mo (0,83×) | 45,7 s · 307 s · 549 Mo (0,66×) |
| Forrest | 6,0 s · 4,1 s · 498 Mo (5,0×) | 42,5 s · 204 s · 577 Mo (0,71×) | 52,3 s · 289 s · 733 Mo (0,57×) |
| L'Odyssée HDR10 | 6,5 s · 5,4 s · 663 Mo (4,6×) | 62,5 s · 345 s · 592 Mo (0,48×) | 82,9 s · 564 s · 825 Mo (0,36×) |
| L'Odyssée DV 8.1 | 7,4 s · 10,6 s · 662 Mo (4,1×) | 59,0 s · 313 s · 746 Mo (0,51×) | 79,4 s · 502 s · 975 Mo (0,38×) |
| Parfaits (son seul) | 3,0 s · 3,9 s · 38 Mo (10×) | 1,07 s · 1,9 s · 46 Mo (28×) | idem |

Un Jellyfin normal ne tient le temps réel sur aucune 4K du Pixel : il plafonne entre 0,36× et 0,83×. Il monte à 92-94 °C, et ses petits cœurs sont bridés à 0,30-0,40 GHz. ProtoFlix monte à 81-91 °C. Les colonnes ProtoFlix ont encore les 20 tampons. Sur Parfaits, l'AAC fait presque tout le temps : le démultiplexage et le remux prennent 0,19 s, le décodage AC3 0,04 s de plus. Avec l'AAC en NEON (`/root/pf-chk`), ces 2,97 s tombent à **1,19 s**, pour le même processeur.

**L'AAC NEON dans la construction de production** (`ffmpeg.sh` arm64, `/root/pf-chk`), 30 s de 5.1 à 640 kb/s, médiane de 3 : 1,72 s (1,91 s de processeur) sur un fil, **1,34 s** (3,52 s de processeur) en fils automatiques. Les deux sorties ont le même MD5, à chaque passe.

**Autres pistes, mesurées seulement** :
- **Sur la chaîne MFC**, limiter aux gros cœurs (4-7) garde la durée (7,70 contre 7,72 s) et économise 10 % de processeur. Les petits cœurs seuls sont 2,2 fois plus lents. `-filter_threads 1` n'a pas d'effet.
- **Sur la chaîne logicielle** (Parfaits 1080p vers 720p), limiter aux gros cœurs donne 21,9 s contre 22,3 s, et **35 % de processeur en moins** (81 s contre 125 s). Vérifié depuis : x264 n'y gagne pas (plus lent et plus chaud à plusieurs), voir « Pixel 6 : limiter FFmpeg aux gros cœurs ».
- **Le serveur Go** coûte environ 3 % d'un cœur pendant une lecture, et 54 à 79 Mo. Il ajoute 0,11 à 0,38 s au premier segment par rapport à FFmpeg seul, sans cause trouvée.

**Écartés** :
- `-core_only 1` pour le DTS-HD : il perd la partie sans perte, donc le son change ;
- `-noaccurate_seek` : il déplace le point de départ ;
- moins de fils pour x264 ;
- moins de tampons de sortie au décodeur, ou de capture à l'encodeur : presque rien.

### Pixel 6 : le FFmpeg de la nuit déployé (2026-11-30, 09:23)

`deploy/package/ffmpeg.sh` arm64 depuis main (clé de cache `32317056fc5b39e7`), posé dans `/opt/protoflix-test/ffmpeg` avec le serveur main 15cbe3e1 (10 tampons MFC). L'ancien dossier (9.1 du 2026-11-28) est gardé en `ffmpeg.avant-dep30`. Personne ne regardait. Essais sur le Pixel, ancien et nouveau en alternance, processeur à 43-62 °C :

- **Même image** : décodage de Heart 4K (3 s à 2 min), par le MFC comme par le processeur, `framemd5` identiques entre les deux FFmpeg.
- **Même son, 2,5 fois plus vite** : Parfaits, 30 s de 5.1 en AAC 640 kb/s, même MD5. L'ancien met 2,98 à 3,01 s, le nouveau **1,17 à 1,25 s** (trois passes chacun).
- **La chaîne MFC** avec `-num_capture_buffers 10` (Heart 4K, 10 s, G2D vers 1080p, encodage MFC) passe sous le compte `protoflix-media` en 2,79 s.

### Le portable : pourquoi nos 30 s arrivent après celles de Jellyfin sur la RTX (2026-11-30)

Travail d'un agent. Ryzen 5 5600H, RTX 3050 4 Go (pilote 595.84), Ubuntu live. Notre FFmpeg (`ff-aac2`, 9.1-protoflix). Les deux extraits de L'Odyssée (HEVC 10 bits, 3840×2160, 23,976 im/s), avec la commande relevée dans le serveur de `main` (21:42) :
- HDR10 : 12 Mb/s, donc `p3` ; son AAC copié ;
- Dolby Vision 8.1 : 6,4 Mb/s, donc `p4` ; E-AC-3 converti en AAC 5.1 à 640 kb/s.

FFmpeg est lancé seul, hors du serveur, avec l'extrait en descripteur 3 comme dans le serveur, et sa sortie HLS dans `/tmp`. Le chronomètre s'arrête quand la liste annonce 30 s. Médiane de 3 passes en alternance, le premier passage jeté, 1 s entre deux passes. Avant chaque passe, aucun autre travail sur la carte (`nvidia-smi`, `ps`). Scripts : `/opt/pf/rtx30` sur le portable.

**L'écart vient de la mesure.** Le banc compte les 30 s à partir du premier segment reçu. Le nôtre arrive deux fois plus tôt. Depuis la demande (premier segment + 30 s), avec les chiffres du banc (« Le portable avec L'Odyssée, tous les chemins ») :

| Extrait | ProtoFlix | Jellyfin |
|---|---|---|
| HDR10 | **2,31-2,34 s** | 2,34-2,36 s |
| Dolby Vision 8.1 | **2,45-2,46 s** | 2,50-2,51 s |

Le spectateur a ses 30 s aussi tôt en HDR10, et 2 % plus tôt en Dolby Vision.

**Où passe le temps** (30 s, `-f null`, sans le son, étapes ajoutées une à une) :

| Étape | HDR10 | Dolby Vision |
|---|---|---|
| Décodage NVDEC seul | 2,02 s | 2,09 s |
| + réduction Lanczos | 2,14 s | 2,25 s |
| … bilinéaire au lieu de Lanczos (repère) | 2,03 s | 2,10 s |
| + nos tons, pic de chaque scène | 2,17 s | 2,28 s |
| … pic fixe | 2,17 s | 2,29 s |
| + NVENC (`p3` · `p4`) | 2,32 s | 2,46 s |
| Décodage par le FFmpeg de Jellyfin | 2,03 s | 2,10 s |

- **Le décodage 4K fait 85 à 87 % du temps.** Celui de Jellyfin va à la même vitesse.
- Le Lanczos coûte 0,12 à 0,16 s, et NVENC 0,15 à 0,18 s. Le pic de chaque scène ne coûte rien.
- La carte n'est jamais pleine : NVDEC 63 à 77 %, calcul 52 à 64 %.

**Ce qui ne coûte rien** (commande du serveur, HLS, 30 s annoncées ; HDR10 · Dolby Vision) :

| Essai | Premier segment | 30 s |
|---|---|---|
| Commande du serveur | 0,31 · 0,35 s | 2,17-2,18 · 2,31-2,33 s |
| Sans `-readrate` | 0,31 · 0,35 s | 2,18 · 2,32 s |
| Dolby Vision sans le son | · 0,35 s | · 2,32 s |
| Dolby Vision, fils du son automatiques | · 0,35 s | · 2,32 s (processeur 3,3 s au lieu de 1,9) |
| Confinée par le lanceur, cache CUDA copié | 0,33 · 0,36 s | 2,20 · 2,35 s |
| États de veille du processeur coupés (`/dev/cpu_dma_latency` à 0) | 0,34 · 0,38 s | 2,19 · 2,36 s |

**Le serveur n'ajoute rien.** À travers le vrai serveur, FFmpeg démarre 33 ms après la demande. Le premier segment est écrit à 0,44 · 0,48 s, et le client a ses 30 s à 2,34 · 2,50 s. Ce sont les chiffres de FFmpeg seul quand la carte a reposé 8 s avant, comme dans le banc : premier segment 0,43 · 0,47 s, 30 s à 2,31 · 2,45 s. **Une carte au repos coûte 0,10 à 0,12 s** (5 %) : elle est éveillée, mais ses horloges sont basses. Jellyfin paie la même chose.

**Les fils du décodeur** (médiane de 4, 30 s avec le son ; durée · mémoire de la carte, à 25 Mo près) :

| Extrait | 1 fil (le serveur) | 2 fils | 3 fils |
|---|---|---|---|
| Odyssée HDR10 (`p3`) | 2,20 s · 612 Mo | 2,16 s · 598 Mo | **2,10 s** · 622 Mo |
| Odyssée Dolby Vision (`p4`) | 2,34 s · 666 Mo | 2,34 s · 694 Mo | 2,33 s · 740 Mo |
| Heart 4K SDR | 1,74 s · 367 Mo | 1,75 s · 367 Mo | 1,73 s · 377 Mo |
| Interstellar 4K HDR10 | 2,45 s · 666 Mo | 2,46 s · 718 Mo | 2,46 s · 746 Mo |
| Forrest 4K HDR10 | 1,95 s · 579 Mo | 1,96 s · 619 Mo | 1,97 s · 643 Mo |

Les paquets H.264 sont les mêmes à l'octet avec 1, 2 ou 3 fils (`framemd5` des 720 paquets). Seule L'Odyssée HDR10 gagne (2 à 4,5 %). Partout ailleurs, rien, et jusqu'à 80 Mo de carte en plus. Or la mémoire de la carte fixe le nombre de spectateurs : le serveur garde un fil.

**Essayés et écartés :**
- `-hwaccel_flags +unsafe_output` : 2,12 · 2,28 s (2 à 3 % de moins), mais 862 · 910 Mo de carte, 250 Mo de plus par conversion.
- `scale_cuda` bicubique : 2,07 · 2,20 s (5 à 6 % de moins). Mais il ne prend que 4 points, contre 12 pour le Lanczos, et l'image s'éloigne de la référence. Face à un spline36 du processeur (`zscale`), nos tons après chacun, 10 s à trois endroits : PSNR Y de 50,0 à 55,2 dB contre 55,4 à 58,2 dB en HDR10, et de 50,9 à 53,6 dB contre 54,8 à 56,4 dB en Dolby Vision. SSIM Y : 0,9958 à 0,9975 contre 0,9975 à 0,9986. C'est une perte.

**Retenu : aucun changement.** Nos 30 s ne sont pas plus tardives : le banc les compte à partir de notre premier segment, qui arrive deux fois plus tôt. FFmpeg seul est limité par le décodage 4K. Le Lanczos et NVENC coûtent chacun 5 à 7 %, et ce sont nos choix d'image.

**Les flux CUDA séparés, mesurés (2026-11-30) :** Travail d'un agent. Même portable : Ryzen 5 5600H, RTX 3050 4 Go (pilote 595.84), Ubuntu live. Les deux extraits de L'Odyssée, la commande du serveur (HLS, 30 s annoncées). Médiane de 4 passes en alternance, le premier passage jeté. Avant chaque passe, aucun autre travail sur la carte. Un FFmpeg construit depuis `HEAD` (cc07193c) avec un patch d'essai : chaque variante s'allume par une variable d'environnement. Sans variable, c'est le code de FFmpeg. Scripts : `/opt/pf/cs` sur le portable.

**La piste vient de la lecture, pas de la mesure.** Dans FFmpeg 9.1, `hwcontext_cuda` laisse bien `stream` à NULL. Le décodeur (`nvdec.c`), `scale_cuda`, nos tons et NVENC passent donc tous sur le flux par défaut. Mais NVDEC et NVENC sont des blocs à part : leur travail ne suit pas ce flux. Sur le flux ne passent que la mise à plat de l'image décodée, sa copie, et nos deux noyaux. Ils dépendent l'un de l'autre, image par image.

| Essai (HDR10 `p3` · Dolby Vision `p4`) | Premier segment | 30 s | Mémoire de la carte |
|---|---|---|---|
| Flux par défaut (FFmpeg) | 0,31 · 0,36 s | 2,20 · 2,35 s | 598 · 666 Mo |
| Un flux créé par carte | 0,31 · 0,35 s | 2,20 · 2,35 s | 598 · 666 Mo |
| Un flux créé, non bloquant | 0,31 · 0,35 s | 2,20 · 2,34 s | 622 · 666 Mo |
| Un flux à part pour le décodeur, attendu avant de passer l'image | 0,33 · 0,36 s | **2,52 · 2,39 s** | 598 · 662 Mo |
| … et les filtres qui attendent leur flux (seul montage sûr) | 0,33 · 0,36 s | 2,51 · 2,39 s | 622 · 710 Mo |
| … et le flux non bloquant pour le reste | 0,32 · 0,35 s | 2,52 · 2,39 s | 622 · 710 Mo |

- Les paquets H.264 sont les mêmes à l'octet dans les six cas (`framemd5` des 720 paquets).
- **Un seul flux, bloquant ou non, ne change rien.** Trois conversions à la fois, 60 s chacune : 11,9 · 13,2 s avec le flux par défaut comme avec le flux non bloquant, et la même mémoire (1 800 · 2 000 Mo).
- **Des flux séparés coûtent 14 % en HDR10 et 2 % en Dolby Vision.** Pour séparer les flux, le décodeur doit attendre sa copie avant de passer l'image. Avec un seul flux, cette copie part sans attente et se fait pendant le décodage suivant.
- Rien d'autre à enlever : `scale_cuda` n'attend la carte qu'au changement de taille. Nos tons l'attendent à chaque image pour lire la mesure du pic, mais le pic fixe va aussi vite (plus haut).

**Retenu : aucun changement, pas de patch.** La carte n'est pas pleine parce que le décodage 4K attend le décodeur de NVDEC, pas parce que les flux se suivent.

Note : les images de `HEAD` ne sont plus celles de `ff-aac2` (les tons ont changé à bbdcfd8f et cc07193c). Les chiffres ci-dessus se comparent entre eux, pas à ceux de `ff-aac2`.

**Pourquoi Jellyfin a ses 30 s plus tôt sur Interstellar et Forrest** (commandes relevées dans son journal, `/opt/pf/jf-rtx-*.cmd`, face aux nôtres, `/opt/pf/pf-rtx-*.cmd`) :

| | Jellyfin 12.4 | ProtoFlix |
|---|---|---|
| Réglage NVENC | `p1`, le plus rapide | `p4` |
| Réduction | `scale_cuda` par défaut, bilinéaire | `scale_cuda` Lanczos (0,12 à 0,16 s sur 30 s) |
| Tons | `tonemap_cuda` bt2390, pic fixe à 100 | `tonemap_protoflix_cuda`, pic de chaque scène |
| Débit (Interstellar · Forrest) | 8,8 · 8,4 Mb/s | 5,4 · 3,5 Mb/s |
| Son (Interstellar) | `libfdk_aac` 5.1 | AAC 5.1 à 640 kb/s |

Jellyfin choisit des réglages plus rapides pour l'image : l'encodeur au plus vite, une réduction bilinéaire, des tons fixes. Il envoie en revanche plus de débit. Les tons sont mesurés en partie (section « Les tons dans l'unité de libplacebo ») : notre filtre CUDA suit notre filtre processeur, qui est 6,7 à 16,0 dB plus près de libplacebo que le `tonemapx` de Jellyfin, son filtre processeur. Son `tonemap_cuda` n'a pas été mesuré face à libplacebo. La qualité d'ensemble de ces deux extraits sur la RTX n'est pas mesurée en VMAF (pas de VMAF sur le portable).

### 30 s depuis la demande (premier segment + 30 s), toutes les machines (2026-11-30)

Le banc (`bench/banc_portable.py`) donne deux temps :
- **premier :** de la demande à la fin du premier segment ;
- **t30 (« 30 s prêtes ») :** les 30 premières secondes, comptées **à partir du premier segment reçu**.

Le spectateur, lui, attend la somme. Chaque case ci-dessous est donc **premier + t30, calculé passe par passe**, puis la plage sur les passes (min-max). Ce n'est ni une somme de médianes, ni une somme de plages. Deux passes par case, sauf mention. Les deux temps sont arrondis au centième dans les fichiers : la somme est juste à 0,01 s près.

Les fichiers bruts sont des lignes JSON de `banc_portable.py`, une par extrait. Sur le portable, dans `/opt/pf` ; sur le N100, dans `~/cmp`.

#### Le portable (Ryzen 5 5600H, RTX 3050, Radeon Vega)

**L'Odyssée, tous les chemins** (`/opt/pf/resultats-ody.jsonl`, essais `ody-cpu|rtx|amd-1|2`, section « Le portable avec L'Odyssée, tous les chemins (2026-11-30, nuit) »). Le serveur de `main` de 21:42, Jellyfin 12.4, Emby 4.10 sur le processeur seul.

| Chemin, extrait | ProtoFlix | Jellyfin | Emby |
|---|---|---|---|
| Processeur, Parfaits (son seul) | **0,57-0,62 s** | 0,94-1,19 s | 1,19-1,42 s |
| Processeur, Heart 4K SDR | 10,05 | 8,34-8,66 | **7,55-7,56** |
| Processeur, Interstellar 4K HDR10 | 11,61-11,83 | 11,87-12,06 | **9,57-9,63** |
| Processeur, Forrest 4K HDR10 | 9,59-9,76 | 9,69-10,07 | **7,59-7,65** |
| Processeur, Odyssée HDR10 | 15,26-15,43 | 14,32-14,43 | **11,25-11,43** |
| Processeur, Odyssée DV 8.1 | 14,81-14,87 | 13,95-13,99 | **11,02-11,18** |
| RTX, Parfaits | **0,57-0,58** | 1,05-1,26 | — |
| RTX, Heart | **1,68-1,74** | 1,80-1,85 | — |
| RTX, Interstellar | 2,41-2,42 | **2,19-2,22** | — |
| RTX, Forrest | 1,91-1,96 | **1,73-1,74** | — |
| RTX, Odyssée HDR10 | **2,31-2,34** | 2,34-2,36 | — |
| RTX, Odyssée DV 8.1 | **2,45-2,46** | 2,50-2,51 | — |
| Radeon, Parfaits | **0,57-0,62** | 1,05-1,27 | — |
| Radeon, Heart · Interstellar · Forrest | 5,16-5,27 · 7,44-7,46 · 5,66-5,68 | erreur 500 | — |
| Radeon, Odyssée HDR10 · DV | 7,24-7,25 · 7,39 | erreur 500 | — |

- **Sur le processeur,** nous rattrapons Jellyfin sur Interstellar et Forrest : à égalité ou un peu devant. Il reste devant sur Heart (nous mettons 16 à 20 % de plus) et sur L'Odyssée (6 à 8 % de plus), en encodant deux fois moins de débit (CRF 23, contre CRF 15 plafonné chez nous). Emby a ses 30 s de 17 à 27 % plus tôt que nous sur toutes les 4K : il ne mappe pas les tons HDR et envoie deux fois moins de débit.
- **Sur la RTX,** nous sommes devant sur Heart et L'Odyssée, et derrière sur Interstellar (9 à 10 % de plus) et Forrest (10 à 13 % de plus).
- **Le son seul (Parfaits)** est prêt 1,5 à 2 fois plus tôt que chez Jellyfin, sur les trois chemins.

**Tout ce que coûte une lecture** (`/opt/pf/resultats-tout.jsonl`, essais `tout-*`, section « Tout ce que coûte une lecture, sur le portable (2026-11-29) ») :

| Chemin, extrait | ProtoFlix | Jellyfin | Emby |
|---|---|---|---|
| Processeur, Parfaits | **0,84-0,86 s** | 1,06-1,27 s | 1,19-1,48 s |
| Processeur, Heart | 10,66-10,77 | 8,63-9,08 | **7,59** |
| Processeur, Interstellar | 12,94-13,09 | 12,71-12,82 | **9,64-9,70** |
| Processeur, Forrest | 10,05-10,57 | 10,10-10,16 | **7,73-7,85** |
| RTX, Parfaits · Heart | **0,84-0,85 · 1,72-1,73** | 1,04-1,27 · 1,81-1,85 | — |
| RTX, Interstellar · Forrest | 2,47 · 2,00-2,01 | **2,20-2,22 · 1,73-1,83** | — |
| Radeon, Parfaits | **0,90-0,91** | 1,05-1,27 | — |
| Radeon, Heart · Interstellar · Forrest | 5,20-5,21 · 7,59-7,63 · 5,76-5,81 | erreur 500 | — |

**Le portable sur ses cartes** (`/opt/pf/resultats-cartes.jsonl`, essais `cartes-*`, section « Le portable sur ses cartes, face à Jellyfin (2026-11-29) ») :

| Chemin, extrait | ProtoFlix | Jellyfin |
|---|---|---|
| RTX, Parfaits | **0,85-0,86 s** | 1,05-1,27 s |
| RTX, Heart (carte réveillée pendant la mesure) | 3,31-3,32 | 3,32-3,35 |
| RTX, Interstellar | 2,44 | **2,20-2,22** |
| RTX, Forrest | 2,01 | **1,73** |
| Radeon, Parfaits | **0,85** | 1,05-1,27 |
| Radeon, Heart · Interstellar · Forrest | 5,22 · 7,57-7,60 · 5,74-5,78 | erreur 500 |

Sur Heart, les deux serveurs paient le réveil de la carte : ils sont à égalité.

**La 0.1.0 sur le processeur seul** (`/opt/pf/resultats-010.jsonl`, essais `rel010-cpu-*`, section « Le portable sur le processeur seul : la 0.1.0 face à Jellyfin et Emby (2026-11-29) ») :

| Extrait | ProtoFlix 0.1.0 | Jellyfin | Emby |
|---|---|---|---|
| Parfaits | 1,37 s | **0,95-1,19 s** | 1,19-1,43 s |
| Heart | 11,13-11,21 | 8,16-8,20 | **7,32** |
| Interstellar | 13,27-13,28 | 11,54-11,59 | **9,22-9,28** |
| Forrest | 10,95-11,02 | 9,17-9,41 | **7,16-7,33** |

**ProtoFlix seul, les étapes du 2026-11-29** (même fichier, processeur seul ; aucun autre serveur dans ces essais). De gauche à droite : x264 sur 12 fils (`fils`, tableau « 12 fils ») ; Fraunhofer (`fdk`, colonne « Fraunhofer ») ; AAC accéléré (`aac`, colonne « avant » de « Les deux changements dans le serveur ») ; fils bornés et guet à 5 ms (`tick`, colonne « après » du même tableau) ; départ de l'image clé (`cle`) ; ancienne conversion finie en arrière-plan (`nett`, trois passes) :

| Extrait | `fils` | `fdk` | `aac` | `tick` | `cle` | `nett` |
|---|---|---|---|---|---|---|
| Parfaits | 1,37 s | 0,85-0,87 | 0,85-0,86 | 0,84-0,85 | 0,86-0,91 | 0,85-0,90 |
| Heart | 10,69-10,70 | 10,61-10,76 | 10,83-10,86 | 10,47-10,48 | 10,49-10,65 | 10,41-10,54 |
| Interstellar | 12,39-12,52 | 12,13-12,37 | 12,65-13,04 | 12,22-12,28 | 12,21-12,46 | 12,19-12,49 |
| Forrest | 10,15-10,21 | 10,00-10,15 | 10,32-10,35 | 9,96-9,97 | 9,70-9,96 | 9,85-9,90 |

**Un passage seulement** (`/opt/pf/resultats-memoire.jsonl`, section « Tout ce que coûte une lecture », relevés de la mémoire des programmes et de `-threads 1`) :

| Extrait | Processeur : PF · JF | RTX : PF · JF | RTX, `-threads 1` (PF) | Radeon, `-threads 1` (PF) |
|---|---|---|---|---|
| Parfaits | **0,90** · 1,27 s | **0,84** · 1,27 s | 0,84 s | 0,85 s |
| Heart | 10,64 · **8,97** | **1,72** · 1,74 | 1,68 | 5,26 |
| Interstellar | **12,94** · 13,28 | 2,48 · **2,22** | 2,42 | 7,48 |
| Forrest | **10,20** · 10,82 | 1,97 · **1,73** | 1,96 | 5,65 |

#### Le N100 d'un collègue (Intel, 4 cœurs)

**L'Odyssée, HDR10 et Dolby Vision** (`~/cmp/resultats-odyssee.jsonl`, section « N100 : L'Odyssée en IMAX, HDR10 et Dolby Vision (2026-11-30, nuit) »). ProtoFlix de `main` (21:42), Jellyfin 12.4 en QSV. ProtoFlix a quatre passes sur les extraits communs (essais `odyssee-*` et `odyssee-dv-*`), deux sur le Dolby Vision :

| Extrait | ProtoFlix | Jellyfin QSV |
|---|---|---|
| Parfaits (son seul) | **1,16-1,17 s** | 1,45-1,80 s |
| Heart 4K SDR | **3,75-3,78** | 4,23-4,27 |
| Interstellar 4K HDR10 | **5,52-5,67** | 6,38-6,43 |
| Forrest 4K HDR10 | **4,06-4,10** | 4,80-4,84 |
| Odyssée HDR10 IMAX | **5,17-5,24** | 5,80-5,84 |
| Odyssée DV 8.1 | **5,41** | 6,24-6,26 |

**Sur le N100, ProtoFlix a ses 30 s plus tôt partout :** de 10 à 15 % sur les 4K, et 20 à 35 % sur le son seul.

**Le serveur de `main` 0597ada4** (`~/cmp/resultats-tout.jsonl`, essais `tout-*`, ProtoFlix seul ; sections « Le N100 avec le serveur de `main` (0597ada4 …) » et la colonne « maintenant » de « Six patchs de plus »). Jellyfin vient du fichier du disque, mesuré le même jour, comme dans le README :

| Extrait | ProtoFlix | Jellyfin QSV (`resultats-disque.jsonl`) |
|---|---|---|
| Parfaits | **1,15-1,17 s** | 1,45-1,87 s |
| Heart | **3,74-3,77** | 4,21-4,30 |
| Interstellar | **5,52-5,55** | 6,37-6,38 |
| Forrest | **4,07** | 4,78-4,81 |

**Le disque relevé** (`~/cmp/resultats-disque.jsonl`, essais `disque-*`, section « Le disque aussi, sans root ») :

| Extrait | ProtoFlix | Jellyfin QSV |
|---|---|---|
| Parfaits | 1,75-1,77 s | 1,45-1,87 s |
| Heart | **3,76-3,80** | 4,21-4,30 |
| Interstellar | **5,51-5,54** | 6,37-6,38 |
| Forrest | 4,83 | **4,78-4,81** |

**Le confinement qui perdait QSV** (`~/cmp/resultats-main.jsonl`, section « N100 : le confinement des moteurs perdait QSV (2026-11-29) ») : `main-*` avant la correction, `env-*` après, `qsv-main-*` pour Jellyfin :

| Extrait | ProtoFlix avant | ProtoFlix corrigé | Jellyfin QSV |
|---|---|---|---|
| Parfaits | 1,76 s | 1,76 s | 1,44-1,87 s |
| Heart | 4,13-4,15 | **3,78-3,81** | 4,23-4,41 |
| Interstellar | 5,93-5,94 | **5,54** | 6,38-6,62 |
| Forrest | 4,71-4,76 | 4,76-4,77 | 4,79-4,80 |

**Les extraits corrigés** (`~/cmp/resultats2.jsonl`, section « N100, extraits corrigés : face à Jellyfin et Emby (2026-11-28, nuit) ») : ProtoFlix `direct-*`, Jellyfin `qsv-*` et `cpu-*`, Emby `cpu-*` :

| Extrait | ProtoFlix (carte) | Jellyfin QSV | Jellyfin processeur | Emby processeur |
|---|---|---|---|---|
| Parfaits | 1,95-1,96 s | 1,44-1,81 s | **1,44 s** | 1,76-2,12 s |
| Heart | **4,12-4,17** | 4,22-4,28 | 20,18-20,34 | 18,18-18,64 |
| Interstellar | **6,11-6,12** | 6,34 | 22,11-22,17 | 15,48-15,50 |
| Forrest | **4,67-4,68** | 4,79-4,82 | 18,29-18,31 | 12,93-13,02 |

#### Sans données par passe

- **Pixel 6 :** aucun passage de `banc_portable.py`. Les mesures du Pixel sont des durées de FFmpeg seul et des premiers segments du serveur, sans t30.
- **OVH (2026-11-09) :** le tableau « De bout en bout » donne déjà un total depuis la demande. Ses fichiers bruts ne sont pas sur les machines relues ici.
- **La 0.1.0 sur le N100** (un passage, section « N100 : QSV dans notre FFmpeg ») : son fichier n'a pas été retrouvé.
- **Écartés :** les fichiers du 2026-11-28 avec les extraits faussés (portable `/opt/pf/resultats.jsonl` et `resultats-docker.jsonl`, N100 `~/cmp/resultats.jsonl`), voir l'avertissement plus haut. Et `/opt/pf/resultats-tout2.jsonl` (essais `tout2` et `tout2b`, 2026-11-29 au soir) : ProtoFlix y répond 503 au premier lancement, et aucun tableau du README n'en vient.

### N100 : ce que le serveur Go ajoute au premier segment (2026-11-30)

Sur le Pixel 6, le serveur ajoutait 0,11 à 0,38 s au premier segment par rapport à FFmpeg seul, sans cause trouvée. Mesuré ici sur le N100 du collègue : serveur de `main` avec des horodatages provisoires (non gardés), sur le port 8099 avec sa propre copie des données, notre FFmpeg `ff-vkunit`, fichier en cache. Le client demande la lecture, puis la playlist, l'init et le premier segment, comme un lecteur HLS. Trois sauts par lecture (30, 50 et 70 %). Machine au repos avant chaque série.

**Où passe le temps d'un départ** (Heart 4K vers 1080p sur la carte, sous `strace -f`, un passage) :

| Étape | Durée |
|---|---|
| HTTP, plan, session écrite dans la base | 8 ms |
| `ffmpeg -version`, à la première lecture seulement | 11-13 ms |
| `fork` + `exec` du lanceur | 2 ms |
| Le lanceur `protoflix module-exec`, jusqu'à l'`exec` de FFmpeg | 23-33 ms |
| FFmpeg, jusqu'à `init.mp4` | 130 ms |
| FFmpeg, jusqu'au premier segment | 155 ms |
| Le serveur voit le segment (regard toutes les 5 ms) | 0,6-5 ms |
| Réponse, puis playlist, init et segment | 3 + 15 ms |

Pendant un saut sur la carte, s'y ajoutent 8 à 17 ms d'attente de la fin de l'ancienne conversion (ses sessions d'encodage sont comptées). Quand la vidéo est copiée, la sonde `firstFrame` prend 70 à 86 ms.

**Première cause : le lanceur.** Chaque FFmpeg et chaque ffprobe passe par `protoflix module-exec`, c'est-à-dire tout le serveur. Go initialise ses 266 paquets avant `main` : 16 ms d'horloge (httpapi 3,4 ms, errorreport 3,3, surfaces 1,5, federation 1,2…). L'ancienne mesure du saut ne voyait que `cmd.Start` (moins de 1 ms) : ce temps se passe dans l'enfant. 40 lancements alternés, médianes :

| Commande | Durée |
|---|---|
| `ffmpeg -version` seul | 5,6 ms |
| par `protoflix module-exec` | 25,4 ms |
| par un lanceur réduit au confinement (3,6 Mo) | 7,1 ms |

Le confinement lui-même (Landlock, seccomp) coûte 1,5 ms. Le reste, 18 ms, c'est le démarrage du gros binaire.

**Deuxième cause : le cache des shaders de Mesa.** Un moteur confiné a pour `$HOME` le dossier de sa conversion, neuf à chaque fois. Les pilotes Vulkan de Mesa (ANV sur Intel, RADV sur AMD) y cherchent leur cache, le trouvent vide, et recompilent nos shaders de tons à chaque départ et à chaque saut. Interstellar (4K HDR10 vers 1080p, tons en Vulkan, QSV), la commande du serveur seule, médiane de 5 :

| `$HOME` de FFmpeg | Premier segment |
|---|---|
| le compte, cache rempli | 368 ms |
| dossier neuf (comme dans le serveur) | 424 ms |
| dossier neuf, cache rempli par une image de synthèse copié dedans (copie comprise) | 370 ms |

Le cache rempli avec un pic de 1000 nits sert aussi à un film à 1242 nits (369,9 ms). **Même image** : les 144 images décodées (`framemd5`) de 6 s de départ et de saut sont identiques avec et sans cache, sur Interstellar et L'Odyssée Dolby Vision, deux passes chacun.

**Retenu dans le serveur** :
- `protoflix-engine` (`cmd/protoflix-engine`) : `module-exec` et `media-run` dans un petit programme, installé à côté de `protoflix`. Le serveur ne s'en sert que s'il est à côté de lui et de la même version (`protoflix-engine version`) ; sinon, il se lance lui-même, comme avant.
- Le cache de Mesa : la détection fait déjà tourner les chaînes Vulkan de la lecture, confinées, sur des images faites par la carte. Le cache qu'elles laissent est gardé. Chaque conversion qui passe par Vulkan en reçoit une copie dans son dossier, comme pour CUDA. Ce qu'un fichier hostile fait écrire là ne sert à aucune autre conversion. Le cache fait 2,2 Mo.
- La version de FFmpeg est demandée pendant l'autotest, plus à la première lecture.

**Résultat dans le serveur**, `main` contre la modification, trois tours alternés de trois lectures, médianes (départ : 9, sauts : 27) :

| Extrait | Départ | Sauts |
|---|---|---|
| Heart, 4K SDR | 266 → **252 ms** | 297 → **272 ms** |
| Parfaits, 1080p, vidéo copiée | 201 → **181 ms** | 268 → **233 ms** |
| Interstellar, 4K HDR10 | 474 → **417 ms** | 641 → **573 ms** |
| L'Odyssée, Dolby Vision 8.1 | 473 → **412 ms** | 669 → **600 ms** |

Soit 14 à 69 ms de moins, sans changer l'image. Sur Parfaits, la sonde `firstFrame` passe aussi par le lanceur : 86 → 71 ms.

**Ce qui reste entre le serveur et FFmpeg seul** (mêmes commandes, sans confinement) : 42 ms sur Heart (252 contre 210 ms), 48 ms sur Interstellar (417 contre 369), 18 ms sur Parfaits (181 contre 163). Il se décompose ainsi :
- avant FFmpeg : 3 à 7 ms (HTTP, plan, base, copie du cache) ;
- le lanceur : 1,5 ms ;
- voir le segment : 0 à 5 ms ;
- la réponse : 2 à 3 ms ;
- la playlist, l'init et le segment : 5 à 10 ms, que tout lecteur HLS demande.

Il reste environ 20 à 25 ms non expliqués, entre le lancement et le segment, pour les conversions sur la carte. Ce n'est ni le confinement (même durée, seul et confiné), ni le disque (dossier sur le disque ou en mémoire : 210-212 ms).

**Pour le Pixel 6** (non mesuré ici) : le lanceur y démarre sur des cœurs ARM, sans doute bien plus lentement. Si les moteurs y passent par le service média, chaque lancement fait même démarrer le gros binaire deux fois (`media-run`, puis `module-exec`). `protoflix-engine` remplace les deux. C'est la piste la plus probable pour les 0,11 à 0,38 s.

**Livré** : `deploy/package/build.sh` construit `protoflix-engine` avec les mêmes réglages que `protoflix` et le pose à côté, dans le paquet Debian et dans l'archive (`install.sh` l'installe). L'image Docker aussi. Reste la mise à jour automatique : elle ne remplace que `protoflix`, et l'ancien lanceur, d'une autre version, est alors ignoré.

### Pixel 6 : le petit lanceur des moteurs mesuré (2026-11-30, 10:24)

Serveur et lanceur de main baaefd08, déployés sur `protoflix-test`. Le Pixel n'a pas Landlock : chaque moteur passe par le service média (`media-run` côté serveur, puis `module-exec` dans le service). Personne ne regardait.

- **Démarrer le binaire seul** (`version`, 3 séries de 10) : 54 à 60 ms pour `protoflix`, 5 à 7 ms pour `protoflix-engine`.
- **Un moteur lancé par le vrai service média** (`ffmpeg -version` sous le compte du serveur, 3 séries de 10 en alternance, `sudo` compris, 50 à 70 ms) :

| Chemin | Par lancement |
|---|---|
| FFmpeg seul | 243 ms |
| Par le service, avec `protoflix` (avant) | 555 à 600 ms |
| Par le service, avec `protoflix-engine` | **295 à 311 ms** |

Le passage par le service coûtait 310 à 360 ms de plus que FFmpeg seul. Il n'en coûte plus que 50 à 70 ms : **environ 0,27 s de moins à chaque lancement d'un moteur**, donc à chaque départ et à chaque saut. C'est l'essentiel des 0,11 à 0,38 s que le serveur ajoutait au premier segment. Pas encore mesuré avec un vrai lecteur : il faudrait un jeton d'administrateur sur le Pixel.

**Incident du déploiement** : main b5597720 a refusé toute vidéo de 10:16 à 10:18. Le service média venait d'être rendu non « dumpable » (audit V1, zone 6), et il ne pouvait plus lancer les moteurs : `fork/exec …: permission denied`. Reproduit à la main hors de systemd, puis corrigé dans 057789ef (l'appel retiré du service, gardé dans le serveur). Seul le Pixel le voyait, puisque seules les machines sans Landlock passent par le service.

### N100 : banc complet avec le petit lanceur (2026-11-30, 10:34)

Serveur de main aff76d24, avec `protoflix-engine` à côté et le FFmpeg amd64 de main (`~/cmp/main2`, `~/cmp/ff-main`). Jellyfin 12.4 en QSV, comme dans les bancs précédents. `run_complet.sh` : `banc_portable.py`, 3 passes par serveur, les 6 extraits, ProtoFlix puis Jellyfin, machine au repos avant. Résultats bruts : `~/cmp/resultats-complet.jsonl` (essais `complet-*` et `qsv-complet-*`). Chaque case donne la plage sur les 3 passes. « Depuis la demande » est premier + t30, passe par passe.

| Extrait | Premier segment | 30 s depuis la demande | Saut (médiane) | Processeur pendant t30 | Mémoire des programmes |
|---|---|---|---|---|---|
| Heart 4K SDR | **0,26-0,29** · 1,00-1,05 s | **3,72-3,74** · 4,19-4,23 s | **0,27-0,28** · 2,94-2,95 s | **4,5-4,7** · 4,7-5,2 s | **67-69** · 156-157 Mo |
| Interstellar 4K HDR10 | **0,41-0,45** · 1,50-1,52 | **5,43-5,46** · 6,35-6,43 | **0,57** · 4,26-4,28 | **6,9-7,1** · 8,0-8,7 | **105-109** · 270-271 |
| Forrest 4K HDR10 | **0,39-0,40** · 1,20-1,30 | **4,01-4,02** · 4,79-4,83 | **0,52-0,53** · 3,56-3,57 | **3,8** · 4,6-4,9 | **89-92** · 250-253 |
| L'Odyssée HDR10 IMAX | **0,41-0,44** · 1,40-1,41 | **5,14-5,20** · 5,80-5,92 | **0,92-0,95** · 3,87-3,97 | **4,3-4,4** · 4,9-5,0 | **102-107** · 213-217 |
| L'Odyssée DV 8.1 IMAX | **0,43-0,44** · 1,50-1,51 | **5,32-5,34** · 6,22-6,27 | **0,60-0,61** · 4,25 | **6,2-6,5** · 7,4-7,5 | **107-109** · 265-270 |
| Parfaits 1080p (son seul) | **0,20** · 0,69-1,70 | **1,13-1,14** · 1,44-2,55 | **0,23-0,24** · 0,82-0,83 | 2,5-2,6 · **1,0-1,6** | **13-15** · 14-32 |

(ProtoFlix · Jellyfin QSV.)

- **Devant partout depuis la demande** : 10 à 17 % plus tôt sur les 4K, et 21 à 55 % sur le son seul.
- **Le premier segment arrive 3 à 4 fois plus tôt**, et les sauts sont 4 à 11 fois plus courts en 4K (3,5 fois sur Parfaits).
- **Moins de processeur** sur toutes les vidéos, et **2,0 à 2,8 fois moins de mémoire en 4K**. Sur Parfaits, Jellyfin prend moins de processeur. Les deux encodent le son en AAC 5.1 à 640 kb/s (son journal : `libfdk_aac -ac 6 -ab 640000`), mais `libfdk_aac` coûte moins que notre AAC à tous ses fils : 1,14 s contre 3,08 s de processeur pour 30 s de Heart (plus haut).
- **Températures** : le boîtier monte à 46-60 °C chez nous, 50-59 °C chez Jellyfin.
- **Face au serveur d'hier soir** (`odyssee-dv`, main de 21:42, mêmes extraits) : le premier segment baisse de 0,46-0,52 à 0,39-0,45 s sur les 4K HDR, et de 0,22-0,24 à 0,20 s sur Parfaits. Les sauts baissent de 0,58-0,68 à 0,52-0,61 s, et de 1,00 à 0,93 s sur L'Odyssée HDR10. Les 30 s depuis la demande gagnent 0,03 à 0,09 s. C'est le petit lanceur et le cache Mesa gardé.

### N100 : l'image d'Emby, à côté de ProtoFlix et de Jellyfin (2026-11-30)

Travail d'un agent sur le N100 d'un collègue, banc `bench/embyq.py`. Emby 4.10.2 sans abonnement, donc sur le processeur seul.

**Les commandes d'Emby viennent de son propre journal** (`emby-data/logs/ffmpeg-transcode-*`), après une vraie lecture des six extraits par `banc_portable.py` (essai `embyq-1`). Sur les films HDR, le journal dit : « Tone Mapping would be desired, but software tone mapping is disabled ». C'est son réglage par défaut. Emby réduit l'image (`scale=width=1920:height=…,format=yuv420p`) : les codes PQ 10 bits sont coupés en 8 bits, sans courbe de tons. Le flux reste étiqueté BT.2020 et PQ. Son x264 : `veryfast`, profil `main`, CRF 23, `subme=0:me_range=4:rc_lookahead=10:partitions=none`, une image clé toutes les 72 images. Son plafond, toujours tiré du journal : 11,36 Mb/s pour Heart, 5,25 pour Forrest, 8,14 pour Interstellar, 11,68 pour L'Odyssée HDR10, 9,58 pour L'Odyssée DV. Le son : AAC 5.1 à 384 kb/s, ou copié s'il est déjà en AAC. Le Dolby Vision 8.1 est traité comme du HDR10 (couche de base).

Jellyfin 12.4 a été passé sur le processeur le temps d'une lecture (`mb_mode.py jellyfin none`), puis remis en QSV ; ses réglages sont revenus à l'identique. Ses commandes viennent aussi de son journal : `tonemapx` (bt2390, pic 100), `veryfast`, CRF 23, `subme=0:me_range=16:rc_lookahead=10:me=hex`. L'Odyssée DV passe chez lui par le même `tonemapx` que le HDR10.

**Les tons face à libplacebo.** Les 16 scènes de 8 s de `~/cmp/tons-agent`, mêmes conditions que la section « Les tons dans l'unité de libplacebo » : l'image d'Emby avant encodage (`em.nut`, son propre FFmpeg 5.1), jugée par `ev.sh` comme une image SDR, en PSNR Y (erreur moyenne) face à libplacebo. ProtoFlix et Jellyfin sont repris de cette section (colonne « Après » et `tonemapx`). PSNR Y · luminance moyenne :

| Scène | ProtoFlix | Jellyfin | Emby | Luminance de libplacebo |
|---|---|---|---|---|
| Forrest 10 s | **48,85** · 76,0 | 35,69 · 72,5 | 30,37 · 74,8 | 76,4 |
| Forrest 30 s | **49,30** · 64,6 | 36,71 · 61,7 | 28,18 · 64,3 | 64,9 |
| Forrest 55 s | **50,95** · 89,6 | 34,95 · 85,4 | 27,52 · 83,2 | 89,7 |
| Forrest 80 s | **51,28** · 74,1 | 35,91 · 70,8 | 29,58 · 71,6 | 74,5 |
| Forrest 110 s (sombre) | **47,98** · 51,2 | 38,80 · 49,2 | 28,89 · 51,7 | 51,4 |
| Forrest 118 s (sombre) | **47,37** · 57,0 | 37,56 · 54,6 | 27,90 · 57,0 | 57,3 |
| Interstellar 3 s | **41,73** · 70,1 | 32,07 · 67,0 | 22,10 · 63,2 | 71,0 |
| Interstellar 15 s | **49,36** · 73,5 | 34,35 · 71,9 | 19,95 · 64,2 | 73,6 |
| Interstellar 35 s | **42,63** · 70,0 | 33,44 · 66,7 | 21,95 · 62,5 | 69,5 |
| Interstellar 50 s | **39,93** · 69,8 | 33,20 · 66,6 | 21,15 · 61,8 | 69,8 |
| Interstellar 70 s | **50,40** · 72,0 | 37,56 · 72,4 | 20,54 · 64,4 | 72,0 |
| Interstellar 100 s (clair) | **47,09** · 86,1 | 32,59 · 83,5 | 19,47 · 73,3 | 86,4 |
| Interstellar 110 s (clair) | **38,75** · 91,1 | 31,22 · 86,3 | 18,99 · 75,2 | 90,5 |
| L'Odyssée 20 s (sombre) | **49,14** · 40,3 | 40,53 · 38,9 | 32,65 · 44,5 | 40,7 |
| L'Odyssée 60 s | **50,47** · 56,7 | 38,45 · 54,3 | 30,35 · 59,4 | 57,0 |
| L'Odyssée 100 s | **51,54** · 80,2 | 35,92 · 76,6 | 28,00 · 77,5 | 80,4 |

- **Emby est le plus loin de libplacebo sur toutes les scènes** : 19,0 à 32,7 dB. Nous sommes devant lui de 16,5 dB (L'Odyssée 20 s) à 29,9 dB (Interstellar 70 s). Jellyfin est devant lui de 5,3 à 17,0 dB.
- **Sa luminance moyenne reste proche sur Forrest et L'Odyssée** (à 6,5 niveaux au plus), mais elle tombe de 7 à 15 niveaux sur Interstellar. L'écart de PSNR vient surtout des contrastes et des couleurs : une image PQ lue comme du SDR est terne et délavée.
- **Limite :** c'est l'image qu'Emby envoie, jugée comme SDR. Un client qui lit les étiquettes BT.2020 et PQ du flux peut appliquer lui-même une courbe de tons (certains navigateurs le font). Ce cas n'est pas mesuré ici.

**L'encodage, scène par scène.** Même mesure que l'étape A et que `bench/jfq.py` : chaque serveur est noté contre sa propre image juste avant l'encodage (FFV1 sans perte), quelle que soit sa courbe. 10 s par scène, à 10, 50 et 90 s de chaque extrait. Chaque serveur prend son propre FFmpeg et ses arguments ; seule la sortie HLS est remplacée par un fichier. ProtoFlix : la chaîne processeur du serveur (`zscale` bicubique, `tonemap_protoflix=peak=…:dynamic=1` avec le pic que le serveur lit, CRF 15, `subme=3:trellis=1:me=dia`, 4 fils), sous son plafond réel : 8 Mb/s, ou le débit de la source s'il est plus bas (3,50 Mb/s pour Forrest, 5,43 pour Interstellar, 6,39 pour L'Odyssée DV). Le N100 n'a pas de libvmaf. Les images et les encodages ont donc été faits sur le N100, et la note calculée sur le PC de développement (FFmpeg 9.0.2 de Gyan, `vmaf_v0.6.1`, 4 fils). Seule la luminance de l'image de référence a été transférée : `vmaf_v0.6.1` ne lit pas la chrominance, et sur heart-10 la note est la même avec l'image complète (88,116). Débit fait (kb/s, vidéo seule) · VMAF moyen / 5 % pires :

| Scène | ProtoFlix | Jellyfin | Emby |
|---|---|---|---|
| heart-10 | 8 390 · **95,54 / 93,96** | 1 882 · 88,76 / 85,50 | 1 868 · 88,12 / 84,05 |
| heart-50 | 8 647 · **96,95** / 85,70 | 6 099 · 92,55 / **85,85** | 6 264 · 91,00 / 84,92 |
| heart-90 | 8 349 · **98,90 / 94,47** | 2 461 · 90,74 / 83,81 | 2 562 · 89,54 / 81,35 |
| forrest-10 | 3 766 · **96,79 / 93,85** | 1 669 · 89,95 / 86,43 | 1 400 · 88,26 / 85,08 |
| forrest-50 | 3 778 · **98,14 / 93,71** | 1 661 · 91,73 / 84,30 | 1 292 · 88,58 / 82,13 |
| forrest-90 | 3 740 · **96,70 / 93,53** | 1 466 · 89,91 / 85,76 | 1 277 · 88,04 / 83,92 |
| inter-10 | 5 846 · **99,47 / 97,08** | 2 524 · 94,76 / 90,56 | 1 921 · 92,17 / 88,35 |
| inter-50 | 4 421 · **96,57 / 95,53** | 958 · 92,04 / 89,80 | 744 · 91,39 / 89,00 |
| inter-90 | 5 755 · **97,78 / 95,84** | 1 588 · 92,66 / 89,35 | 1 195 · 91,30 / 88,32 |
| L'Odyssée HDR10, 10 s | 8 632 · **97,35 / 91,79** | 3 827 · 89,91 / 82,23 | 3 324 · 84,15 / 74,71 |
| L'Odyssée HDR10, 50 s | 8 596 · **97,30 / 93,54** | 3 563 · 87,65 / 82,90 | 3 170 · 84,78 / 79,37 |
| L'Odyssée HDR10, 90 s | 8 586 · **96,45 / 93,64** | 1 993 · 88,03 / 84,11 | 1 589 · 85,26 / 81,16 |
| L'Odyssée DV, 10 s | 6 883 · **94,09 / 87,10** | 4 000 · 88,29 / 82,46 | 3 690 · 82,71 / 75,50 |
| L'Odyssée DV, 50 s | 6 865 · **96,18 / 92,01** | 3 178 · 87,35 / 82,20 | 2 874 · 84,60 / 79,06 |
| L'Odyssée DV, 90 s | 6 504 · **95,52 / 93,08** | 1 471 · 88,16 / 84,12 | 1 142 · 86,43 / 81,01 |

- **Emby est derrière Jellyfin sur toutes les scènes** : 0,6 à 5,8 points en moyenne, et 0,8 à 7,5 sur les pires images. L'écart est le plus grand sur L'Odyssée (pires images à 74,7 et 75,5 contre 82,2 et 82,5). Il encode avec moins de débit que Jellyfin, sauf sur heart-50 et heart-90. Ses réglages x264 sont plus rapides : `me_range=4` et `partitions=none`.
- **ProtoFlix est devant les deux sur chaque scène en moyenne** (+4,4 à +9,7 points sur Jellyfin, +5,2 à +13,2 sur Emby), avec 1,4 à 4,6 fois le débit de Jellyfin. Sur les pires images, une exception : heart-50, où nous sommes à 85,70 contre 85,85 pour Jellyfin (et 84,92 pour Emby). Sur le portable, avec 12 fils pour x264, nous étions à 86,29 sur cette scène ; ici x264 a 4 fils.
- **Jellyfin retombe sur les chiffres du portable** (heart-10 : 88,76 / 85,50 contre 88,77 / 85,48 ; inter-50 : 92,04 / 89,80 contre 92,03 / 89,81). La mesure est donc la même d'une machine à l'autre.
- **Interstellar part ici à 5,43 Mb/s**, le débit de sa source, comme dans le serveur ; le banc du portable (`cpu_vmaf.py`) le plafonnait à 3,5 Mb/s.
- **Limite :** l'image d'Emby avant encodage est une image PQ coupée en 8 bits. VMAF n'est pas fait pour juger cette image-là ; ses chiffres d'encodage comparent les encodeurs, pas ce que voit le spectateur (voir les tons plus haut).

Sources : `~/cmp/emby-data/logs/ffmpeg-transcode-*` (30-11, 10:39 à 10:43) et `~/cmp/jf-data/log/FFmpeg.Transcode-2026-11-30_1*` sur le N100 ; tons : `~/cmp/tons-agent/data/*/ev/emby.*` (`python3 table.py apres jellyfin emby`) ; encodage : `bench/embyq.py prep` sur le N100, `bench/embyq.py score` sur le PC.

### Les tons sur le processeur face à Jellyfin, avec le pic de chaque scène (2026-11-30)

Le site disait : sur le processeur seul, ProtoFlix convertit le HDR 1,6 à 1,9 fois plus lentement que Jellyfin. Ce chiffre vient du Xeon d'OVH, avant la 0.1.0 : le FFmpeg de Debian, et nos tons lus dans une table par `lut3d`. Notre filtre `tonemap_protoflix` l'a remplacé depuis. Mais le pic mesuré à chaque image (`dynamic=1`, le réglage du serveur) n'avait jamais été chronométré face à `tonemapx`. C'est fait ici.

**Conditions.** Portable Ryzen 5 5600H (6 cœurs, 12 fils, AVX2), Ubuntu en session live, au calme. Notre FFmpeg de production (`ffmpeg.sh`, commit `8f01e812`). Celui de Jellyfin : `jellyfin-ffmpeg` 8.1.3. Passes alternées, la première jetée (à froid), médiane de 7 pour le filtre seul, de 5 pour la chaîne. Banc : `cputons.py`.

**Le filtre seul.** 120 images 1080p HDR10, déjà réduites, gardées brutes en mémoire. Le temps de simple lecture est retiré. Chaque serveur réduit avant les tons : le filtre reçoit donc du 1080p dans les deux cas. Nous : `tonemap_protoflix=peak=…:dynamic=1`, comme le serveur. Jellyfin : `tonemapx=tonemap=bt2390:desat=0:peak=100`, comme dans son journal. Le serveur donne 2 fils aux filtres (`-filter_threads 2`).

| Extrait | Fils | **ProtoFlix** | Pic fixe | `tonemapx` | Écart |
|---|---|---|---|---|---|
| Interstellar 1920×1080 | 1 | **971 ms** | 910 | 1303 | −25 % |
| | 2 | **414 ms** | 371 | 561 | −26 % |
| | 6 | **145 ms** | 135 | 225 | −36 % |
| | 12 | **159 ms** | 147 | 206 | −23 % |
| Forrest 1920×802 | 1 | **720 ms** | 686 | 970 | −26 % |
| | 2 | **324 ms** | 279 | 423 | −23 % |
| | 6 | **109 ms** | 95 | 175 | −38 % |
| | 12 | **116 ms** | 112 | 172 | −33 % |
| L'Odyssée 1920×1080 | 1 | **962 ms** | 921 | 1277 | −25 % |
| | 2 | **423 ms** | 374 | 544 | −22 % |
| | 6 | **151 ms** | 127 | 237 | −36 % |
| | 12 | **157 ms** | 147 | 203 | −23 % |

- **Nous sommes devant partout**, de 22 à 38 %, pic mesuré compris.
- **La mesure du pic coûte** 4 à 7 % du filtre sur un fil, 12 à 16 % sur deux, soit 0,3 à 0,4 ms par image.
- Sur 12 fils, notre filtre va un peu moins vite que sur 6 (les cœurs logiques). Le serveur n'en donne que 2.

**La chaîne entière, sans encodage.** 30 s de chaque film 4K : décodage, réduction et tons, sortie `-f null`. L'encodeur est retiré, pour que la différence de débit (CRF 15 chez nous, CRF 23 chez Jellyfin) ne cache rien. Chaque serveur avec sa propre commande. Nous : `-threads 6 -filter_threads 2`, `zscale` bicubique, nos tons. Jellyfin : ses options, `scale`, `tonemapx`, ses fils par défaut. Durée · processeur consommé :

| Film | **ProtoFlix** | Jellyfin | Décodage seul (nous · Jellyfin) |
|---|---|---|---|
| Interstellar | **7,95 s · 53 s** | 8,32 s · 83 s | 5,87 s · 5,92 s |
| Forrest | **6,73 s · 39 s** | 6,76 s · 66 s | 5,49 s · 5,08 s |
| L'Odyssée HDR10 | **9,26 s · 65 s** | 9,63 s · 95 s | 6,81 s · 7,26 s |

- **Jamais plus lents** : 4 % devant sur Interstellar et L'Odyssée, à égalité sur Forrest (0,4 %).
- **Un tiers de processeur en moins** (32 à 40 %).
- **Le décodage HEVC fait l'essentiel du temps** (70 à 80 %). Sur Forrest, notre décodage à 6 fils va 8 % moins vite que celui de Jellyfin, qui en prend 12 ; nos tons rattrapent cet écart. Avec les fils par défaut de FFmpeg, nous passons à 6,58 s, mais à 62 s de processeur : le réglage du serveur est fait pour l'encodeur à côté (2026-11-29).
- **Profil** (`perf`, Forrest) : chez nous, 75 % du temps au décodage, 25 % aux filtres, dont `zimg` 10 %. Chez Jellyfin, `libswscale` 13 % et `tonemapx` 16 %.

**L'Intel N100 reste à mesurer.** D'autres bancs y tournaient pendant toute la séance : rien n'y a été chronométré.

**Verdict.** La phrase du site est fausse aujourd'hui. Sur le processeur seul, le filtre de tons est 22 à 38 % plus rapide que celui de Jellyfin, pic de chaque scène compris. La chaîne entière va aussi vite ou plus vite, avec un tiers de processeur en moins. Aucun changement du filtre n'était nécessaire.

## Base de données : index des écrans principaux (audit V1, zone 13, 2026-11-30)

Conditions : PC de développement (Windows), SQLite 3.50.4 par Python, un seul fil, meilleur temps de 5 passes. Base d'essai jetable faite avec les 56 migrations : 3 000 films, 100 séries de 3 saisons de 10 épisodes (6 000 fichiers, 30 000 flux), 5 000 lignes d'historique, 3 000 progressions. Une page fait 50 titres. Les temps sont ceux d'une base chaude. À refaire sur Zetta avec 50 000 titres.

| Requête | Avant | Après |
|---|---|---|
| Grille par date d'ajout (`ListItemsByAdded`) | 24,8 ms | 0,8 ms (filtre des bibliothèques sans son index, `+i.library_id`) |
| Grille par titre (`ListItemsByTitle`) | 19,1 ms | 1,4 ms (idem) |
| Grille par année (`ListItemsByYear`) | 20,6 ms | 1,7 ms (idem, et index `coalesce(year, 0)`, migration 00057) |
| « Continuer à regarder » (`ResumePoints`) | 64,6 ms | 1,6 ms (index `account_id, updated_at, item_id`, migration 00057) |
| Suppression d'un titre avec 80 000 lignes d'historique (mesure de la relecture) | 38 ms | 1,5 ms (index sur `item_id`) |

Le seul indice `+i.library_id`, sans l'index d'année, ralentit la grille par année (25,7 ms) : les deux vont ensemble.

Index de recherche (migration 00058, même base, 3 200 titres indexés, 200 mises à jour d'affilée) : effacer puis réécrire l'entrée d'un titre coûtait 2,48 ms, en lisant tout l'index (la colonne `item_id` de FTS5 n'est pas indexée). Par le numéro du titre (`search_keys`), cela coûte 0,19 ms. Le coût d'avant grandit avec la bibliothèque, celui d'après non. La migration a gardé les 3 200 entrées, et la recherche les trouve toujours.

Compression gzip du serveur (`compress.go`), sur le build du site du 2026-11-30 à 09:32 : le premier chargement lit 21 fichiers JS et CSS depuis `index.html`. Ils pèsent 675 Kio bruts et 209 Kio en gzip niveau 6 (celui du serveur), soit 3,2 fois moins à envoyer. Mesure faite par Python sur ce PC, sans réseau. Le gain sur une vraie 4G reste à mesurer (Lighthouse).

Sur Zetta (2026-11-30, Intel Core i5 M480 sans AVX, disque système Hitachi 5 400 tr/min, système au repos depuis 2 min), test `TestBrowseAndIndex50k` (`PROTOFLIX_BENCH=1`, compilé pour linux/amd64 v1). La base compte 50 000 films, 100 000 lignes d'historique sur 1 000 d'entre eux, et 20 000 progressions pour un compte ; elle est faite en 57 s. Avant et après sont mesurés sur la même base :

| Mesure | Avant | Après |
|---|---|---|
| Page de grille de 200 par date d'ajout | 774 ms (max 2,4 s) | 3,6 ms |
| Une entrée de l'index de recherche réécrite | 71,7 ms | 0,97 ms |
| « Continuer à regarder », 20 000 progressions | 398 ms | 1,9 ms |
| Titre avec 100 lignes d'historique supprimé | 47,1 ms | 5,2 ms |
| Tout le catalogue lu page par page, comme l'accueil web (250 pages de 200) | (≈ 250 × 774 ms, plus de 3 minutes) | 5,5 s |

Pour 50 000 titres à identifier, l'index de recherche coûtait à lui seul environ une heure d'écrivain sur cette machine (71,7 ms par titre) ; il en coûte maintenant moins d'une minute. Le web ne doit de toute façon plus lire tout le catalogue (confié à sa session).

Caches de SQLite sur Zetta (même machine, `TestPragmas50k`, même base de 50 000 films, cache du système vidé avant chaque réglage). « D'abord » est la première lecture, à froid ; « ensuite » est la médiane des 5 suivantes :

| Requête | Par défaut | Cache 16 Mio + mmap 256 Mio | Après `PRAGMA optimize` |
|---|---|---|---|
| Comptage de la grille (chaque titre vérifié) | 8,34 s / 637 ms | 2,85 s / 684 ms | 7,71 s / 634 ms |
| Page 250 de la grille (par décalage) | 3,05 s / 803 ms | 0,82 s / 813 ms | 3,22 s / 789 ms |
| Recherche « film 42 » | 168 ms / 3,3 ms | 41 ms / 1,4 ms | 183 ms / 4,7 ms |
| « Continuer à regarder » | 135 ms / 0,48 ms | 143 ms / 0,48 ms | 446 ms / 0,86 ms |

`PRAGMA optimize` a coûté 7,8 s sans rien gagner : il n'est pas lancé. Le `mmap` de 256 Mio est gardé pour les lecteurs de la base. À chaud, le comptage de la grille reste à environ 640 ms pour 50 000 titres : c'est le prochain point à régler (un total mis en cache).

Réveils du disque sur Zetta (2026-11-30, 13:10 → 16:10) : un ProtoFlix au repos, avec sa base sur le disque système (Hitachi) et une bibliothèque de 4 films (1,3 Go) sur le disque de données. Ce disque est un Seagate ST1000LM049 de 1 To, monté sur `/srv/data`. Il était remis en veille (`smartctl -s standby,now`) après chaque minute où on l'avait trouvé réveillé (`smartctl -n standby`). Sur 180 minutes, il s'est réveillé 4 minutes, en deux fois : à 13:43–13:44 et à 14:08–14:09. Ensuite, plus aucun réveil pendant 2 heures, malgré les passes horaires du gardien, la sonde des sources toutes les 2 minutes et le relevé des disques toutes les 10 minutes. Le journal du serveur ne montre rien à 13:43 ; à 14:08 tombe le relevé des disques du gardien, qui n'a réveillé le disque à aucune de ses autres heures. Les deux réveils ne sont donc pas attribués : ils viennent soit de la première heure du serveur (premières lectures, mise à jour des dates d'accès), soit d'un autre programme de Zetta. Un serveur au repos laisse donc dormir un disque mécanique.

Web (session web, 950eacd2), serveur jetable de 441 films, compilation de HEAD contre compilation d'après :
- accueil : 5 lectures `/items` et 81 ko avant, contre 6 lectures et 22 ko après ;
- musique : 1 813 composants redessinés en 10 s de lecture avant, contre 74 après (compté par un hook DevTools dans la compilation de production) ;
- copie complète de hls.js retirée : 578 ko (180 ko gzip).
Pas de Lighthouse : le temps jusqu'au premier affichage n'est pas mesuré.

Téléphone (session mobile, b9f0a985), Pixel 9 Pro, application de debug non signée, serveur coupé. Démarrage à froid avec `am start -W`, 10 lancements : médiane 652 → 635 ms, moyenne 659 → 636 ms, en déplaçant Firebase et la planification après la première image. APK de publication construit depuis un arbre propre, sans x86_64 : 17,6 → 12,5 Mo.

### Pixel 6 : limiter FFmpeg aux gros cœurs (2026-11-30, matin)

Travail d'un agent, pour confirmer la piste de la nuit. FFmpeg déployé (`/opt/protoflix-test/ffmpeg`, 9.1-protoflix de 09:23), lancé à la main en root, sans le serveur. « Gros cœurs » : `taskset -c 4-7` (deux A76, deux X1). « Tous » : les huit cœurs, comme aujourd'hui. Commandes du serveur : x264 `veryfast` CRF 15 sous 4 Mb/s, 8 fils, décodage 4 fils, `zscale`, son 5.1 AAC 640 kb/s ; chaîne MFC avec 10 tampons ; son seul avec la vidéo copiée. Sortie HLS fMP4.

Conditions : 3 passes alternées par cas, médianes. Chaque passe part à 50-51 °C (le Pixel refroidit entre deux). Avant chaque passe, l'agent vérifiait que personne ne regardait : il a attendu 13 fois. Température : maximum des trois grappes, relevé toutes les 0,5 s. Processeur : temps utilisateur + système de FFmpeg. Le Pixel est sur le hub, la batterie ne dit rien de la consommation : pas de mesure d'énergie.

**x264, une conversion seule, 30 s de 1080p H.264 vers 720p, sans rythme** (durée · processeur · pic) :

| Extrait | Tous | Gros cœurs |
|---|---|---|
| Parfaits | 13,30 s · 82,9 s · 87 °C | 13,90 s · 52,8 s · 86 °C |
| Imitation Game | 12,72 s · 77,0 s · 87 °C | 13,00 s · 48,7 s · 86 °C |
| Avengers Encore | 15,45 s · 96,3 s · 88 °C | 16,00 s · 60,4 s · 87 °C |
| Max et Léon | 9,48 s · 56,2 s · 83 °C | 9,31 s · 34,2 s · 83 °C |

36 à 39 % de processeur en moins, mais 2 à 4 % plus lent (sauf Max et Léon), et pas plus frais.

**Au rythme de la lecture** (`-readrate 1.5`, 60 s de Parfaits, ce que fait le serveur après la première minute) : 40,4 s des deux côtés, 103 s de processeur contre 158 s. Mais **3 °C de plus** : 77 °C en moyenne contre 74 °C, pic 86 °C contre 82 °C (médianes). Les secondes gagnées étaient des secondes de petits cœurs, qui coûtent peu. Sur les gros cœurs seuls, l'X1 et l'A76 tournent plus vite et chauffent plus.

**Plusieurs conversions x264 à la fois** (durée de l'ensemble) :

| | Tous | Gros cœurs |
|---|---|---|
| 2 × Parfaits, 30 s | 25,8 s | 29,3 s (+14 %) |
| 2 × Imitation, 30 s | 24,5 s | 27,2 s (+11 %) |
| 3 × Parfaits, 30 s | 43,3 s | 48,6 s (+12 %) |
| 3 × Imitation, 30 s | 40,7 s | 43,1 s (+6 %) |
| 2 × Parfaits, 60 s au rythme | 61,2 s | 68,6 s (+12 %) |

Au rythme, deux conversions sur les gros cœurs tombent sous le temps réel (68,6 s pour 60 s de film). Sur tous les cœurs, elles le tiennent tout juste. Une conversion gardée sur les gros cœurs et une libre : la première finit en 42-43 s, la seconde en 62-66 s, sous le temps réel elle aussi.

**Chaîne MFC** (4K vers 1080p, décodage et encodage MFC, G2D) : même durée, 6 à 16 % de processeur en moins, même température.
- Heart, 30 s : 7,05 contre 6,96 s ; 7,7 contre 7,2 s de processeur ; pic 58 °C des deux côtés.
- Interstellar, 30 s : 7,88 contre 7,84 s ; 12,6 contre 10,8 s ; pic 59 °C des deux côtés.
- Interstellar, 90 s au rythme : 42,9 contre 36,8 s de processeur ; 55-56 °C en moyenne des deux côtés.
- 3 × Heart à la fois : 20,4 s des deux côtés ; 26,8 contre 22,5 s de processeur.

**Son seul** (vidéo copiée, 5.1 vers AAC 640 kb/s, fils automatiques) : plus rapide, moins de processeur. Le patch `0032` écarte déjà les aides de l'AAC des petits cœurs ; le fil de l'encodeur, lui, pouvait encore y tomber.
- Parfaits (AC3) : 1,35 contre 1,22 s ; 4,0 contre 2,8 s de processeur.
- Imitation (AC3) : 1,54 contre 1,23 s ; 4,7 contre 2,9 s.
- Heart (E-AC3) : 1,83 contre 1,31 s ; 5,1 contre 3,1 s.
- 3 × Heart à la fois : même durée, 12,8 contre 8,7 s de processeur.
- Heart, 90 s au rythme : 40,7 contre 33,4 s de processeur ; 51 °C en moyenne des deux côtés.
- Pics : 62-64 °C contre 64-65 °C.

**Même sortie.** Sans rythme, Parfaits et Imitation donnent chacun un seul MD5 sur leurs 42 sorties : seules ou à plusieurs, gros cœurs, tous, ou mélangés. Au rythme, les 24 sorties de Parfaits ont aussi un seul MD5. Le son seul aussi, sur ses trois extraits. Avengers et Max et Léon changent de MD5 à chaque passe, même sur tous les cœurs : x264 avec plafond (VBV) et plusieurs fils dépend de l'ordre où les fils finissent. Sans `-maxrate`/`-bufsize`, leurs sorties sont identiques, gros cœurs ou non. L'encodeur MFC ne refait jamais deux fois la même vidéo. Son son est identique, sauf la durée des deux derniers paquets d'Interstellar, qui suit la fin de la vidéo (des deux côtés).

**Ce que fait le serveur** (`claimCPUs`, `transcoding/ffmpeg/cpus.go`) : une lecture qui démarre seule, et dont le processeur ne fait pas l'image (son seul, vidéo copiée, ou image entièrement au MFC et au G2D), part sur les cœurs rapides. Pas x264 : plus chaud au rythme, plus lent à plusieurs. Les cœurs rapides viennent de `cpu_capacity`, avec la règle du patch `0032` : on écarte les plus lents s'ils valent au plus la moitié des plus rapides. Le Pixel 6 donne 4-7. Sur x86 et sur les Intel hybrides (E-cores au-dessus de la moitié), rien ne change. Le masque est posé sur le fil qui lance FFmpeg, juste le temps du `fork` : tous les fils de FFmpeg en héritent. Le service média donne à son moteur les cœurs de son appelant.

**Piste trouvée en passant, à suivre** : au rythme de la lecture, le pool de fils de l'AAC (patches `0028`-`0030`) double le processeur du son seul. Heart, 90 s de 5.1 à 1,5× : 42,1 s de processeur avec les fils automatiques, 19,6 s avec `-threads:a 1`. Même MD5. Sans rythme, le pool reste plus rapide (README, AAC NEON).

### Audit V1, zone 12 : nos patchs corrigés (2026-11-30)

Travail d'un agent, sur les constats de la relecture des patchs (`docs/security/audit-v1.md`, zone 12). Les corrections sont minimales. Là où le chemin est légitime, le son et l'image sortent identiques.

**Ce qui change :**
- **`0013` (AV1 BigOcean du Pixel 6)** :
  - le tampon d'entrée est demandé à la taille du paquet plus 64 octets de marge (`AV_INPUT_BUFFER_PADDING_SIZE`), puis refusé s'il revient plus petit. Avant, un AV1 piégé faisait écrire 64 octets au-delà de la projection ;
  - la géométrie envoyée par le démon est vérifiée : largeur et hauteur non nulles et valides, pas d'au moins une ligne (et au plus `INT_MAX`), les deux plans dans la projection, sans chevauchement ;
  - chaque projection d'image vit dans un `AVBufferRef`, que gardent les images sorties. Un tampon que le démon remplace n'est démonté qu'après la dernière image qui le lit (avant : `munmap` sous des images encore en vol) ;
  - le socket doit être tenu par root ou par notre compte (`SO_PEERCRED`), sinon repli sur libdav1d ;
  - au passage, une image dont la création échouait à moitié ne libère plus un contexte encore référencé.
- **`0014`** : une lecture au processeur d'une image en dma-buf est fermée par `DMA_BUF_SYNC_END`.
- **`0010`** : `scale_g2d` ne ferme plus le descripteur 0 après un format de sortie refusé.
- **`0012`** : les réponses gardées sur les projections V4L2 (chemin USERPTR) sont oubliées à chaque nouvelle configuration de l'entrée.
- **`0005`** : un tampon CAPTURE d'encodeur est rendu au pilote même quand le paquet n'a pas pu être fait.
- **`0024`** : le verrou des imports VAAPI est créé à l'initialisation du contexte Vulkan, plus au premier import, où deux fils pouvaient le créer à la fois. Chaque surface gardée tient une référence sur le contexte VAAPI d'origine : son adresse ne peut plus être reprise par un autre.
- **`0027`** : `ff_lpc_init` remet les poids de Hann à zéro avant toute allocation qui peut échouer, et libère ceux d'une initialisation précédente.
- **`0028`** : `ff_aac_pool_run` vérifie que le nombre de tâches tient sur 20 bits. Un fil endormi voit aussi l'arrêt de la réserve, même si le compteur de lots a fait le tour.
- **`0030`** : les MDCT des fils d'aide sont appelées par les fonctions du fil principal. On vérifie maintenant à l'ouverture que ce sont bien les mêmes ; sinon, un seul fil.
- **`0011`** et **`0029`** : seul le contexte de leurs hunks est refait.

**Vérifiés sans changement :**
- `0029` : `nmr_solve` n'a que des tampons locaux, et chaque treillis écrit son propre `chosen[]`.
- `0030` : les tâches ne modifient que l'état psychoacoustique de leur canal. La TNS (qui partage `s->lpc`) reste sur le fil principal.
- `0032` : `HAVE_PTHREAD_SETAFFINITY_NP` et `HAVE_SCHED_GETAFFINITY` sont bien définis. Le code est présent dans les FFmpeg amd64 et arm64 de `ffmpeg.sh`.

**Contrôles :**
- La série complète s'applique dans l'ordre comme le fait `build.sh`. Elle donne exactement l'arbre corrigé, avec le même flou qu'avant (seulement dans les parties inchangées de `0010`).
- AAC, portable (GCC 15), `exact.sh` : 136 fichiers sur 136 identiques à FFmpeg 9.1 d'origine, avec 1, 2, 4 fils et en automatique.
- AAC sous ThreadSanitizer (portable, GCC 15, `--toolchain=gcc-tsan`) : 15 encodages avec 4 fils, 2 fils et en automatique (5.1 à 640 kb/s, Heart et Interstellar en 5.1 et en stéréo, 128 kb/s, VBR `-q:a 2`). **Aucun avertissement**. Les sorties sont identiques à celles de la construction normale. Pour vérifier l'instrumentation, un programme témoin avec une course voulue est bien signalé.
- Pixel 6 (`~/cmp/av1-4k.mkv` du N100, 4K 10 bits, 240 images), le FFmpeg déployé contre le FFmpeg corrigé (`ffmpeg.sh` arm64), personne ne regardait :
  - `av1_bigocean` avec `bigocean_cpu=1` : `framemd5` identiques, sur trois passes ;
  - par `scale_g2d` (1920 de large, `input=auto` et `input=copy`, ce dernier passant par la lecture au processeur de `0014`) : `framemd5` identiques ;
  - le socket du démon est accepté (root) ;
  - format de sortie refusé : `strace` montre un `close(0)` avec l'ancien FFmpeg, plus aucun avec le nouveau ;
  - avec `bigocean_cpu=0`, une lecture au processeur n'est pas déterministe, déjà avec le FFmpeg déployé (deux passes donnent deux `framemd5` différents) : les caches ne sont pas invalidés, c'est voulu. Ce cas n'est pas un critère.
- `deploy/package/ffmpeg.sh` sur une copie (`git archive HEAD engine/ffmpeg` plus les patchs corrigés) se construit sans erreur, en amd64 comme en arm64 (amd64 : 78 min, la machine étant prise par d'autres constructions).

**Non fait :**
- `0013` fait aussi un `DMA_BUF_SYNC_START|READ` sans `END` sur chaque image du bloc. L'ajouter, à la libération de l'image, coûterait une seconde maintenance des caches par image 4K sur le chemin chaud. Avec le tas « system », ce `END` n'a pas d'autre effet. Laissé tel quel, à mesurer si on le veut.
- Le cache des projections de `0012` n'est vidé qu'à une nouvelle configuration de l'entrée. Une réponse fausse demanderait qu'une image hors V4L2 reprenne l'adresse et la taille exactes d'un tampon V4L2 libéré, dans la même configuration. Le décodeur v4l2m2m ne sort que des tampons V4L2.

## Durcissement, composants, veille et fuzzing (audit V1, zone 12.3, 2026-11-30)

L'audit V1 relevait quatre manques dans la construction de FFmpeg. Voici ce qui change, et ce que cela coûte.

### Les options de durcissement

**Ce qui change :** `build.sh` compile FFmpeg et toutes les bibliothèques qu'il construit avec ces options :
- `-fstack-protector-strong` : une sentinelle sur la pile des fonctions qui ont des tableaux ;
- `-D_FORTIFY_SOURCE=2` : les copies de la libc vérifiées quand la taille est connue. Tout est compilé en `-O2` ou `-O3`, ce qu'il faut pour que l'option agisse ;
- `-fstack-clash-protection` : la pile sondée page par page ;
- `-fcf-protection` sur x86-64, `-mbranch-protection=standard` sur arm64 : les marques de flot de contrôle (CET ; BTI et PAC) ;
- `-Wl,-z,relro,-z,now` : la table des adresses en lecture seule, résolue au démarrage.

Sont concernés FFmpeg, dav1d, x264, Chromaprint, et, sur x86-64, libva, gmmlib, le pilote iHD, libvpl et le runtime QSV. Les bibliothèques prises à Debian (x265, zimg, LAME, Vorbis…) restent comme Debian les construit.

**Pourquoi pas `--toolchain=hardened` :** FFmpeg 9.1 l'a toujours. Mais il met la sentinelle sur toutes les fonctions (`-fstack-protector-all`) et ajoute `-fno-strict-overflow`. Il n'a ni la protection contre les chocs de pile, ni CET.

**Une limite :** les marques CET et BTI sont émises dans le code C. Mais l'assembleur de FFmpeg et d'x264 ne les porte pas, ni celui de dav1d sur x86-64. Les programmes ne sont donc pas marqués pour que le noyau les impose. Sur le Pixel 6 (ARMv8.2), les instructions PAC ne font rien.

**Un garde-fou :** `build.sh` s'arrête si `ffmpeg` ou `ffprobe` perd RELRO, BIND_NOW, la sentinelle ou les appels fortifiés.

**Vérifié avec readelf** (à la manière de checksec), sur les paquets construits :

| amd64 | RELRO | Sentinelle | Appels fortifiés |
|---|---|---|---|
| `ffmpeg`, `ffprobe` avant | partiel | non | 0 |
| `ffmpeg`, `ffprobe` après | **complet** | **oui** | **9** |
| libva, libva-drm avant | partiel | non | 0 |
| libva, libva-drm après | complet | oui | 5 et 0 |
| gmmlib avant → après | partiel → complet | oui | 0 |
| runtime QSV (`libmfx-gen`) avant → après | complet | non → **oui** | 0 → 5 |
| pilote iHD avant → après | complet | non → **oui** | 0 → 8 |

Dans les bibliothèques statiques, les marques CET sont dans 21 objets sur 21 pour Chromaprint, 52 sur 99 pour dav1d et 59 sur 86 pour x264 : les autres sont de l'assembleur. Une sentinelle n'est posée que là où une fonction a un tableau sur la pile : 8 objets de Chromaprint, 24 de dav1d, 33 d'x264. Les bibliothèques de Debian ne changent pas : zimg et libnuma restent en RELRO partiel.

**Sur arm64 (compilation croisée)**, `ffmpeg` et `ffprobe` passent de même du RELRO partiel, sans sentinelle ni appel fortifié, au **RELRO complet, avec sentinelle et 9 appels fortifiés**. Les marques BTI sont dans tous les objets de dav1d (72 sur 72), car son assembleur les porte, dans 61 objets d'x264 sur 87 et dans les 21 de Chromaprint.

**La taille :** `ffmpeg` grossit de 1,1 % sur amd64 (24,56 → 24,82 Mo) et de 1,7 % sur arm64 (19,68 → 20,01 Mo).

### Le coût, mesuré

Sur le portable Ryzen 5 5600H (Ubuntu live, sur secteur, en Wi-Fi), rien d'autre ne tournait : le banc attend, et écarte un tour, si un autre FFmpeg tourne. L'ancien FFmpeg (HEAD, cache 32317056fc5b39e7) et le nouveau (d092a21c49f94971) sont lancés en alternance. Le premier tour est écarté, puis on prend la médiane de 7 tours. La série est faite deux fois. Les chaînes sont celles du serveur :
- **x264 :** 20 s d'Interstellar 4K HDR10, `zscale` vers 1080p, `tonemap_protoflix` (pic 1242, dynamique), x264 `veryfast` CRF 15 plafonné, 12 fils ;
- **AAC :** 5.1 à 640 kb/s, 60 s de son en float (48 kHz) ;
- **HEVC :** décodage seul de 20 s d'Interstellar 4K, 6 fils.

| Chaîne | Série | Ancien (s) | Durci (s) | Écart (durée) | Écart (temps processeur) |
|---|---|---|---|---|---|
| x264 4K HDR → 1080p, tons | 1 | 8,833 | 8,825 | −0,1 % | −0,4 % |
| | 2 | 8,894 | 8,918 | +0,3 % | −0,3 % |
| AAC 5.1, 640 kb/s | 1 | 0,925 | 0,920 | −0,5 % | −0,5 % |
| | 2 | 0,929 | 0,920 | −0,9 % | −1,0 % |
| Décodage HEVC 4K | 1 | 4,633 | 4,595 | −0,8 % | −0,8 % |
| | 2 | 4,566 | 4,577 | +0,3 % | +0,5 % |

**Le durcissement ne coûte rien de mesurable.** Les écarts restent sous 1 %, changent de signe d'une série à l'autre et restent dans l'étendue des mesures. Aucune option n'est donc retirée, pour aucune bibliothèque. Le Pixel n'a pas été mesuré. Sur ses cœurs (ARMv8.2), les instructions PAC et BTI ne font rien, et le reste des options est le même que sur x86-64.

**Les sorties sont identiques au bit près** entre l'ancien et le nouveau FFmpeg :

| Sortie | Ancien | Durci |
|---|---|---|
| chaîne x264 (un fil x264), `framemd5` des paquets | `55fc8145…` | `55fc8145…` |
| AAC 5.1, `framemd5` des paquets | `e548011e…` | `e548011e…` |
| décodage HEVC, `framemd5` des images | `6b62a25f…` | `6b62a25f…` |

**Pour x264, l'identité se vérifie sur un seul fil.** Avec le plafond de débit (`-maxrate`) et 12 fils, x264 dépend du rythme des fils. Le même programme donne alors un flux différent d'une fois à l'autre : 3 essais, 3 flux. Sans plafond, ou sur un fil, il est stable. Ce n'est pas lié au durcissement : l'ancien FFmpeg fait de même.

### Les décodeurs anciens : gardés et durcis

**Le propriétaire garde tout (2026-11-30).** ProtoFlix doit lire ce qu'une bibliothèque contient, vieux fichiers compris. Aucun décodeur n'est donc retiré. Ceux qu'on proposait d'ôter sont durcis à la place.

**Ce qui avait été retiré revient :**
- **TAK et Shorten,** avec leurs démuxeurs (`tak`, `shorten`) : il n'en manquait pas d'autre pour qu'ils servent ;
- **JPEG-LS et Targa.**

**La liste discutée ici est tranchée : tout reste.** Cela vaut pour `jpeg2000`, `indeo4` et `indeo5`, `h261`, les codecs de téléphonie (`g723_1`, `g729`, `adpcm_g722`, `adpcm_g726`, `gsm`, `gsm_ms`), `wmv3image` et `vc1image`, `mp3on4` et `mp3adu`, `atrac3p`, `wmavoice` et `tiff`.

**Le durcissement :**
- comme tout décodeur, ils tournent confinés (Landlock et seccomp, ou le service média) ;
- ils passent au fuzzing, avec les harnais de FFmpeg (`fuzz/decoders.sh`) ;
- deux défauts trouvés sont corrigés, par les patchs 0060 (Shorten) et 0061 (JPEG 2000).

Les détails et les mesures sont dans « Plus de formats lus ».

### La veille, planifiée

**`watch.sh` surveille désormais aussi :**
- Chromaprint ;
- Media3, dont l'extension FFmpeg part dans les applications. Les versions candidates sont écartées : GitHub présente 1.12.0-rc01 comme la dernière ;
- le NDK qui compile les décodeurs des applications. Une version corrective du même NDK est à prendre ; un NDK plus récent est à évaluer.

**Il sort en 2 quand une source ne répond pas.** Avant, une panne de réseau passait pour « tout est à jour ».

**Un défaut corrigé :** depuis l'ajout des pilotes Intel (2026-11-28), la boucle réutilisait `$1`. La vérification des bibliothèques Debian lisait alors un nom de dépôt au lieu de `BUNDLED.txt`. Hors de Debian 12, cette vérification est sautée, et le script le dit.

**Ce qu'elle a trouvé le 2026-11-30 :** **NDK r27d** est sorti (nous : r27c), une version corrective à prendre. Le NDK r30 existe aussi. Le reste est à jour, bibliothèques Debian comprises (vérifié dans un conteneur Debian 12).

**La planification proposée :** `deploy/systemd/protoflix-ffmpeg-watch.timer` et `.service`, une fois par jour. Le service lit un clone du dépôt et le `BUNDLED.txt` de la dernière version, sous un compte à part. Il n'a que le réseau et le droit d'écrire dans le clone. L'unité échoue quand quelque chose est plus récent, ou quand une source ne répond pas. Rien n'est activé nulle part : reste à choisir la machine et l'alerte (OnFailure, courriel).

### Le fuzzing des lecteurs de nos correctifs

**Trois cibles nouvelles,** sous AddressSanitizer et UndefinedBehaviorSanitizer :
- `fuzz/sei_fuzz.c` : les SEI HDR10 du 0009 ;
- `fuzz/startcode_fuzz.c` : la recherche des codes de début du 0006 ;
- `fuzz/av1_fuzz.c` : `leb128`, `lire_hdr` et `obu_seq` du 0013.

**Le code testé est celui des correctifs.** `fuzz/extract.sh` le tire du fichier `.patch`, et `fuzz/parsers.sh` construit et lance les trois. Chaque entrée est copiée dans un tampon de sa taille exacte. Une entrée qui fait échouer est gardée (`crash.bin`) et se rejoue.

**Ce qui est vérifié en plus de la mémoire :**
- pour le 0006, la sortie tient dans les 2 × la taille promis, et ne contient que des ensembles de paramètres ;
- pour le 0013, le décalage rendu reste dans le paquet.

**Les résultats,** avec les correctifs de HEAD (abec27b8), dans un conteneur Debian 12 limité à 1 cœur :

| Cible | Entrées | Chemin atteint | Erreurs |
|---|---|---|---|
| SEI (0009) | 33 millions | 1 paquet sur 3 avec mastering display | 0 |
| codes de début (0006) | 33 millions | 62 % des paquets rendent des ensembles de paramètres, 45 millions vérifiés | 0 |
| OBU AV1 (0013) | 33 millions | 18 % avec entête de séquence, 15 % avec métadonnées HDR | 0 |

Environ 3 minutes par cible pour 30 millions d'entrées. Pour vérifier le banc, on a introduit une lecture d'un octet de trop dans le 0006 : elle est trouvée en moins d'une seconde, et `crash.bin` la rejoue.

**Un piège :** sur un noyau à 32 bits d'aléa mmap (WSL2 6.x, Ubuntu 24.04), les sanitiseurs de gcc 12 bouclent parfois avant `main`, sur « AddressSanitizer:DEADLYSIGNAL ». `parsers.sh` lance donc les cibles sans aléa (`setarch -R`) quand c'est permis.

**Pas encore couvert :** les messages du démon du 0013 (`traiter_message`, `sortir_image`). Ils demandent son socket et ses dma-bufs. Leurs vérifications devraient devenir des fonctions pures, que la même cible prendrait.

**`tone.sh` et `dovi.sh`** demandent maintenant un FFmpeg sous UBSan aussi. Un comportement indéfini dans notre filtre compte comme une erreur, et l'entrée est gardée (`keep-*`). Celui du code de FFmpeg est compté à part (`ub.log`). Ils n'ont pas été relancés ici : il faut une construction de FFmpeg sous sanitiseurs.

### Les pires images de heart-50 : l'avance d'x264 (2026-11-30)

Sur heart-50, au N100, nos 5 % pires images étaient au niveau de Jellyfin (85,70 contre 85,85, section précédente). Recherche de la cause, puis vérification sur toutes les scènes.

**Conditions.** Mesure de l'étape A, comme `bench/embyq.py` : notre image juste avant l'encodage (FFV1 sans perte, `zscale` bicubique), encodée par x264 comme le serveur (`veryfast`, CRF 15, plafond 8 Mb/s, réserve 16 Mb, `subme=3:trellis=1:me=dia`, 4 fils, nos images clés). Encodages sur le N100 (`~/cmp/ff-main`, `nice`). Note sur le PC de développement (FFmpeg 9.0.2 de Gyan, `vmaf_v0.6.1`, 4 fils, luminance seule). Travail dans `~/cmp/pires5`. Débit fait (kb/s) · VMAF moyen / 5 % pires.

**Le bruit.** Le même encodage à 4 fils, refait quatre fois : 85,45, 85,70, 85,72 et 85,98 sur les pires images. Notre écart avec Jellyfin (85,85) était donc dans le bruit. Mais nous étions à égalité, pas devant.

**La cause.** Nos pires images sont les images 17 à 23 et 39 à 51 (0,7 à 2,1 s). Le début de la scène est facile : à CRF 15, x264 y dépense 18,5 Mb/s pendant la première demi-seconde (VMAF 99,4). La réserve du plafond est alors vidée. Le passage difficile arrive à 0,7 s : il n'a plus que 8,4 à 8,8 Mb/s, et tombe à 80-85. Avec `rc-lookahead=10` (celui de `veryfast`), x264 voit 10 images d'avance seulement. Il ne voit pas venir le passage difficile. Les pires images de Jellyfin sont ailleurs, réparties sur la scène. Sur ce passage, il dépense 12 Mb/s : son plafond est de 11,36 Mb/s.

**Les pistes, sur heart-50** (une mesure chacune ; le bruit est d'environ ±0,3) :

| Piste | Réglage | Débit · VMAF |
|---|---|---|
| Référence | réglage du serveur | 8 617 · 96,87 / 85,45 |
| Jellyfin | son encodage, contre sa propre image | 6 099 · 92,55 / 85,85 |
| Recherche de mouvement | `me=hex` | 8 583 · 96,91 / 85,57 |
| | ancien `subme=4` | 8 623 · 95,95 / 80,34 |
| | `veryfast` seul | 8 602 · 95,46 / 79,62 |
| Fils | 1 / 2 / 8 / 12 | 85,52 / 85,75 / 86,20 / 85,92 et 87,22 |
| Réserve (VBV) | 1× le plafond | 8 267 · 96,66 / 85,40 |
| | 3× | 8 938 · 97,07 / 86,24 |
| | 4× | 9 266 · 97,19 / 86,55 |
| | `vbv-init=0.5` | 7 952 · 95,96 / 79,90 |
| | CRF 18 / CRF 20 | 85,56 / 85,74 |
| | plafond de Jellyfin (11,36 Mb/s) | 12 144 · 98,61 / 92,85 |
| Images clés | `scenecut=0` | 8 633 · 96,87 / 84,54 |
| AQ, psy | `aq-mode=2` / `aq-mode=3` | 85,28 / 84,32 |
| | `aq-strength=0.6` | 8 545 · 97,44 / 86,86 |
| | `psy-rd=0:0` | 8 619 · 96,93 / 85,31 |
| Avance | `rc-lookahead=15` | 8 648 · 97,23 / 88,08 |
| | `rc-lookahead=20` | 8 649 · **97,56 / 91,37** |
| | `rc-lookahead=30` | 8 654 · 97,67 / 91,60 |
| | `rc-lookahead=40` | 8 626 · 97,76 / 91,79 |
| | `mbtree=0` | 8 602 · 96,58 / 86,21 |
| | `rc-lookahead=20:mbtree=0` | 8 607 · 97,19 / 90,97 |
| | `qcomp=0.7` | 8 584 · 96,87 / 86,31 |

- **Seule l'avance change le résultat.** Avec 20 images, x264 garde de la réserve au début : 14,3 Mb/s la première demi-seconde, puis 10 à 11,5 sur le passage difficile. Les pires images passent de 85,5 à 91,4. Le gain reste sans `mbtree` : il vient du contrôle de la réserve, pas de l'arbre.
- `me=dia` n'y est pour rien (`me=hex` : 85,57). Le nombre de fils non plus. Une réserve plus grande gagne un peu, mais dépasse le plafond donné au client. Le CRF ne change rien : c'est la réserve qui limite.
- Avec `rc-lookahead=20`, le nombre de fils compte peu : 2 fils 91,55 ; 8 fils 90,46 ; 12 fils 89,92 (30 : 90,77 ; 40 : 91,08).

**Les 15 scènes d'`embyq`, N100, 4 fils, plafonds réels** (8 Mb/s ; 3,50 pour Forrest, 5,43 pour Interstellar, 6,39 pour L'Odyssée DV). `rc-lookahead=15` : moyenne de deux passes (elles diffèrent de 0,4 au plus, 0,15 hors odydv-10). Entre parenthèses, l'écart sur les pires images avec le réglage actuel :

| Scène | Jellyfin | Réglage actuel (10) | 15 (deux passes) | 20 |
|---|---|---|---|---|
| heart-10 | 88,76 / 85,50 | 8 390 · 95,54 / 93,96 | 8 618 · 95,64 / 94,12 (+0,16) | 8 613 · 95,66 / 94,49 (+0,53) |
| heart-50 | 92,55 / 85,85 | 8 615 · 96,94 / 85,72 | 8 624 · 97,21 / 87,88 (+2,16) | 8 642 · 97,55 / 91,33 (+5,61) |
| heart-90 | 90,74 / 83,81 | 8 290 · 98,88 / 94,49 | 8 472 · 98,89 / 94,46 (-0,03) | 8 539 · 98,90 / 94,46 (-0,03) |
| forrest-10 | 89,95 / 86,43 | 3 769 · 96,78 / 93,80 | 3 766 · 96,88 / 94,35 (+0,55) | 3 764 · 96,95 / 95,01 (+1,21) |
| forrest-50 | 91,73 / 84,30 | 3 779 · 98,13 / 93,61 | 3 780 · 98,17 / 93,60 (-0,01) | 3 780 · 98,19 / 93,85 (+0,24) |
| forrest-90 | 89,91 / 85,76 | 3 741 · 96,70 / 93,41 | 3 716 · 96,76 / 93,74 (+0,33) | 3 715 · 96,79 / 93,79 (+0,38) |
| inter-10 | 94,76 / 90,56 | 5 848 · 99,47 / 97,12 | 5 851 · 99,46 / 97,06 (-0,06) | 5 853 · 99,45 / 97,13 (+0,01) |
| inter-50 | 92,04 / 89,80 | 4 421 · 96,57 / 95,53 | 4 600 · 96,62 / 95,78 (+0,25) | 4 696 · 96,68 / 95,89 (+0,36) |
| inter-90 | 92,66 / 89,35 | 5 753 · 97,79 / 95,91 | 5 767 · 97,84 / 96,03 (+0,12) | 5 769 · 97,83 / 95,98 (+0,07) |
| ody10-10 | 89,91 / 82,23 | 8 634 · 97,37 / 91,69 | 8 644 · 97,45 / 92,83 (+1,14) | 8 656 · 97,53 / 93,37 (+1,68) |
| ody10-50 | 87,65 / 82,90 | 8 601 · 97,33 / 93,45 | 8 602 · 97,34 / 93,39 (-0,06) | 8 605 · 97,40 / 93,49 (+0,04) |
| ody10-90 | 88,03 / 84,11 | 8 586 · 96,45 / 93,66 | 8 594 · 96,45 / 93,52 (-0,14) | 8 599 · 96,48 / 93,62 (-0,04) |
| odydv-10 | 88,29 / 82,46 | 6 886 · 94,12 / 87,33 | 6 879 · 94,20 / 87,46 (+0,13) | 6 891 · 94,23 / 87,82 (+0,49) |
| odydv-50 | 87,35 / 82,20 | 6 863 · 96,20 / 92,05 | 6 862 · 96,31 / 92,44 (+0,39) | 6 856 · 96,33 / 92,80 (+0,75) |
| odydv-90 | 88,16 / 84,12 | 6 505 · 95,53 / 93,14 | 6 594 · 95,62 / 93,32 (+0,18) | 6 607 · 95,67 / 93,43 (+0,29) |

- **20 ne perd nulle part au-delà du bruit** (au pire −0,04) et gagne jusqu'à +5,61 sur les pires images. Jellyfin reste derrière de 5,4 points au moins (odydv-10).
- **15 ne perd nulle part non plus** (au pire −0,14), mais gagne moitié moins : +2,16 sur heart-50, +1,14 sur ody10-10.
- `rc-lookahead=30` (une passe) : 91,61 sur heart-50, mais ody10-50 −0,37.

**Le portable, 12 fils** (Ryzen 5 5600H, Ubuntu live, `bench/cpu_vmaf.py`, ses plafonds : 8 Mb/s pour Heart, 3,5 pour Forrest et Interstellar, 6,5 pour Parfaits). Moyenne de deux passes par réglage. D'autres agents tournaient en même temps : la qualité n'en dépend pas.

| Scène | Réglage actuel (10) | 15 | 20 |
|---|---|---|---|
| heart-10 | 7 998 · 95,39 / 93,03 | 8 316 · 95,54 / 93,62 (+0,59) | 8 580 · 95,65 / 94,25 (+1,21) |
| heart-50 | 8 541 · 96,78 / 86,98 | 8 586 · 96,91 / 87,30 (+0,31) | 8 554 · 97,13 / 89,14 (+2,16) |
| heart-90 | 8 062 · 98,78 / 94,46 | 8 132 · 98,78 / 94,48 (+0,02) | 8 184 · 98,77 / 94,52 (+0,06) |
| forrest-10 | 3 702 · 96,68 / 94,40 | 3 694 · 96,75 / 94,23 (-0,17) | 3 687 · 96,80 / 93,84 (-0,56) |
| forrest-50 | 3 753 · 98,03 / 93,35 | 3 750 · 98,03 / 93,41 (+0,07) | 3 746 · 98,03 / 93,36 (+0,02) |
| forrest-90 | 3 688 · 96,65 / 93,52 | 3 642 · 96,66 / 93,13 (-0,39) | 3 679 · 96,70 / 93,50 (-0,02) |
| inter-10 | 3 720 · 98,52 / 95,31 | 3 735 · 98,52 / 95,22 (-0,08) | 3 741 · 98,51 / 94,35 (-0,96) |
| inter-50 | 3 588 · 96,35 / 95,40 | 3 540 · 96,37 / 95,44 (+0,04) | 3 530 · 96,35 / 95,37 (-0,04) |
| inter-90 | 3 638 · 96,85 / 94,48 | 3 640 · 96,84 / 94,38 (-0,10) | 3 665 · 96,85 / 94,04 (-0,44) |
| parfaits-10 | 6 920 · 95,84 / 91,70 | 6 938 · 95,80 / 91,56 (-0,15) | 6 929 · 95,77 / 91,80 (+0,10) |
| parfaits-50 | 6 966 · 96,07 / 91,76 | 6 980 · 96,14 / 92,44 (+0,68) | 6 992 · 96,17 / 92,50 (+0,74) |
| parfaits-90 | 6 977 · 99,53 / 96,76 | 6 990 · 99,53 / 96,90 (+0,14) | 7 003 · 99,50 / 96,78 (+0,02) |

- **À 12 fils, 20 a un bilan mitigé.** Heart gagne (+1,21 et +2,16). inter-10 perd 0,96 sur les pires images, inter-90 0,44, forrest-10 0,56. Les deux passes de l'actuel ne diffèrent que de 0,04 sur inter-10 : la perte est réelle.
- **15 n'y gagne presque plus sur heart-50** : +0,31, dans le bruit (passes à 87,67 et 86,93 ; l'actuel à 86,61 et 87,36). Il perd 0,39 sur forrest-90 (93,10 et 93,16 contre 93,62 et 93,41).
- **Les pertes de 20 sont dans la première seconde.** Avec plus d'avance, x264 garde plus de réserve au départ : 3,8 Mb/s au lieu de 4,7 la première demi-seconde d'inter-10. Les images 5 à 15 tombent de 95,5 à 94.
- Elles dépendent des fils et du plafond. Sur le portable, inter-10 à 3,5 Mb/s, avec 20 : 4 fils +0,12 ; 6 fils −0,48 ; 8 fils −0,80 ; 12 fils −0,85 à −1,06. forrest-10 : 4 fils +1,06 ; 6 fils +0,38 ; 8 fils −0,09 ; 12 fils −0,52. Au N100, Interstellar a son vrai plafond (5,43 Mb/s) : aucune perte.
- `vbv-init=1` avec 20, à 12 fils : inter-10 94,70, forrest-10 94,00, heart-50 88,67. Les pertes diminuent sans disparaître.
- Partout, nous restons au-dessus de Jellyfin (tableau « Face à l'encodage de Jellyfin ») : de 3,3 points au moins sur les pires images (heart-50).

**Le coût, au N100** (chaîne processeur du serveur sur 30 s de Heart 4K : décodage, `zscale` vers 1080p, x264 à 4 fils, sortie nulle ; puis le temps jusqu'au premier segment HLS de 1 s). 10, 15 et 20 en alternance, quatre passes, la première écartée, médiane des trois autres. Avant chaque passe, aucun autre processus ne tournait (vérifié ; les bancs d'autres agents attendaient). 14 h 23 à 14 h 29.

| | Durée | Processeur (user) | Premier segment |
|---|---|---|---|
| `rc-lookahead=10` (avant) | 25,02 s | 97,15 s | 1 686 ms |
| `rc-lookahead=15` | 25,07 s (+0,2 %) | 97,09 s | 1 886 ms (+0,20 s) |
| `rc-lookahead=20` | 25,27 s (+1,0 %) | 97,32 s (+0,2 %) | 2 083 ms (+0,40 s) |

- Le premier segment arrive plus tard : x264 attend 5 ou 10 images de plus avant de rendre la première. Au N100, la chaîne tourne à 29 images/s environ : 10 images font 0,35 s.
- Une première série (10, 20, 30) avait donné les mêmes écarts : 24,90, 25,15 et 25,37 s ; 1 671, 2 044 et 2 310 ms.

**Retenu : `rc-lookahead=20`** dans `x264Settings[0]` (2026-11-30). La règle de l'utilisateur : 15 si il ne perd nulle part et garde un net gain sur heart-50, sinon 20. 15 ne perd presque nulle part, mais son gain sur heart-50 disparaît à 12 fils (+0,31) et il perd 0,39 sur forrest-90 à 12 fils. 20 règle heart-50 (+5,6 au N100, +2,2 à 12 fils). Ses prix : 0,4 s de plus avant le premier segment au N100, 1 % de temps, et jusqu'à 1 point sur la première seconde d'une scène à bas plafond avec 6 fils ou plus. Les réglages rapides (`Faster`) gardent l'avance de `veryfast`.

### Décodage HEVC sur le processeur : prédiction pondérée et blocs préchargés (2026-11-30)

Le décodage HEVC fait 70 à 87 % du temps d'une conversion sur le processeur seul. Deux correctifs le raccourcissent : `patches/0040` et `patches/0041`. Aucun ne change une image : les `framemd5` sont identiques.

**Profil.** `perf`, Forrest 4K HDR10, 6 fils, portable. Avant : la compensation de mouvement fait 55 % du décodage. Un tiers de ce temps passe dans la prédiction pondérée (`put_uni_w`, `put_bi_w`), en SSE4, en deux passes, 8 pixels à la fois. Le reste : filtre de blocs 9 % (`v_loop_filter_luma` en AVX, sans AVX2), SAO 4 % (surtout la copie du bloc), calcul des bords 6 %, CABAC et résidus 4 %, noyau et libc 7 %. Les fonctions AVX2 de FFmpeg 9.1 couvrent déjà la compensation non pondérée de 16 à 64 pixels.

**0040 : poids par défaut sans pondération.** x265 (`weightp`, actif par défaut) annonce la prédiction pondérée dans le PPS. Mais dans nos films, chaque tranche envoie les poids par défaut (poids 1 << denom, décalage 0). Dans ce cas, le calcul pondéré donne exactement le même nombre que le calcul simple : (v·2^d + 2^(d+k−1)) >> (d+k) = (v + 2^(k−1)) >> k. FFmpeg prenait pourtant le chemin pondéré. Le correctif prend le chemin simple : AVX2, une seule passe. Forrest, Interstellar et Heart sont concernés ; L'Odyssée HDR10 n'annonce pas de pondération.

**0041 : blocs de référence préchargés.** En 4K 10 bits, une ligne d'image fait 7 680 octets : chaque ligne d'un bloc de référence est dans sa propre page. Les préchargeurs du processeur ne suivent pas. Le décodeur attendait donc la mémoire à chaque ligne : le nombre d'instructions baissait de 34 % avec 0040, mais les cycles de 3 % seulement. Le correctif demande toutes les lignes du bloc (luma puis chroma, filtres compris) avant l'interpolation. Précharger aussi le bloc de destination a été essayé : plus lent sur le N100 (+6 %) et sur Zetta (+6 %), écarté.

**Conditions.** FFmpeg 9.1 réduit au décodeur HEVC, compilé par gcc 15 sur le portable avec les options de durcissement de `build.sh` (statique pour Zetta). « Avant » est 9.1 sans correctif HEVC, « après » 9.1 + 0040 + 0041. Décodage seul, `-f null`. Passes alternées, la première jetée, médiane de 5. Une passe est rejetée si d'autres processus ont pris du processeur pendant elle (bancs d'autres agents ce jour-là). Fils du décodeur : ceux du serveur (`decodeThreads`, la moitié des fils logiques, 2 à 6).

**N100** (4 cœurs, AVX2), 30 s :

| Film | Fils | Avant | Après | Processeur avant → après |
|---|---|---|---|---|
| Forrest | 2 (serveur) | 11,61 s | **9,46 s (−18,5 %)** | 22,2 → 17,7 s (−20 %) |
| Interstellar | 2 (serveur) | 12,74 s | **10,32 s (−19 %)** | 25,0 → 20,1 s (−20 %) |
| Forrest | 4 | 7,95 s | 6,87 s (−14 %) | 26,8 → 21,6 s |
| Interstellar | 4 | 8,37 s | 7,44 s (−11 %) | 29,9 → 25,8 s |

10 s, 2 fils : Heart (8 bits) 5,67 → 5,37 s (−5 %, tout par 0040) ; L'Odyssée HDR10 6,57 → 6,38 s (−3 %, tout par 0041). En 1080p (extraits encodés par x265 pour l'essai), 10 bits −7 %, 8 bits −6,5 %.

**Zetta** (i5 M480, SSE4.2 sans AVX, 2 fils comme le serveur), 10 s : Forrest 8,19 → **6,98 s (−15 %)**, Interstellar 9,17 → **7,93 s (−13,5 %)**. Le processeur baisse d'autant. Sur Zetta, 0040 seul ne gagne que 1 à 2 % : sans AVX2, les deux chemins sont en SSE4. Le gain vient de 0041.

**Portable** (Ryzen 5 5600H, AVX2) :

| Film | 1 fil, 8 s : avant → après | 6 fils (serveur), 30 s : avant → après |
|---|---|---|
| Forrest | 3,72 → 3,36 s (−10 %) | 6,28 → 6,22 s (au bruit près) |
| Interstellar | 4,23 → 3,97 s (−6 %) | 7,08 → 6,89 s (−3 %) |
| L'Odyssée HDR10 | 7,67 → 7,55 s (−1,6 %) | 7,30 → 7,27 s |
| Heart (8 bits) | 6,91 → 6,71 s (−3 %) | 5,62 → 5,72 s (+2 %) |

Sur le portable, à 6 fils, le gain disparaît : son cache de 16 Mio et ses préchargeurs font déjà le travail. Sur Heart, 0041 coûte 1,6 % (0040 y gagne 4 %).

**Construction de production** (`deploy/package/ffmpeg.sh`, Debian 12, gcc 12 ; HEAD contre HEAD + 0040 + 0041, cache `1ed6502b13bc3092`). Portable, même méthode :

| Film | 1 fil, 8 s | 6 fils (serveur), 30 s |
|---|---|---|
| Forrest | 3,68 → **3,30 s (−10 %)** | 6,23 → **6,00 s (−4 %)**, processeur 26,9 → 25,9 s |
| Interstellar | 4,19 → **3,90 s (−7 %)** | 6,94 → 6,90 s, processeur 38,3 → 37,8 s |

N100, Forrest, 2 fils (serveur), 30 s : 11,71 → **9,56 s (−18 %)**, processeur 22,3 → 17,8 s (−20 %). Interstellar n'a pas été refait avec ces constructions (N100 pris par d'autres bancs).

**Exactitude.** `framemd5` identiques avant et après : les 5 films (Forrest, Interstellar, L'Odyssée HDR10 et DV, Heart), à 1 fil, 2 ou 6 fils par images, 4 fils par tranches, 12 fils images+tranches ; 6 flux x265 faits pour l'essai, en 8 et 10 bits, dont une taille impaire, avec de vrais poids (22 à 42 tranches à poids non nuls) ; sur le portable (AVX2), le N100 (44 comparaisons) et Zetta (SSE4). Les deux constructions de production donnent aussi les mêmes `framemd5` sur les 4 films, 6 fils, 30 s. Aucune fonction assembleur n'est touchée : checkasm n'a rien de nouveau à vérifier.

**Les fils du décodeur, piste pour le serveur.** Tous nos films sauf L'Odyssée HDR10 sont encodés en WPP (`entropy_coding_sync`). FFmpeg peut alors décoder les lignes d'une même image en parallèle (`-thread_type slice`) au lieu d'images entières. Les fils partagent la même image, donc le même cache. Mesuré avec 0040 + 0041, 30 s :

| Machine, film | Images ×N (serveur) | Tranches ×N |
|---|---|---|
| Portable, Forrest, 6 fils | 5,80 s · 24,6 s proc. | **4,87 s (−16 %)** · 24,0 s |
| Portable, Interstellar, 6 fils | 6,31 s · 34,4 s | **5,71 s (−10 %)** · 28,7 s (−17 %) |
| N100, Forrest, 2 fils | 9,46 s · 17,7 s | **8,86 s (−6 %)** · 17,1 s |
| N100, Forrest, 4 fils | 6,86 s · 21,6 s | **6,15 s (−10 %)** · 21,5 s |

Sans WPP (L'Odyssée HDR10), les tranches ne donnent qu'un fil : 26,9 s au lieu de 6,8 s sur le portable. Le serveur devrait donc lire le drapeau dans le PPS (hvcC) avant de choisir. Pas encore fait.

**Reste à faire.** Le filtre de blocs luma 10 bits en AVX2, deux bords de 8 lignes à la fois (environ 2 % attendus). La copie du bloc avant le SAO (environ 1 %). La pondération réelle (fondus) en AVX2 : rare dans nos films. Le choix des fils par WPP côté serveur.

### N100 : premier segment sur le processeur seul, face à Jellyfin et Emby (relevé le 2026-11-30)

Tiré du brut `~/cmp/resultats2.jsonl` (banc du 2026-11-28, section « N100, extraits corrigés » : extraits corrigés, `banc_portable.py`, deux passes). Jellyfin 12.4 et Emby 4.10 y convertissent sur le processeur seul (essais `cpu-*`) ; Jellyfin aussi par l'iGPU (`qsv-*`) ; ProtoFlix par l'iGPU (`direct-*`, sa vraie chaîne sur cette machine). Premier segment, de la demande au premier segment reçu :

| Extrait | ProtoFlix (iGPU) | Jellyfin QSV | Jellyfin processeur | Emby processeur |
|---|---|---|---|---|
| Heart 4K SDR | **0,32 s** | 1,01-1,03 s | 4,38-4,48 s | 2,49-2,61 s |
| Interstellar 4K HDR10 | **0,52-0,57** | 1,50-1,51 | 4,76-4,81 | 2,09-2,10 |
| Forrest 4K HDR10 | **0,47** | 1,20-1,21 | 3,85-3,86 | 1,77-1,80 |
| Parfaits 1080p (son seul) | **0,31-0,32** | 0,69-0,92 | 0,59-0,69 | 0,53-0,86 |

ProtoFlix forcé sur le processeur (x264), Heart seulement : 1,69 s avec `rc-lookahead` 10, 2,08 s avec 20 (section des pires images de heart-50, 63ba5d57). Il reste devant Emby (2,49-2,61 s) et Jellyfin (4,38-4,48 s) sur le processeur. Les chiffres ProtoFlix de ce tableau datent du serveur du 2026-11-28 ; le banc complet de 10:34 donne depuis 0,26 à 0,45 s.

### Pixel 6 : le HEVC 10 bits décodé en NEON (2026-11-30, après-midi)

Travail d'un agent, sur le Pixel en lecture seule pour Jellyfin et `protoflix-test`, personne ne regardait (vérifié avant chaque passe : pas de `progress` dans le journal, pas de `ffmpeg` de `protoflix-media` ni de Jellyfin, pas de série d'un autre agent). Décodage logiciel seul (`-an -sn -dn -f null`), `taskset` par grappe, médiane de 5 passes alternées, le téléphone refroidi sous 55 °C avant **chaque** passe ; une passe pendant laquelle un autre travail a démarré est refaite.

**Le constat.** FFmpeg 9.1 n'a, sur aarch64, aucune compensation de mouvement HEVC en 10 bits : `qpel`/`epel` (put, uni, bi, uni_w, bi_w) restent en C, comme la bande SAO et les prédictions intra. En 8 bits, seule la bi-prédiction pondérée (`bi_w` h, v, hv) reste en C. Et notre construction de production (GCC 12) n'auto-vectorise pas (`-fno-tree-vectorize`, voir l'AAC) : ce C est scalaire dans les programmes livrés. Profil (échantillonneur `perf_event_open` maison, X1 + A76, 4 fils, Interstellar 4K HDR10, FFmpeg 9.1 compilé avec symboles) : la compensation de mouvement 10 bits en C fait **environ 70 %** du temps (`qpel_bi_hv` 7,3 %, `pel_bi_pixels` 6,5 %, `luma_hv` 5,9 %, `epel_bi_hv` 4,9 %, `qpel_bi_h` 4,8 %...), le filtre de boucle NEON 4 %, CABAC 1,2 %. En 8 bits (Heart) : `qpel_bi_w_hv` 4,5 %, `epel_bi_w_hv` 4,0 %, `qpel_bi_w_v`/`_h` 5 %, le reste déjà en assembleur. H.264 1080p (Les Parfaits Arnaques) : couvert (CABAC 21 %, filtre et MC en NEON) ; rien à gagner là.

**`0050-hevc-arm64-mc-10-bits-neon.patch`** : un fichier d'intrinsèques NEON (`libavcodec/aarch64/hevcdsp_mc_neon.c`), branché à la fin de `ff_hevc_dsp_init_aarch64` :
- toutes les fonctions `qpel`/`epel` 10 bits, largeurs 4 à 64 (la largeur 2 reste en C) ; la bi-prédiction pondérée 8 bits (`bi_w` h, v, hv) ; la bande SAO 10 bits (une table de 32 décalages par `tbl`) ; la copie `uni` 10 bits (le C appelle `memcpy` à chaque ligne).
- **même image** : les sommes qui peuvent dépasser 16 bits sont faites en 32 bits, comme le C en `int`. Les prises dont les coefficients font au plus 32 en valeur absolue sont additionnées en 16 bits (32 × 1023 tient ; le débordement intermédiaire s'annule), seules les grosses (58, 40, 17...) passent en 32 bits : deux fois moins de multiplications 32 bits pour la première passe. Le bi sans débordement : `(v + s2 + off) >> k` = `srshr(shadd(v, s2), k - 1)`.
- **preuves** : `checkasm` (hevc_pel 621 tests, hevc_sao, tout checkasm 3859 tests, plusieurs graines, sur le Pixel), et `framemd5` identiques à FFmpeg 9.1 d'origine sur 9 films (Interstellar, Forrest Gump, The Odyssey, Heart en 8 bits, Firefox 1080p 10 bits, Casino Royale, Moana, Avatar DV, Skyfall ; 6 s chacun, 1 et 8 fils) : **18 sur 18**, avec la construction de travail (GCC 14) comme avec celle de `ffmpeg.sh` (GCC 12).

**Mesures**, construction de `ffmpeg.sh` (HEAD + `0050`) face au FFmpeg déployé dans `protoflix-test` (HEAD, même `configure`), Interstellar à 30 min (8 s, 4 s sur les A55), durée / processeur :

| Cœurs | déployé | + `0050` | gain |
|---|---|---|---|
| X1 + A76 (4-7), 4 fils | 7,44 / 25,3 s | **4,46 / 14,4 s** | −40 % / −43 % |
| A55 (0-3), 4 fils | 17,79 / 63,5 s | **10,02 / 33,8 s** | −44 % / −47 % |
| les 8, 8 fils | 7,10 / 39,0 s | **4,18 / 20,5 s** | −41 % / −48 % |
| Heart 8 bits, X1 + A76 | 5,54 / 18,6 s | **4,80 / 16,4 s** | −13 % / −12 % |

Interstellar (24 i/s) passe de 27 à 46 images par seconde sur les 8 cœurs, et de 0,22 à 0,40 fois le temps réel sur les seuls A55. Départ des passes 51-54 °C, fin de passe 54-56 °C sur les A55, 63-69 °C sur les gros cœurs.

**Avec les `0040`/`0041` d'un autre agent** (poids par défaut sans pondération, blocs de référence préchargés ; constructions de travail GCC 14, qui auto-vectorise le C : les écarts sont donc plus petits qu'en production) :

| Interstellar | 9.1 d'origine | `0040`+`0041` | + `0050` |
|---|---|---|---|
| X1 + A76, 4 fils | 4,86 / 15,7 s | 4,98 / 16,1 | **4,56 / 15,2** |
| A55, 4 fils | 11,72 / 41,7 s | 8,48 / 29,5 | **7,18 / 24,3** |
| The Odyssey, X1 + A76 | | 12,78 / 46,6 | **11,73 / 43,2** |
| Heart 8 bits, X1 + A76 | 5,10 / 17,1 | 4,46 / 14,8 | 4,55 / 15,2 |
| X1 seuls (6-7), 2 fils, 6 s | 4,48 / 8,18 | 4,49 / 8,32 | **3,93 / 7,22** |
| A55 seuls, 4 fils, 2e série | 12,18 / 42,1 | 8,62 / 29,6 | **7,24 / 24,3** |

Sur les gros cœurs mélangés, les passes sont bimodales (le planificateur pose les fils sur un X1 ou un A76) : les A55 seuls donnent les écarts les plus sûrs. Sur les A55 (cœurs dans l'ordre), `0040`+`0041` font à eux seuls −29 %, surtout par le préchargement. Un préchargement dans les fonctions (toutes les lignes du bloc avant de filtrer, sans `0040`/`0041`) donne le même résultat que `0041` : 7,30 / 24,7 s sur les A55, 3,80 / 6,94 s sur les X1. Il est retiré de `0050` pour ne pas doubler celui de `0041`.

**Banc des fonctions** (`checkasm --bench`, un X1, largeur 32, face au C de GCC 14 qui est auto-vectorisé ; face au C scalaire de production l'écart est bien plus grand) : `qpel_h` 2,2×, `qpel_v` 2,4×, `qpel_hv` 1,5×, `qpel_bi_h`/`_v` 2,5×, `qpel_bi_hv` 1,7×, `pel_bi_pixels` 3,1×, `epel_bi_hv` (16) 1,8×, `qpel_uni_w_h` 1,7×, `qpel_bi_w_hv` 1,5× ; en 8 bits `qpel_bi_w_hv` 1,2×. La copie `uni` NEON est plus lente que `memcpy` au banc (0,8×) et neutre en décodage (libc + copie : 6,6 % contre 6,5 %).

**Ce qui reste** (profil après `0050` + `0040`/`0041`, Interstellar) : la compensation de mouvement 10 bits fait encore ~45 %, surtout la seconde passe de `hv` (8 prises sur des valeurs de 16 bits, sommées en 32 bits : rien à regrouper) et les copies `pixels`/`bi_pixels`, bornées par la mémoire ; libc 5 %, le filtre de boucle 4-6 %, `ff_hevc_hls_filter` et `deblocking_boundary_strengths` (C, toutes profondeurs) 6-7 %. Pas encore faits : les prédictions intra 10 bits (< 0,5 % ici), la transformée 4×4 DST 10 bits, le `chroma_mc` H.264 10 bits (aucun H.264 10 bits sur le Pixel), la largeur 2. L'assembleur à la main ne donnerait guère plus sur le filtre : le code que GCC tire des intrinsèques est déjà serré (vérifié au désassembleur).

### Les fils du décodeur dans le serveur : WPP (2026-11-30, après-midi)

La piste ci-dessus est en place. À l'analyse, le serveur lit les données du codec de chaque flux HEVC (`ffprobe -show_entries stream=extradata -show_data`, quelques centaines d'octets). Il en tire les PPS et regarde `entropy_coding_sync_enabled_flag`. Si tous les PPS l'ont, le flux est marqué WPP (colonne `media_streams.wpp`, migration 00059). Décodé sur le processeur, il l'est alors par lignes d'une même image (`-thread_type slice`), avec autant de fils qu'avant. Sans WPP, sans données (MPEG-TS) ou décodé par la carte : rien ne change. Les fichiers déjà analysés le sont à nouveau (version d'analyse 6).

**Conditions.** La chaîne du serveur telle que `TestBanc` la construit (`BANC_CPU=1`, 1080p) : décodage, `zscale`, `tonemap_protoflix` au pic de chaque scène, x264 avec ses réglages du jour. Notre FFmpeg de production avec 0040 et 0041. Sortie `-f null` pour la chaîne, HLS fMP4 pour le premier segment (temps jusqu'au premier segment écrit). Images et tranches alternées, première passe jetée, médiane de 5. Une passe est rejetée si d'autres processus ont pris du processeur pendant elle.

**Portable** (Ryzen 5 5600H ; 6 fils de décodage, x264 en 12 fils) :

| Film | Chaîne, 30 s : images → tranches | Processeur | 1er segment au début | 1er segment après un saut (60 s) |
|---|---|---|---|---|
| Forrest | 10,14 → **9,41 s (−7 %)** | 102 → 91 s (−11 %) | 1,35 → **1,17 s (−13 %)** | 1,62 → **1,34 s (−17 %)** |
| Interstellar | 12,93 → **12,14 s (−6 %)** | 134 → 118 s (−12 %) | 1,73 → **1,48 s (−14,5 %)** | 2,06 → **1,84 s (−10,5 %)** |

**N100** (2 fils de décodage, x264 `superfast` en 4 fils, comme le serveur l'y choisit) :

| Film | Chaîne, 30 s | Processeur | 1er segment au début | Après un saut |
|---|---|---|---|---|
| Forrest | 15,40 → 15,82 s (+3 %) | 56,7 → 55,8 s | 1,46 → **1,40 s (−4 %)** | 2,15 → **1,97 s (−8 %)** |
| Interstellar | 19,74 → 19,90 s (+1 %) | 72,6 → 72,4 s | 1,78 → **1,71 s (−4 %)** | 2,30 → **2,22 s (−3 %)** |

- **Sur le portable, tout va plus vite**, avec un huitième de processeur en moins.
- **Sur le N100, le premier segment arrive plus tôt**, mais la chaîne entière va aussi vite à 1 à 3 % près. Avec 2 fils de décodage et x264 à côté, partager une image ne gagne plus rien.
- **Sans WPP, les tranches seraient une erreur** : L'Odyssée HDR10, forcée en tranches sur le portable, prend 29,6 s au lieu de 16,2 s (+82 %), et son premier segment après un saut 10,2 s au lieu de 3,5 s. Le serveur lui garde les images, sur les deux machines.
- **Mêmes images.** Le décodage donne les mêmes images par construction. Vérifié sur la sortie entière : x264 sur 1 fil, sans VBV, 10 s, les 240 paquets sont identiques en tranches et en images, pour les trois films sur le portable, pour Forrest et Interstellar sur le N100.

**Retenu dans le serveur** : les rangées seulement à partir de 4 fils de décodage (portable, gros serveurs). Le N100 et les vieux i5 (2 fils) gardent les images entières, où les rangées coûtent 1 à 3 % de débit, celui qui compte quand la 4K y tient tout juste.

### L'AAC : les fils au rythme de la lecture, et un fil moins cher (2026-11-30, après-midi)

Travail d'un agent. Trois patchs, `0033` à `0035`, et un fichier, `codecs/aacenc_cost_protoflix.c`. Le son sort identique à l'octet.

**Où partait le processeur au rythme de la lecture.** Les fils d'aide de `0028` attendent 15 µs en tournant entre deux lots, puis s'endorment. Une trame en 5.1 lance des dizaines de lots. Au rythme (`-readrate 1.5`), l'encodeur attend chaque trame : à chaque trame, les aides se réveillent, tournent pendant toute la trame, puis se rendorment. `perf` sur le portable, sans rythme : 29 % des échantillons dans `pool_worker`, l'attente active. Le travail utile ne change pas.

**`0033` : les fils seulement quand les trames attendent.** L'encodeur note l'heure de la fin de chaque trame. Une trame part sur les fils si les 3 dernières sont arrivées moins de 1 ms après la fin de la précédente : elles faisaient la queue. Sinon, elle est encodée sur le seul fil de l'encodeur, et les aides dorment. Le serveur garde donc les fils pendant la première minute (lue sans rythme, `-readrate_initial_burst 60`) et s'en passe ensuite. Le fil qui calcule une tâche ne change rien au résultat.

**`0034` : le coût seul d'une bande, en vecteurs.** Les courbes de `nmr` ne demandent que le coût d'une bande, pour chaque facteur d'échelle candidat.
- Livres 7 à 11 (paires non signées, échappement compris), sur x86 : 4 coefficients à la fois en SSE4.1, 8 en AVX2. Mêmes opérations, mêmes opérandes, même ordre que le C. Seule la somme, et son arrêt à `uplim`, va paire par paire, comme en C. Les tables sont lues une à une : les `gather` d'AVX2 étaient plus lents sur le N100. Sur ARM, le NEON de `0031` reste.
- Livres 1 à 6, partout : le C additionnait aussi l'énergie des valeurs quantifiées, une chaîne d'additions que personne ne lit ici. Le nouveau chemin ne fait que le coût.
- Au démarrage, chaque valeur des livres est comparée à `ff_aac_codebook_vectors`. Au moindre écart, le C reste.

**`0035` : le filtre passe-haut du modèle psychoacoustique en vecteurs** (SSE2, NEON), 4 sorties à la fois, chaque voie avec les opérations du C. La construction n'a pas de contraction (`fmadd`) : vérifié dans le code compilé.

**Même son.** Une construction de contrôle compare chaque coût de bande et chaque filtre au C, et s'arrête au premier écart. Aucun écart sur 2,8 à 6,8 millions de bandes par fichier : Heart (E-AC-3 5.1) et Parfaits (AC-3 5.1), 640 et 256 kb/s en 5.1, 128 kb/s en stéréo. Sur le N100 (AVX2), sur Zetta (SSE4.1, sans AVX) et sur le Pixel (NEON). Puis les MD5, 30 s par cas : 5.1 à 640, 384 et 256 kb/s, stéréo à 256, 192 et 128 kb/s, avec 1, 2 fils et automatique.
- **amd64, construction de production** (`ffmpeg.sh`, avec `0033` à `0035`) contre celle de `main` : 144 fichiers sur 144 identiques, sur le portable. Huit sources : Heart, Parfaits, Interstellar, Forrest, deux extraits en WAV 5.1, stéréo à 44,1 kHz, mono.
- **Constructions réduites**, avant contre après : 108 sur 108 sur Zetta (SSE4.1), 144 sur 144 sur le portable (AVX2). Sur le Pixel (NEON), « après » contre le FFmpeg installé : 99 sur 108 ; les 9 autres sont identiques à « avant » (36 sur 36 sur ces deux sources).
- Au rythme aussi, chaque machine donne un seul MD5 pour ses passes, avant comme après, 1 fil comme automatique.
- La construction de production arm64 n'était pas finie à la fin du travail. Sur le Pixel, contre son FFmpeg installé, la construction réduite « avant » diffère déjà sur 9 cas sur 108 (stéréo à 44,1 kHz en 640 et 384 kb/s, mono passé en stéréo à 256 kb/s), exactement comme « après » : c'est la construction réduite, pas les patchs. À refaire avec la construction de production arm64.

**Les mesures.** FFmpeg réduit à l'AAC, statique, construit avec le GCC 12 de Debian 12 comme `ffmpeg.sh` ; sur le portable, les constructions de production elles-mêmes. « Avant » : les patchs de `main`. « Après » : avec `0033` à `0035`. Heart, E-AC-3 5.1 vers AAC 5.1 à 640 kb/s. Processeur : utilisateur + système de toute la commande FFmpeg (décodage compris). Médianes, passes alternées.

Au rythme (`-readrate 1.5`, 60 s de son, 40 s de durée), processeur :

| Machine | Avant, 1 fil | Avant, automatique | Après, 1 fil | Après, automatique |
|---|---|---|---|---|
| Pixel 6 (3 passes, 50 °C au départ, personne ne regardait) | 24,7 s | **37,4 s** | 24,3 s | **24,5 s** |
| Zetta, i5 M 480 (3 passes) | 16,3 s | **25,3 s** | 13,1 s | **13,1 s** |
| N100 (3 passes) | 7,8 s | **13,3 s** | 7,3 s | **7,4 s** |
| Portable, Ryzen 5 5600H, constructions de production (3 passes) | 4,7 s | **7,6 s** | 4,1 s | **4,1 s** |

Sans rythme, 30 s, durée · processeur :

| Machine | Avant, 1 fil | Avant, automatique | Après, 1 fil | Après, automatique |
|---|---|---|---|---|
| Pixel 6, tous les cœurs (5 passes) | 1,66 · 2,44 s | 1,27 · 4,14 s | 1,59 · 2,22 s | 1,29 · 4,18 s |
| Pixel 6, gros cœurs (`taskset -c 4-7`, 5 passes) | 1,61 · 2,06 s | — | 1,55 · 2,07 s | — |
| Zetta, SSE4.1 (5 passes) | 3,32 · 3,68 s | 2,36 · 6,09 s | **2,63 · 2,99 s** | **2,04 · 5,18 s** |
| N100, AVX2 (5 passes) | 1,61 · 1,77 s | 1,13 · 2,88 s | **1,47 · 1,62 s** | 1,07 · 2,71 s |
| Portable, AVX2, constructions de production (5 passes) | 0,98 · 1,08 s | 0,55 · 1,76 s | **0,78 · 0,89 s** | **0,48 · 1,53 s** |

- **Au rythme, les fils automatiques coûtent maintenant ce que coûte un fil** : 35 % de processeur en moins sur le Pixel, 44 % sur le N100, 45 % sur le portable, 48 % sur Zetta. La durée ne bouge pas. Sans les fils, un fil coûte aussi moins (`0034`, `0035`).
- **Sans rythme, la vitesse reste** : les fils servent comme avant (Pixel 1,29 s contre 1,27 s, dans le bruit).
- **Sur un fil, `0034` et `0035`** : 19 % de processeur en moins sur Zetta (SSE4.1), 18 % sur le portable (AVX2), 8 % sur le N100 (AVX2 sur cœurs Gracemont), 4 % de durée sur le Pixel (son NEON avait déjà les paires).
- Le Pixel sur tous ses cœurs est bruité sur un fil : le fil de l'encodeur tombe tantôt sur un A55, tantôt sur un gros cœur. D'où la ligne `taskset -c 4-7`, ce que fait le serveur pour le son seul.

**L'écart avec `libfdk_aac`** (N100, Jellyfin 12.4, même commande, 5 passes) : 0,99 s de durée et 1,14 s de processeur pour 30 s. Nous : 1,47 s et 1,62 s sur un fil, 1,4 fois plus de processeur (1,77 s avant). Notre `nmr` cherche le meilleur facteur d'échelle par un treillis complet, avec une vingtaine de bissections de lambda par canal et par trame, et calcule le coût de chaque candidat. Fraunhofer, lui, estime. Sur le portable (`perf`, un fil, avec les paires en vecteurs) : coût des bandes en paires 21 %, passe avant du treillis 10 %, courbes 7 %, livres 1 à 6 environ 10 %, modèle psychoacoustique 5 %. Le reste de l'écart tient à la méthode, pas au code : on ne le comblera pas sans changer le son.

**À savoir pour la suite :** le seuil de `0033` (1 ms, 3 trames) se règle par `AAC_POOL_IDLE_US` et `AAC_POOL_WAITING_RUN`. Une bibliothèque qui appelle l'encodeur depuis un fil occupé à autre chose entre deux trames passe aussi en ligne : le son ne change pas, seule la vitesse.

**Essayé et écarté :** les `gather` d'AVX2 pour les tables (plus lents sur le N100, 1,63 contre 1,60 s). L'attente active réduite n'a pas été retouchée : elle fait la vitesse sans rythme (README, `0028`).

### N100 : la chaîne Intel sur la carte, profilée (2026-11-30)

Travail d'un agent sur le N100 du collègue, compte `protoflix`, sans root. La commande est celle du serveur (`~/cmp/cmdcap.txt`) : décodage VA-API HEVC 10 bits 4K, `scale_vaapi` en P010, `hwmap` vers Vulkan, `tonemap_protoflix_vulkan=…:vaapi_out=1`, `hwmap` vers VA-API puis QSV, `h264_qsv` basse consommation, HLS fMP4. 30 s par film, FFmpeg de `main` (`~/cmp/ff-main`). Banc `~/cmp/igpu/igpu.py` : n copies lancées ensemble, rondes alternées, machine au repos et boîtier sous 60 °C avant chaque passe, passe refaite si un autre FFmpeg tourne. Mesures :
- **la carte, moteur par moteur**, par les compteurs du pilote (`/proc/<pid>/fdinfo`, `drm-engine-*`) : `perf` est fermé au compte (`perf_event_paranoid` 4) ;
- **la mémoire de la carte**, par la hausse de `Shmem` dans `/proc/meminfo` (les objets i915 y sont ; la somme par client compte deux fois les surfaces partagées) ;
- **le processeur par fil**, par `/proc/<pid>/task`, et des piles prises par gdb (`gsample.py`) ;
- **le premier segment**, à l'apparition de `seg00000.m4s`.

**Où va le temps de la carte**, un spectateur (secondes d'activité pour 30 s de film) :

| | Moteur vidéo (VDBox) | Moteur de rendu |
|---|---|---|
| Forrest : décodage seul | 1,87-1,93 | 0 |
| Forrest : + `scale_vaapi` | 2,01 | 1,43-1,60 |
| Forrest : + nos tons (mesure du pic comprise) | 1,98 | 2,79 |
| Forrest : chaîne complète, `h264_qsv` | **3,69-3,80** | 2,81 |
| Interstellar : décodage seul · complète | 2,74-2,78 · **5,14-5,29** | 0 · 3,70 |
| Heart (SDR) : décodage seul · complète | 1,79-1,80 · **3,53-3,56** | 0 · 0,53-0,58 |

Nos tons coûtent 1,07 s de rendu, la mesure du pic 0,25 s, la réduction 1,4-1,6 s.

**La limite est le moteur vidéo, unique sur le N100 (`vcs0`)** : le décodage HEVC 4K y prend environ la moitié, l'encodeur H.264 basse consommation l'autre. Au nombre de spectateurs que tient le N100, il est occupé à 97-98 % : Forrest à 7 (26,5 s d'activité sur 27,3 s), Interstellar à 5 (26,1 sur 26,7), Heart à 8 (28,4 sur 29,0). Le rendu n'y est qu'à 75 %, la fréquence de la carte reste à 744-750 MHz (pas de freinage), et le temps vidéo par spectateur ne bouge pas de 1 à 7 copies. Le plafond est donc 30 s / temps vidéo d'une copie : 8,0 sur Forrest, 5,8 sur Interstellar, 8,5 sur Heart ; nous tenons 7, 5 et 8. Rien dans la chaîne entre le décodeur et l'encodeur ne peut ajouter un spectateur.

Les réglages de l'encodeur ne changent pas son temps : `-strict -1` (sans conformité HRD) 3,69 s contre 3,69, `-bitrate_limit 0` 3,73 ; `-low_delay_brc 1` est plus lent (6,42 s sur Interstellar) ; `-extbrc 1` échoue. QSV encode de façon déterministe : le même flux au bit près d'un passage à l'autre, ce qui sert de preuve ci-dessous (`framemd5` des paquets).

**Le processeur** (Forrest, son copié, 3,4 s pour 30 s) : 0,7-0,8 s au fil du décodeur, 0,75 s au fil des filtres, et 1,3 s aux fils du runtime QSV (`libmfx-gen`, qui prennent le nom du fil des filtres) : la préparation des commandes de l'encodeur dans le pilote iHD (`vaEndPicture`). Le fil des filtres passe l'essentiel de son temps bloqué dans `vaSyncSurface`, avant chaque passage à Vulkan.

**`scale_vaapi=format=nv12` avant QSV ne copie rien.** Même taille, même format : `scale_vaapi` laisse passer les surfaces (son mode `passthrough`). Il ne servait qu'à donner le format VA-API au lien entre les deux `hwmap` ; `format=vaapi` fait la même chose, flux identique au bit près. La note « une copie sur la carte » de la section QSV plus haut est fausse.

#### Deux périphériques de trop par conversion

`hwmap=derive_device=…` ne reprend jamais un périphérique dérivé avant : il en crée un nouveau (`av_hwdevice_ctx_create_derived` ne cherche que parmi les parents). La commande ouvrait donc :
- **deux périphériques Vulkan** : `-init_hw_device vulkan=vk@va`, que rien n'utilisait, et celui de `hwmap=derive_device=vulkan` ;
- **trois sessions QSV** : `-init_hw_device qsv=qs@va`, inutilisée, celle de `hwmap=derive_device=qsv`, et celle de l'encodeur.

Et le chargeur Vulkan ouvre chaque pilote installé par Ubuntu (AMD, Nouveau, lavapipe et son LLVM, Asahi, VirtIO…) : 30 ms pour ouvrir Vulkan, dont 18 rendues par `VK_LOADER_DRIVERS_SELECT=*intel_icd*` (151 → 133 ms pour un FFmpeg qui ouvre VA-API et Vulkan, médiane de 11). `*intel*`, qui garde hasvk pour les Intel anciens, gagne autant : 206-208 ms contre 212-214 avec `*intel_icd*` et 231-241 sans filtre, sur une machine plus chargée. La mémoire résidente de chaque FFmpeg qui ouvre Vulkan baisse de 63 Mo.

**Changé dans le serveur** (`server/internal/transcoding/ffmpeg`) :
- `vulkan.go`, `vulkanVAAPIDecoderArgs` : plus de `-init_hw_device vulkan=vk@va` ; `-filter_hw_device va`. Le seul Vulkan est celui que `hwmap` dérive, pendant que le décodeur tourne déjà.
- `qsv.go` : `qsvDeviceArgs` retiré (et ses quatre appels dans `vaapi.go` et `vulkan.go`) ; `format=vaapi` au lieu de `scale_vaapi=format=nv12` ; `-async_depth 2`.
- `vadrivers.go` : `useVulkanDriver`, appelé au début de `vaapiOn` : sur une carte Intel (vendeur `0x8086` dans `/sys/class/drm/renderD*/device/vendor`), `VK_LOADER_DRIVERS_SELECT=*intel*` dans l'environnement de FFmpeg (ANV, et hasvk pour les Intel anciens). Les essais du démarrage tournent avec : si Vulkan n'y passe plus, ce sont les chaînes VA-API qui restent.

**`-async_depth 2`** (4 par défaut dans FFmpeg) : le même flux au bit près (1, 2 et 4 comparés), chaque paquet sort deux images plus tôt, et le runtime garde moins de tampons. À 1, la conversion seule ralentit de 1 à 2 % : écarté.

Un spectateur, 5 rondes alternées, médianes (premier segment · durée · processeur · mémoire résidente de FFmpeg · mémoire de la carte) :

| | Avant | Périphériques uniques + pilote Intel seul | + `-async_depth 2` |
|---|---|---|---|
| Forrest 4K HDR10 | 0,321 s · 3,97 s · 3,49 s · 169 Mo · 315 Mo | 0,289 · 3,94 · 3,46 · 105 · 305 | **0,260** · 3,93 · 3,46 · **105** · **299** |
| Interstellar 4K HDR10 | 0,378 s · 5,44 s · 6,83 s · 182 Mo · 354 Mo | **0,321** · 5,39 · 6,85 · **120** · 344 | 0,321 · 5,39 · 6,81 · 120 · 344 |
| Heart 4K SDR | 0,211 s · 3,70 s · 4,49 s · 96 Mo · 214 Mo | 0,198 · 3,68 · 4,53 · 91 · 214 | **0,197** · 3,68 · 4,50 · 91 · **203** |

Au plafond, trois rondes alternées (vitesse de la plus lente · mémoire prise au système au pic) :

| | Avant | Après (les trois changements) |
|---|---|---|
| Forrest, 7 spectateurs | 1,10× · 2 776-2 895 Mo | 1,10× · 2 620-2 667 Mo |
| Interstellar, 5 | 1,11-1,12× · 2 314-2 352 Mo | 1,12× · 2 164-2 197 Mo |
| Heart, 8 | 1,03-1,04× · 2 178-2 250 Mo | 1,04× · 2 052-2 153 Mo |

Même nombre de spectateurs (le moteur vidéo), 30 à 60 ms de moins au premier segment sur les films HDR, 62 à 64 Mo de mémoire résidente de moins par FFmpeg qui ouvre Vulkan, 150 à 250 Mo de moins au système à pleine charge. **Même image** : les paquets encodés (`framemd5`, 10 s) sont identiques au bit près avant et après, sur Forrest et Heart, pour chaque variante (`ff-main`, sans le Vulkan nommé, sans la session QSV, avec `hwmap` sur le Vulkan nommé, `format=vaapi`, `async_depth` 1, 2 et 4).

#### Dans FFmpeg : 0080 et 0081

Écrits, **pas encore construits ni mesurés** : la construction amd64 est restée plus de trois heures dans `apt` puis l'édition des liens de l'iHD, faute de disque dans la machine Docker du PC (d'autres conteneurs y écrivaient 24 Go). Ils ne sont pas dans `patches/`.
- **0080, `-frame_queue_size` (fftools)** : le nombre d'images en attente entre le décodeur et ses filtres, et entre les filtres et l'encodeur, réglable à 1 (2 par défaut). Le décodeur HEVC du N100 tient 9 surfaces 4K P010 (19 à 25 Mo chacune) : 5 pour la DPB, le reste en route vers `scale_vaapi`. On attend une surface de moins, 19 à 25 Mo de carte par spectateur. À mesurer : la mémoire, et que la vitesse d'un spectateur ne baisse pas. Le serveur ne peut passer l'option qu'à notre FFmpeg.
- **0081, `hwcontext_vulkan` (après 0024)** : une surface VA-API déjà importée est reprise du cache sans être exportée de nouveau (`vaExportSurfaceHandle` et la fermeture de ses descripteurs à chaque image). Le fil des filtres ne l'attend plus non plus (`vaSyncSurface`, la moitié des échantillons de ce fil) quand l'import attend lui-même les écritures de VA-API sur la carte (sync file, `DMA_BUF_IOCTL_EXPORT_SYNC_FILE`). À prouver : `framemd5` des images avant l'encodeur et des paquets encodés, seul et à 7 ensemble ; puis le processeur, le premier segment, et le débit à 1 et 7 spectateurs.

**Écartés :**
- **La mesure du pic dans le shader des tons** (une passe et un envoi de moins par image). L'image N prend le pic de l'image N-1 ; mesurée dans le même passage que les tons de N-1, elle oblige à attendre la fin de ces tons avant d'envoyer ceux de N, au lieu d'en avoir deux en vol. Le gain possible est 0,25 s de rendu sur 30 s, sur un moteur qui n'est pas la limite.
- **Toute autre retouche de la chaîne pour plus de spectateurs** : le moteur de rendu n'est pas la limite, et le moteur vidéo ne fait que décoder et encoder.

### Le vectoriseur de GCC 12 dans nos constructions (2026-11-30, soir)

**D'où vient `-fno-tree-vectorize`.** Du `configure` de FFmpeg 9.1, pas de `build.sh` ni du durcissement de `d0e285ba`. Avec GCC < 13, il ajoute `-fno-tree-vectorize` sur toutes les architectures (« historically been buggy ») ; avec GCC 13 et après, il garde le vectoriseur sur x86, arm et aarch64 seulement. `ffmpeg.sh` construit sur Debian 12, donc avec GCC 12.2 : tout le C sans assembleur tourne en scalaire dans nos paquets, arm64 et amd64. `--extra-cflags=-ftree-vectorize` ne suffit pas : ces drapeaux passent avant ceux du `configure`, et le dernier l'emporte.

**L'essai.** Un correctif d'une ligne au `configure` garde le vectoriseur de GCC 12 sur x86 et aarch64, avec `-O3` et le durcissement inchangés. Construit par `ffmpeg.sh` pour arm64, le `ffmpeg` passe de 20,1 à 22,4 Mo : le vectoriseur a bien travaillé. Dans le `config.mak` d'une construction GCC 12 amd64, il n'y a plus de `-fno-tree-vectorize`, et `-O3` reste.

**Au bit près**
- **arm64, sur le Pixel** (ancien et nouveau `ffmpeg.sh`) :
  - `framemd5` de 13 films, 6 s chacun, en 1 et 8 fils (HEVC 10 et 8 bits, H.264, Dolby Vision, 1080p 10 bits) : **26 sur 26 identiques**.
  - 16 sorties de chaînes, toutes identiques : décodage HEVC 10/8 bits et H.264 en 1 et 8 fils ; son décodé ; AAC 5.1 640k et stéréo 192k, en 1 fil et en automatique ; `tonemap_protoflix=dynamic=1` après `zscale` ; `zscale` seul en 10 et 8 bits ; x264 en 1 fil sans VBV avec nos réglages, seul et après les tons.
  - Pas d'AV1 sur le Pixel. dav1d est de toute façon construit à part, par meson.
- **amd64, GCC 12 vectorisé** (image Debian 12 d'une construction `ffmpeg.sh`, hors réseau, 3 cœurs) :
  - **FATE sans échantillons : 3121 tests, tous bons** (565 de filtres, 373 vsynth, 107 lavf, 56 acodec, 30 sws, 102 groupes checkasm).
  - checkasm groupe par groupe : **100 groupes sur 100**, sur le portable (Ryzen 5600H, AVX2) comme sur Zetta (i5 M 480, sans AVX).
- **checkasm arm64 en GCC 12** : pas construit, faute de chaîne GCC 12 arm64 sans téléchargement. Celui de GCC 14, qui vectorise aussi, passait ses 3859 tests (`0050`).

**Un défaut trouvé au passage, dans `0027`.** checkasm lancé d'un seul tenant plante sur les deux machines x86 (SIGSEGV ou `free()` invalide, rc 139/134), alors que chaque groupe passe seul. La cause :
- `tests/checkasm/lpc.c` déclare `LPCContext ctx;` sur la pile sans l'initialiser ;
- le `ff_lpc_init` de `0027` commence par `av_freep(&s->hann_buf)`, et libère donc ce qui traîne sur la pile.

Les codeurs de FFmpeg ont des contextes mis à zéro : la production n'est pas touchée. checkasm l'est, et tout futur appelant avec un contexte sur la pile le serait aussi. Le correctif est à faire dans `0027` : ne pas libérer dans `ff_lpc_init`, ou mettre le contexte à zéro dans checkasm. **Fait le 2026-11-30 au soir** : `ff_lpc_init` met `hann_buf` à NULL au lieu de le libérer, comme FFmpeg fait pour `windowed_buffer` ; `ff_lpc_end` le libère toujours. Les codeurs partent de contextes mis à zéro : leur sortie ne peut pas changer.

**Mesures sur le Pixel.** `ffmpeg.sh` HEAD contre HEAD + vectoriseur, gros cœurs 4-7, médiane de 5 passes alternées, refroidi sous 55 °C avant chaque passe (départ 52-55 °C), personne ne regardait. Durée / processeur :

| Chaîne | sans | avec | écart |
|---|---|---|---|
| Interstellar 4K HDR10 → 720p SDR, tons + x264 (10 s) | 10,74 / 38,4 s | 10,83 / 39,2 | +0,8 % / +1,9 % |
| Les Parfaits 1080p H.264 → 720p x264 (20 s) | 6,63 / 23,5 s | 6,76 / 24,1 | +1,9 % / +2,6 % |
| AAC 5.1 640k (60 s) | 2,46 / 5,11 s | 2,39 / 4,95 | −2,7 % / −3,1 % |

Le décodage seul n'a pas été mesuré : l'utilisateur s'est mis à regarder un film, la série a été arrêtée et n'a pas repris. Ce qui coûte dans nos chaînes est déjà en assembleur, dans des bibliothèques construites à part (x264, zimg, dav1d), ou vectorisé à la main (nos tons, `0050`). Le vectoriseur n'y change donc rien, sauf un peu pour l'AAC.

**amd64 pas mesuré.** Les deux constructions `ffmpeg.sh` amd64 (ancienne et nouvelle) sont mortes à 19:04, après plus d'une heure, avec le démon Docker du poste (« error waiting for container: unexpected EOF »). Le démon ne répondait plus ensuite.

**Décision : pas retenu pour l'instant.** Le correctif est au bit près partout où c'est vérifié. Mais il ne gagne rien sur le Pixel hors de l'AAC (−3 %), et les chaînes x264 sont un peu plus lentes (+1 à +3 %, à la limite du bruit). Il reste prêt, hors du dépôt, à reprendre si amd64 montre un gain.

### La chaîne du processeur, profilée de bout en bout (2026-11-30)

Où va le temps d'une conversion sur le processeur seul, hors du décodeur HEVC (autre chantier, patchs 0040 à 0049) et de l'encodeur AAC (0033 à 0039) ? La commande exacte du serveur (`ffmpeg.go`), 30 s, sortie HLS fMP4 :
`-threads 6 -filter_threads 2 -i film.mkv -map 0:0 -vf zscale=w=1920:h=…:f=bicubic[,tonemap_protoflix=peak=1000:dynamic=1],format=yuv420p -c:v libx264 -preset veryfast -crf 15 -maxrate 8M -bufsize 16M -threads 12 -force_key_frames … -x264-params log-level=error:subme=3:trellis=1:me=dia:rc-lookahead=20`, le son en AAC stéréo (`aresample` + `alimiter`, `-threads:a 1`), `-f hls … -hls_segment_type fmp4`. Scripts : `bench/chaine/` (`run.sh` la commande, `cat.sh` le classement du profil, `q2.sh` la qualité, `qbench.sh` les temps).

**Le profil** (portable Ryzen 5 5600H, `perf record -g` de tout le processus, FFmpeg de développement non dépouillé : GCC 15 du portable, options de durcissement de `build.sh`, seulement les composants de la chaîne). Part des échantillons :

| Étape | Forrest 4K HDR10 → 1080p | Heart 4K SDR → 1080p |
|---|---|---|
| x264 (ses fils, et l'appel `x264_encoder_encode`) | 45,8 % | 46,3 % |
| décodage HEVC | 34,7 % | 42,5 % |
| `tonemap_protoflix` (dont la mesure du pic 0,6 %) | 6,8 % | — |
| `zscale` (zimg) | 4,9 % | 2,7 % |
| son (décodage, filtres, AAC) | 0,6 % | 0,7 % |
| noyau (fils des filtres et d'x264) | 0,7 % | 0,4 % |
| copies `memcpy` hors x264, cadre `ffmpeg` (ordonnanceur, files) | 0,2 % | 0,2 % |
| démultiplexage Matroska, multiplexage HLS fMP4 | 0,04 % | 0,05 % |

- **Le cadre ne coûte rien.** Aucune image n'est copiée entre le décodeur, les filtres et l'encodeur : des références seulement (`av_frame_ref`, files de l'ordonnanceur). `zscale` ne recopie pas les images du décodeur (alignées sur 64 octets, `realign_frame` ne fait rien). La seule copie est celle qu'x264 fait de chaque image dans ses propres tampons (`plane_copy`, `plane_copy_interleave`) : 0,3 à 0,5 %. La lui donner en NV12 n'en retirerait qu'une partie : non poursuivi.
- **Les conversions de format sont déjà en une passe chacune** : le décodeur sort du `yuv420p10`, `zscale` le réduit sans changer de format, nos tons sortent directement le `yuv420p` d'x264 (`format=yuv420p` ne fait rien). Pas de passage en RGB, ni en flottants, ni de 10 bits planaires intermédiaires.
- **Hors décodage et x264, il ne reste que les tons (7 %) et la réduction (3 à 5 %).** Démultiplexage, multiplexage et HLS : négligeables.
- Par étapes (décodage seul, + `zscale`, + tons, sortie `-f null`, 30 s, 3 passes) : Forrest 24,8 s de processeur, +6,9 s, +8,3 s ; Heart 30,0 s, +6,2 s. Sur Zetta (i5 M 480, SSE4.2 sans AVX, 10 s, fils du serveur : 2 et 2) : Forrest 15,5 s, **+6,0 s** pour `zscale`, **+16,8 s** pour les tons, la chaîne complète 75 s : **les tons font 22 % du processeur d'une conversion sur une machine sans AVX2**, contre 7 % sur le Ryzen. Ce sont les deux cibles.

**`swscale` à la place de `zscale` ? Non.** Celui de FFmpeg 9.1 est trois fois moins cher que zimg sur Zetta (2,9 ms de processeur par image 4K contre 11, mesure indicative), mais son image s'éloigne de la référence (spline36 de zimg) sur la chrominance : en 10 bits, U 66,8 dB contre 71,6 ; en 8 bits, 57,2 dB de moyenne contre 59,4. Écarté.

#### 1. `tonemap_protoflix` en SSE4.1, pour les processeurs sans AVX2

Sans AVX2 (Intel avant Haswell, Atom, Celeron et Pentium Silver jusqu'à Gemini Lake : beaucoup de petits serveurs), le filtre prenait son code générique : huit voies dans deux registres SSE chacune, et le gamma lu dans une table de 256 Ko espacée régulièrement (grossière près du noir, et hors du cache de ces processeurs). Ajouté dans `filters/vf_tonemap_protoflix.c` : une version SSE4.1 sur le modèle de NEON, quatre voies d'un registre, choisie à l'exécution quand l'AVX2 manque (`simd=0` garde le générique).

**Le gamma de cette version.** Essayé d'abord : l'arithmétique d'`oetf_avx2` (polynôme, puissances de 2^(1/12) par `pshufb`). Sur Zetta, le filtre n'allait qu'un quart plus vite que le générique : en retirant tour à tour les morceaux (versions de diagnostic, sous charge), le gamma faisait plus de la moitié du temps, les lectures de la table PQ 11 %, la division rien. Retenu : **une table indexée par les bits du nombre lui-même**, son exposant (les 32 octaves sous 1,0) et les 10 premiers bits de sa mantisse, avec une interpolation linéaire sur le reste. 128 Ko, chaque octave aussi finement échantillonnée, près du noir comme près du blanc.

Image, 48 images 1080p de Forrest et d'Interstellar (`dynamic=1`), face aux tons exacts (le code générique avec `pow()` en double pour le gamma ; la table PQ, commune à tous les chemins, inchangée) :

| Chemin | Forrest | Interstellar |
|---|---|---|
| générique (avant, sans AVX2) | 70,99 dB | 65,93 dB |
| AVX2 (inchangé) | 75,09 dB | 75,97 dB |
| SSE4.1, gamma d'`oetf_avx2` (essai) | 75,12 dB | 75,99 dB |
| SSE4.1, gamma par la table interpolée (essai sans interpolation : 72,51 et 73,77 dB) | **97,23 dB** · SSIM 1,000000 | **82,86 dB** · SSIM 0,999995 |

**Les machines sans AVX2 gagnent aussi en exactitude** : leur image est maintenant la plus proche des tons exacts de tous les chemins. AVX2, AVX-512 et générique sont inchangés au bit près (`framemd5` identique à la production) ; la version SSE4.1 donne la même image au bit près avec GCC 12, 14 et 15.

Vitesse, le filtre seul sur un fil (48 images 1080p de Forrest, temps processeur, lecture des images retirée, 5 passes alternées gardées, `bench/chaine/qbench.sh`), GCC 12 comme `build.sh` :

| Machine | générique (avant) | **SSE4.1** | AVX2 |
|---|---|---|---|
| Ryzen 5 5600H, AVX2 coupé (`-cpuflags -avx2-fma3-avx`) | 1,02 s | **0,51 s (−50 %)** | 0,24 s |
| Zetta, i5 M 480 (Westmere), au calme | 1,67 s | **1,32 s (−21 %)** | — |

Sur Westmere, le générique compilé par GCC 12 était déjà bon (le même code par GCC 14 : 3,0 s) : le gain y est d'un cinquième.

**Dans la chaîne entière sur Zetta** (commande du serveur, Forrest 4K HDR10 → 1080p, 10 s, fils du serveur 2 et 2 ; « avant » : le même binaire avec `half=0` et `simd=0`, c'est-à-dire zimg et le générique, identiques au bit près à la production ; 5 passes alternées gardées, au calme) : **20,22 s → 19,59 s (−3,1 %), 72,6 s → 69,8 s de processeur (−3,8 %)**, les deux changements ensemble.

#### 2. `zscale` : la moitié exacte sans zimg (patch 0070)

Quand `zscale` ne fait que diviser la largeur et la hauteur par deux, en 4:2:0 de 8 ou 10 bits, bicubique par défaut, sans rien changer d'autre (le cas 4K → 1080p du serveur), chaque échantillon de sortie a les mêmes huit coefficients. Le patch le fait lui-même : les lignes d'abord (huit lignes d'entrée en une ligne de 16 bits gardant 4 ou 6 bits de fraction), puis les colonnes, en multiplications-additions de paires de 16 bits (`pmaddwd`), deux lignes de sortie à la fois en AVX2, SSE2 ailleurs sur x86 ; les deux lignes nouvelles de chaque sortie sont lues d'avance. Même noyau que zimg (Catmull-Rom, b = 0, c = 1/2 : vérifié, le bicubique par défaut de zimg est celui-là, pas Mitchell), même placement de la chrominance (gauche, centre, haut, bas), mêmes bords (miroir avec répétition du bord : mesuré contre zimg, 72 dB sur les colonnes et lignes du bord contre 61 à 67 pour les autres règles). Tout autre cas (autre rapport, autre filtre, changement d'espace de couleurs, ARM) reste à zimg. `half=0` rend celui de zimg, identique au bit près à la production. AVX2 et SSE2 donnent la même image au bit près, quel que soit le compilateur (GCC 12, 14, 15).

Image, face à une référence plus fine que les deux : spline36 de zimg calculé sur la source passée d'abord en 16 bits (son propre arrondi 64 à 256 fois plus fin). La sortie de `zscale` (24 images 4K) :

| | zimg (avant) | **moitié (0070)** |
|---|---|---|
| Forrest, 10 bits : PSNR moyen · SSIM | 64,59 dB · 0,999845 | **64,94 dB · 0,999868** |
| Heart, 8 bits | 58,2970 dB · 0,998982 | **58,2971 dB · 0,998982** |
| Forrest, face au même bicubique calculé en 16 bits | 70,19 dB | **71,72 dB** |

En 10 bits, zimg arrondit davantage que le patch (le même noyau calculé en 16 bits est 1,5 dB plus près du nôtre). En 8 bits, les deux sont les mêmes à l'arrondi près (73 dB l'un de l'autre). L'image qu'x264 reçoit, après nos tons (`dynamic=1`), face à spline36 en 16 bits suivi des tons exacts : Forrest 45,76 → **45,87 dB**, SSIM 0,997026 → **0,997489** ; Interstellar 46,14 → **46,20 dB**, 0,997462 → **0,997731**. Partout égal ou meilleur.

Vitesse de la réduction seule (cycles par image 4K, `perf`, un fil, Ryzen 5 5600H) : Forrest 10 bits **16,7 → 12,1 Mcycles (−28 %)**, Heart 8 bits **11,6 → 7,7 (−34 %)** ; en SSE2 (AVX2 coupé) 16,1 → 12,9 et 10,8 → 10,6. Sur Zetta (SSE2, GCC 12, au calme), temps processeur pour 24 images 4K, lecture retirée : Forrest 10 bits 0,54 → **0,46 s (−15 %)**, Heart 8 bits 0,44 → **0,32 s (−28 %)**. La réduction reste limitée par la mémoire : huit lignes de 7,7 Ko par ligne de sortie, relues dans le cache de second niveau. Deux lignes de sortie à la fois en SSE2 était plus lent (16 registres seulement).

**Dans la chaîne entière** (commande du serveur, 30 s, même binaire avec `half=0` et `half=1`, 7 passes alternées gardées après une passe à froid, une passe jetée dès que le reste de la machine a pris plus de 2 s de processeur pendant qu'elle tournait, `bench/chaine/qbench.sh`) :

| Portable, Ryzen 5 5600H | zimg | **moitié** |
|---|---|---|
| Forrest 4K HDR10 → 1080p | 10,82 s · 112,4 s de processeur | **10,68 s · 110,2 s (−1,2 % · −1,9 %)** |
| Heart 4K SDR → 1080p | 10,57 s · 112,2 s | **10,48 s · 111,3 s (−0,9 % · −0,9 %)** |

Plus rapide à chacune des 7 passes en HDR, à 6 sur 7 en SDR. Petit, la réduction ne pesant que 3 à 5 % de la chaîne. Une première série, sans la règle des 2 s, ne voyait rien sous le bruit : un autre banc tournait par moments sur le portable (sa charge moyenne servait de garde, et celle-ci comptait nos propres passes : remplacée). Sur Zetta, la chaîne HDR entière gagne 3,1 % avec les deux changements (section 1).

Ces passes ont été faites avec un FFmpeg de développement (GCC 12 de Debian 12, seulement les composants de la chaîne) ; le flux encodé avec `half=0` y est identique au bit près à celui de la production (x264 sur un fil et sans VBV, `bench/chaine/det.sh`, Forrest et Heart, 5 s), preuve que rien d'autre ne change.

#### Ce qui n'a pas été fait, et pourquoi

- **Fusionner la réduction et les tons en un filtre** : l'image 1080p 10 bits entre les deux (4,6 Mo) reste dans le cache de troisième niveau ; à gagner au mieux la moitié des 1,5 % que coûtent son écriture et sa relecture. Non fait.
- **Plus de fils pour les filtres, NV12 vers x264** : déjà réglés (`-filter_threads 2`, 2026-11-29) ; la copie d'x264 pèse 0,3 à 0,5 %.
- **Le serveur** : aucune ligne de `ffmpeg.go` ne change. Le patch 0070 s'applique à la commande actuelle (`zscale=w=…:h=…:f=bicubic`), et la version SSE4.1 des tons se choisit seule.

## Plus de formats lus, et les vieux décodeurs durcis (2026-11-30)

**Le choix du propriétaire :** ProtoFlix est un vrai serveur de médias. Il lit ce qu'une bibliothèque peut contenir, vieux fichiers compris. Les décodeurs anciens ne sont plus retirés : ils sont durcis. Le retrait de d0e285ba est annulé : TAK, Shorten, JPEG-LS et Targa reviennent.

**La méthode :** la liste de `components.sh` est comparée aux 609 décodeurs et 371 démuxeurs de FFmpeg 9.1. On ajoute ce qu'une bibliothèque peut plausiblement contenir, et seulement si FFmpeg le lit seul. Rien de ce qui demande une bibliothèque de plus, ni encodeur, ni protocole, ni périphérique.

### Ajoutés

| Domaine | Démuxeurs | Décodeurs | Fichiers qu'on rencontre |
|---|---|---|---|
| Sans perte, retour | `tak`, `shorten` | `tak`, `shorten` | `.tak`, `.shn` (concerts, échanges de musique) |
| DSD | `iff`, `wsd` | `dst` | `.dff` (DSDIFF, DST compris), `.wsd`. Le scanner liste déjà `.dff`, qui ne se lisait pas |
| Sony, MiniDisc | `oma`, `aea` | `atrac1`, `atrac3al`, `atrac3pal` | `.oma`/`.aa3` (SonicStage), `.aea` (MiniDisc copiés) |
| Son en WAV, TV | `spdif`, `loas` | — | DTS ou AC-3 dans un WAV (« DTS-CD »), AAC LATM nu des chaînes DVB |
| Enregistrements TV | `wtv`, `ty`, `nuv`, `pva` | `nuv` | Windows Media Center, TiVo, MythTV (RTjpeg), TechnoTrend |
| Vidéosurveillance | `dhav` | — | exports Dahua (H.264/H.265) |
| Web ancien | `nsv`, `ivr`, `vqf` | `rv60`, `twinvq` | Nullsoft Video, RealPlayer (`.ivr`, RealVideo HD), TwinVQ (`.vqf`) |
| Cinématiques | `bink`, `smacker` | `bink`, `binkaudio_dct`, `binkaudio_rdft`, `smacker`, `smackaud` | `.bik`, `.smk` |
| Vieux QuickTime | — | `rpza`, `smc`, `eightbps`, `qdraw`, `mace3`, `mace6`, `qdmc` | MOV des années 1990 |
| Vieux AVI | — | `indeo2`, `truemotion1`, `truemotion2`, `adpcm_ima_dk3`, `adpcm_ima_dk4`, `imc`, `iac`, `truespeech`, `sp5x`, `amv`, `adpcm_ima_amv` | AVI de CD-ROM, d'appareils photo, de baladeurs AMV |
| Captures | — | `fraps`, `lagarith`, `magicyuv`, `tscc`, `tscc2`, `zmbv`, `flashsv`, `flashsv2`, `mss1`, `mss2` | jeux, tutoriels, cours en FLV ou WMV |
| Caméras, montage | — | `cfhd`, `aic`, `v210`, `apv`, `dvaudio` | GoPro CineForm, iMovie, captures 10 bits, APV des Samsung, son DV en MOV |
| Diffusion | — | `dirac`, `cavs` | BBC Dirac en MKV ou TS, AVS chinois en TS |
| Téléphones anciens | `qcp` | `qcelp`, `evrc` | 3GP des téléphones CDMA, mémos vocaux `.qcp` |
| Téléphonie | — | `adpcm_g726le` | G.726 en WAV |
| Sous-titres | `aqtitle`, `mpsub`, `mcc` | — | AQTitle, MPlayer, MacCaption |
| Images, retour | — | `jpegls`, `targa` | |

Au total : 22 démuxeurs et 50 décodeurs de plus, et le retour des quatre décodeurs retirés.

**Le serveur les indexe (d2070fef).** Ces extensions sont ajoutées à `server/internal/scanner/scanner.go` et à `server/internal/catalog/music.go`. Les téléchargements reprennent la liste de la musique : un `.tak`, un `.shn` ou un `.dff` qui arrive est rangé en musique.

### Écartés

| Écartés | Pourquoi |
|---|---|
| musique de tracker (MOD, XM, IT, S3M), sons de consoles (GME) | demandent libopenmpt ou libgme |
| livres audio Audible (`aa`, `aax`) | protégés : il faut la clé du compte |
| menus de DVD (`dvdvideo`), DASH | demandent libdvdnav/libdvdread ou libxml2. Les VOB se lisent déjà (`mpegps`) |
| AVS2, AVS3, EVC, LC3, Codec2, télétexte, ARIB | bibliothèques externes |
| AC-4 | un démuxeur, pas de décodeur dans FFmpeg 9.1 |
| OptimFROG, LA | pas de décodeur dans FFmpeg |
| RKA, OSQ, WavArc, Bonk, A-pac, HCOM | compresseurs d'essai ou d'archive, introuvables en médiathèque |
| jeux et consoles : VQA, RoQ, Interplay, Sega FILM, PSX STR, THP, XMV, HNM, CRI, ADX, BRSTM, ATRAC9, XMA, VMD et environ 150 autres | fichiers de jeux, pas des films. Bink et Smacker sont gardés : ce sont les seuls qui circulent comme vidéos (cinématiques) |
| vieux ordinateurs et dessins : ANSI, ILBM, 8SVX, FLIC, CDXL, PCX, SGI, Sun, XBM, XPM, PhotoCD, PSD, QOI, DDS, EXR, HDR, DPX | images ou animations, pas des médias de bibliothèque. Les pochettes sont en JPEG, PNG ou WebP |
| studio et diffusion : Dolby E (`s337m`), GXF, LXF, R3D, MLV, Cine, HAP, NotchLC, ProRes RAW, Canopus HQ, HQX et Lossless, SheerVideo, AVRP, AVUI, Y41P, R210, R10K | fichiers de montage ou de caméras de cinéma. CineForm et v210 sont gardés : ce sont les seuls qu'on croise hors d'un studio |
| téléphonie et radio : iLBC, SBC, aptX, Siren, G.728, DFPWM, DSS | flux d'appels ou de Bluetooth, pas des fichiers de bibliothèque |
| captures rares : VMware, Cisco, Citrix G2M, Screenpresso, RSCC, FIC, MTS2, Dxtory, MSA1, MSCC | très rares. Fraps, TechSmith, Lagarith, MagicYUV, ZMBV et Windows Media Screen sont gardés |
| VP4, VP7, KMVC, CYUV, ULTI, CLJR, VCR1, WNV1, XL, LOCO, AASC, LCL | codecs d'AVI des années 1990 sans usage connu en film. À ajouter sur un fichier réel |
| démuxeurs bruts (H.261, H.263, Dirac, DNxHD, CAVS, APV, IAMF, PCM nus, images à l'unité) | un flux nu ne se trouve pas en bibliothèque. Les codecs se lisent dans leurs conteneurs |
| SWF, Vivo, MTV | Flash et vieux baladeurs. L'AMV passe par le démuxeur AVI |
| WebP animé, APNG en fichier | des images animées, pas des vidéos |

### Le fuzzing des décodeurs anciens

**Le banc :** `fuzz/decoders.sh` construit les harnais de FFmpeg (`tools/target_dec_fuzzer.c` et `tools/target_dem_fuzzer.c`). Il prend nos sources : FFmpeg 9.1 avec nos patchs et nos codecs. La compilation se fait avec clang 14, libFuzzer, AddressSanitizer et UndefinedBehaviorSanitizer, dans un conteneur Debian 12 limité à 2 cœurs. On obtient un programme par cible : 71 décodeurs et 22 démuxeurs.

```
sh fuzz/decoders.sh build ffmpeg-9.1.tar.xz /tmp/fz 2   # clang, libclang-rt-14-dev, lld, nasm, zlib1g-dev
sh fuzz/decoders.sh seeds /tmp/fz
sh fuzz/decoders.sh run /tmp/fz 180 4 [cibles]          # secondes par cible, cibles en parallèle
sh fuzz/decoders.sh replay /tmp/fz dec_shorten crash-…
```

**Les graines :**
- là où FFmpeg a un encodeur, un petit fichier valide, écrit par un FFmpeg de la même source sans sanitiseurs. `fuzz/seed_dec.c` le met au format du harnais : paquets, extradata, paramètres. C'est le cas de JPEG 2000, JPEG-LS, Targa, TIFF, H.261, G.723.1, G.722, G.726, MagicYUV, CineForm, Flash Screen 1 et 2, ZMBV, RPZA, SMC, Dirac (VC-2), v210, et du DTS/AC-3 en WAV et du WTV ;
- sinon, des paquets vides avec des paramètres sensés (fréquence, canaux, taille de bloc, extradata pour WMA Voice), ou le nombre magique du conteneur.

**Où le banc tourne :** sur Zetta (i5 sans AVX, Debian 13, 4 fils, `nice`). Les programmes y sont copiés depuis le conteneur. Sur le PC de développement, WSL2 a 32 bits d'aléa mmap : l'ASan de clang 14 y plante avant `main`, et `setarch -R` est refusé dans Docker.

**Les durées :** 8 minutes pour chacun des 21 décodeurs que l'audit proposait de retirer, 3 minutes pour chaque nouveau décodeur et démuxeur. Les cibles corrigées ou mal amorcées sont relancées 3 à 8 minutes. Au total, environ 7,6 heures-cœur.

**Les défauts trouvés, corrigés par les patchs 0060 à 0063 :**

| Patch | Cible | Défaut | Gravité |
|---|---|---|---|
| `0060-shorten-frequence-d-echantillonnage-valide` | `shorten` | Fréquence nulle ou négative lue dans l'entête WAVE ou AIFF : chaque trame est refusée par `decode.c` (« invalid frame… This is a bug ») avec `AVERROR_BUG`. Trouvé en quelques secondes, 48 entrées | faible : ni lecture ni écriture hors limites ; le fichier échoue mal |
| `0061-jpeg2000-pas-de-saut-dans-un-flux-vide` | `jpeg2000` | `bytestream2_skip` sur un flux vide de tampon NULL, à la fin des paquets d'une tuile : NULL + 0, comportement indéfini (UBSan) | faible : arithmétique sur NULL, aucun accès |
| `0062-imc-iac-frequence-et-canaux-valides` | `imc`, `iac` | Ni fréquence ni canaux vérifiés : trames invalides et `AVERROR_BUG`, comme Shorten. IAC calcule en plus ses tables à partir de la fréquence. 411 entrées | faible |
| `0063-smacker-table-des-images-dans-le-fichier` | démuxeur `smacker` | Un fichier de 44 octets annonce 16 millions d'images : la table est lue après la fin du fichier, une entrée d'index par image. Plus de 25 s sous ASan, des centaines de Mo | moyenne : déni de service à l'analyse |

**Ce qui est vérifié pour chaque correction :**
- l'entrée minimisée (`-minimize_crash`) échoue avec l'ancien programme et passe avec le nouveau, comme toutes les entrées gardées : 48 pour Shorten, 4 pour JPEG 2000, 411 pour IMC, 2 pour Smacker (0,3 s au lieu de plus de 25 s) ;
- la cible a été relancée : plus rien en 5 à 8 minutes.

Ces défauts se lisent dans le code de 9.1, sans rien télécharger. Les corrections sont les nôtres.

**Le résultat :** aucune erreur mémoire (ASan) ni fuite dans les 93 cibles. Les quatre défauts ci-dessus sont les seuls trouvés.

| Cibles | Couverture finale (arêtes) | Erreurs |
|---|---|---|
| liste de l'audit | `jpeg2000` 26 873, `h261` 14 525, `wmv3image` 12 587, `shorten` 10 820, `atrac3p` 10 806, `jpegls` 10 165, `wmavoice` 9 598, `tiff` 9 496, `mp3adufloat` 8 137, `g723_1` 7 250, `mp3on4float` 7 066, `indeo4` 6 586, `g729` 6 394, `adpcm_g722` 5 380, `gsm_ms` 5 289, `targa` 5 273, `gsm` 5 248, `indeo5` 4 833, `vc1image` 4 209, `adpcm_g726` 3 759, `tak` 3 601 | 0 après 0060 et 0061 |
| 50 nouveaux décodeurs | de `iac` 23 175, `imc` 21 952, `amv` 9 405, `sp5x` 9 263, `cfhd` 8 659, `dirac` 8 291 et `rv60` 8 073 à `mss1` 2 381 et `twinvq` 2 352 | 0 après 0062 |
| 22 nouveaux démuxeurs | de `oma` 13 973, `tak` 9 139, `wsd` 7 501 et `spdif` 7 409 à `iff` 2 251 et `wtv` 1 540 | 0 après 0063 |

**Les limites :**
- 3 à 8 minutes par cible, c'est un premier passage, pas une campagne. OSS-Fuzz fait tourner ces harnais en continu sur l'amont ;
- la couverture reste basse sans bonne graine : `mss1`, `mss2`, `dvaudio`, `qdmc`, `twinvq`, `aic`, `iff`, `wtv`. Il leur faudrait de vrais fichiers ;
- `tak` et la plupart des nouveaux décodeurs n'ont pas d'encodeur : ils partent de rien.

**À relancer** quand on change de version de FFmpeg ou qu'on touche ces patchs. Les corpus obtenus (169 Mo, 3 Mo compressés) ne sont pas dans le dépôt.

### Reste à vérifier

Le paquet n'a pas encore été construit : Docker Desktop est tombé sous la charge des constructions parallèles. Restent donc à mesurer :
- la croissance de `ffmpeg` (24,82 Mo à HEAD) ;
- le décodage des échantillons des nouveaux formats ;
- l'identité des `framemd5` en HEVC, H.264, AAC et AC-3.

TAK, Shorten, ATRAC, DST, QCELP, EVRC, Bink, Smacker, RealVideo HD, Indeo 2, TrueMotion, Fraps, Lagarith, TechSmith et les autres décodeurs sans encodeur ne sont essayés que par le fuzzing, pas sur un vrai fichier.

### N100 : banc complet de fin de journée, face à Jellyfin (2026-11-30, 20:50)

Même banc que celui de 10:34 (« N100 : banc complet avec le petit lanceur ») : `run_head.sh`, `banc_portable.py`, 3 passes par serveur, les 6 extraits, ProtoFlix puis Jellyfin 12.4 en QSV, machine au repos avant. Serveur 042e8700 (chaîne Intel allégée : un seul appareil Vulkan, pilotes Vulkan d'Intel seuls, QSV en `async_depth 2` ; lookahead 20 ; décodage par rangées réservé aux machines à 4 fils de décodage et plus, donc pas ici), FFmpeg amd64 de 8db53b5c construit par `ffmpeg.sh` (AAC 0033-0035, HEVC 0040-0041, tons SSE4.1, 0070). Le serveur avait d'abord fait sa réanalyse unique (00059) sur sa copie des données, arrêtée avant le banc. Résultats bruts : `~/cmp/resultats-head.jsonl` (essais `head-*` et `qsv-head-*`), résumé par `~/cmp/resume_head.py`. Plage sur les 3 passes ; « depuis la demande » est premier + t30.

| Extrait | Premier segment | 30 s depuis la demande | Saut (médiane) | Processeur pendant t30 | Mémoire des programmes |
|---|---|---|---|---|---|
| Heart 4K SDR | **0,27-0,29** · 1,00-1,04 s | **3,73-3,75** · 4,17-4,28 s | **0,26** · 2,94-2,95 s | **4,6-4,7** · 4,6-5,2 s | **61-63** · 156-157 Mo |
| Interstellar 4K HDR10 | **0,39-0,41** · 1,50-1,51 | **5,42-5,45** · 6,34-6,36 | **0,52** · 4,26 | **7,1-7,2** · 8,0-8,6 | **89** · 270-272 |
| Forrest 4K HDR10 | **0,31-0,35** · 1,20-1,31 | **3,94-4,00** · 4,79-4,82 | **0,46-0,47** · 3,46-3,56 | **3,8-3,9** · 4,7-4,8 | **74** · 249-250 |
| L'Odyssée HDR10 IMAX | **0,38-0,40** · 1,40-1,50 | **5,08-5,13** · 5,81-5,88 | **0,88-0,90** · 3,96-3,97 | **4,2-4,4** · 4,8-5,0 | **88-89** · 217-220 |
| L'Odyssée DV 8.1 IMAX | **0,40-0,41** · 1,50-1,51 | **5,29-5,32** · 6,22-6,26 | **0,55-0,56** · 4,26-4,27 | **6,5-6,6** · 6,9-7,5 | **92-93** · 265-271 |
| Parfaits 1080p (son seul) | **0,18-0,20** · 0,69-0,97 | **1,02-1,08** · 1,45-1,87 | **0,23** · 0,73-0,82 | 2,4 · **1,0-1,8** | **13-14** · 15-24 |

(ProtoFlix · Jellyfin QSV.)

- **Devant partout depuis la demande** : 10 à 18 % plus tôt sur les 4K, 26 à 45 % sur le son seul. Le premier segment arrive 3,4 à 4,2 fois plus tôt sur les 4K (jusqu'à 5,4 sur le son seul), les sauts sont 3,2 à 11 fois plus courts, la mémoire 2,4 à 3,4 fois plus basse sur les 4K.
- **Face au banc de 10:34** (même machine, mêmes extraits) : la mémoire des programmes baisse de 9 à 18 % sur les 4K (Forrest 89-92 → 74 Mo, Interstellar 105-109 → 89), le premier segment de 0,03 à 0,08 s sur les 4K HDR (Forrest 0,39-0,40 → 0,31-0,35 s), les sauts de 0,01 à 0,06 s ; Parfaits gagne 0,05 à 0,11 s sur les 30 s. Le reste est dans le bruit : sur le N100 la vidéo passe par la carte, et le débit tient à son moteur vidéo, déjà presque plein (« N100 : la chaîne Intel sur la carte, profilée »).
- **Jellyfin n'a pas bougé** entre les deux bancs (même plage à 0,05 s près) : la machine est la même, l'écart vient de nous.
- Le processeur de Parfaits pendant t30 reste au-dessus de Jellyfin : nous encodons en AAC 5.1, lui en stéréo, et la première minute se lit sans rythme, donc avec les fils de l'AAC (`0033` ne les retire qu'au rythme de la lecture).

### Les nouveaux formats sur la construction officielle, et zlib (2026-11-30, soir)

Construction `ffmpeg.sh` amd64 de d2070fef (codecs de eba7b660), comparée à celle de 8db53b5c, sur le portable (`codecs/check.sh` de l'agent, 1 fil) :
- **Rien ne change pour l'existant** : H.264, HEVC 10 bits, AAC 5.1 et AC-3 décodés au bit près (framemd5 identiques).
- **241 décodeurs au lieu de 191, 103 lecteurs de formats au lieu de 81.** `ffmpeg` passe de 24,9 à 25,9 Mo.
- **16 des 19 échantillons de nouveaux formats se décodent** sans erreur : AC-3 dans du WAV (spdif), CineForm, Dirac, G.722, G.723.1, G.726, H.261, JPEG 2000, JPEG-LS, MagicYUV, RPZA, SMC, Targa, TIFF, v210, WTV.
- **Trois manquaient : Flash Screen Video 1 et 2, et ZMBV.** Ils demandent zlib, et la construction n'en avait pas : le `libssl-dev` de Debian 12 n'amène pas `zlib1g-dev`, et `configure` retire alors en silence tout ce qui en dépend. Cela touchait aussi, depuis toujours, **le PNG et l'APNG** (pochettes et images jointes aux films), TechSmith, les pistes Matroska compressées par zlib et les en-têtes QuickTime compressés. Corrigé dans e2365a7f : `zlib1g-dev` dans `ffmpeg.sh` et le Dockerfile, `--enable-zlib`, et la construction échoue désormais si le PNG manque. `libz.so.1` est une bibliothèque du système, déjà comptée comme telle par `bundle.sh`.
- **Vérifié après la correction** (construction `ffmpeg.sh` de e2365a7f) : les 19 échantillons se décodent, Flash Screen Video, ZMBV et PNG compris ; 247 décodeurs. L'existant reste au bit près (H.264, HEVC 10 bits, AAC 5.1, AC-3 sur le portable ; son AAC 5.1, décodage HEVC et H.264, `zscale` + tons sur le Pixel), et la chaîne 4K HDR → 1080p x264 garde sa vitesse (portable, 4 fils, 8 s : 3,66-3,68 s contre 3,69-3,74 s).

### N100 : les correctifs 0080 et 0081 mesurés (2026-11-30, soir)

FFmpeg de HEAD (e122d048) avec 0080 et 0081, construit sur le portable (`/tmp/pfbuild-igpu`, 30 min), copié sur le N100 en `~/cmp/ff-igpu`, face à `~/cmp/ff-head` (HEAD officiel). La commande est celle du serveur de 042e8700 : un seul Vulkan, pas de session QSV en trop, pilote Vulkan d'Intel seul, `format=vaapi`, `-async_depth 2`. Même banc que plus haut (`~/cmp/igpu/igpu.py`), machine au repos avant chaque passe.

**Même image, au bit près, sur 30 s de Forrest, Interstellar et Heart :**
- les images avant l'encodeur sont identiques (`framemd5`, `ff-head`, `ff-igpu`, `ff-igpu` avec `-frame_queue_size 1`) ;
- les paquets encodés aussi ;
- et encore à plusieurs : 7 Forrest ensemble et 5 Interstellar ensemble donnent chacun le flux d'une conversion seule.

Pour les images, le `hwdownload` se fait depuis Vulkan, sans `vaapi_out` : celui qui suit les surfaces VA-API rendues par notre filtre échoue (« Invalid argument »), sur `ff-head` comme sur `ff-igpu`.

**Un spectateur**, 5 rondes alternées, médianes (premier segment · durée · processeur · mémoire de la carte) :

| | `ff-head` | + 0081 | + 0081 et `-frame_queue_size 1` (0080) |
|---|---|---|---|
| Forrest | 0,264 s · 3,93 s · 3,47 s · 301 Mo | 0,279 · 3,97 · 3,71 · 302 | 0,270 · 3,96 · 3,60 · **276** |
| Interstellar | 0,321 s · 5,39 s · 7,03 s · 345 Mo | 0,328 · 5,49 · 7,47 · 345 | 0,326 · 5,49 · 7,43 · **339** |
| Heart | 0,199 s · 3,68 s · 4,53 s · 204 Mo | 0,198 · 3,69 · 4,57 · 204 | 0,200 · 3,69 · 4,59 · **187** |

**Au plafond**, trois rondes (vitesse de la plus lente · mémoire de la carte de toutes) :

| | `ff-head` | + 0081 | + 0080 |
|---|---|---|---|
| Forrest, 7 | 1,10× · 2 127-2 128 Mo | 1,10× · 2 125-2 135 Mo | 1,10× · **1 947-1 951 Mo** |
| Interstellar, 5 | 1,12× · 1 730-1 734 Mo | 1,11-1,12× · 1 728-1 730 Mo | 1,11-1,12× · **1 692-1 700 Mo** |
| Heart, 8 | 1,04× · 1 625-1 632 Mo | 1,04× · 1 623-1 637 Mo | 1,04× · **1 490-1 493 Mo** |

- **0081 est écarté.** Ne plus réexporter la surface ni l'attendre par `vaSyncSurface` ne gagne rien, et coûte un peu : 0,1 à 0,45 s de processeur en plus pour 30 s, Interstellar 0,1 s plus lent, le premier segment 7 à 15 ms plus tard. Attendre la carte sur le fil des filtres ne coûtait donc rien.
- **0080 est gardé.** Avec une seule image en attente au lieu de deux, chaque conversion économise une surface 4K : 17 à 26 Mo de mémoire de carte, 6 Mo sur Interstellar. Soit 135 à 180 Mo de moins à 7 ou 8 conversions, sans changer la vitesse, l'image ni le premier segment.
- **Le serveur l'utilise sans risque.** Il ne passe `-frame_queue_size 1` qu'aux chaînes VA-API, et seulement si le FFmpeg en place connaît l'option. Ce test se fait au démarrage (`Hardware.FrameQueue1`, essai sur une image de synthèse).

### Décoder sur le processeur quand la carte est pleine (2026-11-30, soir)

**Le mode hybride** existait pour Nvidia, réglé par une variable d'environnement : une fois la carte pleine, une conversion de plus est décodée, réduite et convertie en SDR par le processeur, puis encodée par la carte. Il passe maintenant :
- aux cartes VA-API et QSV ;
- et devient un **réglage d'administrateur, désactivé par défaut**.

**Sur VA-API et QSV, seul le décodage change de place.** L'image décodée est montée sur la carte (`format=nv12|p010le,hwupload`), et la chaîne de la carte continue comme avec son propre décodeur : réduction `scale_vaapi`, nos tons Vulkan, encodeur QSV ou VA-API (`ffmpeg/hybrid.go`). Les chaînes qui décodent par Vulkan (les tons sur AMD) gardent la chaîne du processeur avant l'encodeur, comme chez Nvidia.

**Même flux au bit près que le décodage par la carte**, 30 s, en 2 fils de décodage comme le serveur :
- sur le N100 : paquets identiques sur Forrest, Interstellar et Heart ;
- sur la Vega du portable, Heart en `h264_vaapi` : identiques aussi.

Quand le processeur fait aussi les tons (Nvidia, et le HDR sur AMD), l'image est celle de notre filtre sur le processeur. Interstellar 4K HDR10 → 1080p, 30 s, comparé à la référence sans perte du processeur (`zscale` bicubique et `tonemap_protoflix`, la chaîne même de l'hybride, donc à son avantage) :

| | PSNR Y | SSIM |
|---|---|---|
| RTX, sur la carte | 42,97 dB | 0,9902 |
| RTX, hybride | **43,06 dB** | **0,9905** |
| Vega, sur la carte (Vulkan) | 41,43 dB | 0,9854 |
| Vega, hybride | **42,15 dB** | **0,9866** |

**Le N100 ne gagne pas de spectateur.** Son processeur décode Forrest à 4,35×, Interstellar à 3,95× et Heart à 3,03×, sur 4 fils (3,1 à 3,8 cœurs). Mais pendant que les autres conversions tournent :
- l'hybride prend 1,9 cœur avec Forrest et Heart (2 à 3 sur Interstellar) ;
- et il ralentit le moteur vidéo des autres : 3,77 → 4,3-4,8 s par spectateur sur Forrest, 5,25 → 6,0-6,4 s sur Interstellar.

La mémoire, partagée par le processeur et la carte, est la limite : décodage 4K, conversion de format et montée sur la carte. Avec 4 fils de décodage, vitesse de la plus lente, sur la carte · hybride :

| | Sur la carte seule | Plafond + 1 sur la carte | Plafond + 1 hybride |
|---|---|---|---|
| Forrest (plafond 7) | 1,10-1,11× | 0,97× | 0,91× · 0,90-0,91× |
| Interstellar (plafond 5) | 1,12× | 0,93× | 0,91× · 0,84-0,85× |
| Heart (plafond 8) | 1,04× | 0,92× | 0,96× · 0,96× |

**Comme le serveur l'utiliserait sur le N100** : la carte s'arrête à 5 conversions (`vaapiMaxEncodesLowPower`), la 6e est hybride, en 2 fils de décodage. Mêmes mesures :

| | 5 sur la carte | 6 sur la carte | 5 sur la carte + 1 hybride |
|---|---|---|---|
| Forrest | 1,54× | 1,28× | 1,27× · 1,03-1,04× |
| Heart | 1,66× | 1,38× | 1,47-1,48× · 1,43× |
| Interstellar (4 au lieu de 5) | 1,39-1,40× | 1,11× (5) | 1,17-1,18× · **0,82-0,83×** |

La 6e lecture, refusée aujourd'hui, passe sur Heart et, de justesse, sur Forrest, mais pas sur Interstellar. Une 6e sur la carte ferait aussi bien ou mieux : sur le N100, le vrai levier serait un plafond qui suive le film, pas l'hybride.

**Sur le portable, l'hybride gagne un spectateur** (Ryzen 5 5600H, 12 fils ; commandes du serveur, son copié ; deux rondes alternées) :

| | Plafond sur la carte | + 1 sur la carte | + 1 hybride |
|---|---|---|---|
| Vega (VA-API), Heart 4K SDR | 5 à 1,15-1,20× | 6 à 1,00× | 5 + 1 : **1,11×** (73 à 80 s de processeur) |
| Vega (Vulkan), Interstellar 4K HDR10 | 4 à 1,01-1,04× | — | 4 + 1 : **1,01-1,02×** (110 à 124 s) |
| RTX 3050, Interstellar 4K HDR10 | 5 à 2,6-3,0× | 6 : échec, mémoire de la carte | 5 + 1 : **2,7×** (72 à 76 s) |

Avec un 2e hybride, la RTX échoue (« Cannot allocate memory ») : le maximum, un quart des fils logiques (3 sur ce portable), dépasse sa mémoire. Le Ryzen tient la Vega à 6 + 1 à 0,94× ; 7 sur la carte donnent 0,85×.

**Le réglage.** *Gestion › Serveur › Lecture et conversion*, sous la carte « Conversion vidéo », quand la carte de la machine peut le faire : « Décoder sur le processeur quand la carte est pleine ».
- Désactivé par défaut. Il s'applique aux conversions qui démarrent ; un saut dans une conversion hybride la garde hybride.
- Côté serveur :
  - l'API : `GET`/`PUT /api/v1/admin/server/transcoding` (`hybrid_decode`, `hybrid_available`) ;
  - le choix est enregistré dans les réglages (`transcoding.hybrid_decode`), et remis au démarrage ;
  - `PROTOFLIX_TRANSCODE_HYBRID` ne sert plus que tant que l'administrateur n'a rien choisi.
- Au plus un quart des fils logiques en hybride (1 sur le N100, 3 sur le portable), comme avant.

### Des plafonds qui suivent le film et la mémoire de la carte (2026-11-30, soir)

Dans le serveur, à partir des mesures ci-dessus ; rien de nouveau mesuré sur les machines.

**N100 : la part du moteur vidéo** (`ffmpeg/n100.go`). Le plafond fixe de 5 devient une part par conversion, son temps de moteur vidéo, et le serveur en démarre tant que la somme tient. Le modèle, ajusté sur les trois films (millisecondes de `vcs0` par mégapixel) :
- décodage HEVC 10 bits 0,466 par mégapixel source (Interstellar décodé seul), 8 bits 0,408 (Heart) ;
- encodeur QSV basse consommation 1,72 par mégapixel de sortie (chaîne complète moins le décodage : 1,60 à 1,74), 7 % de plus par l'encodeur VA-API ;
- sortie comptée au moins au quart de la source, comme mesuré (4K → 1080p) : une sortie plus petite ne compte pas moins.

Le modèle donne 3,97 s pour 30 s de Forrest, 5,35 d'Interstellar, 3,70 de Heart (1 à 4 % au-dessus des mesures). Le budget est celui de 8 Heart, 29,7 s pour 30 s. Résultat : **7 Forrest, 5 Interstellar, 8 Heart**, au plus 8 en tout. Ce qui n'a pas été mesuré (autre codec source, HEVC en sortie, HDR gardé, entrelacé, sous-titres incrustés, tons hors de la carte, hybride, source non décrite) compte au moins un cinquième, soit jamais plus qu'avant. Appliqué aux cartes Alder Lake-N et Twin Lake (PCI 0x46D0 à 0x46D4), avec l'encodeur basse consommation ; les autres cartes gardent leur plafond fixe. Le plan transmet maintenant la cadence et la profondeur de la source (`in_frame_rate`, `in_bit_depth`).

**Nvidia : l'hybride borné par la mémoire de la carte** (`ffmpeg/nvidia.go`). Une conversion hybride compte 300 Mio (157 mesurés), à côté des 650 par conversion sur la carte et des 400 de marge : 1 sur la RTX 3050 de 4 Go (au lieu de 3, le quart des fils), 6 sur une carte de 6 Go, 1 si la mémoire est inconnue. Avant chaque hybride, `nvidia-smi` doit aussi rapporter 400 Mio libres. Sinon, la conversion passe entièrement sur le processeur (x264 allégé), dans le même quart des fils, au lieu d'échouer ; un saut l'y garde.

**Le repli sur le processeur dans un dossier disparu** (« chdir … no such file or directory », vu une fois sur le portable). Cause la plus probable, d'après le code : la conversion était arrêtée ou remplacée (Stop, un saut, une autre lecture du compte) pendant que sa carte échouait. Son dossier était en cours de suppression, et le repli partait quand même. Le cas échéant, il aurait laissé tourner un FFmpeg que personne n'arrêtait. Maintenant, le repli vérifie que la session est toujours la sienne avant de recréer le dossier. Une conversion qui démarre pendant qu'on l'arrête s'arrête aussitôt, et l'appel répond `session_stopped` (409) au lieu de 502.

**À vérifier sur les machines :** le N100 à 7 Forrest, 5 Interstellar, 8 Heart en vrai, et des mélanges (4 Forrest + 1 Interstellar + 2 Heart, part 0,96). La cadence réelle de Heart (23,976 supposé : à 25 i/s il n'en passerait que 7). Sur la RTX, 5 + 1 hybride, puis la 7e lecture sur le processeur. Est-ce bien la mémoire qui manque au 2e hybride, et pas la limite de sessions NVENC du pilote, qui répond aussi « out of memory » ?

### Zetta : banc complet sur le processeur seul, face à Jellyfin (2026-11-30, soir)

Zetta : Intel Core i5 M 480 (2 cœurs, 4 fils, SSE4.2, sans AVX), 8 Go, Debian 13 ; la GTX 460M (Fermi) n'a pas de pilote chargé et ne décode de toute façon pas le HEVC. Les deux serveurs convertissent donc sur le processeur seul. ProtoFlix 042e8700 avec le FFmpeg amd64 de 8db53b5c (`ffmpeg.sh`), après sa réanalyse unique. Jellyfin 10.11 et son FFmpeg 8.1.3-Jellyfin copiés du N100 (aucun téléchargement), réglé sur « aucune accélération » avec ses tons activés (bt2390). Son FFmpeg, construit pour la glibc 2.43 du N100, tourne par le chargeur de la glibc du N100 (`jfffwrap.sh`), et Jellyfin avec l'ICU du N100. `banc_portable.py` (sans relevé Nvidia : `BANC_NO_NVIDIA=1`), 3 passes par serveur, les 6 extraits ; résultats bruts `/home/protoflix/cmp/resultats-zetta.jsonl` (essais `zetta-*` et `cpu-zetta-*`). Les relevés de température de cette machine ne sont pas lus par le banc.

**Définitions différentes, à savoir.** Notre serveur chronomètre son encodeur au démarrage (30 Mpx/s ici) et plafonne la sortie à 720p sur cette machine (raisons `output_limited_by_server`, `server_too_slow`) ; Jellyfin choisit la sienne d'après le débit demandé (12 Mb/s), sans regarder la machine. Flux reçus : 4,4 à 5,3 Mb/s chez nous, 2,9 à 5,1 Mb/s chez Jellyfin.

| Extrait | Premier segment | 30 s depuis la demande | Saut (médiane) | Processeur pendant t30 | Mémoire des programmes |
|---|---|---|---|---|---|
| Heart 4K SDR | **2,32-2,42** · 10,79-11,04 s | **43,3-43,6** · 49,7-50,6 s | **3,6-3,8** · 33,1-33,2 s | **120-121** · 150-152 s | **202-206** · 404-414 Mo |
| Interstellar 4K HDR10 | **2,24-2,29** · 12,76-12,87 | **39,5-40,0** · 60,8-61,3 | **4,0** · 37,5-37,7 | **134** · 187-189 | **348-379** · 691-702 |
| Forrest 4K HDR10 | **1,88-1,95** · 10,36-10,48 | **33,5-33,6** · 50,7-50,9 | **4,2-4,5** · 37,1 | **107** · 157 | **293-303** · 560-570 |
| L'Odyssée HDR10 IMAX | **3,14-3,18** · 17,90-17,99 | **60,9-61,3** · 85,8-86,1 | **12,0-12,1** · 22,3-53,2 | **186** · 267 | **295-310** · 575-581 |
| L'Odyssée DV 8.1 IMAX | **3,00-3,02** · 17,79-17,90 | **51,1-51,5** · 78,4 | **6,2-6,4** · 44,5-44,7 | **166** · 238 | **383-394** · 704-712 |
| Parfaits 1080p (son seul) | **0,37-0,38** · 1,07-1,82 | **2,08-2,33** · 2,28-3,25 | 1,23-1,31 · 1,23-1,28 | 4,5-4,7 · **2,0-3,3** | 17-31 · 15-21 |

(ProtoFlix · Jellyfin, processeur seul.)

- **Aucun des deux ne tient la 4K en temps réel ici** : 30 s de film demandent 33 à 61 s chez nous, 50 à 86 s chez Jellyfin. La limite est le décodage HEVC 10 bits (168-171 Mpx/s mesurés au démarrage, quand la 4K à 24 images/s en demande environ 200) : aucune définition de sortie plus basse ne la lève.
- **Malgré tout, nous sommes devant partout sur la 4K** : 30 s de film 12 à 35 % plus tôt (Heart 12-14 %, les autres 29 à 35 %), premier segment 4,5 à 6 fois plus tôt, sauts 6,9 à 9,5 fois plus courts (L'Odyssée HDR10 : 1,8 à 4,4 fois), 20 à 32 % de processeur en moins, et environ deux fois moins de mémoire. Une part vient de notre sortie en 720p, choisie parce que la machine est lente.
- Sur Parfaits (son seul), Jellyfin prend moins de processeur : il encode en stéréo, nous en 5.1. Les 30 s depuis la demande se recouvrent (2,08-2,33 contre 2,28-3,25 s), le premier segment est 2,8 à 4,9 fois plus tôt chez nous.

### « Jamais de pause » : baisser la définition quand la conversion ne suit pas (2026-11-30)

**Le réglage.** Gestion › Serveur, « Quand la conversion ne suit pas » : « Toujours la meilleure qualité » (par défaut) ou « Jamais de pause ». Rien ne change tant que l'administrateur ne le choisit pas. Côté API : champ `when_too_slow` (`best_quality` | `never_pause`) de `GET/PUT /api/v1/admin/server/transcoding`, à côté de `hybrid_decode` ; clé `playback.when_too_slow` de la table `settings`.

**Ce que fait le serveur** (`server/internal/transcoding/keepup.go`) :
- **La mesure.** La vitesse de FFmpeg (`speed=`) est une moyenne depuis le départ, pauses comprises : inutilisable pour décider. Le gestionnaire relève lui-même la position produite à chaque tour de surveillance (5 s) et calcule la vitesse sur les 20 dernières secondes. Les pauses (conversion en avance de 60 s) remettent la mesure à zéro.
- **La décision.** Sous 0,8× après 10 s de mesure, ou sous 0,97× après 20 s. Au-dessus, rien : une lecture qui suit n'est jamais touchée.
- **Elle part du plan.** Le plafond du démarrage (`max_height`, 720p sur Zetta), le réglage x264 plus rapide choisi par la prévision (`faster`) et les raisons `output_limited_by_server` / `server_too_slow` restent tels quels : les tailles plus petites partent de la taille déjà prévue, et leur coût vient de la même prévision (`softwareSpeed`).
- **La taille.** La plus grande des tailles prévues (720p, puis 540p, comptées comme une image 16:9) dont la vitesse prévue dépasse 1,15×. Sans chronométrage du processeur (carte, ou processeur non chronométré) : 35 % du travail ne dépend pas de la taille, le reste suit les pixels. Le réglage x264 ne change pas. Le débit suit la taille (4 Mb/s en 720p, 2 Mb/s en 540p, jamais plus que prévu).
- **Le mur du décodeur.** La baisse n'est prise que si elle doit suivre (prévision ≥ 1×), ou au moins diviser par deux la part du temps passée à attendre (1/v − 1). Sinon la taille est gardée, et le journal le dit une fois.
- **Seulement vers le bas.** Encore en retard après une baisse : un cran de plus s'il en reste un, jamais de remontée. Un saut dans le film garde la taille réduite.
- **La bascule.** La conversion est arrêtée, puis sa playlist relue : ce qu'elle liste est entier (`temp_file`). Une nouvelle conversion repart exactement à la fin du dernier segment entier, avec son propre segment d'initialisation (`init1.mp4`), des numéros de segments qui suivent (`-start_number`) et des temps qui continuent ceux d'avant (`-output_ts_offset`, et `movflags=+frag_discont+negative_cts_offsets` pour que le muxer fMP4 ne les ramène pas à zéro). La playlist servie joint les parties avec `#EXT-X-DISCONTINUITY` et la nouvelle `#EXT-X-MAP`. Le client ne fait rien : ni nouvelle session, ni saut. Le web affiche « Définition réduite (540p) pour éviter les pauses » ; la frise des lectures note « Définition réduite ».

**hls.js 1.7 (light), Chrome du volet de navigation, à la jointure** (mire 1280×720 puis 640×360, 23,976 i/s, x264 à B-frames, AAC ; FFmpeg 9.0.2 de Gyan sur le PC) :
- Temps de la deuxième partie ramenés à zéro, avec discontinuité : un trou de 0,083 s (le décalage de deux images des B-frames) dans le tampon, et **l'image figée 3 s** jusqu'au coup de pouce de hls.js (`bufferStalledError`, `bufferNudgeOnStall`).
- Temps continus, avec ou sans discontinuité : **un seul intervalle tamponné (0 → 20,1 s), aucune attente, aucune image perdue**, le changement de taille au bon instant, `ended` à la fin. Retenu, avec la discontinuité (conseillée par la RFC 8216 quand l'encodage change).

**Essai réel sur Zetta.** Conditions : 2026-11-30, 22:04 → 22:41, Zetta seul (le banc de la session principale venait de finir ; charge 1,3 à 3,4 au départ de chaque passe), i5 M 480 sans AVX, 4 fils, Debian 13, FFmpeg `ff-head` du banc, code de la branche (`TestKeepUpTrial`, `server/internal/transcoding/ffmpeg/keepup_trial_test.go`) : détection et chronométrage du démarrage, `Decide` avec le profil web-chromium, gestionnaire réel. Extraits de 2 min de `banc-films`. Vitesse : film produit par 10 s de temps écoulé. Le lecteur est simulé : il lit la playlist au temps réel, attend où elle s'arrête et repart avec 2 s d'avance (hls.js repart plus tôt, ExoPlayer plus tard : le nombre d'attentes en dépend, leur durée totale moins). Une passe par cas, sauf mention.

| Film, cas | Réglage | Taille | Vitesse avant | Bascule | Vitesse après | Attentes | Temps d'attente |
|---|---|---|---|---|---|---|---|
| Interstellar 4K HDR10, plafond 720p, `superfast` | meilleure qualité | 1280×720 | 0,76 à 0,96× | — | — | 42 | 19,3 s sur 144 s |
| idem | jamais de pause | → 960×540 | 0,79× (prévu 0,90× en 540p) | à 14 s du film, 20 s de lecture | 0,95 à 1,03× | 14 (9 avant 24 s, 5 entre 94 et 114 s) | 8,1 s sur 130 s |
| idem, 2e passe | jamais de pause | → 960×540 | 0,79× | à 14 s | 0,94 à 1,02× | 14 | 8,2 s sur 130 s |
| Forrest 4K HDR10, plafond (1280×534), `superfast` | meilleure qualité | 1280×534 | 0,86 à 1,16× | — | — | 10 | 4,8 s sur 134 s |
| idem | jamais de pause | → 960×400 | 0,71× | à 26 s du film | 1,03 à 1,32× | 2 (dont 5,0 s à la bascule) | 7,0 s sur 136 s |
| L'Odyssée 4K HDR10 IMAX (20 Mb/s), plafond 720p | jamais de pause | 1280×720 gardé | 0,50 à 0,57× | aucune : prévu 0,58× en 540p, le décodeur est le mur | — | 41 | 76,3 s sur 170 s |
| Les Parfaits 1080p H.264, client limité à 6 Mb/s, sans plafond (1916×800, `superfast`) | meilleure qualité | 1916×800 | 1,23 à 1,72× | — | — | 0 | 0 |
| idem | jamais de pause | 1916×800 | 1,23 à 1,72× | aucune | — | 0 | 0 |
| idem, plafond du serveur (1280×534, réglage habituel) | jamais de pause | 1280×534 | 1,22 à 1,45× | aucune | — | 1 (au démarrage) | 0,4 s |
| Les Parfaits 1916×800, machine occupée (un autre spectateur : x264 `superfast` 1080p au temps réel à côté) | meilleure qualité | 1916×800 | 0,77 à 0,94× | — | — | 55 | 23,6 s sur 148 s |
| idem | jamais de pause | → 1280×534 | 0,85× (prévu 1,62× en 720p) | à 20 s du film, 24,5 s de lecture | 1,03 à 1,51× | 6, toutes avant la bascule (dont 1,0 s à la bascule) ; aucune ensuite pendant 100 s | 4,8 s sur 127 s |

**Ce qu'on en tire :**
- **Une lecture qui suit n'est pas touchée** (Les Parfaits, 1,2 à 1,7×) : aucune bascule, avec le réglage ou sans.
- **Le cas utile est celui de l'encodeur** : une machine occupée, ou une prévision trop optimiste. Les Parfaits sur Zetta occupé : 23,6 s d'attente en 2 min deviennent 4,8 s, et plus aucune après la bascule.
- **La 4K HEVC sur Zetta est surtout limitée par le décodeur**, comme l'a vu le banc : le plafond de 720p du démarrage était déjà là. Une marche de plus (540p) aide encore près du temps réel (Interstellar 0,85× → ≈ 0,98×, attentes divisées par 2,4 ; Forrest ≈ 0,9× → 1,1×), et pas quand le décodage seul ne tient pas (L'Odyssée à 20 Mb/s, 0,5× : taille gardée, le journal le dit).
- **La bascule coûte une attente** : 1,0 s pour le H.264, 5,0 s pour Forrest (le décodage 4K HEVC repart de l'image clé avant la coupure, à 0,7×). Sur un extrait de 2 min, Forrest y perd (7,0 s contre 4,8 s) ; sur un film entier, les petites attentes de la taille prévue continuent, plus après la bascule.
- **La prévision du coût des tailles est un peu prudente** en 4K (0,90× prévu en 540p, 0,95 à 1,03× mesuré).

**Pas vérifié :** ExoPlayer/Media3 (TV, téléphone) et Safari ne sont pas essayés à la jointure ; leur prise en charge des discontinuités et des changements d'`EXT-X-MAP` en HLS fMP4 est documentée, pas mesurée ici. La TV et le téléphone ne disent pas encore « Définition réduite » (seul le web l'affiche ; le champ `lowered` est dans la réponse du heartbeat et dans la session). Les cartes (VAAPI, NVENC, QSV, hybride) ne sont pas essayées avec le réglage.

### Le portable : banc complet de fin de journée, face à Jellyfin (2026-11-30, soir)

Ryzen 5 5600H (6 cœurs, 12 fils), RTX 3050 4 Go, Radeon Vega, Ubuntu 26.04 live. ProtoFlix 19f51e9c avec `protoflix-engine` et le FFmpeg amd64 de e2365a7f (`ffmpeg.sh` : HEVC 0040-0041, WPP, AAC 0033-0035, tons SSE4.1, 0070, zlib), après sa réanalyse unique. Jellyfin 12.4 par son paquet. `run_head.sh` puis `run_head_banc.sh` (les chemins comme `run_banc.sh` : cartes cachées par `InaccessiblePaths`), `banc_portable.py`, **2 passes** par serveur et par chemin, les 6 extraits. Bruts : `/opt/pf/resultats-head.jsonl` (essais `head-cpu|rtx|amd-*`). Chaque case est premier + t30 calculé passe par passe, puis la plage.

**À savoir avant de comparer avec la nuit dernière :** la machine est plus lente ce soir pour les deux serveurs (Jellyfin, processeur, Heart : 9,19-9,29 s contre 8,34-8,66 s la nuit dernière ; Interstellar 14,2-14,4 contre 11,9-12,1). Seule la comparaison dans un même banc compte.

| Chemin, extrait | 30 s depuis la demande PF · JF | Premier segment PF · JF | Saut PF · JF | Flux reçu PF · JF |
|---|---|---|---|---|
| Processeur, Parfaits (son seul) | **0,55** · 0,95-1,22 s | **0,11** · 0,46-0,71 s | **0,16** · 0,52-0,61 s | 6,9 · 8,6 Mb/s |
| Processeur, Heart 4K SDR | 10,69-10,96 · **9,19-9,29** | **0,90-0,91** · 2,27-2,29 | **1,00-1,01** · 5,98 | 9,2 · 3,2 |
| Processeur, Interstellar 4K HDR10 | **12,38** · 14,24-14,38 | **1,06-1,11** · 3,49 | **1,39-1,42** · 9,16-9,24 | 6,2 · 3,3 |
| Processeur, Forrest 4K HDR10 | **9,63-9,72** · 11,31-11,37 | **0,85-0,86** · 2,77 | **1,18** · 8,22-8,31 | 4,1 · 2,9 |
| Processeur, L'Odyssée HDR10 | 16,36-16,58 · **16,07-16,27** | **1,43-1,45** · 3,68-3,79 | **2,74-2,75** · 10,55-10,75 | 9,0 · 4,7 |
| Processeur, L'Odyssée DV 8.1 | **14,86-14,99** · 16,21-16,34 | **1,28-1,29** · 4,10 | **1,74-1,79** · 9,91-9,99 | 7,5 · 5,2 |
| RTX, Parfaits | **0,51-0,55** · 1,04-1,26 | **0,11-0,12** · 0,45-0,73 | **0,16** · 0,52-0,61 | 6,9 · 8,6 |
| RTX, Heart | **1,72** · 1,80-1,83 | **0,33** · 0,65-0,67 | **0,42-0,43** · 1,01-1,02 | 13,3 · 13,7 |
| RTX, Interstellar | 2,41 · **2,19-2,21** | **0,44** · 0,75-0,76 | **0,56** · 1,21 | 6,2 · 11,2 |
| RTX, Forrest | 1,94-1,95 · **1,73-1,82** | **0,43** · 0,65-0,66 | **0,54** · 1,12 | 4,1 · 10,0 |
| RTX, L'Odyssée HDR10 | 2,33-2,34 · 2,32-2,43 | **0,43** · 0,85 | **0,79-0,80** · 1,42 | 13,0 · 13,6 |
| RTX, L'Odyssée DV 8.1 | 2,42-2,51 · 2,49-2,50 | **0,44-0,48** · 0,85-0,86 | **0,60** · 1,31 | 7,4 · 10,9 |
| Radeon, Parfaits | **0,55** · 0,95-1,29 | **0,11** · 0,46-0,79 | **0,16** · 0,61 | 6,9 · 8,6 |
| Radeon, Heart · Interstellar · Forrest | 5,70-6,94 · 7,47-7,50 · 5,75-5,76 · erreur 500 | | | |
| Radeon, L'Odyssée HDR10 · DV | 7,32 · 7,43 · erreur 500 | | | |

(Gras : le plus tôt ; égalité à 0,05 s près sans gras.)

- **Sur le processeur, la journée a retourné trois films** : Interstellar 13-14 % plus tôt que Jellyfin (égalité la nuit dernière), Forrest 14-15 % plus tôt (égalité), L’Odyssée Dolby Vision 7 à 9 % plus tôt (6-8 % derrière). L'Odyssée HDR10 passe à égalité (1 à 3 % derrière, contre 6-8 %). **Seul Heart reste derrière**, de 15 à 19 % : nous y envoyons près de trois fois plus de débit (9,2 contre 3,2 Mb/s, CRF 15 plafonné contre son CRF 23), donc une image bien meilleure.
- **Sur le processeur, toujours** : premier segment 2,5 à 3,3 fois plus tôt, sauts 3,8 à 7 fois plus courts, 1,3 à 1,7 fois moins de mémoire. Le processeur est plus bas, sauf sur Heart et L'Odyssée HDR10, où nous encodons deux à trois fois plus de débit.
- **Sur la RTX** : devant sur Heart (4-6 %), à égalité sur les deux L'Odyssée, encore derrière sur Interstellar (9-10 %) et Forrest (7-13 %). Rien d'aujourd'hui ne touchait ce chemin. Sur ces deux films, Jellyfin envoie 1,8 à 2,4 fois plus de débit (NVENC en `p1`, réduction bilinéaire, tons figés : « La RTX à armes égales »). Chez nous, partout : premier segment 1,5 à 2 fois plus tôt, sauts 1,8 à 2,4 fois plus courts.
- **Sur la Radeon, Jellyfin échoue toujours sur les cinq films 4K** (erreur 500 à chaque requête) ; nous les servons en 5,7 à 7,5 s pour 30 s.
- **Le son seul** est prêt 1,7 à 2,3 fois plus tôt, sur les trois chemins.

## Reste à faire

- Essayer le filtre Vulkan de 9.1 sur une vraie carte (AMD ou Intel) : seul lavapipe l'a fait tourner.
- Faire tourner `watch.sh` régulièrement, et tenir les 7 jours de l'ADR 0041 quand elle signale quelque chose.
- Mesurer sur d'autres processeurs : le N100 est fait (plus haut). Restent le Ryzen 7840HS (avec sa Radeon 780M en VA-API et en Vulkan) et le Ryzen 9 9000 X3D d'un collègue, et un Intel de 12e génération ou après.
- Intel : la chaîne VA-API → Vulkan → VA-API est dans le serveur. Elle ne servira qu'avec une version de notre FFmpeg qui a `hwmap` (`components.sh`, c0060e99) : il faut la sortir et la livrer.
- Regarder pourquoi Jellyfin sert plus vite que ProtoFlix en débit pur (t30) sur le processeur seul et la RTX : preset et débit.
- Applications TV et mobile : demander la prévision du plan à l'ouverture d'une page, pour réveiller la carte comme le site.

