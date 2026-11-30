# Étude : tout module refaisable en graphe, sans perdre la sécurité

Étude du 2026-11-08, à la demande de l'utilisateur : « il faut que tout puisse être refait. Même le module de téléchargements, ou Mega-Debrid par exemple ». Elle part d'une lecture complète des modules en Go, du moteur des graphes et du confinement. Les faits ci-dessous viennent du code (chemins relatifs à `server/`).

## La réponse courte

Oui, presque tout peut être refait en graphe, à une condition : **le graphe décide, le serveur exécute**. Un module se compose de deux parties :
- **la politique**, ce que le module décide : quoi demander à un service, comment lire sa réponse, quelle route prendre, quel fichier garder, quelle chaîne associer à quel guide ;
- **le mécanisme**, ce qui touche aux octets, au disque et aux droits : télécharger un fichier de 40 Go en reprise, le copier dans une bibliothèque, lancer FFmpeg, écrire la base.

Aujourd'hui déjà, les modules Go séparés ne font que de la politique : c'est le serveur qui copie les fichiers, vérifie qu'ils sont des médias et les place (`internal/downloads/client.go:261-430`). Pour tout refaire en graphe, il faut donc :
1. que le moteur sache **répondre aux mêmes demandes** que les modules Go (les « rôles » : recherche, débridage, transfert, sous-titres, métadonnées, TV) ;
2. que les **mécanismes du serveur** deviennent des **services** qu'un graphe appelle par des cartes, chacun gardé par une capacité que l'administrateur accepte et par les contrôles que le serveur fait déjà.

Une seule exception est proposée : **les mises à jour du serveur** (expliqué plus bas).

## Ce que demande chaque module

| Module | Ce qu'il fait | Ce qui manque au moteur | Faisable |
|---|---|---|---|
| **Torznab** (`modules/torznab`, 197 lignes) | Recherche dans des indexeurs Torznab | Le rôle « recherche » (`search.query`) ; trier et dédoublonner une liste ; interroger plusieurs indexeurs | Oui, facilement |
| **Mega-Debrid** (`internal/debrid/megadebrid`, 248) | Débride liens et torrents | Le rôle « débridage » (4 demandes : se connecter, débrider, envoyer un torrent, suivre) | Oui ; le serveur garde déjà le jeton et télécharge le lien |
| **Transmission** (197) | Confie les magnets à un Transmission à soi | Le rôle « transfert » (`transfer.add/status`) ; une **mémoire de session** (l'identifiant de session, refait sur 409) | Oui ; le serveur copie déjà les fichiers |
| **qBittorrent** (224) | Pareil, avec qBittorrent | Pareil, plus des cookies de session | Oui |
| **OpenSubtitles** (481) | Cherche et récupère des sous-titres | Le rôle « sous-titres » ; un **jeton de connexion gardé scellé** ; **attendre et réessayer** (429, `Retry-After`) ; la clé d'application, compilée aujourd'hui | Oui |
| **TMDB** (`internal/metadata/tmdb`, 748) | Fiches de films et séries | Le rôle « métadonnées » (chercher, détailler, saisons, images) ; un rythme de 250 ms entre deux appels. L'appariement reste dans le catalogue (`catalog/match.go`) | Oui |
| **MusicBrainz** (225) | Pochettes et années d'albums | Le rôle « source musicale » ; 1,1 s entre deux appels | Oui |
| **Téléchargements** (`internal/downloads`, 3 300) | Ajouter un lien ou un magnet, le récupérer, le placer | Des **services** : télécharger une adresse en reprise, placer un fichier dans une bibliothèque, vérifier un média, demander une analyse. La politique (route directe, débrideur ou client, liste d'hébergeurs, nom du fichier, choix des fichiers d'un torrent, messages) passe dans le graphe | Oui, en séparant politique et mécanisme |
| **TV Freebox** (`internal/livetv`, 5 150 avec IPTV) | Chaînes, guide, enregistrements de la box | Le rôle « source de TV » (liste des chaînes, guide, adresse d'un flux) ; un **service de diffusion** (le hub FFmpeg reste au serveur) ; une carte **HMAC-SHA1** pour la connexion à la box ; le jeton d'application scellé | Oui, la diffusion restant un service |
| **TV IPTV** | Listes M3U et guides XMLTV | Le même rôle, une analyse M3U et XMLTV (le XML existe déjà) | Oui |
| **BitTorrent intégré** (`modules/torrent`, 410 + bibliothèque anacrolix) | Le protocole pair-à-pair lui-même | Des sockets brutes, refusées au moteur, et c'est voulu : un graphe ne parlera jamais TCP/UDP directement | **La politique oui, le protocole non** : le moteur BitTorrent devient un service officiel ; le graphe décide quels fichiers garder, les limites, le réseau local |
| **Mises à jour** (`internal/updates`, 1 434) | Vérifie les signatures du serveur et le remplace | — | **Non, proposé comme exception** : c'est la racine de confiance |

### Pourquoi les mises à jour restent en Go

Ce module vérifie la signature de la nouvelle version du serveur, puis demande à un service privilégié (root) de remplacer le binaire et la base (`cmd/protoflix/update.go`, `internal/updates/apply.go`). Un graphe capable de le refaire pourrait remplacer le serveur lui-même : plus aucune garantie ne tiendrait. Sa politique (avertir ou installer seul, la fenêtre horaire) est déjà réglable. Le module reste lisible et documenté, mais il n'est pas refaisable.

## Les trois ajouts au moteur

### 1. Les rôles : répondre aux demandes du serveur

Aujourd'hui, un graphe ne répond qu'à l'affichage d'un écran, à une action d'écran, à la vérification et au changement des réglages (`blueprint/catalog.go:27-76`). Chaque rôle ajoute des **points de départ** et une **carte de réponse**, comme « Donner les valeurs de l'écran » :

- **Recherche** : « À une recherche » (texte cherché) → « Rendre des résultats » (titre, taille, sources, magnet).
- **Débridage** : « À une connexion au débrideur », « À un lien à débrider », « À un torrent envoyé », « Au suivi d'un torrent » → leurs réponses.
- **Transfert** : « À un ajout » et « Au suivi d'un transfert » → l'état (taille, progression, fini, fichiers).
- **Sous-titres** : « À une recherche de sous-titres » (titre, année, IMDb, saison, épisode, langues, empreinte du fichier) → la liste ; « À un sous-titre demandé » → son adresse (le serveur le récupère et le vérifie).
- **Métadonnées** : « À une recherche de titre », « Au détail d'un titre », « À une saison » → les fiches ; les images sont données par adresse.
- **Source de TV** : « À la liste des chaînes », « Au guide », « À un flux demandé » → l'adresse du flux et son format.

Le serveur garde ses adaptateurs actuels (`internal/debrid/remote`, `internal/transfer`, `internal/indexsearch`, `internal/subtitles/wire.go`) : il envoie la même demande à un module Go ou à un module décrit, et **vérifie la réponse de la même façon**. Ces vérifications existent déjà : tailles plafonnées, magnets valides, liens http(s) seulement, 100 résultats au plus (`indexsearch.go:62-92`, `transfer.go:74-114`, `remote.go:83-88`). Le lien entre un module et son rôle, aujourd'hui écrit en dur par identifiant (`app/metadata.go:215-233`), devient une déclaration du manifeste, déduite des cartes du graphe.

### 2. Les services : ce que seul le serveur fait

Chaque service est une carte qui demande au serveur de faire quelque chose, avec ses contrôles à lui :

| Service | Ce que fait le serveur | Ce qu'il contrôle (déjà aujourd'hui) |
|---|---|---|
| **Télécharger une adresse** | Une tâche `downloads.fetch` : reprise, limite de débit, reprise après coupure | Adresses publiques seulement, taille maximale, place disque, droits du compte vérifiés chaque minute (`downloads.go:202-206`, `fetch.go:365-521`) |
| **Placer dans une bibliothèque** | `storage.Import` : lien dur ou copie, jamais d'écrasement | La bibliothèque est en ligne, le compte y a droit, le quota de l'espace privé, nom nettoyé (`fetch.go:612-650`, `storage/importfile.go`) |
| **Vérifier un média** | ffprobe | Le fichier est bien un média (`fetch.go:280-304`) |
| **Récupérer depuis un client** | Copier depuis le dossier local du client | `os.Root` : aucun chemin ne sort du dossier, taille annoncée, fichier régulier (`client.go:334-433`) |
| **Diffuser un flux** | Le hub FFmpeg (HLS) | Schémas permis, nombre de flux, réseau local seulement pour la box (`livetv/hub.go`) |
| **Pair-à-pair** | Le moteur BitTorrent officiel | Adresses privées refusées, débit, pas d'envoi par défaut (`modules/torrent/engine.go`) |

Le graphe ne touche jamais un fichier. Il demande, et le serveur fait ou refuse.

### 3. Les petites cartes qui manquent

- **Une mémoire de session** : une valeur gardée entre deux appels, perdue au redémarrage (le jeton de Transmission, les cookies de qBittorrent, le jeton d'OpenSubtitles).
- **Un secret gardé** : une valeur scellée par le serveur, comme les réglages secrets aujourd'hui (secretbox). Aujourd'hui, un secret ne peut pas être gardé (`types.go:92-104`).
- **Attendre** (250 ms à 3 s), et **réessayer après** une réponse 429 en lisant `Retry-After`.
- **HMAC-SHA1 et SHA-256**, pour la connexion à la Freebox et les empreintes.
- **Trier une liste par champ** et **dédoublonner par champ** (Torznab).
- **Des appels en parallèle** (4 au plus, la limite du courtier) : utile pour Torznab, mais pas obligatoire (une boucle reste dans le budget).

Chaque rôle a son propre budget : 45 s pour une recherche ou des sous-titres, 60 s pour un appel de débridage ou de transfert, comme les adaptateurs aujourd'hui. Ce n'est pas les 1,8 s d'un écran.

## Ce que la sécurité doit gagner d'abord

La lecture du moteur et du confinement relève des failles réelles. Il faut les corriger **avant** d'ouvrir des capacités plus fortes.

1. **Épuiser la mémoire.** « Assembler des textes » et « Écrire en JSON » ne vérifient la taille du résultat qu'après l'avoir construit (`engine/pure.go:110-124, 1027-1041`), et une liste compte 16 octets par élément quoi qu'elle contienne (`engine.go:327-331`). Un graphe de quelques cartes peut ainsi demander des dizaines de Go. Le moteur n'a aucune limite de mémoire (`MemoryMax` est encore à faire, ADR 0024). Et les essais de la relecture tournent **dans** le processus de `pfsubmit` (sur le serveur OVH) et de `pfrepo` (sur la machine qui signe). **Correctif** :
   - vérifier la taille avant de construire ;
   - compter les octets réels des listes ;
   - une limite de mémoire pour le moteur ;
   - les essais de relecture dans un sous-processus plafonné.
2. **Un secret peut partir vers n'importe quel hôte déclaré.** Le contrôle limite un secret aux en-têtes et au corps d'une requête, pas au destinataire. **Correctif** : chaque secret est lié aux hôtes où il peut aller, et l'administrateur le voit (« votre mot de passe OpenSubtitles va à api.opensubtitles.com »).
3. **Les données de visionnage peuvent sortir sans le dire.** L'œuvre regardée, la position, les réponses d'un formulaire et les données gardées par personne peuvent partir vers un hôte déclaré sans qu'aucune capacité ne le signale. **Correctif** : le contrôle du graphe déduit « envoie des données de visionnage à … », affiché à l'installation.
4. **Une adresse réglée peut viser le réseau local.** Une adresse choisie par l'administrateur (`network_configured`) peut être `http://127.0.0.1`, un routeur ou `169.254.169.254`, et le module écrit lui-même le libellé du réglage. **Correctif** :
   - les adresses de métadonnées du cloud et le port du serveur lui-même toujours refusés ;
   - le réseau local permis seulement si l'administrateur coche « sur mon réseau local », avec un avertissement.
5. **L'administrateur ne voit que le réseau.** Tout le reste de l'analyse (secrets lus, données gardées, écrans, minuteries) est calculé mais jamais montré (`Definition.Analysis()`), et une mise à jour qui ajoute des données gardées ou des secrets ne redemande rien (`store.go:729-736`). **Correctif** : tout ce que le module fait est montré à l'installation, et toute capacité nouvelle redemande l'accord.
6. **La catégorie se déclare.** L'avertissement des modules d'acquisition dépend de la catégorie choisie par l'auteur. **Correctif** : la catégorie est déduite des rôles.

## Les capacités, par niveau

Chaque nouvelle liberté a sa capacité, déduite du graphe (jamais déclarée à la main) et montrée à l'installation avec ce qu'elle permet.

| Niveau | Capacités | Ce que voit l'administrateur |
|---|---|---|
| **Courant** | Écrans ; Internet vers des hôtes écrits ; données gardées ; minuteries ; rôles de recherche, de sous-titres, de métadonnées | La liste, comme aujourd'hui |
| **Sensible** | Secrets (avec leurs hôtes) ; données de visionnage envoyées ; adresse réglée sur le réseau local | Une ligne en évidence pour chacune |
| **Fort** | Placer dans une bibliothèque ; télécharger des fichiers ; rôles de débridage et de transfert ; pair-à-pair ; diffuser un flux | Un écran d'accord à part, comme pour un module non officiel aujourd'hui |

Pour un module de la communauté, le niveau fort est relu par l'éditeur du dépôt avant signature (ADR 0039). Un module qui n'est publié dans aucun dépôt reste installable par l'administrateur, après un accord explicite.

## L'ordre proposé

Chaque module refait arrive avec **son test d'équivalence**, comme la « Tour des écrans » face au module Go de démonstration (`modules/exemple_surfaces/graph_test.go`) : à mêmes demandes, mêmes réponses.

1. **Sécurité d'abord** : les six corrections ci-dessus. C'est le préalable.
2. **Les rôles dans le moteur, avec Torznab** : le plus simple, il valide le mécanisme.
3. **Mega-Debrid, Transmission, qBittorrent** : débridage et transfert, la mémoire de session.
4. **OpenSubtitles** : le secret gardé, attendre et réessayer.
5. **TMDB et MusicBrainz** : le rôle métadonnées.
6. **Téléchargements** : les services « télécharger », « placer », « vérifier », puis le module refait en graphe qui les orchestre.
7. **TV Freebox et IPTV** : la source de TV et le service de diffusion.
8. **BitTorrent** : le moteur pair-à-pair en service officiel, et sa politique en graphe.

Le moteur publié dans le dépôt officiel devra suivre chaque étape. Sa publication attend l'accord de l'utilisateur.

## Questions pour l'utilisateur

- **Les mises à jour du serveur** restent-elles l'exception, non refaisable ?
- **Les modules de la communauté** peuvent-ils demander le niveau fort (placer dans une bibliothèque, télécharger), après relecture par l'éditeur du dépôt ? Ou bien ce niveau est-il réservé aux modules officiels ?
- **L'ordre** : la sécurité d'abord, puis Torznab, est-ce le bon départ ?
