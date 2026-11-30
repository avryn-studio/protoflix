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
4. **Le lien appartient à un compte de chaque côté.** Créer un lien demande d'être administrateur, ou d'être autorisé par un administrateur (table `federation_accounts`). On ne partage que ce qu'on voit, et seulement tant qu'on le voit. Chez B, le lien n'est vu que par le compte qui l'a accepté, sauf s'il l'ouvre à d'autres comptes de B, dans leurs propres droits.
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
