# ADR 0027 — Mises à jour automatiques ou en un clic

- **Statut** : Accepté le 2026-11-07, sur demande de l'utilisateur : « Tout doit pouvoir se mettre à jour automatiquement, ou simplement en un clic dans l'admin ». La source de publication et la garde de la clé restent à décider, voir « À décider ». Amendé le 2026-11-09 pour l'image Docker, à la demande de l'utilisateur : « porter aussi l'installation à un container docker, en conservant le système de mises à jour » (section « Sous Docker »). Amendé le 2026-11-28, à la demande de l'utilisateur : « faut faire le système de vraie publication », et « l'idée c'est quand même d'avoir un vrai système de mises à jour parfaitement fonctionnel ». La publication est décidée (section « Publication ») ; sous Docker, l'agent reçoit en option le socket et remplace l'image entière (section « Sous Docker, avec le socket »).
- **Date** : 2026-11-07

## Contexte

La cible est le serveur domestique sous Linux. Son propriétaire ne doit pas avoir besoin d'un terminal pour rester à jour, et un serveur qu'on ne met pas à jour devient un risque. Jusqu'ici, `backup-restore-upgrade.md` écartait la mise à jour automatique en V1.

La difficulté tient en une phrase : le service tourne sans privilèges, en face du réseau et de fichiers hostiles, et remplacer ses fichiers demande root. Lui donner ce droit transformerait toute faille du serveur en prise de contrôle de la machine.

## Décision

**Deux acteurs.**

- **Le serveur, sans privilèges**, cherche la version, vérifie sa signature, télécharge le fichier, attend la fin des lectures, puis dépose une demande dans `DATA_DIR/updates/request.json`.
- **`protoflix-update.service`, en root**, démarré par `protoflix-update.path` quand ce fichier apparaît, tient tout ce qui vient de ce dossier pour hostile. Il revérifie la signature avec les clés **du binaire installé**, refuse toute version qui n'est pas plus récente, recopie le fichier dans `/var/cache/protoflix-update` et vérifie l'empreinte de cette copie. Il passe par `os.Root`, donc un lien planté dans le dossier ne mène nulle part.

Un serveur compromis ne peut donc demander qu'une version plus récente, signée par le projet.

**Signature.** Ed25519 de la bibliothèque standard, sur un manifeste JSON détaché (`latest.json`, `latest.json.sig`). Le manifeste n'est lu qu'une fois la signature vérifiée. `protoflix-release` crée la clé et signe.

**Quelles clés.** Depuis le 2026-11-28, la clé de versions est **certifiée par la clé racine du projet**, la même que celle du dépôt officiel des modules (ADR 0024), fixée dans le binaire. La racine signe une liste, `keys.json`, publiée à côté du manifeste (`repo.ServerKeys` : un numéro, les clés de versions, les clés volées). Ainsi :

- une seule racine est à garder hors ligne ;
- la clé de versions se remplace sans nouvelle compilation ;
- une clé volée se révoque : la liste qui la retire l'écarte, même si un binaire la porte.

Le service root et l'agent revérifient la liste avec la racine de leur propre binaire, et gardent hors de portée du serveur le plus haut numéro vu (`/var/lib/protoflix-update/keys-version`, ou le volume `protoflix-app` sous Docker). Une liste plus ancienne est refusée, et une fois une liste vue, la retirer de la demande ne fait pas revenir une clé révoquée. Des clés fixées à la compilation (`PROTOFLIX_UPDATE_KEYS`) restent possibles, pour une construction qui n'est pas celle du projet. Sans clé ni racine, le module dit pourquoi il ne peut rien faire.

**Installation.** Le chemin est celui d'une mise à jour à la main, déjà essayé sur des systèmes vierges : `apt-get install` du `.deb`, ou `install.sh` de l'archive, selon le chemin du binaire. L'interface web et le FFmpeg de ProtoFlix (ADR 0041, depuis le 2026-11-09) sont dans le même paquet : ils changent avec le serveur, et reviennent en arrière avec lui. Un client qui voit `/api/v1/server/info` changer de version recharge sa page.

**Retour arrière.** Avant de remplacer quoi que ce soit, le service est arrêté, puis le binaire, l'interface et la base (`-wal` et `-shm` compris) sont copiés. Si l'installation échoue, ou si le serveur ne répond pas dans la bonne version sous 5 minutes, tout est remis et le serveur relancé. Le résultat est écrit dans `updates/result.json` et montré à l'administrateur. Si la base a déjà migré, ce qui a été écrit après la migration est perdu, mais le serveur n'a alors jamais répondu correctement.

**Sous Docker.** Les deux acteurs deviennent deux conteneurs de la même image (`deploy/docker/compose.yaml`). Aucun n'a accès au socket Docker, qui vaut root sur la machine hôte.

- **`server`**, sans privilèges, lancé par `protoflix launch`. Ce lanceur démarre la plus récente des deux versions disponibles : celle de l'image, ou celle installée dans le volume `protoflix-app`, monté ici en lecture seule. Quand le fichier `hold` apparaît dans ce volume, il arrête le serveur, le signale par `DATA_DIR/updates/held`, attend que `hold` disparaisse, puis relance.
- **`updater`**, lancé par `protoflix update-agent`, joue le rôle de `protoflix-update.service`. Il tourne en root dans son conteneur, avec pour seules capacités `CHOWN`, `DAC_OVERRIDE` et `FOWNER`. Il est relié au seul réseau interne qui mène au serveur et ne télécharge rien. Il surveille `request.json` et fait les mêmes vérifications, puis :
  1. pose `hold` et attend `held` ;
  2. sauvegarde la base et la version du volume ;
  3. installe le binaire, l'interface et les applications de l'archive `tar` dans `protoflix-app/release`, par renommage ;
  4. lève `hold` et attend que le serveur réponde dans la nouvelle version.

  En cas d'échec, il remet la base et l'ancienne version du volume. Si c'était la version de l'image qui tournait, il vide le volume.

Comme la version la plus récente l'emporte, tirer une nouvelle image met aussi à jour. Le serveur sait qu'il est dans l'image par `PROTOFLIX_CONTAINER` ; il propose les mises à jour si `PROTOFLIX_SELF_UPDATE` est aussi donné, ce que fait le fichier compose, qui démarre l'agent.

**Installé à la main** (2026-12-10, demande du propriétaire pour le banc du Pixel). `PROTOFLIX_SELF_UPDATE=check` met le serveur en disposition `manual` : il cherche et annonce les versions comme une installation publiée, l'écran le dit, et `apply` répond `update_manual` ; rien n'est téléchargé. La version proposée est l'archive (`tar-<arch>`). Les bancs se construisent avec `deploy/bench/build.sh`, qui donne l'adresse du canal et un numéro `X.Y+1.0-dev.N` comparable aux versions (`docs/operations/test-bench.md`).

**Sous Docker, avec le socket** (2026-11-28, l'option par défaut du fichier compose). Le volume ne change que le serveur, l'interface, les applications et FFmpeg. L'agent lui-même, le système de l'image, libva et les pilotes VA ne changent qu'avec l'image. Donné le socket Docker, l'agent remplace donc l'image elle-même :

1. il lit la demande et revérifie le manifeste comme plus haut ; le manifeste signe, pour chaque architecture, **l'empreinte** de l'image (`images.amd64 = { ref, digest }`) ;
2. il fait tirer `ref@digest` par Docker et vérifie que l'image obtenue porte cette empreinte ;
3. il arrête le conteneur du serveur, copie la base, puis refait le conteneur sur la nouvelle image, avec tout ce qu'il avait : volumes, ports, réseaux et leurs alias, cartes, environnement, étiquettes de compose. Ce qui venait de l'ancienne image (environnement, commande, étiquettes) cède la place à celui de la nouvelle ;
4. si le serveur répond dans la nouvelle version sous 5 minutes, l'ancien conteneur est supprimé et l'étiquette que compose connaît (`:latest`) désigne la nouvelle image : un `docker compose up -d` la garde. Sinon l'ancien conteneur revient, avec la base d'avant ;
5. enfin il démarre un agent sur la nouvelle image, qui supprime l'ancien et prend son nom. S'il ne démarre pas, l'ancien reste.

Le socket vaut root sur la machine, comme le service root d'un paquet. La confiance est donc la même : l'agent n'a pour réseau que celui qui mène au serveur, ne lit que la demande, revérifie la signature avec ses propres clés, et ne fait tirer que l'image dont le manifeste signe l'empreinte. Un serveur compromis ne peut toujours demander qu'une version plus récente, signée. Qui refuse le socket retire sa ligne du fichier compose : l'agent revient au volume, et l'administration dit que le système de l'image se met à jour en tirant l'image.

Essayé le 2026-11-28 dans Docker Desktop (Windows 11, Docker 29.9), conteneurs plafonnés, source et registre d'essai servis par `protoflix-release serve` : de 1.0.0 à 1.1.0 en 10 s après le clic, le serveur et l'agent sur la nouvelle image, `:latest` déplacée ; la version tient après `docker restart` et `docker compose up -d` ; une 1.2.0 dont le serveur ne démarre pas revient à 1.1.0 en quelques secondes (le conteneur arrêté ou relancé suffit à conclure, sans attendre les 5 minutes), la base d'avant remise.

Essayé ensuite sur un vrai Linux, le même jour : Ubuntu 26.04 (clé live, noyau 7.0) avec le Docker 29.1 et le compose 2.40 de la distribution, même essai plafonné. Le premier passage a trouvé ce que Docker Desktop cachait : ce Docker-là ne prend l'API qu'à partir de la 1.44, quand Desktop prend encore la 1.40. L'agent, qui demandait la 1.41, ne voyait donc pas le socket, et ne le disait pas. Désormais il demande à Docker les versions qu'il prend : il garde la 1.41 quand Docker la prend, sinon il prend la plus ancienne que Docker accepte. S'il ne peut pas se servir d'un socket qu'on lui a donné, il écrit pourquoi dans son journal. Le serveur répond aussi `update_needs_socket` pour une version qui n'existe qu'en image quand l'agent n'a pas le socket, et l'écran d'administration le dit. Après cette correction : de 1.0.0 à 1.1.0 en 5 s après le clic, serveur et agent sur la nouvelle image, `:latest` déplacée ; la version tient après un redémarrage et un `compose up -d` ; la 1.2.0 cassée revient à 1.1.0 en quelques secondes, la base d'avant remise. (Sur une clé live, la racine est elle-même un overlay : Docker y demande son stockage sur un tmpfs. Ce n'est pas le cas d'une installation ordinaire.)

**Politique.** Les mises à jour (`system.updates`, une fonction du serveur réglée sur son écran depuis le 2026-11-08, ADR 0022) sont **désactivées par défaut**, comme tout appel sortant (`secrets-and-privacy.md` §7). *Changé le 2026-12-10, décision du propriétaire :* la **recherche** est allumée par défaut, l'installation automatique reste éteinte (politique `notify`). Un serveur qui n'a jamais choisi se met à chercher ; un « éteint » enregistré par l'administrateur reste éteint, même après un effacement des données du module (`Manifest.On`). Une fois actif :

- `notify` : il cherche une fois par jour, et l'administrateur installe en un clic ;
- `auto` : il installe aussi seul, aux heures choisies (3 h à 6 h par défaut), sauf pour une nouvelle version majeure ou une version qui a déjà échoué ici : celles-là attendent un clic.

Dans les deux cas, l'installation attend qu'aucune lecture ni chaîne TV ne tourne. Le clic peut passer outre avec `force`. Seules la version et l'adresse IP de la machine sont visibles de la source.

**Ce qui ne se met pas à jour ainsi.**

- **Image Docker lancée sans le conteneur `updater`** : le module l'indique, c'est l'image qui se remplace.
- **Lancement manuel**, comme l'unité d'essai du Pixel : même réponse, puisque ni les unités ni le chemin du paquet ne sont là.
- **Modules externes** : même principe de signature, mais avec leur propre accord de l'administrateur à chaque élargissement de droits (ADR 0024).
- **Application Android TV** : portée par le paquet du serveur et proposée par lui (`/api/v1/clients/android-tv`, 2026-11-08) ; Android demande toujours une confirmation, et vérifie la signature de l'APK. Voir `docs/tv/produit.md`. Depuis le 2026-12-10, le serveur prend aussi les nouvelles versions des applications publiées entre deux des siennes, avec ce même module : ADR 0063.

## Publication

Décidée le 2026-11-28 avec l'utilisateur.

- **Où** : `https://updates.protoflix.club`, des fichiers statiques servis par Caddy sur le serveur OVH du projet, à côté de `modules.protoflix.club`. Le canal stable est `stable/latest.json`, avec `latest.json.sig` et `keys.json` ; les paquets sont dans `stable/<version>/`. C'est l'adresse fixée à la compilation des versions du projet (`PROTOFLIX_UPDATE_URL`), modifiable dans le module.
- **L'image Docker** : `updates.protoflix.club/protoflix`, sur le même site. La lecture du protocole des registres n'est faite que de GET : `protoflix-release image` écrit l'image en fichiers (`v2/protoflix/blobs/…`, `v2/protoflix/manifests/…`), et Caddy les sert avec le bon type. Aucun démon de registre, rien à quoi se connecter, et rien à surveiller de plus qu'un site statique. Chaque tirage coûte la bande passante d'OVH : c'est le choix de l'utilisateur, plutôt qu'un registre tiers.
- **La clé** : une clé de versions, créée sur le PC de publication à côté des clés des modules, hors du dépôt, et certifiée par la clé racine (« Quelles clés »). La racine doit encore partir sur deux supports hors ligne et quitter le PC, comme pour les modules. Une clé de versions perdue ou volée se remplace par une nouvelle liste ; seule la perte de la racine imposerait une réinstallation à la main.
- **Le geste de publication** : `deploy/package/publish.sh <version>` construit les paquets et l'image, signe et envoie (`docs/operations/publishing.md`).
- **Pour une installation à la main** (ajouté le 2026-12-10, audit V1, 8.1) : chaque dossier `stable/<version>/` porte un `SHA256SUMS` de ses fichiers, `compose.yaml` compris, et sa signature Ed25519 brute `SHA256SUMS.sig`, faite par la clé de versions. La clé publique est dans le dépôt (`deploy/package/release-key.pem`) : `openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig`, puis `sha256sum -c`. Compose reste sur `:latest` : épinglé par empreinte, il ramènerait l'ancienne image après une mise à jour automatique.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Le serveur se remplace lui-même | Une seule pièce | Fichiers modifiables par le compte du service : une faille devient permanente | Écarté |
| Dépôt APT signé et `unattended-upgrades` | Standard | Debian seulement, ni clic, ni attente des lectures, ni retour arrière | Peut s'ajouter plus tard |
| The Update Framework | Défense contre le gel et la clé volée | Une dépendance et des rôles de clés lourds pour une seule source | Reconsidérer si la distribution grandit |
| Image Docker et Watchtower | Rien à écrire | Rend Docker obligatoire, ce que le projet écarte | Écarté |
| Sous Docker, un agent qui tient le socket Docker et remplace l'image | Remplace aussi l'agent et le système de l'image | Le socket vaut root sur l'hôte : une faille de l'agent devient une prise de la machine | Écarté le 2026-11-09 ; **retenu en option le 2026-11-28**, avec la même confiance que le service root (« Sous Docker, avec le socket ») |
| Registre d'images tiers (Docker Hub, ghcr.io) | Bande passante gratuite | Un compte et une dépendance de plus ; limites de tirage | Écarté par l'utilisateur (2026-11-28) |
| Démon de registre sur OVH (`registry`) | Standard | Un service de plus, et un accès en écriture à protéger | Écarté : des fichiers statiques suffisent à la lecture |

## Conséquences

- (+) Plus besoin de terminal pour rester à jour, et un échec revient seul à l'état d'avant.
- (+) Le serveur garde ses restrictions : aucun droit de plus.
- (−) Une pièce en root de plus à relire. Elle reste courte, et ne fait confiance qu'à une signature.
- (−) La clé de signature devient le bien le plus sensible du projet.
- (−) Pas de défense contre le gel : une source compromise peut cacher une version récente, sans pouvoir en faire installer une ancienne.
- (−) Après un retour arrière sur un `.deb`, `dpkg` croit la nouvelle version installée jusqu'à la mise à jour suivante.
- (+) Sous Docker avec le socket, tout se met à jour : le système de l'image, les pilotes et l'agent compris.
- (−) Sous Docker sans le socket, la mise à jour change le serveur, l'interface, les applications et FFmpeg. L'agent et le système de l'image, dont libva et les pilotes, ne changent qu'en tirant une nouvelle image.
- (−) Une image ne se tire que pour les architectures publiées : arm64 se construit par émulation, plus lentement.

## Essai réel : 1.1.1 vers 1.2.0 (2026-12-11, matin)

Trois conteneurs Debian 12 avec systemd sur une machine Debian de test. Chacun a le paquet officiel 1.1.1 de updates.protoflix.club, un compte administrateur et une bibliothèque d'un ou deux films. La mise à jour va chercher la 1.2.0 publiée et signée sur le canal stable.

- **Par le bouton** (réglage « prévenir »). Les mises à jour activées, la vérification trouve la 1.2.0. Après l'appui, `update-apply` l'installe en 6 s, résultat `ok`.
  - La base passe du schéma 61 au 73, après une sauvegarde `backups/pre-migrate-v61-….db`, et garde son film.
  - Le FFmpeg 9.1-protoflix du paquet sert la lecture : un film H.264 en remux, un MPEG-2 converti (premier segment de 335 Ko).
  - Les 8 modules sont là (`playback.together` en plus des 7 de la 1.1.1). Les applications servies passent à la 1.0.0 (TV code 21, téléphone code 19), APK compris.
- **En automatique** (« automatique », heures 8 à 10 UTC, l'heure de l'essai). La 1.2.0 s'installe 3 s après l'enregistrement du réglage, sans geste, résultat `ok`, mêmes vérifications.
- **Coupée pendant le dépaquetage**, par un `SIGKILL` de `protoflix-update.service` pendant `dpkg --unpack`.
  - Le paquet reste en 1.1.1 et rien n'est touché, mais le serveur reste arrêté jusqu'au redémarrage de la machine. La 1.1.1 n'a pas encore l'unité de reprise, qui arrive avec la 1.2.0.
  - Après redémarrage, la 1.1.1 tourne et repropose la 1.2.0. Un nouvel appui l'installe.
- **Coupée après le dépaquetage**, pendant l'attente de santé. Le `postinst` de la 1.2.0 a déjà démarré le serveur : il tourne en 1.2.0, base migrée avec sa sauvegarde. L'administration montre « à jour », sans résultat de la dernière tentative. L'unité de reprise ne fait rien au redémarrage, car la 1.1.1 n'écrit pas encore de journal.
  - Il reste 212 Mo dans `/var/cache/protoflix-update` (le paquet et la copie de l'ancien état). La prochaine mise à jour les efface en commençant.

Non vu en vrai : le retour en arrière quand la nouvelle version ne répond pas à l'attente de santé. Seuls les tests le couvrent : il faudrait une version publiée qui ne démarre pas. La reprise au démarrage (journal, unité `protoflix-update-recover`) ne servira qu'aux mises à jour qui partent d'une 1.2.0.

## Relecture avant la 1.4.0 (2026-12-13)

- **Journal resté en place.** Un retour en arrière qui échoue garde le journal. Au démarrage suivant, si la version installée est l'ancienne et qu'elle répond, seuls les fichiers sont remis, la base n'est pas touchée : elle a pu servir depuis. Une autre version, installée à la main, clôt le journal. Quand la copie de la base revient quand même, celle qu'elle remplace reste à côté (`protoflix.db.before-rollback`), une seule fois.
- **`apt`.** L'installation est simulée avant l'arrêt du serveur et attend le verrou 5 minutes. Si `apt` échoue au retour alors que l'ancienne version est encore en place, elle est relancée sans lui ; sinon les fichiers copiés servent.
- **Docker.** L'updater écrit `image.json` dans son dossier avant d'arrêter le serveur. S'il meurt, le suivant termine : le nouveau serveur reste s'il répond, sinon l'ancien revient. Limite : ce dossier est dans le conteneur de l'updater. S'il est recréé entre-temps, il ne reste que l'ancien conteneur `-previous`, retiré à la mise à jour suivante si le serveur tourne.
- **Refus avant l'arrêt.** Le serveur lit le résultat et rend le bouton, avec la raison.
- **Migration qui échoue.** Une seule copie par version du schéma et par jour ; redémarrages de plus en plus espacés, jusqu'à une minute (systemd 254 et plus). Pas de limite au nombre d'essais : un disque absent au démarrage peut revenir.
