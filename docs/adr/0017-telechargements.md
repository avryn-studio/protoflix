# ADR 0017 — Module Téléchargements (HTTP et BitTorrent)

- **Statut** : **Accepté** le 2026-11-05 par l'utilisateur (BitTorrent et débridage inclus, chacun pilotable par un réglage). BitTorrent tranché le 2026-11-07, voir « BitTorrent en module ». Reste ouvert : le texte des conditions d'utilisation.
- **Date** : 2026-11-05

## Contexte

Le produit veut une page « Téléchargements » : liens HTTP directs et torrents (magnet ou fichier `.torrent`), une file avec progression, débit et pairs, une destination (bibliothèque partagée selon les droits, ou bibliothèque privée), puis un import et une analyse automatiques.

Ce module change la nature du serveur : il devient un client réseau sortant et, pour BitTorrent, un **pair qui accepte des connexions entrantes et redistribue des données**. Ces données peuvent être protégées par le droit d'auteur, et la responsabilité en incombe à l'administrateur. ProtoFlix ne doit pas devenir un outil facilitant l'acquisition de contenus sans droits, ce que la licence et la communication du produit devront encadrer.

## Décision proposée

- Un module `internal/downloads`, **désactivé par défaut**. Il est activé par l'administrateur, puis ouvert compte par compte (droit dans `account_policies`).
- **Interface `Fetcher`** avec deux adaptateurs :
  1. **HTTP(S)** : client sortant commun avec protection SSRF (adresses privées et métadonnées cloud refusées, redirections revalidées), taille maximale, reprise sur `Range`, vérification du type réel du fichier après téléchargement ;
  2. **BitTorrent** : bibliothèque Go en processus ou démon externe, voir les alternatives. Le partage (seed) est **désactivé par défaut**, avec un ratio et une durée de partage configurables. Le port entrant est désactivé par défaut. Chiffrement du protocole quand c'est possible. Liaison possible à une interface réseau (VPN) choisie par l'administrateur.
- Chaque téléchargement est un **job durable** (ADR 0006) avec quota disque, limites de débit globales, et un répertoire d'arrivée séparé des bibliothèques. L'import se fait par déplacement atomique vers la destination, puis un job d'analyse est lancé, suivi d'un appariement de métadonnées. Le chemin d'import passe par la couche `storage` (racines autorisées).
- Les fichiers téléchargés ne sont **jamais exécutés**. Les archives ne sont pas extraites en V1 ; depuis l'ADR 0035, le module `downloads.archives` extrait les vidéos et les sons d'un ZIP. Les extensions hors média sont rejetées à l'import.

## Alternatives à évaluer (BitTorrent)

| Option | Pour | Contre |
|---|---|---|
| `anacrolix/torrent` (Go, MPL-2.0) en processus | Un seul binaire, contrôle fin | Surface d'attaque réseau dans le processus serveur ; maturité à mesurer |
| Démon externe (qBittorrent-nox, Transmission) piloté par API | Moteurs éprouvés, isolation par processus et compte | Un composant de plus à installer ; API tierces à suivre |
| Pas de BitTorrent, HTTP seulement | Surface et risque juridique minimaux | Fonction demandée partiellement livrée |

**Recommandation** : livrer HTTP d'abord. Pour BitTorrent, privilégier un **démon externe isolé** (compte système distinct, sans accès en écriture aux bibliothèques) plutôt qu'une bibliothèque dans le processus serveur.

## BitTorrent en module (décision du 2026-11-07)

Ni dans le serveur, ni par un démon à installer : un **module téléchargeable** (ADR 0024), `downloads.bittorrent`, écrit avec `anacrolix/torrent`. Il a son propre `go.mod`, si bien que le serveur ne gagne aucune dépendance, et il tourne confiné : il a des sockets, puisqu'un client ne peut pas s'en passer, mais ni la base ni les clés. Il est absent tant qu'il n'est pas installé, comme ce qu'il expose.

Par défaut :

- **Aucun partage une fois le fichier arrivé** : pas de réglage de ratio, le torrent est abandonné dès la fin. Le fichier est déplacé vers la bibliothèque, et il n'y a plus rien à partager.
- **Aucun envoi pendant le téléchargement**, ce qui ralentit souvent. Un réglage l'ouvre, avec ce qu'il engage.
- **Aucun port entrant**, ni ouverture automatique sur la box.
- **Aucune adresse privée**, ni pair, ni annuaire : un torrent ne doit pas pouvoir sonder le réseau local. Un réglage l'ouvre.
- **Seuls l'audio et la vidéo sont récupérés**. Le reste, exécutables compris, reste de l'autre côté.

Le serveur ne fait pas confiance au module : il vérifie les tailles, le chemin, un fichier ordinaire sans autre nom, puis relit le contenu comme tout téléchargement. Quota et limites valent comme pour un lien.

Ce qui n'est pas protégé : l'adresse IP de la machine reste visible des autres participants, et ce qui est téléchargé reste la responsabilité de l'administrateur. La description du module le dit avant l'activation.

## Route de débridage (ajout du 2026-11-05)

Demande produit : un connecteur **Mega-Debrid**, pour éviter la lenteur des torrents.

- Troisième adaptateur `Fetcher` : **`debrid`**, derrière une interface `DebridProvider`. Mega-Debrid est le premier fournisseur, et l'interface ne dépend d'aucun fournisseur en particulier. Elle expose :
  - `Connect` (vérifie les identifiants et renvoie le compte et l'échéance premium) ;
  - `SubmitTorrent` (magnet ou `.torrent`) et `TorrentStatus` (progression de la mise en cache) ;
  - `UnlockLink` (lien d'hébergeur → URL HTTP directe).
- **Route torrent via le débrideur** : le magnet est transmis au service, le serveur attend la mise en cache (état `caching`, avec `cached_ratio`), puis récupère le fichier en **HTTP direct** avec le fetcher HTTP habituel (protection SSRF, quotas, limites de débit) avant l'import normal. **Le serveur ne rejoint jamais le réseau P2P** : pas de port entrant, pas de partage. Cette route est donc utilisable même si le client BitTorrent n'est pas activé, à condition que le module Téléchargements le soit.
- **Route hébergeurs** : un lien d'hébergeur de fichiers est d'abord débridé en URL directe, puis téléchargé en HTTP.
- **Jeton** : il est stocké **chiffré** en base avec la clé de secrets du serveur, jamais renvoyé au client, jamais écrit dans les journaux, et effacé quand le compte est délié. Le serveur le vérifie auprès du fournisseur avant de l'enregistrer.
- **À vérifier avant l'implémentation** : aucune documentation officielle de l'API Mega-Debrid n'a été trouvée le 2026-11-05. Il faut confirmer avec le fournisseur ou son support :
  - le mode d'authentification (jeton fourni par le compte, ou échange identifiant et mot de passe contre un jeton) ; dans le second cas, le serveur n'enregistre **que** le jeton obtenu, jamais le mot de passe ;
  - la gestion des torrents par l'API ;
  - les limites de débit et les conditions d'utilisation de l'API.
- **Responsabilité** : la route de débridage supprime l'exposition réseau P2P, **pas** la question du droit sur les contenus récupérés. Elle reste couverte par la validation humaine ci-dessous et par les conditions d'utilisation du produit.

## À valider par un humain

1. Inclure BitTorrent dans le produit, compte tenu de la responsabilité juridique et de l'image du produit, et sous quelle forme (intégré ou démon externe).
2. Inclure le connecteur de débridage (Mega-Debrid), avec la même réserve sur les contenus.
3. Le texte des conditions d'utilisation qui encadre ce module.

### Décision de l'utilisateur (2026-11-05)

Relayée par la session de design, puis **confirmée directement par l'utilisateur**, avec une précision : *les torrents sont un réglage*. L'utilisateur veut un logiciel libre où « chacun est maître de ce qu'il fait avec », sans restriction ajoutée par le logiciel.

Tout est piloté par des réglages d'administration, visibles et modifiables à tout moment :

| Réglage | Défaut | Effet |
|---|---|---|
| Module Téléchargements | désactivé | active la page et l'API ; ensuite, droit par compte (`downloads_allowed`) |
| `torrents_enabled` | **activé** dès que le module l'est | accepte les magnets et `.torrent` en route `direct` (client BitTorrent). Désactivé : la route `direct` refuse les torrents (`torrents_disabled`), mais la route `debrid` reste possible |
| `seeding_enabled` | désactivé | partage après téléchargement, avec limites de ratio et de durée |
| `incoming_port_enabled` | désactivé | port entrant BitTorrent (meilleure connectivité, exposition réseau accrue) |
| Routes de débridage (`route_torrents`, `route_hosters`) | désactivées tant qu'aucun compte n'est lié | indépendantes de `torrents_enabled` |

Le défaut « activé » de `torrents_enabled` suit le souhait relayé : les torrents sont disponibles dès que l'administrateur ouvre le module. Changer ce défaut ne touche qu'une valeur de réglage.

Inchangé :

- Les mesures de sécurité (SSRF, quotas, isolation du démon, aucune exécution de fichier téléchargé) protègent le serveur de l'administrateur et ne restreignent pas ses usages.
- La recommandation d'un **démon externe isolé** pour BitTorrent est maintenue ; c'est un choix technique, à trancher à l'implémentation.
- Le texte des conditions d'utilisation reste ouvert, avec le modèle de distribution.

## Risques

- SSRF, fichiers hostiles, saturation du disque ou de la bande passante, exposition réseau, responsabilité juridique de l'administrateur.
- Détails dans `docs/security/threat-model.md`.

## Hébergeurs pris en charge (2026-12-10)

- **Seuls les hébergeurs que Mega-Debrid sert passent par lui.** Le serveur lit la liste publique de Mega-Debrid (`getHostersList`, sans compte) au plus une fois par heure, avec l'état de chaque hébergeur. Un lien va au débrideur seulement si sa machine, ou l'un de ses parents (`www.trbt.cc` est à `trbt.cc`), est un domaine d'un hébergeur listé et disponible. Un hébergeur absent de la liste ou indisponible : téléchargement normal, sans débridage (une page HTML d'hébergeur est alors refusée, comme tout contenu HTML).
- La liste fixe du serveur (1fichier, uptobox…) ne sert plus que tant que Mega-Debrid n'a jamais répondu. Après un échec, la dernière liste reçue reste, et le serveur redemande dix minutes plus tard.
- La page Téléchargements montre les hébergeurs indisponibles sans qu'on les cherche (`GET /downloads/hosters`), et le formulaire prévient quand le lien collé en vise un. Le module donne l'état par `down` dans `debrid.hosters` ; un module plus ancien ne l'envoie pas, et tous ses hébergeurs comptent alors comme disponibles.
- Le module `debrid.megadebrid` n'est plus expérimental depuis sa version 1.2.0 (`support: validated`), après des téléchargements réels sur le Pixel de test.

## Implémentation, premier lot (2026-11-05)

- **Modules** (ADR 0022) : `downloads` (Téléchargements) et `debrid.megadebrid` (qui requiert `downloads`), tous deux expérimentaux et désactivés par défaut. Réglages : téléchargements simultanés (pris en compte au démarrage) et débit maximal global.
- **Routes livrées** : HTTP direct ; magnet et liens d'hébergeurs via Mega-Debrid. **Pas encore** : client BitTorrent intégré (un magnet en route `direct` est refusé avec `torrents_unavailable`), fichiers `.torrent`, réglages `seeding_*` et `incoming_port_enabled`.
- **Mega-Debrid** : l'API est publique, sur `https://www.mega-debrid.eu/index.php?page=api` (lue le 2026-11-05). L'authentification passe par `connectUser` avec identifiant et mot de passe. Le contrat `debrid/connect` prend donc `login` et `password`. Seul le jeton renvoyé est conservé, chiffré ; le mot de passe ne l'est jamais. Le jeton reste valable « jusqu'à la prochaine connexion ». S'il est refusé, le compte passe en erreur et l'admin le relie. Appels espacés (250 ms) : l'API bannit au-delà de 50 requêtes par seconde ou de 4 échecs de connexion. Les torrents passent par `uploadTorrent` puis `getTorrent` ; le lien `ub_link` est ensuite débridé par `getLink`. La page ne précise pas l'unité de `progress` ni les valeurs de `status` : ce point est à valider sur un vrai compte.
- **Chiffrement au repos** (décision ouverte, tranchée) : la source d'un téléchargement (URL ou magnet, qui peut porter un jeton) est **chiffrée** avec la clé du serveur (`downloads.source_sealed`). Elle n'est jamais renvoyée aux clients ni écrite dans les libellés, sujets ou charges des jobs, qui ne portent que l'identifiant public.
- **Fichiers** : les fichiers en cours sont dans `DATA_DIR/downloads/<id>.part`, hors des bibliothèques, et reprennent par `Range` depuis la taille réelle sur disque. Un contenu HTML est refusé (lien expiré, page d'attente). À la fin, le fichier est importé à la racine du premier dossier en ligne de la bibliothèque (`storage.Import`) : renommage atomique, ou, entre deux volumes, copie vers un `.part` ignoré par le scanner puis renommage. Il n'écrase jamais un fichier existant (« Nom (2).mkv »). Seuls les fichiers vidéo et audio reconnus par le scanner sont importés. Un scan de la source suit et enchaîne l'analyse.
- **Limites (2026-11-06)** : taille maximale par fichier (`max_file_gib`, 200 Gio par défaut), vérifiée sur la taille annoncée puis sur ce qui arrive réellement, le fichier partiel étant alors supprimé (`too_large`). Espace à garder libre (`min_free_gib`, 10 Gio par défaut) sur le disque de `DATA_DIR`, qui porte aussi la base : vérifié au départ, sur la taille annoncée, puis chaque seconde (`disk_full`, fichier partiel gardé pour une reprise). Une réponse compressée est refusée (`compressed_response`), rien n'est décompressé. 100 téléchargements non terminés au plus par compte non admin (`too_many_downloads`). Les fichiers partiels sans téléchargement sont retirés à la vérification du module. Avant l'import, ffprobe lit le type réel du fichier, dans les mêmes conditions qu'une analyse de scan : illisible ou sans image ni son, il reste dans le dossier d'arrivée (`not_media`). Sans ffprobe, seul le nom décide. L'import passe par un lien physique, qui échoue si le nom vient d'être pris, sans jamais écraser ; sur un système de fichiers sans liens, une vérification juste avant le renommage le remplace, avec une fenêtre très courte.
- **Messages d'erreur** : un téléchargement et son job sont lus par leur propriétaire. Ils ne portent que des textes écrits pour lui, jamais d'erreur brute ni de chemin ; le détail va dans les journaux.
- **Droits** : le droit est revérifié quand le téléchargement démarre, puis chaque minute : un droit retiré arrête aussi ce qui était en file (`download_forbidden`), et interdit la reprise. Mettre en pause et supprimer restent possibles. Une route de débridage coupée par l'admin s'applique même si le client la demande (`debrid_route_disabled`). `downloads_allowed` ou rôle admin. **Destination (décision du 2026-11-06)** : voir une bibliothèque ne donne pas le droit d'y ajouter, car le nom d'un fichier décide de ce qu'il devient au catalogue (un film quelconque nommé comme un film pour enfants). L'administrateur ouvre donc chaque bibliothèque aux téléchargements (`accepts_downloads`, fermé par défaut, y compris pour les bibliothèques existantes) ; ailleurs, un compte non admin reçoit `destination_not_allowed`. Fermer une bibliothèque arrête aussi ce qui y était en file. L'administrateur n'est pas concerné. Un compte ne voit que ses téléchargements ; l'admin les voit tous, car les bibliothèques privées (ADR 0018) ne sont pas encore une destination.
