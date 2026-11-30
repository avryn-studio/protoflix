# ADR 0054 — Le pilote vidéo Intel livré avec notre FFmpeg

- Statut : accepté (2026-11-28), à la demande de l'utilisateur : « Oui, avec une ADR ».
- Amende : ADR 0041 (« Ce qui reste au système » : libva n'y reste plus en amd64)

## Contexte

L'ADR 0041 laisse au système libva, libdrm et les pilotes VA-API : ils vont avec le noyau et le matériel, et un FFmpeg statique qui emportait sa propre libva plantait.

Le 2026-11-28, sur l'Intel N100 d'un collègue (Ubuntu 26.04, iHD 26.1.2), le pilote du système a montré trois défauts (`engine/ffmpeg/README.md`, « Le portable, le N100 et Docker ») :
- **`tonemap_vaapi` rend chaque image noire.** Le serveur lisait le HDR10 en noir jusqu'à la correction de la détection (c0060e99), qui envoie depuis les tons au processeur.
- **Le décodage AV1 de la puce n'est pas proposé,** alors que le N100 l'a.
- **La version « libre » du pilote,** celle de Debian par défaut, n'encode qu'à qualité fixe, sans le débit cible que le serveur donne (l'UHD 750 d'OVH, 2026-11-10).

Avec le pilote iHD 26.3.5 et la libva 2.24.1, sur le même N100 et avec notre FFmpeg :
- `tonemap_vaapi` donne l'image ;
- la carte décode l'AV1 4K, 10 s en 0,92 s avec 0,3 s de processeur, contre 3,03 s et 7,0 s pour dav1d.

Jellyfin (`jellyfin-ffmpeg`, 222 Mo) livre ses pilotes VA-API Intel et AMD et sa libva. Emby (917 Mo) livre tout, sa libc et l'OpenCL d'Intel compris.

## Décision

En amd64, **notre FFmpeg emporte le pilote VA-API d'Intel, iHD, avec la libva et la gmmlib qui vont avec**. Ils sont construits par nous, depuis leurs sources, à des versions épinglées par leur empreinte (`engine/ffmpeg/build.sh`) :
- intel-media-driver 26.3.5, avec les noyaux non libres d'Intel : c'est ce qui donne l'encodage au débit cible ;
- gmmlib 22.10.2 ;
- libva 2.24.1, celles que ces notes de version demandent.

Ce que ça change :
- **Où ils vont :** `lib/` du FFmpeg livré pour libva et gmmlib, et `lib/dri/iHD_drv_video.so` pour le pilote, environ 50 Mo. FFmpeg est lié à notre libva et la trouve par `$ORIGIN`.
- **Ce qui reste au système :** les pilotes AMD (Mesa), Nvidia, Vulkan, libdrm et le noyau. Le serveur donne à FFmpeg `LIBVA_DRIVERS_PATH`, notre dossier puis ceux du système. libva prend le pilote par son nom, le nôtre pour Intel et Mesa pour AMD. Une libva récente ouvre les pilotes plus anciens.
- **Si le nôtre ne marche pas sur une machine** (noyau trop ancien, carte trop récente) : au démarrage, le serveur essaie d'abord la chaîne VA-API avec nos pilotes. Si elle ne trouve rien, il recommence avec ceux du système seuls, puis garde le chemin qui marche, et l'écrit dans son journal.
- **arm64 :** rien ne change. Il n'y a pas de puce Intel, libva reste celle du système.
- **Pas d'OpenCL :** nos tons passent par notre filtre, sur le processeur, en CUDA ou en Vulkan. Le runtime de calcul d'Intel, que Jellyfin demande et qu'Emby livre, n'a pas sa place ici.

### QSV (amendé le 2026-11-28, à la demande de l'utilisateur : « Oui, ajoute QSV »)

Avec le pilote viennent aussi :
- libvpl 2.17.0, le répartiteur oneVPL, auquel FFmpeg est lié (`--enable-libvpl`) ;
- le module d'exécution GPU d'Intel, vpl-gpu-rt `intel-onevpl-26.3.5` (`libmfx-gen`), du même trimestre que le pilote.

Ils permettent `h264_qsv`. Le serveur l'utilise au bout des chaînes qui restent entièrement sur la carte : décodage, réduction, tons (`tonemap_vaapi` ou notre filtre Vulkan), puis `hwmap` vers QSV. C'est le même bloc d'encodage que l'encodeur basse consommation de VA-API, mais piloté plus efficacement en préréglage « veryfast ». Sur le N100, une conversion seule va aussi vite (6,43× contre 6,49× en 4K HDR10, 7,94× contre 7,28× en SDR), mais à plusieurs chacune gagne 6 à 9 % : 7 à 1,06× du temps réel au lieu de 1,00×. Après notre filtre sans copie, une copie sur la carte (`scale_vaapi`) précède `hwmap`, qui refuse sinon ses surfaces. Le répartiteur trouve le module par `ONEVPL_SEARCH_PATH`, que le serveur donne, comme `LIBVA_DRIVERS_PATH`, et que le service média laisse passer pour le seul dossier `lib` du FFmpeg. Le HEVC et le HDR conservé restent à VA-API. Si QSV n'est pas trouvé au démarrage, VA-API encode comme avant.

Les deux composants sont sous licence MIT.

### Sécurité et suivi
- **Les correctifs** d'intel-media-driver, de gmmlib et de libva suivent la règle de l'ADR 0041 : livrés en moins de 7 jours. `engine/ffmpeg/watch.sh` les surveille.
- **Le pilote tourne dans le processus FFmpeg,** confiné comme lui (ADR 0028). Il lit les en-têtes des flux pour la carte : c'est du code de plus exposé aux fichiers hostiles, à jour plutôt que figé avec la distribution.

### Licence
- **intel-media-driver et gmmlib sont sous licence MIT, libva aussi.** Les noyaux non libres sont des binaires d'Intel fournis avec les sources, sous la même licence : on peut les redistribuer, Jellyfin et Debian (`non-free`) le font.
- **Les sources :** leurs archives partent avec celles de FFmpeg (`protoflix-<version>-ffmpeg-sources.tar`).

## Conséquences

- (+) Le HDR10 juste et rapide sur les Intel dont le pilote du système est défaillant, et l'AV1 par la carte là où la puce le décode.
- (+) La même conduite sur toutes les distributions et dans Docker, essayée par nous avec chaque version.
- (+) L'encodage au débit cible, même là où la distribution n'a que le pilote libre.
- (−) Environ 60 Mo de plus par version amd64 (dont 11 Mo pour QSV : libvpl 0,4 Mo, `libmfx-gen` 10 Mo ; le paquet passe de 104 à 114 Mo), et quelques minutes de construction, en cache comme le reste.
- (−) Cinq composants de plus à suivre pour la sécurité (libva, gmmlib, iHD, libvpl, le module QSV).
- (−) Un pilote plus récent que le noyau peut ne pas marcher. Le retour aux pilotes du système le couvre.
