# Déploiement

## Installer

Essayé sur des systèmes vierges avec un vrai systemd : Debian 13 et Ubuntu 24.04 (`deploy/package/test/run.sh`). La lecture y est faite par le processeur : aucune accélération matérielle n'y est validée.

**Le paquet, l'archive et l'image apportent le FFmpeg de ProtoFlix** (ADR 0041) : rien à installer à part. Ils demandent une distribution récente (glibc 2.36) : Debian 12 et 13, Ubuntu 24.04 et plus récents. Sur Ubuntu 22.04, passez par l'image Docker.

Un FFmpeg du système reste accepté à partir de la 5.1, celle de Debian 12, avec `PROTOFLIX_FFMPEG_PATH` et `PROTOFLIX_FFPROBE_PATH`. Avec un FFmpeg trop ancien, le serveur démarre, l'écrit dans son journal et n'analyse ni ne convertit rien, sans toucher à ce qu'il connaît déjà.

Avec un FFmpeg du système antérieur à la 6.1, deux différences :
- **Le fichier est rouvert.** Avant FFmpeg 6.0, le moteur ne sait pas lire le fichier que le serveur lui a ouvert : il le rouvre par `/dev/fd/3`, et seuls les formats de fichiers multimédias lui sont permis. Sous le compte séparé du service média (ADR 0028), ce compte doit pouvoir lire la bibliothèque.
- **Le démarrage est un peu plus lent.** La conversion ne prend pas d'avance au démarrage : elle travaille aussi vite qu'elle peut, mise en pause quand elle a trop d'avance sur le lecteur.

Les tests du moteur passent sous FFmpeg 5.1, Debian 12, VAAPI compris. Le paquet 1.0.0 publié s'installe sur un Debian 13 vierge (`apt install ./protoflix_1.0.0_amd64.deb`, 2026-11-30) ; il n'a pas encore été installé sur un Debian 12 vierge.

### Debian, Ubuntu

```bash
wget https://updates.protoflix.club/stable/1.0.0/protoflix_1.0.0_amd64.deb
sudo apt install ./protoflix_1.0.0_amd64.deb
```

Sur une carte ARM (Raspberry Pi 4 et 5, téléphone sous Linux…), `arm64` au lieu d'`amd64`. Les fichiers de chaque version sont dans `https://updates.protoflix.club/stable/<version>/`, avec les sources du FFmpeg livré.

Le paquet apporte son FFmpeg, crée l'utilisateur `protoflix` (dans les groupes `video` et `render`), démarre le service et donne l'adresse à ouvrir pour créer le compte administrateur.

- **Premier compte** : sa création demande un code que le serveur écrit dans son journal, nouveau à chaque démarrage (`journalctl -u protoflix`), et n'est possible que depuis le réseau local. `PROTOFLIX_SETUP_TOKEN` le fixe d'avance (16 caractères au moins).

- **Vos films** doivent être lisibles par l'utilisateur `protoflix`, et hors de `/var/lib`.
- **Réglages** : `/etc/protoflix/protoflix.env`, gardés lors des mises à jour.
- **Mise à jour** : la même commande avec le nouveau paquet. La base est migrée au démarrage, après une sauvegarde vérifiée.
- **Retrait** : `sudo apt remove protoflix` garde la base. `sudo apt purge protoflix` efface aussi la base et les réglages. Vos films ne sont jamais touchés.
- **Journal** : `journalctl -u protoflix`.

### Autres systèmes avec systemd

```bash
tar xzf protoflix-<version>-linux-amd64.tar.gz
cd protoflix-<version>-linux-amd64
sudo sh install.sh
```

Il faut systemd. L'archive apporte son FFmpeg ; s'il ne démarre pas, il manque `libva2` et `libva-drm2`. `sudo sh install.sh --remove` retire le service et garde la base.

### Docker

```bash
docker compose -f deploy/docker/compose.yaml up -d
```

L'image vient de `updates.protoflix.club/protoflix` (amd64 et arm64). Pour la construire depuis ce dépôt : ajoutez `-f deploy/docker/compose.build.yaml` et `--build`. Il faut BuildKit (`docker buildx`) : sur Debian et Ubuntu, le paquet `docker.io` ne l'a pas, installez aussi `docker-buildx`. Sans lui, Docker se rabat sur l'ancien constructeur, qui refuse le Dockerfile (« failed to parse platform »). Indiquez d'abord vos dossiers dans `compose.yaml`. Dans l'interface, ajoutez la bibliothèque sous son chemin dans le conteneur (`/media/films`). L'image contient le FFmpeg de ProtoFlix (ADR 0041) : avant de la diffuser hors de votre serveur, voir `risks.md`.

- **Mise à jour** : comme pour le paquet, en un clic ou automatiquement, depuis Administration › Mises à jour. Le conteneur `updater` a le socket Docker : il fait tirer l'image de la nouvelle version, par l'empreinte que la version signe, refait le conteneur du serveur dessus, puis le sien. Tout change donc, le système de l'image et ses pilotes compris. Si le serveur ne répond pas dans la nouvelle version, l'ancien conteneur revient, avec la base d'avant (ADR 0027, « Sous Docker, avec le socket »). Un `docker compose up -d` ensuite garde la nouvelle version.
- **Sans le socket** : le socket vaut root sur la machine. Si vous ne voulez pas le donner, retirez sa ligne dans `compose.yaml`. L'`updater` installe alors le serveur, l'interface et FFmpeg dans le volume `protoflix-app`. Le système de l'image ne change qu'avec `docker compose pull && docker compose up -d`.
- **Sans mises à jour intégrées** : retirez le service `updater` et `PROTOFLIX_SELF_UPDATE` ; l'image se met alors à jour seulement en la remplaçant.

### Carte graphique

Le serveur essaie au démarrage ce que la machine sait faire, et n'utilise que ce qui a fonctionné. Si ça échoue en cours de route, le processeur prend le relais.

- **Nvidia** : installez le pilote de la carte, avec la bibliothèque `libnvidia-encode`. En Docker, décommentez `gpus` dans `compose.yaml`. Mesuré sur une GTX 1080 par le pilote Windows dans Docker, et sur une RTX 3050 sous Ubuntu 26.04 (`engine/ffmpeg/README.md`, « Le portable »). Sur une carte de 4 Go, le décodage hybride (option de la gestion) se limite à une conversion, la mémoire de la carte étant le plafond.
- **Intel et AMD (VAAPI)** : la partie graphique intégrée décode le H.264 et le HEVC (10 bits compris), réduit l'image et l'encode en H.264. Il faut le pilote VAAPI de la carte : `intel-media-va-driver-non-free` pour Intel, `mesa-va-drivers` pour AMD ; le paquet met déjà l'utilisateur du service dans le groupe `render`. Mesuré sur un Intel UHD 750 : six conversions 4K vers 1080p tiennent ensemble le temps réel (`docs/testing/benchmarks/vaapi-intel-uhd750.md`), et les tons HDR se calculent sur la carte. Sur un Intel N100, la limite suit le film : de 5 à 8 conversions 4K selon son coût pour le moteur vidéo, jamais plus que ce qui a été mesuré (`engine/ffmpeg/README.md`). Une Radeon Vega (Ryzen 5 5600H) convertit les films 4K HDR10 et Dolby Vision, tons compris, sous Ubuntu 26.04.

### Port

Le paquet et l'image écoutent sur le port **8097**, car 8096 est celui de Jellyfin et les deux peuvent tourner côte à côte. Le binaire lancé seul reste sur `127.0.0.1:8096`.

### Construire les paquets

```bash
sh deploy/package/build.sh <version>
sh deploy/package/test/run.sh <version>
```

Ils sortent dans `dist/`, depuis le dernier commit. Il faut seulement git et Docker.

## 1. Plateformes

| Plateforme | Statut |
|---|---|
| Linux x86_64 | Cible prioritaire. Installation essayée sur Debian 13 et Ubuntu 24.04 ; le paquet 1.0.0 publié s'installe sur un Debian 13 vierge |
| Linux ARM64 | Le serveur, le lanceur et le FFmpeg du paquet 1.0.0 tournent sur un Pixel 6 (Debian), avec sa chaîne matérielle, sous une unité systemd faite à la main ; le paquet lui-même n'a pas encore été installé par `apt` sur une machine ARM vierge |
| Windows 10 et 11, x86_64 | **En préparation** : l'installateur et le service sont écrits, rien n'est publié (ADR 0075, `docs/operations/installation-windows.md`) |
| macOS | Non supporté comme serveur (le développement local fonctionne) |

Dépendances d'exécution :

- **aucune base de données à installer** : la base est un fichier SQLite embarqué dans le binaire (ADR 0019), `protoflix.db` dans `PROTOFLIX_DATA_DIR`. `DATA_DIR` doit être sur un **disque local** : le serveur refuse de démarrer si la base est sur un montage SMB ou NFS, car le verrouillage de SQLite n'y est pas fiable ;
- FFmpeg et ffprobe, version 5.1 ou plus, vérifiée au démarrage ;
- pour l'accélération matérielle : pilotes et périphériques exposés (`/dev/dri` pour VA-API/QSV, runtime NVIDIA pour NVENC/NVDEC). Aucune combinaison n'est déclarée supportée avant test (`docs/media/`).

Pas de serveur de base de données, pas de Redis, pas de broker, pas de moteur de recherche externe (ADR 0013, 0019).

## 2. Configuration

Configuration validée au démarrage : une combinaison invalide arrête le processus avec un message explicite. Valeurs par défaut sûres.

| Variable | Défaut | Rôle |
|---|---|---|
| `PROTOFLIX_HTTP_ADDR` | `127.0.0.1:8096` | Adresse HTTP. Loopback par défaut : l'exposition passe par un reverse proxy |
| `PROTOFLIX_DATA_DIR` | `/var/lib/protoflix` | Données persistantes : base SQLite `protoflix.db` (avec `-wal` et `-shm`), clé de chiffrement des secrets, artwork, sauvegardes. **Disque local obligatoire** |
| `PROTOFLIX_AUTO_MIGRATE` | `false` (`true` dans l'image Docker) | Migre une base existante au démarrage, après une sauvegarde vérifiée. Sinon, le serveur refuse de démarrer et indique `protoflix migrate up`. Une base neuve est toujours initialisée |
| `PROTOFLIX_FEDERATION_TLS_ADDR` | vide | Liens v2 : ouvre à cette adresse (`:8443`) un HTTPS propre au serveur, pour les serveurs liés seulement, au certificat fait de la clé d'installation et épinglé par l'autre serveur. Un lien direct en HTTPS sans domaine ni mandataire ([guide des liens](federation.md)) |
| `PROTOFLIX_FEDERATION_TLS_PUBLIC` | vide | Le nom ou l'adresse, et le port, sous lesquels ce HTTPS est joint depuis Internet (redirection de port de la box). Les adresses IPv6 publiques de la machine sont données de toute façon |
| `PROTOFLIX_FEDERATION_LOOPBACK` | `false` | Liens entre serveurs (ADR 0050) : autorise un serveur lié sur cette même machine (deux serveurs côte à côte, pour un essai). Sinon une adresse de lien vers cette machine est refusée, comme le link-local toujours |
| `PROTOFLIX_FEDERATION_CONVERT_HERE` | `true` | Liens entre serveurs (ADR 0050) : ce serveur peut proposer de convertir lui-même un film d'un serveur lié, en lisant l'original chez lui, quand l'autre ne convertit pas pour le lien, n'a ni moteur ni place, ou n'a que son processeur alors que celui-ci a une carte ([étude](../design/federation/conversion-chez-celui-qui-recoit.md)). `false` : il ne le propose jamais |
| `PROTOFLIX_CACHE_DIR` | `DATA_DIR/cache` | Caches régénérables : images des fournisseurs (`artwork/`), plus tard miniatures. Peut être supprimé sans perte (tout est retéléchargé), ou placé sur un autre disque |
| `PROTOFLIX_TRANSCODE_DIR` | `CACHE_DIR/transcode` | Segments temporaires des conversions. **Vidé à chaque démarrage** : ne jamais le faire pointer vers un dossier contenant autre chose. Une conversion peut occuper autant que le fichier source (40 Gio au plus) |
| `PROTOFLIX_DISCOVERY` | activé | `off` : le serveur ne s'annonce plus sur le réseau local (mDNS, réseaux privés seulement). Les clients saisissent alors son adresse |
| `PROTOFLIX_FFMPEG_PATH` | `ffmpeg` trouvé dans le `PATH` | Chemin absolu de FFmpeg, utilisé par les conversions de lecture et la TV en direct (ADR 0021). Introuvable : seuls les fichiers lisibles tels quels sont lus, la TV répond `tv_unavailable`, le reste du serveur fonctionne. Version 5.1 au moins ; la TV en direct profite de la 7.0 (`-readrate_initial_burst`) |
| `PROTOFLIX_FFPROBE_PATH` | `ffprobe` à côté de `PROTOFLIX_FFMPEG_PATH`, sinon celui du `PATH` | Chemin absolu de ffprobe, utilisé pour analyser les fichiers (pistes, HDR, chapitres). Introuvable : les fichiers sont indexés mais pas analysés, un avertissement est journalisé au démarrage. L'image Docker contient le FFmpeg de ProtoFlix, choisi par défaut |
| `PROTOFLIX_PLAYBACK_EXPERIMENTAL` | `true` | Laisse les règles de compatibilité non encore mesurées par le banc décider de la lecture directe (`compatibility-matrix.md`). À `false`, seules les règles validées servent ; il n'y en a aucune tant que le banc n'existe pas |
| `PROTOFLIX_READAHEAD_MIB` | `256` | Mémoire de fichiers que la lecture anticipée peut remplir devant toutes les lectures en cours ensemble, sur les disques lents seulement : mécaniques, USB, partages réseau (ADR 0029). Entre 32 et 4096, ou `0` pour l'arrêter |
| `PROTOFLIX_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `PROTOFLIX_LOG_FORMAT` | `json` | `json` ou `text` (développement) |
| `PROTOFLIX_LOG_DIR` | `DATA_DIR/logs` | Fichiers du journal, en plus de journald ou Docker (ADR 0053) ; `off` n'en écrit aucun |
| `PROTOFLIX_LOG_MAX_MIB` | `200` | Place totale des fichiers du journal (20 au moins) ; les plus anciens partent d'abord |
| `PROTOFLIX_LOG_KEEP_DAYS` | `14` | Durée de garde d'un fichier mis de côté |
| `PROTOFLIX_ERROR_REPORTS_URL` | `https://protoflix.club/api/error-reports` | Où partent les rapports d'erreur, une fois l'envoi activé par l'administrateur dans les paramètres (désactivé par défaut) ; `off` retire ce choix (ADR 0053) |
| `PROTOFLIX_ROLES` | `api,worker,scanner` | Rôles actifs dans ce processus (ADR 0002) |
| `PROTOFLIX_TRUSTED_PROXIES` | vide | CIDR des reverse proxies dont les en-têtes `X-Forwarded-*` sont crus. Vide = aucun |
| `PROTOFLIX_PLAIN_PASSWORD_FROM_OUTSIDE` | `false` | Depuis l'extérieur de la maison, un mot de passe (connexion, invitation, réinitialisation, changement, confirmations) n'est accepté qu'en HTTPS : en HTTP simple, la réponse est `403 https_required`. `true` l'accepte, pour un serveur pas encore derrière HTTPS ; le journal le signale alors une fois par heure |
| `PROTOFLIX_DNS` | vide | Serveurs DNS que ProtoFlix interroge à la place de ceux de la machine, par exemple `1.1.1.1,8.8.8.8` (adresses IP, port 53 par défaut). Le reste de la machine ne change pas. Utile quand la box répond mal pour un site ; les noms connus d'elle seule ne sont alors plus trouvés, sauf ceux du fichier `hosts` |
| `PROTOFLIX_PUBLIC_URL` | — | URL publique (vérification `Origin`, liens d'invitation) |
| `PROTOFLIX_ADMIN_ADDR` | vide (désactivé) | Écoute d'administration sans authentification (`/metrics`, `/debug/pprof/`), ex. `127.0.0.1:9096`. Jamais derrière le proxy public |
| `PROTOFLIX_OTLP_ENDPOINT` | vide (désactivé) | Export des traces en OTLP/HTTP vers un collecteur choisi par l'administrateur, ex. `http://127.0.0.1:4318` |
| `PROTOFLIX_INTERNAL_ADDR` | vide (désactivé) | API interne coordinateur ↔ workers distants (ADR 0020, § 8). Jamais derrière le proxy public ; toujours en TLS, certificat fait de la clé d'installation |
| `PROTOFLIX_REMOTE_JOBS` | vide | Tâches laissées aux workers distants (`offline.convert`, `media.analyze`, `media.previews`, `media.markers`, `music.loudness`) : le rôle `worker` du coordinateur ne les fait plus. Demande `PROTOFLIX_INTERNAL_ADDR` (§ 8) |
| `PROTOFLIX_MEDIA_SERVICE` | — | Socket du service média (ADR 0028), pour les noyaux sans Landlock : voir `deploy/systemd/protoflix-media.service` |
| `PROTOFLIX_ISOLATE_MEDIA` | `true` | Confine FFmpeg et ffprobe (ADR 0028). À ne couper qu'en dernier recours |
| `PROTOFLIX_PRIVATE_MAX_GIB` | `0` | Plafond de tous les espaces privés ensemble, 0 pour aucun |
| `PROTOFLIX_GUARDIAN_RATE_MIB` | `25` | Débit de lecture du gardien de la bibliothèque, en Mio/s (ADR 0032). `0` arrête les sommes de contrôle |
| `PROTOFLIX_GUARDIAN_VERIFY_DAYS` | `90` | Chaque fichier est relu et vérifié après ce nombre de jours |
| `PROTOFLIX_SMART_DIR` | `/var/lib/protoflix/smart` (paquet et tar : `/var/lib/protoflix-smart`) | Rapports SMART déposés par le minuteur root optionnel de `deploy/smart`, dans un dossier de root : le compte du serveur ne doit pas pouvoir y détourner les écritures de root (audit V1, 10.5). Le serveur ne lance jamais `smartctl` |
| `PROTOFLIX_PUSH_RELAY` | vide (désactivé) | Relais de notifications du projet (ADR 0034), `https://push.protoflix.club` pour le relais officiel. Vide : rien ne part vers le projet, les applications vérifient le serveur toutes les 15 minutes. Voir [push-relay.md](push-relay.md) |
| `PROTOFLIX_PRIVATE_DIR` | `/var/lib/protoflix/private` | Bibliothèques privées des comptes (quota par compte fixé dans l'admin) |
| `PROTOFLIX_DOWNLOADS_DIR` | `/var/lib/protoflix/downloads` | Quarantaine du module Téléchargements (désactivé par défaut) |
| `PROTOFLIX_ALLOWED_ORIGINS` | vide | Origines navigateur supplémentaires autorisées à appeler l'API avec cookies, ex. `http://localhost:5173` pour le serveur de développement web. L'origine du serveur est toujours autorisée |
| `PROTOFLIX_LOCAL_NETWORKS` | plages privées RFC 1918, ULA IPv6, loopback | Plages considérées comme « local » pour l'accès distant et le code rapide. Dans un conteneur, tant que cette variable n'est pas donnée, la passerelle du réseau du conteneur compte comme extérieure : Docker en IPv6 sans pare-feu, Docker ou Podman sans root et les proxys en espace utilisateur y font arriver tous les visiteurs. Seule exception : le premier administrateur peut être créé à travers la passerelle avec le code d'installation, pour le navigateur de la machine qui fait tourner Docker (`http://localhost:8097`, Docker Desktop) |
| `PROTOFLIX_TRANSCODE_QUOTA` | `20GiB` | Plafond du répertoire de transcodage |
| `PROTOFLIX_CACHE_QUOTA` | `10GiB` | Plafond du cache |

Les noms définitifs seront figés avec l'implémentation de `internal/platform/config` ; ce tableau est la référence de départ.

## 3. Répertoires

| Répertoire | Contenu | Sauvegarde | Quota |
|---|---|---|---|
| `DATA_DIR` | base SQLite (`protoflix.db`, `-wal`, `-shm`), clé de secrets, artwork d'origine téléchargé ou importé, configuration locale, `backups/` | **Oui**, via `protoflix backup create` (jamais une copie à chaud de `protoflix.db` seul, voir `backup-restore-upgrade.md`) | Surveillé ; écritures refusées proprement sous un seuil d'espace libre |
| `CACHE_DIR` | dérivés régénérables | Non | Oui, éviction LRU |
| `TRANSCODE_DIR` | segments temporaires par job | Non | Oui, nettoyage au démarrage et par TTL ; nouvelles sessions refusées si saturé |
| `PRIVATE_DIR` | fichiers des bibliothèques privées, un sous-répertoire opaque par compte | Option (voir sauvegarde) | Quota par compte + plafond global |
| `DOWNLOADS_DIR` | quarantaine des téléchargements avant import | Non | Oui ; refus de nouveaux téléchargements sous un seuil d'espace libre |
| Journaux | stdout/stderr → journald ou Docker | Selon politique | Rotation par journald / pilote Docker |
| Bibliothèques | médias originaux ; un dossier caché `.protoflix` à la racine d'une bibliothèque ouverte aux téléchargements reçoit ce qui arrive (téléchargement, extraction, fichiers déposés sur le site, ADR 0035 §7 et 0047) avant d'être rangé par un lien, sans copie | Hors périmètre ProtoFlix | — (écrite seulement par les téléchargements) |

Recommandation : `TRANSCODE_DIR` sur un disque rapide distinct ou un `tmpfs` de taille bornée, jamais sur le même système de fichiers que `DATA_DIR` sans quota : une saturation du disque bloquerait les écritures de la base.

## 4. Service systemd natif

Utilisateur dédié sans shell ni répertoire personnel :

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin protoflix
```

L'unité est `deploy/systemd/protoflix.service` ; le paquet `.deb` l'installe sous `/lib/systemd/system`. Pour l'adapter à la machine, ne la modifiez pas : ajoutez un complément (`sudo systemctl edit protoflix`), qu'une mise à jour garde.

**Bibliothèques en écriture.** `ProtectSystem=strict` met tout le système en lecture seule pour le serveur, sauf `/var/lib/protoflix`. Il lit les bibliothèques, mais n'y écrit pas. Trois fonctions écrivent dans le dossier d'une bibliothèque :
- supprimer un film du disque ;
- les téléchargements et les fichiers envoyés, rangés dans la bibliothèque, avec leur dossier `.protoflix` d'arrivée ;
- les sous-titres et les `.nfo` posés à côté d'un téléchargement.

Pour elles, ouvrez le dossier par un complément :

```ini
[Service]
ReadWritePaths=/srv/media/films /srv/media/series
```

Chaque chemin doit exister, sinon le service ne démarre pas (226/NAMESPACE). Préfixé de `-`, un dossier absent est ignoré (un disque débranché). Le compte `protoflix` doit aussi avoir le droit Unix d'y écrire.

L'assistant « Ajouter une bibliothèque » essaie ce droit (`access(2)`, sans rien écrire) et affiche la ligne de commande toute prête : le droit du compte par une ACL (`setfacl`), puis le complément dans `protoflix.service.d/bibliotheques.conf`. Avec Docker, c'est le « :ro » du volume à retirer, ou le droit du compte du conteneur sur l'hôte.

Sans ce complément, ces fonctions s'arrêtent avec un message clair, et le chemin est dans le journal du serveur :
- `library_read_only` (409) pour la suppression et l'annonce d'un envoi ;
- l'erreur `library_read_only` du téléchargement, sans nouvel essai, quand il ne peut pas être rangé.

Essai du 2026-12-11 sur Zetta, avec le paquet 1.2.0 : la suppression d'un film répondait « Internal server error », un envoi « aucun dossier de cette bibliothèque n'est en ligne », et un téléchargement aurait été réessayé huit fois avant « erreur du serveur ». Les trois disent maintenant ce qui manque. Avec `ReadWritePaths=` et le dossier au compte `protoflix`, la suppression est passée.

**Cartes graphiques.** `DevicePolicy=closed` n'ouvre que les cartes : Intel et AMD (`char-drm`), Nvidia (`char-nvidia`, `char-nvidia-frontend` et `char-nvidia-uvm`). Le serveur doit aussi être dans le groupe `render` (`SupplementaryGroups=render video`). Les pilotes Nvidia récents nomment la carte `nvidia` dans `/proc/devices`, les anciens `nvidia-frontend`. L'unité de la 1.2.0 ne connaissait que le second : avec le pilote 620, CUDA et NVENC étaient refusés et aucune chaîne Nvidia n'était trouvée (essai du 2026-12-11, RTX 3050 d'un portable). La version suivante ouvre les deux. En 1.2.0, ajoutez `DeviceAllow=char-nvidia rw` dans un complément.

Les puces ARM passent par d'autres périphériques (`/dev/video*`, `/dev/dma_heap/*`, `/dev/g2d`…), que l'unité n'ouvre pas : `char-video4linux` ouvrirait aussi les webcams. Seul le Google Tensor du Pixel s'en sert aujourd'hui. Son complément les nomme un par un (`DeviceAllow=/dev/video6 rw`…), voir `docs/operations/test-bench.md`.

**Mémoire exécutable.** `MemoryDenyWriteExecute=yes` interdit d'écrire puis d'exécuter de la mémoire. FFmpeg est lancé par le serveur et hérite de cette règle. Mesuré le 2026-12-11 avec le FFmpeg du paquet 1.2.0 :
- VAAPI (Intel) et les cartes Nvidia (NVENC, NVDEC, `scale_cuda`, `tonemap_protoflix_cuda`, Vulkan, `tonemap_protoflix_vulkan`) marchent, avec ou sans la règle ;
- seul Vulkan sur le processeur (lavapipe, llvmpipe) échoue sous la règle. Le serveur ne s'en sert jamais : son Vulkan est toujours celui d'une carte.

**Mémoire du service.** L'unité ne fixe ni `MemoryHigh` ni `MemoryMax` : la bonne valeur dépend de la machine. Chaque conversion demande à partir la première si la mémoire manque (`OOMPolicy=continue`), et les modules ont leur propre limite. Sur une petite machine, un complément peut borner le tout (le Pixel : `MemoryHigh=700M`, `MemoryMax=1200M`).

`ProtectProc=invisible` n'est pas mis : le serveur ne lit que ses propres processus et ceux qu'il lance, mais rien n'a été mesuré avec.

Le fichier `protoflix.db` est créé avec les permissions `0600`, propriétaire `protoflix` (`StateDirectoryMode=0750`, `UMask=0027`). Il n'existe pas de mot de passe de base : la protection de la base repose sur les permissions du fichier et du répertoire.

**Limites des modules.** L'unité porte `Delegate=cpu memory pids` et `ProtectControlGroups=private` : le serveur se place dans `<unité>/server` et donne à chaque module son cgroup (un cœur, sa mémoire, 512 tâches ; ADR 0024, « Bornes du disque et du processeur »). Une unité faite à la main sans ces lignes marche encore : les modules gardent alors les limites du lanceur, et l'administration l'indique sur chaque module. Le journal dit au démarrage « modules: each in its own cgroup » ou pourquoi non.

## 5. Docker Compose

Docker est une option, pas une obligation (accès GPU et montages parfois plus simples en natif).

Le fichier de référence est `deploy/docker/compose.yaml` : un conteneur `server` sans privilèges ni capacités, un conteneur `updater` pour les mises à jour (ADR 0027), et les volumes `protoflix-data` (base, images, sauvegardes) et `protoflix-app` (versions installées). Pour une carte Intel ou AMD, décommentez `devices` et `group_add`, avec le GID du groupe `render` de l'hôte. Pour Nvidia, décommentez `gpus`.

Points à vérifier : volume `protoflix-data` sur un disque local de l'hôte (pas un montage réseau), GID `render` différent selon l'hôte, montages SMB/NFS des **bibliothèques** déjà montés sur l'hôte puis exposés en `:ro`. Un seul coordinateur doit ouvrir le volume de données : ne jamais lancer deux conteneurs `protoflix` coordinateurs sur le même `protoflix.db`.

**Liens entre serveurs (ADR 0050) sous Docker.** La clé qui fait l'identité du serveur (`push-install.key`) est dans `protoflix-data` : recréer le conteneur garde les liens. Il n'y a rien à ouvrir. Un serveur que personne ne peut joindre se relie lui-même à l'autre et partage par cette connexion : c'est lui qui accepte l'invitation. Quelques points propres au conteneur :

- **VPN de l'hôte (Tailscale, WireGuard).** Le conteneur, sur le réseau de Docker, ne voit pas les interfaces de l'hôte : ProtoFlix ne peut pas mettre seul l'adresse VPN dans ses invitations. La page Liens le dit, et « Ajouter une adresse » permet de la donner, avec le port publié (`100.101.102.103:8097`). La page la retient pour les invitations suivantes. Sortir vers un VPN de l'hôte marche sans réglage, par la route de l'hôte. Avec `network_mode: host`, ou Tailscale en conteneur voisin (`network_mode: service:tailscale`), ProtoFlix voit le VPN et met son adresse lui-même.
- **Noms MagicDNS** (`machine.tailnet.ts.net`) : le DNS du conteneur ne les résout pas toujours. Donnez plutôt l'adresse 100.x.
- **Port publié autre que 8097** (`18097:8097`) : l'invitation porte l'adresse que le navigateur utilise, donc le bon port. Pour une adresse ajoutée à la main, mettez le port publié.
- Essayé le 28 novembre 2026 : un serveur dans un conteneur limité (2 cœurs, 2 Go), dont l'adresse était inconnue de l'autre serveur, a accepté une invitation d'un serveur de l'hôte (adresse ajoutée `host.docker.internal:8193`). Les deux titres sont arrivés chez l'autre serveur. L'un a été lu par la connexion inversée, identique octet pour octet, et la copie permise de l'autre est faite. La copie d'un titre seulement lisible est refusée (403 `federation_copy_denied`).

## 6. Reverse proxy

Le serveur n'assure pas TLS lui-même en V1 : il écoute en HTTP sur loopback (ou un réseau Docker privé) derrière un reverse proxy.

Exigences :

- TLS terminé au proxy ; HSTS côté proxy une fois la configuration stable.
- `PROTOFLIX_TRUSTED_PROXIES` restreint à l'adresse du proxy ; sinon `X-Forwarded-For` est ignoré.
- **Le proxy doit envoyer `X-Forwarded-For`** (Caddy le fait seul, nginx avec la ligne ci-dessous). Sans cet en-tête, chaque visiteur arrive de l'adresse du proxy, que le serveur prend pour la maison : l'accès à distance par compte et le code rapide réservé à la maison ne protègent plus rien (audit V1, 10.3). Il en va de même pour un tunnel `ssh -R`, Docker sans pare-feu en IPv6, ou Docker et Podman sans root.
- Les exemples visent `127.0.0.1:8096`, l'adresse du binaire seul ; le paquet et l'image écoutent sur **8097**.
- Pas de mise en mémoire tampon des réponses de streaming et de SSE.
- Délais longs pour SSE ; requêtes `Range` transmises telles quelles.
- Taille maximale de corps modeste, sauf sur les routes d'envoi de « Ma bibliothèque » (envoi reprenable par morceaux, ADR 0018) : la taille de morceau est à fixer, et le proxy doit l'accepter.

### Caddy

```caddyfile
media.example.org {
    reverse_proxy 127.0.0.1:8096 {
        flush_interval -1          # SSE et streaming sans tampon
        transport http {
            read_timeout 0         # flux longs
        }
    }
    request_body {
        max_size 10MB
    }
}
```

### nginx

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name media.example.org;
    # ssl_certificate ... ; ssl_certificate_key ... ;

    client_max_body_size 10m;

    location / {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;           # streaming
        proxy_request_buffering off;
        proxy_read_timeout 1h;         # SSE, lectures longues
    }

    # Liens entre serveurs (ADR 0050) : la connexion inversée est une mise à
    # niveau HTTP/1.1, comme un WebSocket. Caddy la laisse passer sans réglage.
    location /api/v1/federation/peer/tunnel {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_buffering off;
        proxy_read_timeout 1h;         # fermée plus tôt : l'autre serveur en rouvre une
    }

    location /api/v1/events {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 24h;
    }
}
```

Le chemin SSE exact sera fixé par la spécification OpenAPI (`api/openapi.yaml`).

## 7. Exposition à distance

- Ne jamais exposer directement le port 8096 sur Internet.
- Les endpoints d'administration restent accessibles via le même domaine mais exigent le rôle admin ; une option pour restreindre `/api/v1/admin/*` aux réseaux locaux est planifiée.
- `/metrics` n'est jamais exposé par le proxy (écoute séparée, voir `observability.md`).
- Le caractère local ou distant d'une connexion (droit « accès distant », code rapide) est déduit de l'IP client vue à travers `PROTOFLIX_TRUSTED_PROXIES` et de `PROTOFLIX_LOCAL_NETWORKS`. Un proxy mal déclaré fait apparaître tout le monde comme local : `protoflix doctor` doit le signaler.

## 8. Workers distants (ADR 0020)

Par défaut, tous les rôles tournent dans un seul processus, le **coordinateur**, qui est le seul à ouvrir `protoflix.db`. Un worker distant est une autre machine qui fait certaines tâches pour lui. Il n'accède **jamais** à la base : il demande les tâches au coordinateur par l'API interne, lui renvoie ce qu'il a produit, et c'est le coordinateur qui enregistre le résultat.

**Ce qu'un worker fait aujourd'hui** : avec FFmpeg, les conversions des copies hors-ligne pour les téléphones, les aperçus de la barre de lecture, les génériques des séries et le volume sonore de la musique ; avec ffprobe, l'analyse des fichiers. Les autres tâches restent sur le coordinateur. Le volume sonore n'est confié qu'à un worker qui voit tous les dossiers de musique, et les génériques d'une bibliothèque à un worker qui voit tous ses dossiers.

- **Coordinateur** : `PROTOFLIX_INTERNAL_ADDR` (désactivé par défaut), par exemple `10.0.0.5:8097` sur le réseau local. Cette adresse n'est **jamais** publiée par le reverse proxy public. L'API est toujours en TLS, avec un certificat fait de la clé d'installation du serveur, sans autorité ni certificat à fournir.
- **Enrôlement** : dans l'administration, Gestion › Serveur › Workers distants (ou `POST /api/v1/admin/workers` avec un nom). Le jeton (`pfw1_…`) n'est montré qu'une fois et seul son SHA-256 est gardé. Il porte l'empreinte de la clé du serveur : le worker refuse tout autre certificat. Il se met dans un fichier (`PROTOFLIX_WORKER_TOKEN_FILE`), jamais en ligne de commande. Révoquer un worker refuse son jeton dès la requête suivante, et le worker s'arrête.
- **Correspondance des sources** : `PROTOFLIX_SOURCE_MAP` donne, pour chaque dossier de bibliothèque du coordinateur, son chemin sur le worker (`/srv/films=/mnt/nas/films`), ou le chemin seul s'il est le même. Le worker lit les fichiers par son propre montage. Une tâche dont le dossier n'est pas dans sa liste ne lui est pas confiée : elle revient aussitôt dans la file, sans compter d'essai.
- **Partage avec le coordinateur** : par défaut, le coordinateur fait aussi ces tâches lui-même, et la première machine libre les prend. Pour les laisser aux workers, donnez-les dans `PROTOFLIX_REMOTE_JOBS` (`offline.convert`, `media.analyze`, `media.previews`, `media.markers`, `music.loudness`, séparés par des virgules). Le coordinateur garde son rôle `worker` pour tout le reste (scans, identification…). Sans worker connecté, ces tâches attendent.
- **Panne** : un worker perdu laisse expirer son bail, et la tâche repart dans la file. Le coordinateur redémarré oublie les dossiers que chaque worker voit, et le worker les redit de lui-même.
- **Conversion pendant la lecture** : un worker qui a FFmpeg propose aussi sa carte (ou son processeur) pour les lectures, dès que `PROTOFLIX_INTERNAL_ADDR` est réglé sur le coordinateur. Une lecture y va quand elle y donne une meilleure image que sur le coordinateur, ou quand le coordinateur n'a plus de place. Le worker envoie chaque segment au coordinateur, qui le sert au lecteur : le lecteur ne parle qu'au coordinateur, et le worker n'est jamais joint. Si le worker tombe pendant une lecture, le coordinateur la continue ailleurs, à partir du dernier segment reçu, dans la même liste de lecture. Un film encore en téléchargement et un sous-titre stylé à incruster restent sur le coordinateur. Le worker doit avoir la même version que le coordinateur, ce que ses mises à jour assurent. `PROTOFLIX_WORKER_PLAYBACK=0` sur un worker l'en dispense. Détails : ADR 0020, « Ce que l'étape 3d a fixé ».

Exemple de worker :

```ini
# Environnement du worker (machine avec la carte graphique)
PROTOFLIX_COORDINATOR_URL=https://10.0.0.5:8097
PROTOFLIX_WORKER_TOKEN_FILE=/etc/protoflix/secrets/worker-token
PROTOFLIX_SOURCE_MAP=/srv/films=/mnt/nas/films;/srv/series=/mnt/nas/series
# Facultatif : dossier de travail (par défaut, worker/ dans le dossier de cache),
# conversions en même temps (1 par défaut), FFmpeg et ffprobe (trouvés comme le serveur
# les trouve : sans FFmpeg le worker ne convertit pas, sans ffprobe il n'analyse pas)
PROTOFLIX_WORKER_DIR=/var/cache/protoflix/worker
PROTOFLIX_WORKER_CONCURRENCY=1
# Facultatif : 0 pour ne pas proposer la carte aux lectures (proposée par défaut)
PROTOFLIX_WORKER_PLAYBACK=1
```

**Installation** : le paquet `protoflix` (ou l'archive et son `install.sh`) installe aussi l'unité `protoflix-worker.service` et son fichier de réglages `/etc/protoflix/worker.env`, sans les activer. Sur la machine du worker :

1. installez le paquet comme pour un serveur ;
2. enrôlez le worker dans l'administration du coordinateur, puis mettez le jeton dans `/etc/protoflix/secrets/worker-token` (`root:protoflix`, `0640`) ;
3. remplissez `/etc/protoflix/worker.env` (adresse du coordinateur, correspondance des dossiers) ;
4. `sudo systemctl disable --now protoflix`, sauf si la machine est aussi un serveur, puis `sudo systemctl enable --now protoflix-worker`.

L'utilisateur `protoflix` doit pouvoir lire les dossiers de la correspondance ; le service les voit en lecture seule, avec le même durcissement que le serveur. Une mise à jour du paquet laisse le serveur éteint sur une machine qui n'est que worker, et relance le worker.

**Mises à jour** : le worker suit la version de son coordinateur. Quand celui-ci est passé à une version plus récente et que c'est la dernière du canal, le worker la télécharge, en vérifie la signature et la fait installer par `protoflix-update.path`, comme le serveur, entre deux tâches. Il ne prend jamais d'avance sur son coordinateur. Lancé à la main (`protoflix worker` sans l'unité), il ne se met pas à jour.

Essai du 2026-12-10 : coordinateur sur une machine Debian, worker sur une autre machine du réseau local, dans un conteneur limité à 4 cœurs. Une copie basse qualité (480p) d'un film de 40 s en 1080p a été convertie par le worker et était prête en 5,5 s. Révoqué pendant qu'il tournait, le worker s'est arrêté à la requête suivante. Même montage avec `PROTOFLIX_REMOTE_JOBS=media.analyze` : trois films (dont un fichier cassé) analysés par le worker en 605 ms et enregistrés sur le coordinateur. Puis aperçus, génériques et volume sonore : voir la fin de l'ADR 0020.

## 9. Module Téléchargements BitTorrent (si activé)

Le client BitTorrent n'est pas embarqué dans le binaire : c'est un **module à installer** depuis Gestion › Modules, `downloads.bittorrent` (ADR 0017 et 0024). Il tourne dans un processus confiné, n'écrit que dans son propre dossier, et n'a accès ni aux bibliothèques ni à la base. Connexions entrantes et envoi aux autres éteints par défaut ; rien n'est partagé une fois le fichier arrivé. L'adresse IP du serveur est visible des autres participants.
- Alternatives à un port ouvert (VPN maillé, tunnel) : documentées comme choix de l'administrateur, non intégrées au produit.

## 10. Mot de passe oublié (ADR 0056)

Un membre demande un code à l'administrateur (Administration › Utilisateurs, sur son compte). L'administrateur qui a oublié le sien lance, sur la machine du serveur, sans l'arrêter :

```bash
sudo protoflix account reset-password votre@adresse
docker compose exec server protoflix account reset-password votre@adresse
```

La commande affiche un code, valable 30 min et une fois, et le lien de la page qui l'ouvre. Elle lit `/etc/protoflix/protoflix.env` si `PROTOFLIX_DATA_DIR` n'est pas dans son environnement. Le nouveau mot de passe ferme toutes les sessions du compte.

## 11. Vérification après installation (planifiée)

Commande `protoflix doctor` : base ouverte en lecture et en écriture, `DATA_DIR` sur un système de fichiers local (refus des montages SMB/NFS), mode WAL actif, `PRAGMA quick_check`, migrations à jour, permissions de `protoflix.db` (`0600`), FFmpeg trouvé et version, permissions des répertoires, espace disque, accès en lecture aux bibliothèques, présence d'en-têtes proxy attendus, avertissements de configuration (écoute non loopback sans proxy de confiance, fichiers de secrets trop permissifs, `PROTOFLIX_INTERNAL_ADDR` joignable depuis Internet ou sans TLS hors `localhost`).
