# ADR 0041 — Le FFmpeg de ProtoFlix

- Statut : accepté (2026-11-09) ; amendé le même jour, à la demande de l'utilisateur, « passer les mises à jour FFmpeg dans ProtoFlix, et vraiment intégrer ce FFmpeg à ProtoFlix » : il est livré dans chaque version du serveur, et non plus dans un paquet à part (« Construction et distribution »). Amendé le 2026-11-11 : arm64 construit par compilation croisée, et les correctifs du Pixel 6 (gs101) repris de Pixel Server dans les nôtres, pour qu'une seule version serve aussi au Pixel. Le 2026-11-13, la base passe à la branche 9.0 (9.0.2). Le 2026-11-14, OpenSSL du système est lié pour la TV en `https`, ce qui met le FFmpeg livré sous GPL version 3. Le 2026-11-27, à la demande de l'utilisateur, la base passe à la tête de la branche `release/9.0` (commit 76c070a, épinglé par son empreinte), pour prendre ses mille corrections sans attendre l'archive signée de 9.0.3 ; on revient à l'archive signée dès qu'elle sort. Le 2026-11-28, à la demande de l'utilisateur, la base passe à FFmpeg 9.1 (archive signée) : son nouvel encodeur AAC (`nmr`) bat l'ancien sur tous les extraits notés, en stéréo comme en 5.1, sans coûter plus de calcul. Le correctif 0016 est retiré : sa correction est dans 9.1.
- Remplace en partie : le choix d'utiliser le FFmpeg de la distribution seul (paquet `ffmpeg (>= 7:5.1)`)

## Contexte

La conversion vidéo est le travail le plus lourd d'un serveur multimédia domestique, et c'est là que ProtoFlix doit battre Jellyfin et Emby. Le FFmpeg des distributions a trois limites :
- **Les versions varient beaucoup** : 5.1 sur Debian 12, 6.1 sur Ubuntu 24.04, 7.1 sur Debian 13. Le serveur porte des cas particuliers pour chacune, et certaines ont des défauts, comme l'encodeur Intel de la 5.1 qui échoue sur certaines tailles d'image.
- **Le HDR coûte cher sur le processeur.** La meilleure chaîne disponible partout (`zscale` et une table `lut3d`) est 40 % plus lente que le filtre `tonemapx` du FFmpeg modifié de Jellyfin.
- **Rien ne s'ajoute** : ni un filtre à nous, ni un correctif, comme celui de `tonemap_vaapi` qui refuse les films HDR10 sans métadonnées de mastering.

Le 2026-11-09, un prototype (`engine/ffmpeg`) a montré l'intérêt d'avoir notre propre FFmpeg :
- un filtre de tons à nous, `tonemap_protoflix`, convertit 30 s de 4K HDR en 10,1 à 10,6 s sur 4 cœurs, contre 10,1 à 10,8 s pour Jellyfin et 15 s pour la table, avec la même image que la table (SSIM ≥ 0,9992) ;
- un correctif de `tonemap_vaapi` envoie à l'iGPU tous les HDR10, avec ou sans métadonnées.

L'utilisateur a écarté le FFmpeg de Jellyfin et demandé « le meilleur FFmpeg possible pour ProtoFlix ».

## Décision

ProtoFlix a son propre FFmpeg : **une version officielle de FFmpeg, figée, plus un petit jeu de modifications à nous**. Il fait partie de chaque version de ProtoFlix, au même titre que l'interface web : il s'installe, se met à jour et revient en arrière avec le serveur.

### Ce qu'il contient
- **Base :** la dernière version corrective de la branche stable suivie : 9.0.x depuis le 2026-11-13, 8.1.x avant. On change de branche quand la suivante a eu sa première version corrective, et après le banc et la suite de tests.
- **Modifications :** dans `engine/ffmpeg/filters` et `engine/ffmpeg/patches`, chacune courte, expliquée et mesurée (`engine/ffmpeg/README.md`). Celles qui intéressent tout le monde sont proposées à FFmpeg.
- **Bibliothèques :** celles que le serveur utilise, ni plus ni moins (en-tête de `engine/ffmpeg/build.sh`). Réduire les composants au strict nécessaire est la prochaine étape (`PLAN.md`, étape 5).

### Sécurité
FFmpeg lit des fichiers hostiles : c'est le composant le plus exposé du serveur.
- **Délai :** une version corrective de FFmpeg, ou un avis de sécurité qui touche un composant que nous livrons, est livrée **en moins de 7 jours**.
- **Origine des sources :** l'archive est vérifiée par son empreinte SHA-256, écrite dans `build.sh`, et par la signature GPG de FFmpeg.
- **Confinement inchangé :** il reste celui de l'ADR 0028 (lanceur confiné, service média). Avoir notre FFmpeg ne relâche rien.

### Construction et distribution
- **Une construction par architecture, valable pour toutes les distributions** (`engine/ffmpeg/bundle.sh`). Elle est faite sur Debian 12, la plus ancienne glibc servie (2.36), et emporte à côté d'elle les bibliothèques de codecs avec lesquelles elle a été construite, trouvées par `$ORIGIN`. Elle tourne donc sur Debian 12 et 13, Ubuntu 24.04 et toute distribution aussi récente.
- **Ce qui reste au système, exprès :** glibc, libstdc++ et libgcc, toujours aussi récentes ; **libva et libdrm**, contre lesquelles les pilotes VAAPI de la machine sont construits ; zlib et expat, que le pilote Mesa charge aussi. Le binaire statique écarté plus bas plantait parce qu'il embarquait sa libva : celle du système résout ce problème.
- **Chromaprint est construit par nous, en statique,** avec sa propre FFT. Celui des distributions est lié à leur FFmpeg, qui entraînait environ 80 bibliothèques (X11, OpenCL, Cairo…) dans le nôtre.
- **dav1d et x264 aussi, depuis le 2026-11-12,** à des versions plus récentes que celles de Debian 12, vérifiées par leur somme. Le gain de vitesse est faible (3 à 7 % pour dav1d), mais leurs versions et leurs corrections dépendent de nous. Leurs archives partent avec les sources de FFmpeg.
- **Où il est installé :**
  - `.deb` : `/usr/lib/protoflix/ffmpeg`. Le paquet ne dépend plus du `ffmpeg` du système, et remplace l'ancien `protoflix-ffmpeg` ;
  - archive : dans `ffmpeg/`, que `install.sh` copie dans `/usr/local/lib/protoflix/ffmpeg` ;
  - image Docker : `/usr/local/lib/protoflix/ffmpeg`, et dans chaque version installée dans le volume `protoflix-app`.
- **La mise à jour est celle du serveur (ADR 0027)** : même manifeste signé, même retour arrière. L'ancien FFmpeg est sauvegardé et remis si la nouvelle version ne répond pas. Une version corrective de FFmpeg est donc une version corrective de ProtoFlix.
- **arm64 par compilation croisée** (2026-11-11) : le compilateur arm64 de Debian 12 et les bibliothèques arm64 du même Debian (multiarch), dans un conteneur amd64. Une dizaine de minutes au lieu de plus d'une heure par émulation. Ce FFmpeg n'est pas lancé là où il est construit : les essais de démarrage du serveur le vérifient sur la machine.
- **La puce du Pixel 6 dans nos correctifs** (`patches/0003` à `0014`, de Pixel Server) : codecs V4L2 du MFC, filtre `scale_g2d`, décodeur AV1 `av1_bigocean`. Ils sont construits pour toutes les architectures et ne servent que sur cette puce. Sur un film 4K HDR10, la chaîne du serveur donne avec eux le même fichier, au bit près, qu'avec le FFmpeg de Pixel Server.
- **Nvidia sans rien lier** (2026-11-14) : les en-têtes `nv-codec-headers` suffisent, FFmpeg ouvre le pilote lui-même quand une carte est là. `scale_cuda` est compilé par clang, sans le kit CUDA.
- **Seulement les composants utilisés** (2026-11-13, `engine/ffmpeg/components.sh`) : ce que le serveur demande, et ce qui lit une bibliothèque de films, de séries et de musique. Moins de code exposé aux fichiers hostiles et au réseau : 192 décodeurs au lieu de 524, 8 protocoles au lieu de 29. Un format qu'une bibliothèque contient et qui manquerait s'ajoute à la liste, avec une nouvelle version.
- **Construction en cache :** `deploy/package/ffmpeg.sh` ne reconstruit FFmpeg que si `engine/ffmpeg` a changé, soit environ 10 minutes sur 6 cœurs.
- **GPL :** avec x264 et x265, le binaire est sous GPL : en version 3 depuis le 2026-11-14, FFmpeg n'acceptant OpenSSL 3 qu'à cette condition (`engine/ffmpeg/README.md`, « La TV en `https` »). Chaque version publie `protoflix-<version>-ffmpeg-sources.tar`, qui contient :
  - les archives de FFmpeg et de chromaprint ;
  - `engine/ffmpeg` ;
  - `BUNDLED-<arch>.txt`, qui liste les paquets Debian des bibliothèques jointes et leurs versions, dont les sources sont publiées par Debian.

  Le serveur ProtoFlix lance FFmpeg comme un programme à part : sa licence à lui ne change pas.

### Comment le serveur s'en sert
- **Sans `PROTOFLIX_FFMPEG_PATH`,** le serveur prend le FFmpeg livré à côté de son binaire (`ffmpeg/` dans une version du volume Docker, `../lib/protoflix/ffmpeg` pour le `.deb` et l'archive), puis `/usr/lib/protoflix/ffmpeg`, puis le FFmpeg du système. Le Pixel prend le nôtre depuis le 2026-11-11, donné par `PROTOFLIX_FFMPEG_PATH` (celui de Pixel Server jusque-là).
- **Au démarrage, chaque capacité est essayée sur quelques images,** comme pour les cartes : filtre de tons (`Hardware.ToneFilter`), tons sur l'iGPU sans métadonnées (`ToneMapNeedsMastering` faux). Ce qui échoue laisse la chaîne précédente : un FFmpeg de distribution reste pris en charge, à partir de la version 5.1.

## Conséquences

- (+) Plus rapide que Jellyfin sur le HDR, à qualité égale ou meilleure, sur toutes les installations, sans paquet à ajouter.
- (+) Le serveur et son FFmpeg ne peuvent pas être en décalage : ils sont essayés, livrés et défaits ensemble.
- (+) Une seule version de FFmpeg à connaître sur les distributions prises en charge : moins de cas particuliers à l'avenir.
- (+) Des correctifs à nous possibles, par exemple sur VAAPI.
- (−) Le suivi de sécurité de FFmpeg devient notre travail, avec un délai promis.
- (−) Chaque version pèse plus lourd, de la taille de FFmpeg et de ses bibliothèques.
- (−) Les bibliothèques jointes sont celles de Debian 12 : leurs correctifs de sécurité nous reviennent aussi, par une nouvelle construction.
- (−) Les constructions coûtent du temps machine, une fois par changement d'`engine/ffmpeg` et par architecture. Celle d'arm64 est croisée, donc aussi rapide que celle d'amd64.
- (−) Les sources sont à publier pour chaque version.
- (−) Les correctifs du Pixel sont à reporter à chaque nouvelle version de FFmpeg, comme Pixel Server le fait pour les siens. Passer de 8.1 à 9.0 a demandé d'en recaler deux, sans toucher à leur code ; la suite du moteur y a trouvé un défaut de FFmpeg 9.0, corrigé par un correctif à nous en attendant celui de FFmpeg (`engine/ffmpeg/README.md`).

## Pas retenu

- **Le FFmpeg de Jellyfin** : écarté par l'utilisateur. Sa feuille de route n'est pas la nôtre.
- **Un binaire statique unique pour toutes les distributions** : il embarque sa propre libva, qui ne s'accorde pas avec les pilotes de chaque distribution. Essayé : le FFmpeg statique de BtbN plante avec la libva de Debian 12. La construction retenue est unique elle aussi, mais laisse libva au système.
- **Un paquet `protoflix-ffmpeg` par distribution** (choix du premier jour) : une construction par distribution, et une mise à jour à part, que l'agent de mise à jour ne savait pas faire, ni sous Docker ni avec l'archive.
- **Rester au FFmpeg des distributions** : pas de filtre à nous, pas de correctif, des versions de 5.1 à 7.1.
