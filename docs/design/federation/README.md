# Liens entre serveurs ProtoFlix : étude

28 novembre 2026. L'étude qui mène à l'[ADR 0050](../../adr/0050-liens-entre-serveurs.md). Les choix marqués **à valider** ont été tranchés par l'utilisateur le même jour (voir l'ADR) ; le plus important : les fiches reçues sont **copiées dans le catalogue** de B dès le lot 1 (§2), et non lues en direct.

## Ce qu'on veut

- Depuis son ProtoFlix, un utilisateur partage — ou non — certaines bibliothèques ou certains titres avec un autre ProtoFlix, à qui il a donné **de quoi se lier**. L'autre ProtoFlix en profite chez lui : il voit, il lit.
- **Aucun lien par défaut.** Un lien naît seulement entre deux utilisateurs, explicitement, des deux côtés.
- **Pas de limite** au nombre de liens d'un serveur.
- **Copier** un titre d'un serveur à l'autre, seulement si le serveur qui le détient l'a permis.
- Aucune clé, aucun secret dans une URL ni dans un journal.

Vocabulaire de l'étude : **A** détient le titre et le partage ; **B** le reçoit. Un même lien sert dans les deux sens : B peut partager avec A sur le même lien, avec ses propres permissions.

## Ce que le serveur a déjà

| Déjà là | Où | Ce qu'on en tire |
|---|---|---|
| Clé d'installation Ed25519, créée au premier lancement | `notify.LoadOrCreateInstallKey` (ADR 0034) | L'identité du serveur : sa clé publique, rien d'autre à créer |
| Requêtes signées `protoflix-relay-v1\n<heure>\n<corps>`, ±5 min, une seule fois | relais push (ADR 0034) | Le même schéma pour les requêtes entre serveurs |
| Droits par compte : bibliothèques, âge, accès distant, qualité à distance | `identity.Policy` | Un compte ne partage que ce qu'il voit ; l'âge de B s'applique aux titres reçus |
| Décision de lecture (direct, remux, transcodage) d'après les capacités du client | `playback` | A décide pour le client de B, comme pour un client à lui |
| Téléchargements à sources multiples, fin commune (ffprobe, rangement) | `downloads` (ADR 0017, 0036, 0047) | Une copie est un téléchargement de source `federation` |
| SHA-256 de chaque fichier | gardien (ADR 0032) | B vérifie une copie de bout en bout |
| Adresse publique du serveur (réglage de l'Accueil des proches) | `welcome` (ADR 0040) | L'adresse que l'invitation donne |
| Liste des réseaux locaux | `Options.LocalNetworks` | HTTP simple permis seulement en local |

Le serveur ne fait pas TLS lui-même : l'accès distant passe aujourd'hui par un mandataire (Caddy, nginx, Tailscale…) ou par le réseau local.

## 1. Confiance et authentification

### L'identité d'un serveur, c'est sa clé

Chaque serveur est connu par sa **clé publique Ed25519** (la clé d'installation). Son empreinte (SHA-256, 32 premiers bits affichés en quatre groupes) se lit dans l'administration, pour comparer de vive voix si on le souhaite. Pas d'autorité, pas de compte central : deux serveurs se font confiance parce que leurs utilisateurs l'ont décidé.

### L'invitation

1. Sur A, Alice ouvre **Liens → Inviter un serveur**. A crée une invitation : un **secret** de 32 octets tirés au hasard, valable **7 jours, une seule fois**, attaché au compte d'Alice. A n'en garde que le SHA-256.
2. A montre une fois un **message prêt à envoyer**, qui contient le code d'invitation :

   ```
   pfl1.<base64url de : 2 | SHA-256 de la clé de A (16 premiers octets) | secret (16) | invitation (16) | adresses>
   ```

   Environ 85 caractères avec une adresse. Il porte tout ce qu'il faut pour joindre A et s'assurer que c'est bien A : la clé elle-même arrive dans la réponse signée à la poignée de main, et B vérifie qu'elle a l'empreinte du code avant de l'épingler. Alice envoie le message à Bruno comme elle veut ; Bruno colle **le message entier** (le code y est trouvé, même coupé sur deux lignes).
   Avant même de créer le code, la page dit si le serveur est **joignable depuis Internet** : ses adresses sont classées (réseau local, VPN de type Tailscale en 100.64/10, ou publiques) et une adresse publique est essayée par le serveur lui-même (`GET /peer/hello`, qui ne dit que l'empreinte). Seulement locale : la page explique qu'il faut une adresse publique ou un VPN commun, avec un lien vers son réglage. Côté B, un code qui n'a que des adresses locales injoignables donne `peer_local_only`, pas un simple « ne répond pas ».
3. Sur B, Bruno colle le code dans **Liens → Accepter une invitation**. B contacte A : `POST /api/v1/federation/peer/handshake`, avec dans le **corps** (jamais l'URL) le secret, la clé publique de B, son nom, ses adresses, et la signature de tout cela par la clé de B.
4. A vérifie le secret (une fois, puis il ne vaut plus rien), enregistre la clé de B, et répond signé par sa clé ; B vérifie que la clé de A est celle de l'empreinte du code. **Chaque côté a épinglé la clé de l'autre.**
5. Le lien existe, **sans rien de partagé** : Alice choisit ensuite ce qu'elle partage, Bruno ce qu'il partage en retour.

Un code volé ne sert qu'une fois, pendant 7 jours au plus, et Alice voit dans sa liste qu'il a servi (« utilisée par *Serveur de Bruno* le… »), et peut défaire le lien.

### Les requêtes entre serveurs

Après la poignée de main, **aucun secret partagé** : chaque requête de B vers A est signée par la clé de B.

```
Protoflix-Peer: <empreinte de B>
Protoflix-Date: <heure Unix>
Protoflix-Nonce: <16 octets, base64url>
Protoflix-Signature: <Ed25519 de "protoflix-peer-v1\n" méthode "\n" chemin?requête "\n" date "\n" nonce "\n" SHA-256(corps)>
```

- ±5 minutes, chaque nonce une seule fois (gardé en mémoire 10 minutes) : pas de rejeu.
- La signature ne vaut que pour cette requête : la voir dans un journal ne permet rien d'autre.
- A répond avec `Protoflix-Signature` : Ed25519 de `"protoflix-peer-answer-v2
" <Protoflix-Signature de la requête> "
" SHA-256(corps)`, pour le JSON, les refus et le `101` du tunnel. B sait que la réponse vient de A et répond à **sa** requête, même derrière un mandataire. Les octets d'un média ne sont pas signés (le transport s'en charge, §5).
- Rien d'une requête signée n'est un secret ; rien n'est donc à masquer dans les journaux. La règle du dépôt reste : pas de corps dans les journaux.

**Pourquoi pas un jeton porteur** échangé à la poignée de main : plus simple, mais c'est un secret durable qui finit un jour dans un journal de mandataire ou une capture. La signature coûte ~50 µs par requête ; une lecture HLS fait une requête par segment de 6 s : négligeable.

### Les comptes

- Un lien appartient, de chaque côté, à **un compte** : celui qui a invité (Alice sur A), celui qui a accepté (Bruno sur B). Le lien est entre utilisateurs, comme demandé.
- **Qui peut créer un lien** : un droit nouveau du compte, `federation_allowed`, éteint par défaut, allumé pour les administrateurs (**à valider**). Partager une bibliothèque du serveur avec l'extérieur engage le serveur : un enfant ne doit pas pouvoir le faire.
- Un compte ne partage que **ce qu'il voit** (ses bibliothèques, sous sa limite d'âge). Si l'administrateur lui retire une bibliothèque, ce qu'il en partageait cesse d'être partagé, au même instant.
- La bibliothèque privée d'un compte (ADR 0018) peut se partager : c'est la sienne.
- **Qui voit chez B** (**à valider**) : par défaut le seul compte de Bruno. Bruno peut ouvrir le lien à d'autres comptes de B, dans leurs propres droits (âge, accès distant).
- L'administrateur de chaque serveur voit tous les liens du serveur et peut en suspendre ou en défaire un.

## 2. Ce qui est partagé

| | Lot 1 | Plus tard |
|---|---|---|
| Métadonnées (titres, résumés, distribution, saisons, épisodes) | lues en direct chez A, à travers B | copie dans le catalogue de B, pour la recherche et l'accueil |
| Images (affiches, fonds) | à travers B, en cache chez B | — |
| Sous-titres | ceux du fichier et ceux à côté | ceux téléchargés par A |
| Lecture | oui | — |
| Progression, « déjà vu » | chez B, au compte de Bruno | — |
| Copie | si A l'a permise | — |
| Télévision en direct, photos, musique | non | musique si demandé |

**Choix retenu : copie dans le catalogue de B.** B lit le catalogue partagé (`GET /peer/catalog`) à la création du lien, quand A le prévient d'un changement de partage, toutes les 15 minutes et sur « Actualiser », et l'écrit dans son catalogue : chaque bibliothèque partagée devient une **bibliothèque liée** (une ligne de `libraries` et une source `federation:<lien>:<bibliothèque>`) que ni la liste des bibliothèques, ni le scan, ni la sonde des disques, ni le gardien ne voient. Fiches, saisons, épisodes, identifiants et analyse technique des fichiers sont copiés ; les images restent chez A et passent par le cache d'images de B. Les titres de A sont donc dans la recherche, l'accueil, les filtres et « Reprendre » de B. Ce que A cesse de partager part de B à la lecture suivante, et A refuse aussitôt de le servir.

*Option écartée* : lire en direct chez A à chaque page de B (toujours à jour, rien de stocké, mais ni recherche ni accueil).

## 3. Lire un titre de A depuis B

```
client de B ──jeton de lecture de B──▶ B ──requêtes signées──▶ A (décide, transcode, sert)
```

- Le client de Bruno parle **à B seulement**, avec ses moyens habituels. B demande à A une session de lecture pour ce client, en passant ses capacités (`playback` de A décide : direct, remux, transcodage), puis **relaie** la liste HLS, les segments, le fichier en direct (avec `Range`) et les sous-titres.
- Les URL du client restent celles de B (`/api/v1/media/s/<jeton de B>/…`, ADR 0009) ; aucune adresse ni aucun jeton de A n'arrive au client. Le client n'a besoin d'aucune mise à jour.
- La session chez A porte l'empreinte de B : une autre clé ne peut pas la lire. Son identifiant n'est pas un secret.
- **Transcodage chez A** (**à valider**). C'est A qui a le fichier : transcoder chez B voudrait lire tout le fichier à travers le réseau, au débit du fichier. A fixe par lien un nombre de lectures simultanées (2 par défaut) et peut interdire le transcodage (« lecture directe seulement ») : sa machine, ses règles. Depuis le 11 décembre 2026, si A refuse de convertir ou le ferait mal, B convertit lui-même en lisant le fichier ([conversion-chez-celui-qui-recoit.md](conversion-chez-celui-qui-recoit.md)).
- Coût : chaque octet passe par B. Quand les clients de Bruno sont chez lui (le cas courant), c'est le chemin le plus court. Un client de Bruno en voyage paie deux trajets ; la lecture directe de A vers ce client demanderait de donner au client une adresse et un jeton de A : exclu au lot 1.
- Le débit de A vers B est plafonné par lien (réglage, sans plafond par défaut), en plus de la qualité maximale à distance du compte de Bruno chez B.

## 4. Permissions

Trois niveaux, chacun comprenant le précédent :

| Niveau | Bruno peut |
|---|---|
| **Voir** | parcourir les titres et leurs fiches |
| **Lire** | les regarder |
| **Copier** | en faire une copie sur son serveur |

- Une permission se pose **par bibliothèque** ou **par titre** (un film, une série entière). Une permission sur un titre l'emporte sur celle de sa bibliothèque, dans les deux sens : on peut partager une bibliothèque en « Lire » et un film en « Copier », ou une bibliothèque en « Copier » et un film en « Aucun ».
- **Aucune** permission n'est posée à la création du lien : rien n'est partagé tant qu'Alice ne l'a pas choisi.
- A vérifie **à chaque requête**, rien n'est porté par un jeton : un partage retiré l'est à la requête suivante, segment HLS compris.
- La limite d'âge de Bruno **chez B** s'applique aussi aux titres de A (A envoie la classification).
- Copier demande un mot de confirmation à Alice quand elle le permet : « Une copie reste chez l'autre serveur, même si vous arrêtez le partage. »

## 5. Copier un titre

1. Bruno voit **Copier sur mon serveur** sur un titre que A permet de copier, et choisit une bibliothèque de B (ou « Automatique », ADR 0036).
2. B demande à A le **manifeste** : `POST /peer/copies` avec le titre. A revérifie la permission et répond la liste des fichiers (nom, taille, SHA-256, sous-titres à côté), ou **403 `federation_copy_denied`**.
3. B crée une **copie**, suivie dans la page du lien (pas dans la file des téléchargements : la table `downloads` n'est pas reconstruite pour une source de plus) ; les octets arrivent par `GET /peer/copies/{titre}/files/{n}` avec `Range` (reprise après coupure), dans le `.protoflix` de la bibliothèque (ADR 0047).
4. À la fin : SHA-256 comparé (quand le gardien de A l'a calculé), fichiers rangés en `Titre (Année)/` ou `Série/Saison NN/`, jamais par-dessus un fichier présent, puis scan de la source : l'identification habituelle de B s'en charge.
5. A revérifie la permission à chaque morceau : un partage retiré arrête la copie.

Une série entière se copie comme un tout (un téléchargement, plusieurs fichiers) ; une saison seule plus tard.

Une copie compte dans les lectures simultanées du lien (une copie = une lecture) et dans son plafond de débit.

## 6. Révocation

- **Défaire le lien**, d'un côté ou de l'autre : le serveur oublie la clé de l'autre **tout de suite** (toute requête est refusée) et l'en avertit par une requête signée, pour qu'il le montre (« Alice a défait le lien »). L'avertissement peut échouer : l'autre le saura à sa requête suivante (401 `peer_unknown`).
- **Suspendre** : les requêtes sont refusées (403 `link_suspended`), les permissions restent. Pour une pause.
- **Retirer un partage** : effet à la requête suivante, lectures et copies en cours comprises.
- **Compte supprimé ou privé du droit `federation_allowed`** : ses liens sont suspendus.
- **Clé du serveur compromise ou perdue** (réinstallation sans sauvegarde) : il faut refaire les liens par une nouvelle invitation. La rotation de clé annoncée aux liens est un lot ultérieur.
- Ce qui a été **copié** reste chez B : on ne reprend pas un fichier. L'interface le dit au moment de permettre la copie.

## 7. Se joindre : NAT, adresse, relais

**Lot 1 : A doit être joignable par B**, à une adresse que l'invitation porte. Les candidates, dans l'ordre : l'adresse publique réglée (Accueil des proches), puis les adresses locales (pour deux serveurs du même réseau). B essaie chacune et retient celle qui répond ; chaque côté peut changer d'adresse et l'annoncer par une requête signée.

Ensuite, du moins cher au plus cher :

1. **Connexion inversée** (faite) : si A est derrière un NAT mais B joignable, A ouvre lui-même des connexions vers B, et B fait passer ses requêtes dedans. Résout le cas d'un seul côté fermé, sans rien chez le projet.
   - A demande `GET /api/v1/federation/peer/tunnel`, signée, avec `Connection: Upgrade` et `Upgrade: protoflix-tunnel/1`, en HTTP/1.1 (une mise à niveau n'existe pas en HTTP/2 ; les mandataires la laissent passer comme un WebSocket). B répond 101 et garde la connexion.
   - La connexion se retourne : B y écrit des requêtes HTTP/1.1 ordinaires, signées, et A y répond par son gestionnaire des serveurs liés. Une connexion porte une requête à la fois ; A en garde **deux en attente** par lien, en rouvre une dès qu'une sert ou se ferme, et n'en tient pas plus de 16.
   - B essaie le tunnel d'abord (3 s d'attente au plus), puis les adresses directes. Un tunnel qui échoue est vidé : A en rouvre.
   - Les deux serveurs le font sur chaque lien, quelle que soit leur joignabilité : le lien marche dès qu'un des deux est joignable, sans rien à régler. Le coût : deux connexions inactives par lien et par sens.
   - Pour la poignée de main, c'est le serveur injoignable qui doit contacter l'autre : il **accepte** l'invitation au lieu d'en créer une. La page le conseille quand le serveur n'a que des adresses locales, et l'erreur `peer_local_only` aussi.
   - **VPN et Docker.** Les invitations portent les adresses VPN du serveur (interfaces `tailscale*`, `wg*`, `zt*`…, adresses 100.64.0.0/10 et `fd7a:115c:a1e0::/48`), au port d'écoute, après l'adresse publique. La page les montre (« joignable par votre VPN »). Un conteneur sur le réseau de Docker ne voit pas le VPN de l'hôte : la page le dit (`in_container`), et l'invitation accepte des adresses ajoutées à la main (4 au plus). Une adresse `localhost` n'est donnée que s'il n'y en a pas d'autre. Chaque adresse est essayée 5 s au plus avant la suivante, au lieu du délai du système, qui va jusqu'à deux minutes sous Linux.
   - **Relecture de sécurité** (28 novembre, par une session à part ; dix constats, corrigés ici) :
     - un nonce n'est retenu qu'une fois la clé reconnue comme celle du lien : un serveur inconnu ne remplit plus le cache. Le cache tient en deux fenêtres de 10 minutes, sans balayage ;
     - les réponses d'erreur sont signées (et portent la clé, pour la poignée de main). Une erreur non signée par la clé épinglée compte comme une adresse injoignable : l'adresse suivante est essayée, et un `401 peer_unknown` d'un tiers ne défait plus le lien. Une horloge décalée donne `clock_skew`, et non plus « lien inconnu » ;
     - aucune redirection n'est suivie. Une adresse de lien n'est jamais sur cette machine (sauf `PROTOFLIX_FEDERATION_LOOPBACK=true`, pour deux serveurs côte à côte), ni en link-local (169.254.169.254), ni non spécifiée, ni multicast. C'est vérifié avant la requête et au moment même de la connexion, ce qui bloque le rebinding DNS ;
     - retirer ou baisser un partage, suspendre ou défaire le lien coupe aussi les réponses en cours (un fichier en cours d'envoi s'arrête là). B redemande à partir de l'octet atteint et reçoit ce que le lien permet désormais ;
     - les copies et les fichiers gardés sur un téléphone comptent dans les lectures simultanées du lien, et la place est prise sous verrou (deux demandes simultanées ne dépassent plus la borne) ;
     - bornes chez B : 16 Mio par réponse JSON, 2 000 fiches par page, 1 000 pages, 300 000 fiches par lien, 200 bibliothèques ; une copie plus grosse que la place libre (moins 2 Gio) est refusée (`507 no_room`) ;
     - chez A, l'empreinte n'est relue qu'à la première page d'une lecture, et le catalogue entier servi aux serveurs d'avant les pages est gardé ;
     - chez B, ce qu'un lien apporte n'est plus vu quand son propriétaire ne peut plus créer de liens (droit retiré, compte enfant, compte désactivé). Copier un titre reçu et `GET /federation/items/{id}` passent par la visibilité du compte, limite d'âge comprise ;
     - le `101` de la connexion inversée est signé : celui qui ouvre la connexion sait que c'est bien le serveur lié qui la prend ;
     - une adresse ne peut envoyer que 200 requêtes par seconde (rafales de 400) aux routes entre serveurs, avant toute vérification de signature : l'adresse du client, derrière un mandataire de confiance. Les requêtes passées par une connexion inversée ne comptent pas ;
     - les connexions inversées prises par le transport comptent dans la limite de 16 par lien, avec celles en attente ;
     - un lien « défait par l'autre » est redemandé, signé, au plus une fois par heure, et tout de suite par « Réessayer ». Si l'autre répond de nouveau, signé (il a retrouvé une sauvegarde), le lien revient ;
     - (29 novembre, seconde relecture) une réponse est signée sur la **signature** de la requête, et non plus sur son seul nonce (`protoflix-peer-answer-v2`). Un refus n'est signé que pour une requête que sa clé a vraiment signée. Avant, quelqu'un sur le chemin qui avait vu passer le nonce de B obtenait de A, avec une requête bidon, un `peer_unknown` signé que B croyait, et le lien était défait. Les serveurs d'avant ce changement ne s'entendent plus avec les suivants : les deux côtés doivent être mis à jour ;
     - (29 novembre, seconde relecture, points bas) poser sur un titre un niveau propre, sous « copier », coupe ce qui est en cours sur le lien : le titre peut permettre moins que sa bibliothèque. Les droits du propriétaire sont relus toutes les 5 secondes tant qu'une réponse est en cours. Une bibliothèque retirée, une limite d'âge posée, le droit de lier retiré ou un compte désactivé coupent donc aussi un fichier en cours d'envoi. La limite par adresse compte l'IPv6 par /64. Quand elle suit 10 000 expéditeurs, elle oublie ceux qui sont revenus au plein, et les nouveaux partagent un seul seau au lieu de tout remettre à zéro. Le cache des nonces donne à chaque lien sa part (43 200 par fenêtre de 10 minutes, un million en tout), et une requête au-delà du débit du lien n'y entre plus ;
     - risque accepté : une copie dont A n'a pas encore le SHA-256, faite en HTTP simple sur un réseau local, n'est pas vérifiée octet par octet. En HTTPS ou par un VPN (WireGuard, Tailscale), le transport garantit déjà les octets.
   - **Grandes bibliothèques** : le catalogue part en pages d'environ 500 fiches (`GET /peer/catalog?page=N&tag=…`). Une œuvre n'est jamais coupée de ses saisons et épisodes. Toutes les pages viennent du même catalogue (`tag`, sinon `412 catalog_changed` et une relecture depuis le début). B écrit chaque page dans sa propre transaction et ne retire ce qui n'est plus partagé qu'après la dernière. Chaque fiche garde son empreinte (migration 00051, `federation_ids.digest`) : une relecture n'écrit que ce qui a changé. Un serveur d'avant les pages reçoit le catalogue entier. La première page porte aussi le nom que A se donne maintenant (`name`) : renommé après la création du lien (revue V1, 1.11), A le fait savoir à la lecture suivante, et B met à jour `peer_name`. Le libellé donné au lien chez B reste devant. La recherche des doublons ne se fait que s'il y a une bibliothèque reçue ; elle est gardée par ensemble de bibliothèques et refaite en arrière-plan, une fois par minute ou dès qu'un catalogue change : une liste ne l'attend que la première fois.
   - **Mesures** (28 novembre 2026, PC de développement Ryzen 7 5700G, 16 Go, Windows 11, Go 1.27.3, SQLite modernc, disque NVMe ; données synthétiques, `PROTOFLIX_LARGE=1 go test -run TestLargeCatalog ./internal/federation/sqlstore/`). A : 10 000 films et 100 séries de 30 épisodes, chaque fichier avec 4 pistes et 1 chapitre ; B : 5 000 de ces films à lui.

     | Étape | Avant | Après |
     |---|---|---|
     | Empreinte du catalogue chez A | 140 à 180 ms | 58 ms |
     | Export chez A (13 400 fiches) | 1,7 à 2,0 s, 168 Mio alloués | 0,5 s, 168 Mio alloués |
     | Taille | 12,7 Mio d'un bloc | 12,7 Mio en 27 pages de 526 Kio au plus |
     | Première lecture chez B | 42,5 s, une page tenant la base 12 s | 11,7 s, une page tenant la base 0,5 s au plus |
     | Relecture sans changement chez B | 1 min 17 s, une page tenant la base 18,6 s | 0,7 s, 49 ms au plus par page |
     | Doublons (15 100 lignes) | 2,9 s toutes les 10 s, dans la requête de liste | 0,66 s en arrière-plan, au plus une fois par minute |

     Les deux colonnes ne sont pas mesurées sous la même charge du PC (d'autres sessions tournaient) : les écarts de l'empreinte et de l'export ne viennent pas des changements. Ceux de la relecture et des doublons, si. La première lecture est passée de 38,5 à 11,7 s (0,9 ms par fiche) en sautant, pour une fiche nouvelle, la suppression préalable dans l'index plein texte : `item_id` n'y est pas indexé, et chaque suppression lisait toute la table (69 % du temps au profilage). Il reste surtout la préparation des requêtes (20 %).
   - **La progression suit la copie** (28 novembre, à la demande de l'utilisateur) : un titre commencé chez B en le lisant depuis A, puis copié, reprend au même endroit dans la copie. Une fois les fichiers de la copie au catalogue, chaque compte y retrouve sa position (la plus récente l'emporte) et ce qu'il a vu jusqu'au bout ; pour une série, épisode par épisode, par leur saison et leur numéro.
   - **Sur un téléphone** (« Garder ») : un titre reçu n'est gardé que si A en permet la copie, car un fichier sur un téléphone est une copie. Il est gardé tel quel : B le relaie depuis A avec `Range` (`GET /peer/files/{file}`, au niveau copier, au débit du lien). Il n'y a pas de conversion pour le téléphone d'un titre reçu (`409 offline_linked_as_is` quand l'appareil ne peut pas le lire tel quel).
   - **Doublons** : un film que ce serveur a déjà, ou que deux liens partagent, ne se montre qu'une fois dans les listes, les facettes, l'accueil et la recherche. On garde le sien d'abord, sinon le lien qui permet le plus (copier, lire, voir), puis l'identifiant le plus petit. Sont le même film deux œuvres qui ont un identifiant TMDb ou IMDb en commun, même par une troisième ; faute d'identifiants, le même genre, le même titre et la même année ; une œuvre sans identifiants (serveur sans service de métadonnées) rejoint aussi l'œuvre qui en a de ce genre, ce titre et cette année, si une seule les a. Une série reçue ne se cache que si celle qu'on garde a au moins autant d'épisodes : une saison chez soi ne cache pas la série entière d'un lien. La page du film garde les autres (`also`), et la liste d'un lien (`origin=lnk_…`) montre tout ce qu'il apporte. Le calcul est gardé 10 secondes.
   - **Images de la barre de lecture** : le catalogue porte, par fichier, la mise en page des planches que A a faites. B la range dans son cache d'aperçus, sous la clé de son propre fichier. Une planche vient de A à la première demande d'un lecteur (`GET /peer/files/{file}/previews/{n}`, au niveau lire ou copier, bornée à 8 Mio et au débit du lien), puis reste. Le catalogue de A est refait au plus tard toutes les 30 minutes, car les planches ne comptent pas dans son empreinte ; l'analyse des fichiers y compte.
   - **Chapitres et marqueurs** : le catalogue porte, par fichier, ses chapitres et ce qu'on peut sauter (générique, résumé). B les range dans ses tables : son lecteur les montre. L'empreinte du catalogue compte les marqueurs, trouvés après les fichiers. Un sous-titre ne s'enregistre pas chez B pour un titre reçu : c'est A qui choisit les pistes.
   - **État du chemin** : chaque lien dit, depuis le démarrage du serveur, par où l'autre a répondu la dernière fois (`route.via` : `direct` et l'adresse, ou `reverse`), quand un chemin a échoué, et si ce serveur garde des connexions ouvertes chez l'autre (`route.back`).
   - Essayé par `internal/app/federation_tunnel_test.go` : l'adresse de A est rendue fausse chez B ; B lit les partages, lit le film et le copie quand même.
2. **Rendez-vous par protoflix.club et perçage de NAT** (fait le 28 novembre, ADR 0052) : pour deux serveurs qu'aucun ne peut joindre. Chacun annonce en UDP à `meet.protoflix.club:7845` les jetons de ses liens (16 octets tirés des deux clés, que seuls les deux serveurs savent calculer) ; le service présente l'une à l'autre deux adresses qui annoncent le même jeton ; les deux envoient des sondes pour ouvrir leurs box, puis celui à la plus petite clé ouvre une connexion QUIC (`golang.org/x/net/quic`, déjà une dépendance) sur le même port, en TLS mutuel épinglé par les clés d'installation. Chaque flux QUIC porte une connexion HTTP/1.1 aux requêtes signées, comme les autres chemins (`route.via = punched`). Une invitation peut s'accepter ainsi. Fonction `system.meet`, éteinte par défaut, sur la page des liens. Échoue quand les deux box changent de port pour chaque destination : un VPN reste alors la solution. Essayé par `internal/app/federation_meet_test.go`.
3. **UPnP / NAT-PMP** pour ouvrir un port : mal vu en sécurité, souvent désactivé ; non.
4. **Relais des médias par le projet** : non. Le débit vidéo coûterait au projet ; et le relais push (ADR 0034) ne transporte que des messages courts, chiffrés, sans rien savoir des serveurs.

Tailscale ou un VPN entre les deux maisons marchent déjà tels quels : il suffit de mettre l'adresse du réseau privé dans l'invitation.

## 8. Sécurité

- **Pas de secret dans une URL** : le secret d'invitation voyage dans le corps de la poignée de main, et n'est gardé qu'en SHA-256. Aucun jeton entre serveurs. Le code d'invitation se montre une fois ; il n'est pas écrit dans un journal ni renvoyé par l'API.
- **Pas de secret dans les journaux** : les chemins `/peer/…` ne portent que des identifiants ; l'empreinte du serveur est journalisée, c'est une identité publique.
- **Transport** (**à valider**) : hors réseau local, A exige HTTPS (celui de son mandataire) ; HTTP simple seulement entre adresses locales. Sinon, les médias et les fiches passeraient en clair sur Internet ; les signatures empêchent de se faire passer pour un serveur, pas d'écouter. Un TLS propre au serveur, au certificat épinglé par la clé d'installation et sans autorité, est fait depuis les liens v2 (2026-12-10, ADR 0050 : `PROTOFLIX_FEDERATION_TLS_ADDR`).
- **B est un client comme un autre pour A**, borné : lectures simultanées par lien, débit, nombre de requêtes (60 par seconde par lien, les segments compris), taille des réponses lues par B (fiches : 4 Mio au plus).
- **A ne fait pas confiance à B pour les droits** : A ne sait rien des comptes de B et ne le demande pas. B applique ses propres droits (qui voit le lien, âge, qualité à distance) ; A applique les siens (ce qu'Alice partage, ce qu'Alice voit encore).
- **B ne fait pas confiance à A pour les contenus** : un fichier copié passe par ffprobe comme un téléchargement ; une fiche reçue est bornée et échappée comme toute donnée extérieure ; une image passe par le cache d'images de B (formats contrôlés).
- **Rien ne sort sans le choix d'un utilisateur** : pas d'annuaire, pas de découverte automatique, pas de « serveurs près de chez vous ».
- **Journal** : chaque création, acceptation, suspension, révocation, changement de permission et copie s'écrit dans l'historique d'administration, avec le compte et l'empreinte.

## 9. Modèle de données (migration 00049, les mêmes tables des deux côtés)

```
federation_accounts   account_id                                                   — autorisés en plus des administrateurs
federation_invites    id, account_id, secret_sha256, label, expires_at, used_at, link_id
federation_links      id, account_id, peer_key, peer_link_id, peer_name, peer_account_name, peer_addresses (JSON),
                      label, state (active|suspended|revoked_by_peer), max_streams, transcode_allowed, synced_at, sync_error, last_seen_at
federation_grants     link_id, scope (library|item), target_id, level (none|view|play|copy)     — ce que je partage
federation_viewers    link_id, account_id                                                       — qui voit chez moi (B)
federation_libraries  library_id, link_id, remote_id, name, level                               — bibliothèques liées (B)
federation_ids        link_id, kind (item|file|artwork), remote_id, local_id, level            — lignes du catalogue faites pour un lien (B)
federation_copies     id, link_id, account_id, remote_item, title, library_id, state, bytes_done, bytes_total, error
```

La progression de Bruno sur un titre de A se garde chez B comme pour ses propres titres : le titre reçu est une ligne de son catalogue. Chez A, une lecture pour B est une session ordinaire au nom d'Alice, marquée « pour un lien » : rien n'est gardé pour elle (ni reprise ni historique), et ses propres bornes de conversions ne s'appliquent pas (le lien a les siennes).

Le plafond de débit par lien est fait (migration 00050, `max_mbps`, 0 = sans limite) : un seul rythme par lien chez A, partagé par ses lectures, ses segments HLS et ses copies, avec 250 ms d'avance au plus après une pause. Un plafond changé s'applique à ce qui joue déjà. Il guide aussi la décision : une lecture qui commence reçoit comme débit maximal sa part du plafond (le plafond divisé par les lectures en cours plus elle), et un fichier au-dessus est converti chez A au lieu de saccader chez B. Sans conversion permise, la lecture est refusée (`transcode_not_allowed`).

## 10. API

**Entre serveurs**, signées (`/api/v1/federation/peer/…`) :

| | |
|---|---|
| `POST /handshake` | poignée de main (le secret d'invitation dans le corps) |
| `DELETE /link` | « je défais le lien » |
| `PUT /link/addresses` | « mes adresses ont changé » |
| `GET /libraries` | ce que A partage, avec le niveau |
| `GET /items?library=&cursor=` · `GET /items/{id}` · `GET /items/{id}/children` | fiches |
| `GET /artwork/{id}` | images |
| `POST /playback/sessions` · `GET/DELETE /playback/sessions/{id}` · `PUT …/progress` | session de lecture |
| `GET /playback/sessions/{id}/hls/{name}` · `/file` · `/subtitles/{name}` | octets (`Range`) |
| `POST /copies` · `GET /copies/{id}/files/{n}` | copie |

**Pour les utilisateurs**, par la session habituelle (`/api/v1/federation/…`) : invitations (créer, lister, retirer), liens (accepter un code, lister, renommer, suspendre, défaire), partages d'un lien (lire, poser), comptes qui voient un lien, et le contenu reçu (bibliothèques, titres, lecture, copie).

## 10 bis. Fait après la première version (lot 1, 28 novembre)

- **Joindre** : message d'invitation court, état de joignabilité avant le code (§1).
- **Voir ce qui est reçu** : chaque titre reçu porte son origine (`origin` : nom donné au lien, sinon la personne, sinon le serveur) ; pastille « Alice » sur les affiches, une rangée « Partagé par Alice » par lien sur l'accueil (« Ajoutés récemment » garde les titres de ce serveur), un choix « Tous les serveurs / Ce serveur / Partagé par … » sur Films et Séries (`GET /items?origin=mine|shared|<lien>`).
- **Partager depuis la fiche** : « Partager avec un serveur lié » sur un film ou une série de ce serveur, le niveau par lien (ou « Comme sa bibliothèque »). Écrans « Qui le voit ici » (comptes du foyer) et « Qui peut créer des liens » (administrateurs) ; vraie fenêtre de confirmation pour défaire un lien.
- **Copies** : dans la page Téléchargements (« Copies depuis des serveurs liés », avec leur avancement), et une notification à la fin ou à l'échec, du même genre que celle d'un téléchargement : tous les clients la montrent déjà.
- **Efficacité** : A résume ce qu'il partage en une ligne (comptes et dernières dates des titres, fichiers, images, et les partages) ; si rien n'a bougé, le catalogue déjà fait resert, et si B a déjà la même version (`If-None-Match`), A répond 304 sans corps. Les segments HLS passent par B au fil de l'eau, sans être d'abord écrits sur son disque.

## 11. Interface du site

- **Réglages → Liens** (comptes qui ont le droit) : « Inviter un serveur » (code et QR montrés une fois), « Accepter une invitation », la liste des liens (nom de l'autre serveur, empreinte, état, dernière fois joint), et pour chacun : **ce que je partage** (bibliothèques et titres, niveau par ligne), **qui le voit chez moi**, suspendre, défaire.
- **Partagés avec moi** : une rangée par lien sur l'accueil et une page par lien, qui ressemble aux bibliothèques ; la fiche d'un titre a **Lire** et, si permis, **Copier sur mon serveur**.
- Sur la fiche d'un titre à soi : **Partager…** (le niveau par lien).

## 12. Essais

- Fait : `internal/app/federation_e2e_test.go` lance deux serveurs complets (lien, partage, liste, recherche, lecture directe et convertie relayées, copie permise, copie refusée, révocation) ; `internal/federation/sign_test.go` couvre la signature, le rejeu, le code et les chemins de copie. Prévu à l'étude :
- Tests Go : deux serveurs dans le même processus (`httptest`), poignée de main, signature (vecteur fixe), rejeu refusé, date hors fenêtre, clé inconnue, partage par bibliothèque et par titre, titre qui l'emporte, lecture relayée (`Range`), copie permise (SHA-256 vérifié), copie refusée (403), révocation qui coupe une lecture en cours.
- Bout en bout : deux serveurs de test réels (**à valider** : le Pixel 6 `protoflix-test` et un second serveur Linux, Zetta ou un conteneur plafonné), liés par une invitation ; une bibliothèque partagée vue et lue, un titre copié, un titre refusé. Pas la série Lost.

### Essai chez un autre foyer (2026-12-10)

Recette : [essai-autre-foyer.md](essai-autre-foyer.md). D'un côté, le serveur d'essai du portable de la maison (accès Free, fibre, Docker en réseau de l'hôte, Ethernet). De l'autre, un serveur d'essai sur le N100 du collègue (accès Orange, Wi-Fi), lancé sans root dans le compte de banc avec `nice` sur 2 cœurs, puis effacé. Les deux tournent avec la même build de main (liens v2). Médias : des mires `lavfi`, avec des films de 60 s en remux de 5 Mo par segment de 10 s.

| Essai | Résultat |
|---|---|
| Invitation de la maison acceptée par le N100, code avec la seule adresse `https://[IPv6]:8443` | Lien actif en 2,23 s, `via: direct`, HTTPS épinglé sans autorité |
| Le N100 lit un film de la maison (remux) | 1er segment en 3,6 s ; 30,6 Mo en 24,2 s (≈ 10 Mb/s, irrégulier : 0,8 à 8,6 s par segment) |
| Le N100 copie ce film | 30,6 Mo en 4 s au plus (≥ 60 Mb/s), SHA-256 identique des deux côtés |
| La maison lit un film du N100 | Par la connexion inverse du N100 (qui n'est pas joignable de dehors) : 1er segment en 3,46 s ; 18,4 Mo en 2,25 s (≈ 65 Mb/s) |
| Rendez-vous, TCP coupé entre les deux (nft sur le portable) | `via: punched`, chemin QUIC en IPv6 |
| Lecture par le chemin percé en IPv6 | 1er segment en 1,41 s ; 30,6 Mo en 6,0 s (≈ 41 Mb/s) |
| UDP IPv6 coupé aussi | Le chemin IPv6 mort reste tenu jusqu'au délai d'inactivité de QUIC (environ 2 min, une synchro en 502 entre-temps), puis un chemin IPv4 s'ouvre 10 s après |
| Lecture par le chemin percé en IPv4 | 1er segment en 935 ms ; 30,6 Mo en 4,2 s (≈ 58 Mb/s) |
| Nouvelle invitation acceptée par le seul rendez-vous | Lien actif en 5,1 s, `via: punched` (après correction, ci-dessous) |
| Liens défaits | La copie reste, lisible |

Deux défauts trouvés et corrigés le même jour :
- **Chemin qui saute toutes les 25 s.** Le rendez-vous présente les deux familles d'adresses à chaque tour, et un chemin vers « une autre adresse » était pris pour un serveur qui a bougé : l'IPv4 remplaçait l'IPv6, puis l'inverse. Maintenant, un chemin vivant dans une famille couvre l'autre (`covers`, `TestWayCoversOtherFamily`). Après correction : un seul chemin IPv6, stable plus de 3 minutes.
- **Seconde invitation entre deux serveurs déjà reliés.** Le chemin ouvert pour le premier lien rendait la nouvelle invitation « occupée » : pas de nouvel appel, et l'attente expirait (`punch_failed`). Le chemin déjà ouvert sert maintenant l'invitation (`TestMeetingPointInvitation`, qui échoue sans la correction).

Reste ouvert : un chemin mort n'est vu qu'au délai d'inactivité de QUIC (environ 2 min). La copie d'une saison n'a pas été refaite ici : la série du N100 n'a pas été reconnue au scan, et cette copie est déjà essayée depuis le 28 novembre.

## Lots

1. **Lot 1** : identité, invitations, liens, permissions, lecture relayée, copie, révocation, site. A joignable directement.
2. **Lot 2** : connexion inversée, métadonnées dans le catalogue de B (recherche, accueil), TV et téléphone (les rangées « Partagés avec moi » ; la lecture marche déjà, c'est B qui sert).
3. Fait depuis : rendez-vous par protoflix.club (ADR 0052), puis les liens v2 (2026-12-10) : preuve d'invitation, jetons tournants, IPv6 au rendez-vous, TLS épinglé, lien mort signalé. Restent à décider : rotation de la clé et conversion chez B (ADR 0050, « Liens v2 »).
