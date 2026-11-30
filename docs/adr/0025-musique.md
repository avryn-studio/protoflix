# ADR 0025 — La musique dans le catalogue

- **Statut** : Accepté le 2026-11-07 (l'utilisateur a demandé de passer à la musique ; choix techniques de l'architecture)
- **Date** : 2026-11-07

## Contexte

Le client web a des pages de musique sur des données de démonstration, le serveur n'a qu'un type de bibliothèque `music`, sans rien derrière. `data-model.md` §6 demandait un ADR avant d'étendre `media_items`.

## Décision

- **Un album et une piste sont des `media_items`** : `album` à la racine, `track` son enfant. Une piste a ses éditions, versions et fichiers comme un épisode. Droits par bibliothèque, sessions de lecture, jetons, progression et absences de fichiers sont donc les mêmes, sans code propre à la musique.
- **Ce qui est propre à la musique est à côté** : `music_artists` (par bibliothèque), `music_albums`, `music_tracks`, et les étiquettes du fichier dans `media_files.tags`.
- **API à part, `/api/v1/music/*`.** Les albums et pistes n'apparaissent pas dans `/items`, l'accueil, « Reprendre », l'historique ni la recherche de films : leurs vues et leur tri n'ont rien à voir. Une piste se lance comme le reste, par `POST /api/v1/playback/sessions`.
- **Identification par étiquettes**, jamais par un service en ligne pour commencer :
  - titre, artiste, album, artiste de l'album, piste, disque, date, genre, compilation, identifiants MusicBrainz lus par ffprobe ;
  - à défaut, le chemin (`Artiste/Album (année)/01 - Titre.flac`, `CD2/`).
  - Il faut l'analyse pour identifier : dans une bibliothèque de musique, un fichier attend d'être analysé.
- **Regroupement** : un album se reconnaît à son nom et à l'artiste de l'album. Sans cette étiquette, à son nom et à son dossier : une compilation mal étiquetée reste un seul album, attribué à « Artistes variés » dès que deux artistes y figurent.
- **Une piste se reconnaît à sa place et à son titre.** Une étiquette de numéro fausse ou répétée ne fait donc pas disparaître un morceau. Le même morceau au même endroit, dans un autre format, devient une autre version.
- **Pochette** : image du dossier (`cover`, `folder`, `front`, `album`), sinon celle intégrée au fichier. Lue au premier affichage, type jugé sur les octets, mise en cache.
- **Lecture** : directe quand le navigateur lit le format (MP3, FLAC, AAC, Opus, Vorbis, WAV selon le client), sans perte et sans charge. Sinon conversion en AAC par le moteur existant (ALAC hors Safari, WMA, APE, DSD…).
- **Âge** : une piste n'a pas de classification. Un album compte pour tous les publics ; pour réserver une bibliothèque, l'administrateur n'en donne pas le droit.

## Reconstruction de `media_items`

Ajouter des valeurs au `CHECK` de `kind` et à son déclencheur demande de reconstruire la table, comme le prescrit SQLite : clés étrangères désactivées, sinon le `DROP` effacerait tout ce qui dépend des œuvres. La migration tourne donc hors de la transaction de goose, dans sa propre transaction, et vérifie `foreign_key_check`. `migrate up` fait une sauvegarde avant. Un test s'assure que sessions, progression et listes survivent.

## Alternatives

- **Tables séparées pour tout** : rejeté, il aurait fallu doubler sessions, jetons et progression, dont les clés étrangères visent `media_items`.
- **`PRAGMA writable_schema`** pour changer le `CHECK` sans recopier : moins de lignes, mais une erreur corrompt tout le schéma.
- **Interroger MusicBrainz dès l'identification** : non. C'est un module activable (ADR 0016, 0022), qui passe après, un album par seconde au plus : il ne donne qu'une pochette et une année quand les fichiers n'en ont pas, et seulement si le titre et l'artiste correspondent. La musique de l'espace privé n'y va jamais. Le service est souvent occupé : la passe s'arrête et reprend à l'heure suivante.

## Pas dans ce lot

Paroles, ReplayGain appliqué à la lecture (les valeurs sont conservées), enchaînement sans blanc, pochettes redimensionnées, musique de la bibliothèque privée (ADR 0018).

## Conséquences

- (+) Rien de neuf à sécuriser pour les droits et la lecture : le même chemin, déjà relu le 2026-11-07.
- (−) Toute la bibliothèque est réanalysée une fois, pour lire les étiquettes (`ParserVersion` 5).
- (−) La recherche de musique est un parcours du titre (`LIKE`), suffisant pour une collection personnelle, sans index plein texte ; à revoir si une mesure le demande.
