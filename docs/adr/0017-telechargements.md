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

## État réel et quotas des hébergeurs (2026-12-12)

- **La liste de Mega-Debrid ne dit pas l'état réel.** Le 2026-12-12, `getHostersList` donnait « up » à ses 100 entrées, Turbobit compris, alors que le débridage d'un lien Turbobit répondait « Aucun serveur disponible pour cet hébergeur ». L'état montré vient donc des téléchargements du serveur (`GET /downloads/hosters`, `state`) :
  - `announced` : seule la liste le dit en marche ;
  - `working` : le serveur en a reçu des octets depuis moins de 24 heures ;
  - `refused` : au dernier essai, aucun serveur pour lui ; jusqu'à une réussite, ou 12 heures sans nouveau refus ;
  - `down` : la liste elle-même le dit indisponible.
- Un fichier supprimé, un lien invalide ou une panne de Mega-Debrid ne comptent pas contre l'hébergeur. Le module donne la raison du refus (`reason` `host_busy`, depuis la version 1.3.0) ; pour un module plus ancien, le serveur la reconnaît à ses mots.
- **Un hébergeur refusé attend, il ne part pas en direct.** En direct, un lien d'hébergeur de fichiers ne donne que sa page d'attente, refusée comme tout HTML. Le lien reste sur la route `debrid`, est essayé tout de suite, puis après 5 min, 20 min, 1 h, 2 h, 4 h, 8 h et 8 h : une journée, le temps qu'un quota quotidien se libère. La carte dit l'heure du prochain essai (`retry_at`) et permet d'essayer tout de suite. Un hébergeur que la liste dit indisponible (`down`) part toujours en téléchargement normal, comme décidé le 2026-12-10.
- **Quotas** : le module lit la colonne premium de la page publique `index.php?page=hosters`, en anglais ou en français, sur l'hôte déjà permis et sans compte. L'API ne les donne pas. Une cellule illisible, une page changée ou muette (3 secondes au plus) donnent « quota non indiqué », jamais une valeur supposée. Ce jour-là : 5 hébergeurs de fichiers limités (Turbobit 80 Go, Filestore.me 50, Isra.cloud 20, ddownload.com et Uploady 10 par jour), 31 illimités, 16 sans indication.
- **Volume du jour** : les octets que ce serveur a reçus de chaque hébergeur, par jour de son horloge, gardés 7 jours (`debrid_usage`). L'écran dit qu'il ne couvre que ce serveur. `getUserHistory` existe dans l'API, mais sa réponse n'est pas décrite et n'a pas été essayée : rien ne s'appuie dessus.
- **Panne ou quota : on ne sait pas.** Le message de Mega-Debrid ne le dit pas, et la cause du refus du 2026-12-12 à 22:36 n'est pas établie. L'écran le dit tel quel.
- Seul le domaine de l'hébergeur est gardé en clair (`debrid_hosters`, `debrid_usage`, `downloads.hoster`), jamais le lien. Ces constats partent avec le compte relié.

## Connexions acceptées par la source (2026-12-12)

Sur le Pixel, le débit d'un téléchargement Mega-Debrid allait de 0 à 19 Mo/s selon la seconde, alors que la ligne donnait 97 Mo/s au même moment vers un autre serveur. Après un seul refus (403, 429 ou 503), le serveur ne demandait plus qu'un morceau à la fois pour tout le reste du fichier.

- **Ce que dit le journal** : un premier fichier, parti à 22:39:14, n'a été refusé qu'une fois le second lancé (22:40:20) ; un refus chacun, à 22:41:11 et 22:42:18. Un troisième, parti à 22:45:29 à côté des deux autres déjà réduits à une connexion, n'en a eu aucun. La limite semble donc commune aux téléchargements d'un même serveur, quelque part entre 6 et 8. C'est une déduction : ni le code HTTP ni le nombre de connexions n'étaient notés.
- **La limite est apprise par serveur et partagée** (`hostgate.go`). Un refus garde le nombre de requêtes qui passaient. Après une minute sans refus, une de plus est essayée ; si elle est refusée, l'attente double, jusqu'à 16 minutes. Les téléchargements d'un même serveur se partagent la limite, et chacun garde toujours au moins une connexion.
- Un morceau refusé est rendu aux autres connexions, jamais redemandé tout de suite : le défaut corrigé par 0881bf69 ne revient pas. Si tout est refusé, le lien est en cause et le téléchargement échoue après quatre essais. Si un autre téléchargement occupe le même serveur, il attend environ trois minutes avant.
- La première réponse est fermée avant d'ouvrir les connexions : la source en comptait une de trop.
- Le journal donne le code HTTP, le protocole, `Retry-After`, le nombre de requêtes ouvertes et celui gardé, sans l'adresse. La carte dit « La source limite » tant que la limite tient (`source_connections`).

Mesures :

| Essai | Avant | Après |
| --- | --- | --- |
| Un fichier, source à 3 connexions | 15,2 à 15,3 Mio/s | 28,4 à 28,6 Mio/s |
| Un fichier, refus passager | 22,2 Mio/s | 35,4 à 35,8 Mio/s |
| Deux fichiers, source à 6 connexions | 28,7 à 28,8 Mio/s | 62,3 à 63,3 Mio/s |

Conditions : source **simulée** à 20 Mio/s au plus par connexion, fichiers de 320 Mio, portable Ubuntu (Ryzen), trois tours alternés avant puis après. Ces chiffres montrent l'effet de la règle, pas le débit de Mega-Debrid.

**HTTP/2 reste, mais chaque connexion est une vraie connexion (2026-12-13).** En HTTP/2, un client Go fait passer toutes ses demandes vers un serveur par une seule connexion TCP : celles d'un fichier, et celles de tous les fichiers du même serveur. Une seule boucle la lit et la déchiffre, sur un seul cœur. Chaque voie d'un téléchargement a donc son propre client (`outbound.Client.Apart`).

Pixel 6 en Wi-Fi, quatre demandes à la fois sur une archive de cdn.kernel.org, 9 s par essai, alternés, sans lecture ni téléchargement à côté :

| | Une connexion partagée | Quatre connexions HTTP/2 | Quatre connexions HTTP/1.1 |
| --- | --- | --- | --- |
| `nice` 15, comme le serveur | 42, 46 et 100 Mo/s | 110, 120 et 107 Mo/s | 124, 120 et 120 Mo/s |
| priorité normale | 96 Mo/s | 116 Mo/s | |

Depuis la tour en filaire : 112 et 113 Mo/s partagée, 115 et 116 Mo/s à quatre. La mesure du 12, faite depuis la tour seulement, ne montrait pas le défaut.

**Sur Mega-Debrid** (1.4.0-dev.64, sans cette correction, un même hébergeur, 2026-12-13, 9 h 55 à 10 h 03) : deux à trois fichiers ensemble, 57 à 108 Mo/s par tranches de 10 s ; le dernier seul, 25 à 31 Mo/s. Aucune connexion refusée. Reste à mesurer : un fichier seul avec la correction.

## Fichiers `.torrent`, secours et DNS (2026-12-13)

À la demande du propriétaire : des indexeurs ne donnent que des fichiers `.torrent`, sans lien magnet.

- **Un `.torrent` est une source comme un magnet** (`torrent_file`, 700 000 octets au plus), donné par la personne ou trouvé par la recherche. Il est gardé scellé avec le téléchargement : sur un site privé, il contient la clé du compte.
- **Le serveur le nettoie** comme un magnet : il garde le contenu et les trackers publics, et retire les web seeds, les pairs et les adresses locales. L'empreinte ne change pas.
- **Route** : Mega-Debrid si sa route est active, sinon le client (seulement si le torrent n'est pas privé), sinon le module BitTorrent. Si Mega-Debrid refuse un torrent, le module BitTorrent le reprend lorsqu'il est installé et activé. L'adresse IP est alors visible des autres participants, ce que dit la description du module.
- **Un torrent privé ne devient jamais un magnet** : le lien ne dirait pas qu'il est privé, et il serait annoncé à tout le monde. Un module trop ancien pour les fichiers le refuse donc, avec un message clair. Il faut Mega-Debrid 1.4.0 et BitTorrent 1.2.0.
- **L'adresse d'un résultat ne sort pas du serveur** : elle porte souvent la clé de l'administrateur. La page reçoit un `ref` valable une heure, pour ce compte seulement, et le module va chercher le fichier.
- **Adresses de secours** (module de recherche 1.1.0) : deux adresses du même site, au même chemin, qui ne diffèrent que par la fin du domaine sont un indexeur et son secours. Les trackers de secours ont leur propre réglage, gardé secret, et ne sont ajoutés qu'aux torrents du même site.
- **`PROTOFLIX_DNS`** : le serveur, et le module BitTorrent avec lui, interrogent les serveurs DNS choisis par l'administrateur, sans toucher à ceux de la machine. Sans ce réglage, quand un nom public mène à la machine elle-même, le module le dit au lieu de « host refused ». Rien n'est changé d'office.

Essai du 2026-12-13 dans un conteneur (Docker de la tour, serveur et modules de ce jour) : le DNS de la box répond 127.0.0.1 pour un indexeur réel, et le module le dit ; avec `1.1.1.1`, le même indexeur répond et refuse une fausse clé. Le torrent libre Sintel (129 Mo), envoyé en fichier puis trouvé par un faux indexeur à clé, arrive en moins d'une minute par le module BitTorrent ; la clé n'apparaît ni dans la réponse de recherche, ni dans le journal. Le même torrent lancé deux fois à la fois se gêne, puis aboutit. 

Essai du même jour sur le Pixel 6, avec le vrai Mega-Debrid (module 1.4.0) : le `.torrent` public Sintel est accepté en fichier et récupéré. Un torrent privé réel de 7,6 Go, annoncé avec 345 sources par son indexeur, est accepté lui aussi (même empreinte, marqué privé, ses deux trackers présents), mais `getTorrent` répond 0 pair, 0 octet/s et 0 % pendant plus de 5 minutes. Rien ne dit si c'est le site ou Mega-Debrid qui refuse l'autre. D'où, dans `cache` : sans pair, sans débit et sans progrès pendant 10 minutes, `debrid_no_source`, c'est-à-dire le module BitTorrent s'il est là, sinon un message et un abandon après 24 heures. `uploadTorrent` donne la taille dans une autre unité (« 7 » pour 7,6 Go) : seule celle de `getTorrent`, en octets, compte.

**Recherche par pages** (module 1.2.0) : l'indexeur ne rendait que ses 25 premiers résultats, faute de `limit`. Le module en demande 100 par page et par indexeur, avec `offset`, et redemande ce qui manque à un indexeur qui en rend moins à la fois. Le serveur classe la fiabilité sur les sources seules : 0, moins de 5, moins de 20, 20 et plus ; un indexeur qui ne les compte pas donne « inconnu », pas « aucune source ». Les filtres lisent le nom, dans le navigateur.

### Relecture avant la 1.4.0 (2026-12-13)

- Le relais vers BitTorrent ne se fait que si Mega-Debrid refuse le torrent (`debrid_refused`, `module_too_old`), ou si l'administrateur a délié le compte ou coupé le module. Une session expirée ou un abonnement fini arrête le téléchargement : la promesse « pas de réseau P2P » ne tombe pas à cause d'un compte.
- La première demande d'un téléchargement refusée en 403, 429 ou 503 pendant qu'un autre occupe le même serveur est redemandée (11 fois, de plus en plus espacées), puis réessayée par la file. Seule, une réponse 403 veut toujours dire « lien mort ».
- « Essayer maintenant » ajoute un essai au lieu d'en prendre un sur les huit de la journée, et « Tout reprendre » laisse leur heure à ceux qui attendent leur hébergeur.

## Implémentation, premier lot (2026-11-05)

- **Modules** (ADR 0022) : `downloads` (Téléchargements) et `debrid.megadebrid` (qui requiert `downloads`), tous deux expérimentaux et désactivés par défaut. Réglages : téléchargements simultanés (pris en compte au démarrage) et débit maximal global.
- **Routes livrées** : HTTP direct ; magnet et liens d'hébergeurs via Mega-Debrid. **Pas encore** : client BitTorrent intégré (un magnet en route `direct` est refusé avec `torrents_unavailable`), fichiers `.torrent`, réglages `seeding_*` et `incoming_port_enabled`.
- **Mega-Debrid** : l'API est publique, sur `https://www.mega-debrid.eu/index.php?page=api` (lue le 2026-11-05). L'authentification passe par `connectUser` avec identifiant et mot de passe. Le contrat `debrid/connect` prend donc `login` et `password`. Seul le jeton renvoyé est conservé, chiffré ; le mot de passe ne l'est jamais. Le jeton reste valable « jusqu'à la prochaine connexion ». S'il est refusé, le compte passe en erreur et l'admin le relie. Appels espacés (250 ms) : l'API bannit au-delà de 50 requêtes par seconde ou de 4 échecs de connexion. Les torrents passent par `uploadTorrent` puis `getTorrent` ; le lien `ub_link` est ensuite débridé par `getLink`. La page ne précise pas l'unité de `progress` ni les valeurs de `status` : ce point est à valider sur un vrai compte.
- **Chiffrement au repos** (décision ouverte, tranchée) : la source d'un téléchargement (URL ou magnet, qui peut porter un jeton) est **chiffrée** avec la clé du serveur (`downloads.source_sealed`). Elle n'est jamais renvoyée aux clients ni écrite dans les libellés, sujets ou charges des jobs, qui ne portent que l'identifiant public.
- **Fichiers** : les fichiers en cours sont dans `DATA_DIR/downloads/<id>.part`, hors des bibliothèques, et reprennent par `Range` depuis la taille réelle sur disque. Un contenu HTML est refusé (lien expiré, page d'attente). À la fin, le fichier est importé à la racine du premier dossier en ligne de la bibliothèque (`storage.Import`) : renommage atomique, ou, entre deux volumes, copie vers un `.part` ignoré par le scanner puis renommage. Il n'écrase jamais un fichier existant (« Nom (2).mkv »). Seuls les fichiers vidéo et audio reconnus par le scanner sont importés. Un scan de la source suit et enchaîne l'analyse.
- **Limites (2026-11-06)** : taille maximale par fichier (`max_file_gib`, 200 Gio par défaut), vérifiée sur la taille annoncée puis sur ce qui arrive réellement, le fichier partiel étant alors supprimé (`too_large`). Espace à garder libre (`min_free_gib`, 10 Gio par défaut) sur le disque de `DATA_DIR`, qui porte aussi la base : vérifié au départ, sur la taille annoncée, puis chaque seconde (`disk_full`, fichier partiel gardé pour une reprise). Une réponse compressée est refusée (`compressed_response`), rien n'est décompressé. 100 téléchargements non terminés au plus par compte non admin (`too_many_downloads`). Les fichiers partiels sans téléchargement sont retirés à la vérification du module. Avant l'import, ffprobe lit le type réel du fichier, dans les mêmes conditions qu'une analyse de scan : illisible ou sans image ni son, il reste dans le dossier d'arrivée (`not_media`). Sans ffprobe, seul le nom décide. L'import passe par un lien physique, qui échoue si le nom vient d'être pris, sans jamais écraser ; sur un système de fichiers sans liens, une vérification juste avant le renommage le remplace, avec une fenêtre très courte.
- **Messages d'erreur** : un téléchargement et son job sont lus par leur propriétaire. Ils ne portent que des textes écrits pour lui, jamais d'erreur brute ni de chemin ; le détail va dans les journaux.
- **Droits** : le droit est revérifié quand le téléchargement démarre, puis chaque minute : un droit retiré arrête aussi ce qui était en file (`download_forbidden`), et interdit la reprise. Mettre en pause et supprimer restent possibles. Une route de débridage coupée par l'admin s'applique même si le client la demande (`debrid_route_disabled`). `downloads_allowed` ou rôle admin. **Destination (décision du 2026-11-06)** : voir une bibliothèque ne donne pas le droit d'y ajouter, car le nom d'un fichier décide de ce qu'il devient au catalogue (un film quelconque nommé comme un film pour enfants). L'administrateur ouvre donc chaque bibliothèque aux téléchargements (`accepts_downloads`, fermé par défaut, y compris pour les bibliothèques existantes) ; ailleurs, un compte non admin reçoit `destination_not_allowed`. Fermer une bibliothèque arrête aussi ce qui y était en file. L'administrateur n'est pas concerné. Un compte ne voit que ses téléchargements ; l'admin les voit tous, car les bibliothèques privées (ADR 0018) ne sont pas encore une destination.

### Collections de films (2026-12-13)

Une archive ou un torrent qui contient plusieurs films est rangé fichier par fichier, chacun dans « Titre (Année)/ ». Les noms de dossier ou de release qui annoncent un ensemble de films (collection, saga, trilogie…) suffisent à dire « film » pour un fichier sans année : la question « Film ou série ? » ne bloque plus tout l'ensemble. « Intégrale » et « coffret » ne suffisent pas, parce qu'ils se disent autant d'une série ; la question est alors posée une fois pour tout. Un dossier de saison n'est jamais un film. Dans un ensemble, le numéro d'ordre ou l'année placés avant le titre ne font pas partie du titre. Les bonus, extraits et bandes-annonces sont écartés des torrents comme ils l'étaient des archives, sauf s'ils sont seuls.

### Route choisie (2026-12-13)

À l'ajout d'un torrent, la personne peut nommer sa route : Mega-Debrid, module BitTorrent ou client. Sans choix, le serveur garde son ordre, et BitTorrent prend le relais de Mega-Debrid s'il est installé. Une route nommée est enregistrée (`route_chosen`) et rien ne la change : choisir Mega-Debrid garde l'adresse IP hors du réseau P2P, même en cas d'échec.
