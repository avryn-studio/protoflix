# ADR 0049 — Module YouTube Music

- **Statut** : **Accepté** le 2026-11-27. Les choix ont été faits par l'utilisateur au fil de l'étude (bibliothèque plutôt qu'écoute, dépôt officiel, Go sans yt-dlp, liens youtube.com, connexion par code) ; le moteur JavaScript a été choisi sur mesures. Module et serveur écrits le même jour, non publiés.
- **Date** : 2026-11-27
- **Précise** : ADR 0017 (téléchargements), ADR 0024 (modules téléchargeables, `network_raw`), ADR 0030 (surfaces), ADR 0036 §3 bis (rangement de la musique).
- **Étude et mesures** : `docs/design/youtube-music/README.md`.

## Contexte

L'utilisateur a YouTube Premium et voulait YouTube Music dans ProtoFlix. Google n'offre aucune API pour écouter : l'API de données donne des listes, jamais le son. Récupérer le son hors des applications de YouTube est contraire à ses conditions ; c'est ce que font yt-dlp et les autres outils.

## Décision

### 1. Des titres ajoutés à la bibliothèque, pas une écoute à la demande

Un lien YouTube collé dans les téléchargements devient des fichiers de la bibliothèque musicale, rangés `Artiste/Album/NN - Titre.opus`. Ils se lisent ensuite partout, hors ligne, sans coupure, comme toute musique, et ne dépendent plus de YouTube. Une écoute à la demande aurait demandé un point d'extension et du code dans chaque client, et se serait arrêtée à chaque changement de YouTube.

### 2. Un module du dépôt officiel, `downloads.ytmusic`

Programme Go statique, confiné comme les autres, catégorie `acquisition`, dépendant de `downloads`. Sa description dit le risque : YouTube peut le bloquer, et la responsabilité de ce qu'on récupère revient à l'administrateur. Le publier, c'est le distribuer, avec le risque de retrait que `ProtoFlix modules et extensions.md` décrit.

### 3. En Go, sans yt-dlp

Le yt-dlp autonome et Deno sont liés à la glibc : sous le confinement, qui ne laisse lire que `bin/` et le dossier de données, ils ne démarrent pas. Le module reprend donc la seule partie YouTube de yt-dlp :

- le client `tv_samsung` (`TVHTML5` 5.20260707) pour le lecteur, et `WEB_REMIX` pour les albums, playlists et titres de YouTube Music ;
- le **solveur de yt-dlp** (`yt-dlp-ejs` 0.8.0, Unlicense, MIT, ISC) pour les défis du lecteur, recopié tel quel dans `solver/` ;
- l'attente des publicités d'avant le titre, sans laquelle le son répond `403`.

Le son est recopié du WebM en Ogg Opus sans être décodé, avec ses étiquettes et la pochette de son album (`METADATA_BLOCK_PICTURE`).

### 4. Moteur JavaScript : QuickJS de `modernc.org/quickjs`

goja demandait 0,9 à 1,3 Gio pour préparer le lecteur de YouTube, au-delà de la limite de 1 Gio des modules ; QuickJS-NG sous wazero était huit fois plus lent. QuickJS de modernc passe sous 256 Mio (Pixel 6, confiné), et ses dépendances sont déjà celles du serveur par `modernc.org/sqlite` : seuls `quickjs` et `libquickjs` sont nouveaux.

### 5. Les liens

`music.youtube.com` (titre, album `browse/MPREb_…`, playlist `playlist?list=`), et sur YouTube les vidéos (`watch?v=`, `youtu.be/`, `shorts/`) et les playlists, certaines musiques n'existant que là ; d'une vidéo, seul le son est gardé. Un tel lien va toujours au module, jamais à un débrideur ni à la règle des routes (`ytmusic_unavailable` sans le module). Il reste un téléchargement `url` en route `direct` : aucune migration.

### 6. Le compte, facultatif, connecté par code

Sans compte : Opus à environ 128 kb/s, et quelques secondes d'attente par titre. Avec un compte YouTube Premium : Opus à 256 kb/s (format 774), sans attente. La connexion se fait comme sur une TV (RFC 8628) : la page du module, pour les administrateurs, montre un code à saisir sur google.com/device. Le module se présente alors comme l'application YouTube pour TV, avec son identifiant. Le jeton de renouvellement reste dans le dossier de données du module, n'est jamais montré, et part avec la purge. Les cookies du navigateur, essayés d'abord, demandaient une manipulation jugée trop pénible.

### 7. Côté serveur : le BitTorrent généralisé

Le module parle comme BitTorrent (`ytmusic.add`, `ytmusic.status`, `ytmusic.stop`, fichiers dans `ytmusic/` de son dossier de données). Le service des téléchargements fait passer les deux par le même code (`runRemote`, `takeRemote`) : tailles vérifiées, fichiers repris un à un, chemins et liens contrôlés, rien n'est cru du module.

## Conséquences

- **Entretien.** YouTube change souvent ; chaque correction YouTube de yt-dlp est à reporter à la main, le solveur à recopier. Les versions de clients sont rassemblées en tête de `yt.go`.
- **Blocage.** Google peut refuser le client TV, l'identifiant de connexion, ou l'adresse du serveur, du jour au lendemain ; il l'aurait déjà fait fin 2024 pour la connexion par code de yt-dlp.
- **Un lien à la fois**, pour ménager YouTube : un album de 10 titres prend environ 1 min 10 s sans compte, 6 s avec Premium pour 4 titres.
- **Une vidéo** n'a pas d'album : elle devient un single, sa chaîne pour artiste, son titre pour album.

## Pas encore fait

- Les titres aimés et les playlists privées du compte : le client `WEB_REMIX` refuse le jeton de la connexion par code.
- Une page de recherche dans ProtoFlix, avec un bouton « Ajouter » : il faudrait qu'un module puisse créer un téléchargement.
- Plusieurs titres en parallèle, pour recouvrir l'attente des publicités.
- La publication dans le dépôt officiel. (Essayé le 2026-11-28 sur le Pixel, dans le vrai site, avec un compte Premium : un album de 10 titres en 22 s, à 256 kb/s.)
- Un clip que YouTube Music ne rattache à aucun album arrive en single sans pochette : la vignette de la vidéo pourrait en servir.
