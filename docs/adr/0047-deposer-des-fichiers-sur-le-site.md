# ADR 0047 — Déposer des fichiers sur le site

- **Statut** : **Accepté** le 2026-11-11 par l'utilisateur (« Accepté, code-le »). Implémenté le même jour : serveur (`downloads/upload.go`, migration 46), contrat, site (`lib/drops.ts`, `DropZone` sur Films, Séries, Musique).
- **Date** : 2026-11-11
- **Précise** : ADR 0017 (téléchargements), ADR 0018 (envoi reprenable vers « Ma bibliothèque »), ADR 0035 (archives, §7 : extraction pendant l'arrivée et dossier `.protoflix`), ADR 0036 (rangement).

## Contexte

L'utilisateur veut glisser-déposer des vidéos, des sons, des dossiers entiers ou des archives (ZIP, RAR) sur les pages Films, Séries et Musique du site, et qu'ils prennent **exactement le chemin d'un téléchargement** : vérification par ffprobe, extraction des archives, rangement (films, séries, `Artiste/Album`, questions « film ou série ? » et « quel album ? »).

Deux choses existent déjà : l'envoi reprenable de « Ma bibliothèque » (ADR 0018 : on annonce la taille, puis des morceaux `PATCH` à leur décalage, `HEAD` pour savoir où le serveur en est, sur le modèle de tus) ; et le job `downloads.fetch`, dont la fin (`unpack`, `checkMedia`, `place`) ne dépend pas de la source.

Sur le Pixel, le dossier d'arrivée et les bibliothèques sont deux montages du même disque : un lien entre eux échoue, et l'import devient une copie. Il faut écrire là où le fichier finira.

## Décision

### 1. Un dépôt est un téléchargement de source `upload`

- Le site **annonce** le dépôt : `POST /api/v1/downloads/uploads` avec la bibliothèque visée et la liste des fichiers (nom, taille, chemin relatif dans le dossier déposé). Le serveur crée un **téléchargement** (`source_kind: upload`, route `direct`) qui apparaît tout de suite dans la file, avec sa progression, comme les autres.
- **Un fichier ou une archive déposés seuls = un téléchargement. Un dossier = un téléchargement**, comme un torrent de plusieurs fichiers : un album reste un seul élément de la file, une seule question « quel album ? » au plus. Une archive trouvée dans un dossier est envoyée à part, comme si elle avait été déposée seule (l'extraction suit un téléchargement par archive).
- Le site ne garde que les vidéos, sons et archives (par l'extension, pour ne pas envoyer pour rien les `.nfo`, images, `.txt`) ; le serveur ne s'y fie pas.
- La liste des fichiers est gardée **scellée**, comme le lien d'un téléchargement (colonne `source_sealed`). Une migration (n° 46) ajoute `upload` aux valeurs permises de `source_kind`.

### 2. Les octets : le protocole de l'ADR 0018

- `HEAD /api/v1/downloads/{id}/files/{n}` donne `Upload-Offset` ; `PATCH` avec `Content-Type: application/offset+octet-stream` et `Upload-Offset` ajoute un morceau (16 Mio côté site). Un décalage faux répond 409 avec le bon : **reprise** après une coupure, un rechargement ou une mise en veille. Le site retient chaque dépôt (nom, taille, date des fichiers) : redéposer les mêmes fichiers reprend où on en était.
- Le corps est lu en flux, jamais en mémoire, et coupé à la taille annoncée. Le délai de lecture du serveur est repoussé à chaque lecture (comme pour « Ma bibliothèque »).
- Sans morceau pendant 10 minutes, le dépôt passe **en pause** (« Envoi interrompu : redéposez les mêmes fichiers pour reprendre »). Une pause ou une suppression dans la file arrête l'envoi.

### 3. Les mêmes bornes qu'un téléchargement, avant le premier octet

À l'annonce, puis à chaque morceau :

- **droits** : ceux d'un téléchargement (`MayDownloadTo` : administrateur partout, sinon `downloads_allowed` et bibliothèque ouverte aux téléchargements ; l'espace privé si le quota le permet), revérifiés par `MayDownload` à chaque morceau et au job ;
- **taille** : chaque fichier sous `max_file_gib` ; vers l'espace privé, le total sous ce qu'il reste du quota ;
- **disque** : la réserve du module, comptée sur ce qui reste à recevoir, sur le disque où l'on écrit ;
- **nombre** : 500 fichiers par dossier au plus, 100 téléchargements en cours par compte (la règle existante).

Un morceau qui dépasse la taille annoncée est refusé et rien n'en est gardé au-delà.

### 4. Écrire à côté de la bibliothèque

Chaque fichier reçu est écrit sous un **nom choisi par le serveur** (`<id>.<n>.up.part`) dans le dossier caché `.protoflix` de la bibliothèque visée (celui de l'ADR 0035, §7), avec les mêmes précautions (dossier ordinaire, pas un lien). Le rangement final est alors un lien, pas une copie. Bibliothèque hors ligne : le dépôt est refusé (409 `library_offline`) plutôt qu'écrit dans le dossier d'arrivée, d'où il faudrait le copier (écart à la proposition, décidé en codant).

**Les chemins envoyés par le navigateur ne servent jamais de chemins**, comme ceux d'une archive : ils ne disent que ce que le fichier est (nom de l'album, de la série, numéro d'épisode), à travers `arrivedAs` et `storage.SafeName`. Un nom absolu, avec `..`, un lecteur Windows ou un caractère nul refuse le dépôt entier (`upload_unsafe`).

### 5. La suite : le job `downloads.fetch`, sans rien de nouveau

Quand tous les fichiers sont là, le job démarre et, au lieu d'aller chercher le fichier, prend ceux reçus : archive → `unpack` ; sinon `checkMedia` puis `place`, fichier par fichier pour un dossier (comme `takeTorrent`). Les questions « film ou série ? » et « quel album ? » se posent de la même façon, les fichiers restant où ils sont jusqu'à la réponse.

**Archive : extraction pendant l'envoi.** Dès les premiers octets d'un ZIP ou d'un RAR, l'extraction anticipée (§7 de l'ADR 0035) suit le fichier qui grandit, d'un morceau à l'autre ; elle s'arrête à une pause et reprend avec l'envoi.

### 6. Sur le site

Sur Films, Séries et Musique, déposer des fichiers montre une zone « Déposer pour ajouter à … ». La destination est la bibliothèque de ce genre que le compte peut remplir : s'il y en a une, c'est elle ; s'il y en a plusieurs, le site demande laquelle ; aucune, la zone dit pourquoi (droit ou bibliothèque fermée). Rien ne s'affiche pour un compte sans droit. L'envoi continue en changeant de page (la file vit hors de la page, comme celle de « Ma bibliothèque ») ; la page Téléchargements montre la progression.

## Alternatives

- **Passer par « Ma bibliothèque » puis déplacer** : deux chemins, un fichier copié entre montages, pas de rangement.
- **Un job d'envoi à part** : il dupliquerait la file, les états, la reprise, les questions. Le téléchargement existant fait déjà tout cela.
- **Formulaire `multipart` en une fois** : pas de reprise, un film de 40 Gio perdu à la moindre coupure, et les proxys coupent les gros corps.
- **Bibliothèque tus** : une dépendance pour quatre en-têtes que le serveur gère déjà (ADR 0018).

## Conséquences

- Migration 46 (table `downloads` reconstruite pour la contrainte) : sur le Pixel, à appliquer avec le script complet.
- Le contrat (`api/openapi.yaml`) gagne trois routes et la valeur `upload` ; la doc des téléchargements décrit le dépôt.
- Un envoi abandonné garde ses morceaux jusqu'à la suppression dans la file ; la vérification du module retire les `.up.part` sans téléchargement, et met en pause les dépôts qu'un redémarrage a laissés en réception.
- Un dépôt reprend après un rechargement de la page : le site retient, dans le navigateur, le téléchargement de chaque groupe de fichiers (chemin, taille, date) et demande au serveur où en est chacun (`GET /downloads/{id}/files`).
- Un dossier de plus de 500 fichiers part en plusieurs téléchargements.

## Critères d'acceptation

- Un film, un dossier d'album et une archive déposés sur le site arrivent rangés dans la bonne bibliothèque.
- Tests serveur : fichier piégé (pas un média, archive hostile), dépassement de taille (annoncée et réelle), quota, noms dangereux, décalage faux, reprise.
- Tests du site : choix de la destination, filtrage, reprise.
