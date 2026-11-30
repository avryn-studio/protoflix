# ProtoFlix pour Android TV : plan produit

Le client du salon. Il complète `PRODUCT.md`, qui reste la référence du produit, et suit ses principes : prouver avant d'afficher, qualité d'origine par défaut, un contrat et plusieurs clients.

## À quoi sert ce client

Regarder sa bibliothèque depuis le canapé. La personne allume, reprend sa série ou choisit un film, et le film démarre. Tout le reste s'efface.

La gestion du serveur (bibliothèques, tâches, utilisateurs, modules, téléchargements) reste sur le web : à la télécommande, ce serait moins bien que sur un ordinateur. Le client TV dit où aller, il ne refait pas la console.

## Ce qui fait réussir ce client

| Promesse | Mesure | Cible | Mesuré sur la TV de référence |
| --- | --- | --- | --- |
| Il s'ouvre vite | démarrage à froid (`am start -W`) | meilleur que Jellyfin sur le même appareil | atteinte en 0.2.9 : médiane 373 ms contre 433 ms. Voir [mesures.md](mesures.md) |
| Il reste léger | taille de l'APK ; mémoire au repos sur l'accueil (PSS) | moins que Jellyfin | **atteinte** après la 0.2.10 : APK de 6,7 Mo, 10,5 Mo sur la TV, contre 15,7 Mo pour Jellyfin ; mémoire du même ordre. Voir [mesures.md](mesures.md) |
| La télécommande ne traîne jamais | images lentes pendant un parcours de l'accueil (`gfxinfo`) | moins de 5 % au réglage Auto ; **non atteinte** : 6,3 à 6,5 % en 0.2.9, contre 10,9 à 12,5 % pour Jellyfin 0.20.1 sur le même parcours | voir [mesures.md](mesures.md) |
| Le film garde sa qualité | part des lectures en lecture directe sur les fichiers 4K HDR | la lecture directe dès que la TV déclare le format | **atteinte** : 60 cas sur 61 du corpus 4K en lecture directe, le 61e étant du Dolby Vision 5 que la TV ne déclare pas ; 14 lectures réelles sur 14 depuis le 2026-11-24. Voir [mesures.md](mesures.md) |
| Chaque compromis est expliqué | le panneau « À propos de cette lecture » montre le plan et ses raisons | 100 % des lectures | fait |

**Appareil de référence** : la TV du propriétaire, HYUNDAI 4K Android TV (Realtek RTD2851A, 4 cœurs, userland 32 bits, 2 Go de RAM, Android 14, HDR10 et HLG). C'est un plancher volontaire : ce qui est fluide ici l'est partout.

## Parcours

1. **Premier lancement** : le serveur trouvé sur le réseau ou son adresse, puis un code à saisir sur un téléphone déjà connecté (ou e-mail et mot de passe). Un serveur injoignable ou qui n'est pas ProtoFlix est dit en clair.
2. **Retour** : l'app rouvre directement sur l'accueil. Si la session a expiré, les comptes déjà connus sur cette TV sont proposés.
3. **Reprendre** : étage « Reprendre », OK, le film repart à sa position.
4. **Choisir** : monter ou descendre d'étage, gauche ou droite pour changer de titre, OK pour la fiche, touche lecture pour lancer directement.
5. **Regarder** : OK met en pause. Gauche et droite sautent de 10 et 30 s. Haut ou bas ouvre les commandes : ligne du film avec aperçu, pistes, épisodes, plan de lecture.
6. **Enchaîner** : passer le générique, épisode suivant, compte à rebours de 10 s à la fin.

## Périmètre

### V1 (construite)

- Connexion : serveur, compte, comptes mémorisés sur l'appareil, code rapide.
- Accueil « Les étages » : À la une, Reprendre, Films récents, Séries récentes, En 4K, Ma liste. Un étage vide n'existe pas. Un titre ajouté au serveur apparaît seul, ici comme dans les grilles : au retour sur l'app et toutes les 2 minutes tant qu'elle est au premier plan, sans déplacer le curseur.
- Films et séries : grille d'affiches paginée, genres, tri, bandeau du titre sous le focus.
- Fiche : image, logo, synopsis, badges, pistes, reprendre ou recommencer, bande-annonce, Ma liste, saisons et épisodes avec le résumé de celui sous la télécommande, distribution en photos, saga, même genre. Une personne ouvre ce qu'elle a fait. Une bande-annonce gardée avec le film se lit dans l'app ; une vidéo YouTube s'ouvre dans l'app YouTube, si la TV l'a, et le bouton le dit.
- Ma bibliothèque, si le compte a envoyé quelque chose dans son espace privé : ses vidéos en rangée, puis ses photos par mois. Une photo s'ouvre en plein écran ; gauche et droite parcourent l'album, OK masque ce qui est écrit, la touche lecture lance un diaporama qui garde l'écran allumé. Visible de ce compte seul ; l'envoi reste sur le web.
- Musique, si le serveur en sert à ce compte : écoutés dernièrement, puis tous les albums ; un album montre sa pochette, son format et ses pistes ; la lecture en cours garde l'écran allumé, gauche et droite changent de piste, bas l'arrête. Retour la laisse jouer : la musique continue pendant qu'on parcourt l'app et derrière l'économiseur d'écran, tenue par un service de premier plan, et un point sur Musique ramène à elle ; un film, une chaîne ou une bande-annonce l'arrête, comme la déconnexion ou un quart d'heure en pause. Un album mène à son artiste et à ses autres albums. La recherche trouve aussi artistes, albums et pistes ; une piste joue son album à partir d'elle. Construite sans bibliothèque musicale sur le serveur d'essai : jamais vue sur la TV. Les listes de lecture du compte s'écoutent comme un album ; on les crée et les range sur le web.
- Historique, onglet de Ma liste : ce qui a été vu jusqu'au bout, le plus récent d'abord, avec le jour.
- Recherche : clavier toujours à l'écran, résultats à mesure des lettres, ajouts récents avant la première.
- TV en direct, si le serveur a des chaînes : le programme en grand, bande « en ce moment » par thème, numéro tapé à la télécommande ; onglet Enregistrements quand la box en a et que l'administrateur les a activés, lus en plein écran avec avance et recul ; lecteur avec programme et horaires, zapping, liste des chaînes, pause et retour au direct.
- Lecteur : lecture directe, remux, transcodage, saut hors de la partie produite, pistes audio, sous-titres texte et image, qualité, chapitres, aperçus, passer le récap, le générique de début et la fin, épisode suivant, plan de lecture expliqué. Un administrateur, ou un compte qui peut télécharger, cherche des sous-titres en ligne depuis le panneau des pistes, ceux faits pour ce fichier d'abord : le serveur garde la piste pour tous les comptes, et elle s'affiche aussitôt. En qualité « auto », l'app envoie son débit et son avance mesurés et applique le conseil du serveur (ADR 0026) ; le plan de lecture dit pourquoi la qualité a changé. Une qualité choisie à la main n'est jamais touchée.
- Réglages : effets (préréglages et chaque effet séparément), lecture, compte, capacités détectées.
- Langues : français et anglais, selon la langue du compte.

### V1.1 (construite, sauf le profil de référence)

| Sujet | État |
| --- | --- |
| Connexion par code à l'écran et QR | fait. Le code est l'écran par défaut, le mot de passe à un appui. `/appareil` sur le web, routes `auth/pairings` |
| Découverte du serveur sur le réseau local | fait. Annonce mDNS `_protoflix._tcp`, désactivable par `PROTOFLIX_DISCOVERY=off` |
| Guide des programmes TV | fait. Onglet Guide de la TV en direct, 6 h à venir |
| Préférences de langues éditables sur la TV | fait. Réglages › Lecture, gardées sur le serveur |
| Rangée « Reprendre » sur l'accueil Android | fait. Rangée Watch Next, avec image et progression |
| Profil de référence (baseline) généré sur la TV | **pas fait** : l'outil standard désinstalle l'application après son test et déconnecterait le propriétaire. Élargir les règles à la main n'a rien apporté de mesurable (voir [mesures.md](mesures.md)) |

### Modules (prête)

L'application lit les modules actifs du serveur (`GET /api/v1/modules`, ADR 0022) au démarrage puis chaque minute au premier plan, et n'affiche que ce qu'ils permettent : TV en direct (`livetv.*`), enregistrements (`livetv.freebox`), sous-titres en ligne (`subtitles.opensubtitles`). Un module activé ou coupé montre ou retire ses pages sans relancer l'application. Un module qu'elle ne connaît pas n'y apparaît pas : un module n'envoie aucun code aux clients (ADR 0024), ce qu'il ajoute arrive par le contrat, et l'application le prend en charge dans une version suivante, livrée par le serveur. Un serveur plus ancien qui ne donne pas la liste reste servi comme avant : chaque page essaie sa route.

Les modules connus au 2026-11-08 (ADR 0022 pour les intégrés, ADR 0024 pour les externes) et ce que la TV en montre :

| Module | Ce qu'il apporte | Sur la TV |
| --- | --- | --- |
| `livetv.freebox`, `livetv.iptv` | TV en direct, guide ; enregistrements avec la Freebox | page TV en direct, onglet Enregistrements |
| `subtitles.opensubtitles` | sous-titres trouvés en ligne et gardés par le serveur | « Chercher en ligne… » dans le panneau des pistes, avec la mention du service, le quota du jour, les résultats déjà gardés grisés et chaque refus expliqué |
| `downloads`, `downloads.bittorrent`, `debrid.megadebrid`, `client.qbittorrent`, `client.transmission`, `search.torznab` | téléchargements, débrideur, clients torrent, recherche par indexeurs | rien : ce sont des outils de gestion, laissés au web (voir « Hors périmètre ») ; ce qu'ils ajoutent aux bibliothèques apparaît comme le reste |
| `music` | musique | pas un module dans le catalogue tant qu'il est « planifié » : l'entrée Musique suit la présence d'albums, pas la liste des modules |
| Sous-titres générés par une IA (lot 6, mis de côté) | une piste de plus, comme les sous-titres gardés | rien à prévoir : s'il revient, il passera par les surfaces |

**Les surfaces (ADR 0030)** sont la base commune : un module déclare ce qu'il montre en blocs (liste, cartes, chiffres, texte, boutons, formulaire, état vide, avertissement), l'administrateur choisit pour chaque client s'il s'affiche et pour qui, et l'application le dessine à sa façon. Un module qui s'en tient à ces blocs apparaît sur la TV sans nouvelle version. L'application les place ainsi :

| Emplacement | Sur la TV |
| --- | --- |
| `nav` | une entrée du rail, avant Réglages, qui ouvre la page du module |
| `title` | une section de la fiche, sous ses boutons |
| `title.action` | un bouton de la fiche, qui ouvre un panneau |
| `player` | une ligne « Plus » du panneau des pistes, ouverte au moment du film |
| `home` | un étage de l'accueil après ceux de l'app, nommé par le module : une carte qui mène à un titre du catalogue est ce titre (image, logo, résumé), une autre montre l'image et les textes du module, et OK fait son action |

Une page se relit selon ce que le module demande (`refresh_s`, avec l'`ETag`), seulement à l'écran et au premier plan. Un bloc inconnu est sauté ; s'il est marqué indispensable, une ligne invite à mettre l'application à jour. Ses tests lisent les exemples du contrat (`api/surfaces/examples`), les mêmes que le serveur et le site.

L'application lit la version 2 des blocs et l'annonce (`blocks=2`) :

- **En-tête** : il remplace le titre de la page, avec son image, sa couleur, ses chiffres et jusqu'à quatre boutons.
- **Grande carte** : elle est dessinée comme l'étage du haut de l'accueil.
- **Onglets** : ils relisent la page avec leur paramètre.
- **Courbe** : elle est tracée sans bibliothèque.
- **Recherche** : la page prend la forme de celle de l'app, avec le clavier de la télécommande à gauche et les résultats à droite. La page est relue après la pause demandée (`debounce_ms`), à partir de la longueur minimale (`min_length`).
- **Lignes et cartes** : elles gagnent leurs détails, leur affiche et le texte de leur progression. Celles qui ont des actions portent un chevron ; OK ouvre un panneau latéral de quatre actions au plus.
- **Direct** : quand la page donne `live_s`, seules les parties marquées `live` sont relues par `/live`, à ce rythme, et changées en place. Une réponse `reload` relit la page entière.
- **Blocs réservés à d'autres clients** : ils sont écartés, comme le champ d'envoi de fichier, qui appartient au site.

Pour un gros module qui sort de ce vocabulaire, l'ordre est le même qu'avant : son point d'extension entre dans le contrat OpenAPI, l'application le prend en charge et le montre seulement quand le module est actif, puis la nouvelle version arrive sur les TV par la mise à jour depuis le serveur.

### Mises à jour (construites)

L'application se met à jour depuis son propre serveur, jamais d'ailleurs : elle ne se décale donc jamais de l'API qu'elle parle. Le paquet du serveur porte l'APK à côté de l'interface web (`/usr/share/protoflix/clients`, ou `PROTOFLIX_CLIENTS_DIR`), et `GET /api/v1/clients/android-tv` en donne la version et l'empreinte.

- La TV regarde au démarrage puis deux fois par jour. Une version plus récente met un point sur Réglages dans le rail, et Réglages › À propos propose « Mettre à jour » : un appui, puis la confirmation d'Android. Jamais en silence, jamais pendant une lecture.
- Le fichier doit avoir l'empreinte annoncée, et Android le refuse s'il n'est pas signé comme l'application installée.
- La première fois, Android demande d'autoriser ProtoFlix à installer des applications : un réglage de sécurité de la TV, laissé à son propriétaire.
- La clé de signature est hors du dépôt, sur la machine qui publie (`~/.protoflix/android-tv`). Perdue, chaque TV devrait désinstaller l'application pour en changer : une copie hors ligne s'impose, comme pour la clé racine des modules.
- Le Play Store viendra ensuite, pour des mises à jour sans confirmation.

### Ensuite

| Sujet | Pourquoi | Dépend de |
| --- | --- | --- |
| Bouton « Passer le récap » sur le web | le serveur le donne déjà | `markers` de type `recap` |

### Hors périmètre

- Gestion du serveur et téléchargements : le web.
- Lecture hors ligne : aucune route ; une TV n'en a pas l'usage.
- Toute fonction d'abonnement ou de paiement : interdit par `PRODUCT.md`.

## Effets : le réglage qui rend l'app légère

Les effets sont nommés par ce qu'on voit à l'écran, pas par leur technique, et chacun se coupe seul.

| Effet | Cinéma | Équilibré | Léger |
| --- | --- | --- | --- |
| Fondus entre images | oui | oui | non |
| Dérive lente de l'image | oui | non | non |
| Couleur du titre | oui | oui | non |
| Mouvement sous le focus | oui | oui | non |
| Mise en scène (image du titre derrière le rideau, mise au point, lueur sous les commandes) | oui | non | non |
| Images de fond nettes (1280 px, 32 bits) | oui | oui | non (960 px, 16 bits) |

**Auto** choisit selon la mémoire réelle de l'appareil : moins de 1,6 Go ou appareil déclaré « petite mémoire » donne Léger, moins de 3,5 Go donne Équilibré, au-delà Cinéma. Le réglage indique ce qu'il a choisi (« Auto (Équilibré) »). « Supprimer les animations » du système l'emporte toujours. Un compteur d'images mesurées s'affiche à la demande.

## Risques et décisions ouvertes

| Sujet | État | Proposition |
| --- | --- | --- |
| Distribution de l'APK | par le serveur, signée avec sa clé définitive depuis le 2026-11-08 | le Play Store ensuite ; garder une copie hors ligne de la clé |
| Profil `androidtv@1` | ajouté côté serveur et déployé sur le Pixel | sans lui, un serveur plus ancien envoie le format le plus sûr et le dit dans le plan |
| Capacités « détectées » | lues des décodeurs de la TV | les passer « validées » seulement après mesure sur le corpus (`docs/testing/media-corpus.md`) |
