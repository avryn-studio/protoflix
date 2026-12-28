# ADR 0050 — Liens entre serveurs ProtoFlix

- **Statut** : **Accepté** le 2026-11-28 : choix validés par l'utilisateur (voir « Choix validés »). Lot 1 construit le même jour (serveur, API, site) et essayé entre deux serveurs locaux (`internal/app/federation_e2e_test.go`) ; essai réel entre le Pixel 6 et un serveur sous Docker fait le même jour, site, téléphone et TV compris (voir « Essai réel »).
- **Date** : 2026-11-28
- **Précise** : ADR 0009 (jetons de lecture), ADR 0017 et 0047 (téléchargements, dépôts), ADR 0018 (bibliothèque privée), ADR 0032 (SHA-256 du gardien), ADR 0034 (clé d'installation, requêtes signées), ADR 0040 (adresse publique).
- **Étude** : [docs/design/federation](../design/federation/README.md).

## Contexte

L'utilisateur veut que deux ProtoFlix puissent se lier : depuis le sien, un utilisateur partage certaines bibliothèques ou certains titres avec un autre ProtoFlix, qui les voit et les lit chez lui, et peut les copier si le serveur qui les détient l'a permis. Aucun lien par défaut, seulement entre utilisateurs et explicitement ; pas de limite au nombre de liens ; aucun secret dans les URL ni les journaux.

## Décision

1. **Identité** : un serveur est sa clé d'installation Ed25519 (ADR 0034). Pas d'autorité ni d'annuaire.
2. **Invitation** : un compte de A crée un code `pfl1.…` (adresses de A, empreinte de sa clé, secret de 16 octets, 7 jours, une fois ; A n'en garde que le SHA-256). Un compte de B le colle ; B fait la poignée de main avec le secret **dans le corps**, sa clé et sa signature ; chaque côté épingle la clé de l'autre. Le lien naît sans rien de partagé.
3. **Requêtes entre serveurs signées** une à une (Ed25519 sur méthode, chemin, date, nonce, SHA-256 du corps ; ±5 min ; nonce à usage unique ; réponses JSON signées). Aucun jeton porteur, donc rien à cacher dans un journal.
4. **Le lien appartient à un compte de chaque côté.** Créer un lien demande d'être administrateur, ou d'être autorisé par un administrateur (table `federation_accounts`). *(Depuis le 2026-12-22, créer, accepter et régler un lien est réservé aux administrateurs, et le serveur le vérifie ; un compte autorisé garde ses liens, choisit ce qu'il y partage et peut les défaire.)* On ne partage que ce qu'on voit, et seulement tant qu'on le voit. Chez B, le lien n'est vu que par le compte qui l'a accepté, sauf s'il l'ouvre à d'autres comptes de B, dans leurs propres droits.
5. **Permissions** `aucune < voir < lire < copier`, par bibliothèque ou par titre, le titre l'emportant ; aucune à la création ; vérifiées par A à chaque requête. La limite d'âge du compte chez B s'applique aux titres reçus.
6. **Lecture relayée par B** : le client parle à B seulement, avec ses jetons de B ; B demande la session à A et relaie HLS, fichier (`Range`) et sous-titres. **A décide et transcode**, dans des bornes par lien (lectures simultanées, 2 par défaut ; transcodage permis ou non ; débit plafonné, lectures et copies ensemble, sans plafond par défaut). Les clients n'ont rien à changer.
7. **Métadonnées copiées dans le catalogue de B** dès le lot 1 (choix C) : B tire de A la liste de ce qui est partagé (fiches, saisons, épisodes, identifiants, analyse technique des fichiers, images à la demande) à la création du lien, toutes les 15 minutes et sur « Actualiser ». Chaque bibliothèque partagée devient chez B une **bibliothèque liée** : une ligne de `libraries` avec une source `federation:` que rien ne scanne, ne sonde ni ne vérifie, absente des listes de bibliothèques ordinaires, vue seulement par les comptes qui voient le lien. Les titres reçus sont donc dans la recherche, les rangées d'accueil, les filtres et « Reprendre » de B. Un titre que A cesse de partager disparaît de B à la synchronisation suivante, et tout de suite pour la lecture (A refuse).
8. **Copie**, une tâche de B : manifeste demandé à A (403 `federation_copy_denied` sinon), octets par `Range` avec reprise dans le `.protoflix` de la bibliothèque choisie, SHA-256 vérifié, rangés en `Titre (Année)/` ou `Série/Saison NN/`, puis un scan de la source (identification habituelle). Suivie dans la page du lien plutôt que dans la file des téléchargements (pas de reconstruction de la table `downloads`). A revérifie la permission à chaque morceau.
9. **Révocation** : défaire un lien oublie la clé de l'autre tout de suite et l'en avertit ; suspendre refuse sans oublier ; retirer un partage agit à la requête suivante. Une copie faite reste chez B, ce que l'interface dit en permettant la copie.
10. **Joindre A** : directement, à l'adresse publique ou locale portée par l'invitation (VPN compris : le serveur y met ses adresses VPN lui-même, et sous Docker, où il ne les voit pas, on les ajoute à l'invitation), ou par la **connexion inversée** (faite le 28 novembre, avancée du lot 2) : chaque serveur garde ouvertes deux connexions vers chacun des serveurs liés qu'il peut joindre (`GET /peer/tunnel`, signée, `Upgrade: protoflix-tunnel/1`), et l'autre lui envoie ses requêtes dedans, signées comme toujours. Un serveur derrière une box sans port ouvert partage donc dès que l'autre est joignable : c'est lui qui accepte l'invitation. Seuls deux serveurs injoignables tous les deux ne peuvent pas se lier. Rendez-vous par protoflix.club plus tard ; **jamais** de relais des médias par le projet ni d'UPnP.
11. **Transport** : HTTPS exigé hors des réseaux locaux ; HTTP simple seulement entre adresses locales.

## Choix validés (2026-11-28)

- **A.** Administrateurs, et les comptes qu'un administrateur autorise.
- **B.** Chez B, le seul compte qui a accepté, qui peut ouvrir le lien à d'autres comptes de B.
- **C.** Métadonnées **copiées chez B dès le lot 1** (et non lues en direct) : §7.
- **D, E, F.** Comme recommandé : transcodage chez A borné par lien ; HTTPS hors réseau local ; connexion inversée au lot 2 (faite finalement avec le lot 1, à la demande de l'utilisateur).
- **G.** Essai : le Pixel 6 (`protoflix-test`) et un serveur Linux dans un conteneur plafonné sur le PC.

## Choix qui étaient ouverts

- **A.** Qui peut créer un lien : droit `federation_allowed`, administrateurs seuls par défaut ? (sinon : tout compte adulte)
- **B.** Chez B, le lien vu par le seul compte qui l'a accepté, ouvrable à d'autres ? (sinon : tous les comptes de B, selon leurs droits)
- **C.** Métadonnées en direct au lot 1 ? (sinon : copiées dans le catalogue de B dès le lot 1, pour la recherche et l'accueil)
- **D.** Transcodage chez A, borné par lien ? (sinon : chez B en lisant le fichier, plus lourd en réseau)
- **E.** HTTPS obligatoire hors réseau local ? (sinon : HTTP permis partout, médias en clair)
- **F.** Connexion inversée au lot 2, pas au lot 1 ?
- **G.** Serveurs d'essai : le Pixel 6 (`protoflix-test`) et un second serveur Linux (Zetta, ou un conteneur plafonné) ?

## Essai réel (2026-11-28)

Le Pixel 6 (`protoflix-test`, arm64, réseau local) et un portable sous Ubuntu 26.04 (clé live), où ProtoFlix tournait dans Docker : l'image construite par `deploy/docker/Dockerfile` et lancée par le `compose.yaml` du dépôt, publiée sur le port 8197, plafonnée à 6 CPU. Tout est passé par l'interface du Pixel et par l'API du portable.

- **Invitation du Pixel, acceptée sous Docker** : le lien se fait. Le portable joint le Pixel directement, et le Pixel joint le portable par la connexion que celui-ci garde ouverte (`via: reverse`).
- **Partage du Pixel vers le portable** : « Films », réglé sur Lire. Les 15 titres arrivent quelques secondes après le réglage. Lecture directe relayée par le portable : 470 Mbit/s, premier Mo en 0,07 s, saut au milieu en 0,15 s. Lecture convertie par le Pixel et relayée : liste de lecture en 0,54 s, segments de 3 Mo en 0,1 s.
- **Partage du portable vers le Pixel, par la connexion inverse seule** : le Pixel lit dans son interface web un extrait du portable, converti là-bas (AC3 vers AAC). Session en 0,41 s, premier segment 0,79 s après l'ouverture de la page, aucune image perdue.
- **Copie** : un film de 1,66 Go copié du Pixel vers le portable en 29 s (environ 460 Mbit/s), avec la même empreinte SHA-256 que l'original.
- **Défaire le lien depuis le Pixel** : le Pixel l'oublie tout de suite, et les copies faites restent.
- **Invitation créée sous Docker** : sans adresse ajoutée, elle ne mène nulle part, et le Pixel le dit en conseillant d'inverser. Avec l'adresse de la machine ajoutée, le lien se fait, direct dans les deux sens. Un film 4K du portable passe sur le Pixel en 3840×1600, premier segment en 0,83 s.

- **Débit plafonné** : lien plafonné à 5 Mbit/s sur le Pixel ; un film de 1080p à environ 7 Mbit/s, demandé par le portable, est converti sur le Pixel (`bitrate_exceeds_limit`, cible 4,5 Mbit/s), premier segment mesuré à 4,63 Mbit/s. Plafond retiré ensuite.
- **TV** (Android TV de référence, sur le Pixel) : la page Films montre les titres du portable avec leur pastille « Portable » ; Max et Léon, détenu ici et partagé aussi par le portable, n'y est qu'une fois, et sa fiche a le bouton « Aussi partagé par Portable », qui ouvre la version du portable (« Partagé par Portable », retour par « Aussi sur ce serveur »). Rien n'a été lu.
- **Téléphone** (Pixel 9 Pro, application 0.3.0, sur le Pixel) : un titre du portable copiable montre « Partagé par Portable » et le bouton « Copier sur mon serveur », dont la fenêtre propose la bibliothèque Films du Pixel (fermée sans copier).
- **Suspendre, autres comptes** (le soir, Pixel en de53d179, portable en 44f88d5b et plus) : lien suspendu depuis le Pixel, le portable se voit refuser la lecture, la copie et la relecture (`403 link_suspended`) mais garde la liste des titres ; repris, tout revient. Sur le portable, un compte adulte d'essai ne voit rien du lien, puis 14 titres une fois ouvert par l'administrateur, ne peut ni régler le lien ni copier (403), et ne voit plus rien une fois retiré.
- **Séries** : Tulsa King partagée à copier depuis le Pixel. Le portable voit ses saisons et épisodes ; le site du portable propose la série, une saison ou un épisode ; une saison trop grosse pour la place libre est refusée d'emblée (`507 no_room`) ; un épisode de 2,06 Go est copié en 21 s dans `Tulsa King (2022)/Saison 03/`. Commencé depuis le Pixel puis copié, un épisode reprend dans la copie là où on l'avait laissé (S03E03, 12 min 34 s).

Corrigé pendant l'essai :

1. **Le nom d'un serveur sous Docker.** Docker donne pour nom d'hôte l'identifiant du conteneur, et l'autre serveur affichait « ProtoFlix (8d553ef5db71) ». Un nom d'hôte de cette forme est maintenant ignoré : le serveur s'appelle « ProtoFlix », et un `hostname:` donné dans compose reste pris. Même chose pour la découverte sur le réseau et la télévision en direct.
   - **Un seul nom partout (2026-12-10, décidé par le propriétaire).** Tant que l'administrateur n'a pas nommé le serveur, toutes les apps disent « ProtoFlix (machine) » : la découverte, les serveurs liés, la Freebox, mais aussi l'écran de connexion, les invitations et `/api/v1/server/info`. Ces trois derniers disaient seulement « ProtoFlix », et le téléphone affichait deux noms pour le même serveur. Le nom donné par l'administrateur, à l'installation ou dans les réglages, remplace l'autre en entier, sans parenthèses. À la première installation, le web propose « ProtoFlix (machine) ». Si on le garde tel quel, rien n'est enregistré, et le nom suit celui de la machine.
2. **Une adresse de la machine elle-même (127.0.0.1), envoyée par un serveur sous Docker** qui n'en connaît pas d'autre. L'autre serveur la gardait, et la tentait quand la connexion inverse manquait (`forbidden_address`). Elle n'est plus gardée, sauf si la demande vient de la même machine.
3. **Un lien défait par un serveur qui ne joint l'autre que par la connexion inverse.** Il ne pouvait pas l'en avertir. L'autre redemandait sa connexion sans fin, et se croyait toujours lié. Un refus signé de cette demande (`peer_unknown`) marque maintenant le lien comme défait par l'autre, et la connexion s'arrête. Un test le couvre (`federation_tunnel_test.go`).
4. **Les refus d'un serveur lié sont dans les journaux des deux côtés** : chez celui qui refuse (quoi, code), et chez celui qui demandait. L'essai a dû les chercher sans eux.
5. **Les messages** : une invitation qui ne donne que l'adresse de sa machine mène au conseil d'inverser, et non plus à « adresse impossible ». Sous Docker, l'écran d'invitation dit d'ajouter l'adresse de la machine, sur le réseau local ou le VPN.

Trouvé aussi pour l'image : il manquait meson au Dockerfile depuis que dav1d est compilé par `build.sh`. Le Dockerfile prend maintenant les mêmes paquets que `deploy/package/ffmpeg.sh`. Sous Ubuntu, `docker.io` sans `docker-buildx` ne sait pas construire l'image (voir `deployment.md`).

## Conséquences

- Un paquet de serveur `federation` (tables `federation_*`, une migration), des routes `/api/v1/federation/…` pour les comptes et `/api/v1/federation/peer/…` entre serveurs, une page **Liens** sur le site. Les titres reçus vivent dans les pages habituelles de B.
- À A, une lecture pour B est une session de lecture ordinaire au nom du compte qui partage, sans reprise ni historique pour lui.
- Chaque lecture d'un titre reçu passe par B : deux trajets pour un client de B hors de chez lui.
- Un serveur réinstallé sans sauvegarde de sa clé perd ses liens : il faut de nouvelles invitations.
- TV et téléphone lisent déjà les titres reçus par B ; leurs rangées « Partagés avec moi » viennent au lot 2.

## Liens v2 (2026-12-10)

Fait après l'audit V1 (6.1, 6.2) et les idées de l'étude (§7, §8), avec l'accord du propriétaire, qui accepte de rompre la compatibilité avec les serveurs 1.1.x. Les liens déjà faits continuent de marcher.

- **Preuve d'invitation** (protocole 2, code de version 3).
  - Le secret ne voyage plus. Celui qui accepte envoie `HMAC(SHA-256(secret), clé ‖ lien ‖ invitation)`. L'invitant recalcule la preuve avec l'empreinte du secret qu'il garde.
  - Celui qui répond à une adresse du code ne peut rien en faire : un appareil qui a repris l'adresse de la maison, ou quelqu'un sur le chemin. Une preuve vue en passant ne sert pour aucune autre clé, ni pour aucun autre lien.
  - Un serveur 1.1.x ne lit pas un code de version 3 : il n'envoie donc jamais le secret pour un tel code. Un code de version 2 est refusé avec `peer_outdated` (« l'autre serveur doit être mis à jour »), et le secret brut aussi.
  - Test : `TestInvitationProof`.
- **Graine du lien** : `HMAC(SHA-256(secret), "protoflix-link-seed-v2" ‖ X25519)`, gardée des deux côtés (migration 00069). Les jetons du rendez-vous en viennent (ADR 0052).
  - Chaque côté envoie à la poignée de main une clé X25519 qui ne sert qu'à elle (`meet_key`), puis l'oublie. Le code seul ne donne donc pas la graine : qui lit un jour un vieux message ne peut pas calculer les jetons (relecture de sécurité, M1).
  - Un serveur qui n'envoie pas cette clé est refusé avec `peer_outdated`.
  - Test : `TestInvitationProof`.
- **HTTPS propre au serveur** (§8 de l'étude) : `PROTOFLIX_FEDERATION_TLS_ADDR` ouvre un port réservé aux serveurs liés.
  - Le certificat est fait de la clé d'installation. L'autre serveur l'épingle lui-même : la clé du lien, ou, à la poignée de main, celle dont le code porte l'empreinte.
  - Le lien direct en HTTPS se fait donc sans domaine, sans autorité et sans mandataire. Il suffit d'un port ouvert, ou de l'IPv6.
  - L'invitation porte ce port aux adresses IPv6 publiques et stables de la machine, et au nom donné par `PROTOFLIX_FEDERATION_TLS_PUBLIC`.
  - Les adresses du HTTPS propre s'écrivent `https+pin://`. Pour elles, et pour toute adresse IP, seule la clé épinglée est acceptée. Un nom DynDNS ou une adresse IPv6 repris par quelqu'un d'autre ne passent donc plus avec un certificat d'autorité (relecture de sécurité, M2).
  - À un nom qui n'est pas marqué ainsi, un certificat qui n'est pas la clé épinglée est vérifié comme d'habitude, auprès des autorités du système : l'adresse d'un mandataire marche toujours.
  - Chaque réponse est vérifiée, pas seulement chaque connexion neuve : une connexion du pool ouverte pour la clé d'un lien ne sert plus un autre lien vers la même adresse (relecture de sécurité, B1).
  - Tests : `TestAuthorityOnlyAtAName`, et `TestOwnHTTPSIsPinned`, qui échoue sans cette vérification.
  - Tests : `TestOwnHTTPSIsPinned` et `TestOwnHTTPSLink`, entre deux serveurs complets.
  - Essai réel (2026-12-10) : serveur d'essai sur le portable Ubuntu de la maison (box Free, IPv6 natif), port 8443. Depuis OVH, `curl` en IPv6 vers `/api/v1/federation/peer/hello` : HTTP/2 200, connexion 22 ms, TLS 1.3 fini à 52 ms, réponse à 76 ms. Sans `-k`, curl refuse le certificat, comme prévu : seul un serveur lié, qui épingle la clé, l'accepte. La box Free laisse entrer l'IPv6 vers le portable ; le Pixel, lui, ne répond pas (son pare-feu).
- **Lien mort signalé.**
  - Un lien actif dont l'autre serveur n'a ni répondu ni appelé depuis trois jours est marqué `dead`, et la page des liens le dit.
  - Le compte du lien reçoit une seule notification (`federation.link_dead`), et une autre seulement si le serveur revient puis se tait de nouveau.
  - Test : `TestDeadLinkReportedOnce`.
- **Copie d'une seule saison** : déjà possible depuis le 28 novembre (essai Tulsa King, ci-dessus).

**Décisions du propriétaire (2026-12-10).**
- **Rotation de la clé : à faire maintenant.** la clé d'installation est aussi épinglée par la TV et le téléphone (audit 6.6) et sert au relais push. La changer demande d'annoncer la nouvelle, signée par l'ancienne, à chaque serveur lié et à chaque appareil. Sans cela, les appareils affichent « Ce n'est plus le même serveur ».
- **Conversion chez celui qui reçoit : faite le 11 décembre 2026.** Choix D inversé : quand A ne convertit pas pour ce lien, ne peut pas convertir, ou décoderait ou encoderait l'image sur son processeur alors que B fait tout sur sa carte, A envoie l'original et B le convertit lui-même. B le propose (`receiver` dans la demande de lecture), A décide (`source` dans la réponse). Matroska seulement, sous les plafonds du lien et sous le débit mesuré du côté de B. FFmpeg reste sans réseau : B lui passe le fichier par un tuyau. Le détail et les mesures sont dans [design/federation/conversion-chez-celui-qui-recoit.md](../design/federation/conversion-chez-celui-qui-recoit.md). La copie reste la voie pour un fichier qu'on veut garder.

## Un serveur lié éteint (2026-12-24)

Constat chez le propriétaire : deux films de Paul, identifiés la veille au soir, n'avaient pas d'affiche. Les images d'un titre reçu n'étaient demandées qu'au premier affichage, et ce jour-là son serveur ne répondait plus depuis le matin.

- **Images gardées d'avance.** Après chaque lecture réussie d'un lien, B va chercher les images qui lui manquent (affiches, puis fonds, puis logos ; les plus récents d'abord ; pas les vignettes d'épisodes), une à la fois, 3 000 au plus par lien et la moitié du cache au plus. Une image gardée à une autre taille est servie si A ne répond pas.
- **Taille utile.** `w780` et `w1280` demandaient à A la largeur 1440, donc l'original. Elles demandent maintenant ses tailles ordinaires.
- **Titres grisés.** `origin.offline` dit qu'A n'a pas répondu à la dernière lecture, ou que le lien est arrêté. Le titre reste dans les listes, sans couleurs, et sa page l'explique. Lire reste possible : A est peut-être déjà revenu.
- **Retour rapide.** Un lien muet est redemandé toutes les 2 minutes (15 sinon) jusqu'à ce qu'il compte comme mort (3 jours), et tout de suite quand A appelle. Une lecture qui échoue fait vérifier le lien aussitôt, une fois par minute au plus.
