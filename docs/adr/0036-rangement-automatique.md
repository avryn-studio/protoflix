# ADR 0036 — Rangement automatique des téléchargements

- **Statut** : **Accepté** le 2026-11-08 par l'utilisateur : rangement par dossiers, choix automatique de la bibliothèque, fichiers jamais renommés ; « pour un film / série qui ne serait pas détecté, il faut demander » (voir §1 bis).
- **Date** : 2026-11-08
- **Précise** : ADR 0017 (import d'un téléchargement), ADR 0035 (archives). S'appuie sur `internal/catalog/naming` (`docs/media/naming.md`).
- **Complété le 2026-11-10** : la musique, rangée par album (§3 bis), à la demande de l'utilisateur après un essai avec une archive d'album dont le nom ne disait rien (`Lova-Wawacity.top.rar`).

## Contexte

Aujourd'hui, un fichier téléchargé est posé **à la racine** du premier dossier de la bibliothèque choisie, sous son nom d'origine. Une saison de série arrive en vrac à côté des films, et c'est à la personne de choisir la bonne bibliothèque.

L'utilisateur (2026-11-08) : il faut reconnaître si une archive, et plus largement un téléchargement, contient **un film ou une série**, le ranger **au bon endroit**, créer **le dossier de la série et celui de la saison** si besoin, et que tout se range seul, « pour garder quelque chose d'organisé, sans se prendre la tête ».

Le serveur sait déjà lire un nom : `naming.ParseEpisode` (S02E03, 2x03, dossier « Saison 2 »…) et `naming.ParseMovie` (titre, année), utilisés par le scan. `naming.IsExtra` reconnaît les bandes-annonces et les *samples*.

## Décision

### 1. Reconnaître chaque fichier

Pour chaque fichier qui va entrer dans une bibliothèque (lien direct, débridage, torrent, client, archive), le serveur lit son chemin **tel qu'il est arrivé** (dossiers du torrent ou de l'archive compris, puis nom du téléchargement) :

| Ce que dit le nom | Nature |
| --- | --- |
| saison et épisode trouvés (`ParseEpisode`) | **épisode** |
| extension audio | **musique** |
| un *sample*, une bande-annonce (`IsExtra`) | **ignoré** : il n'entre pas dans la bibliothèque |
| une année trouvée (`ParseMovie`), sans saison ni épisode | **film** |
| ni épisode, ni année, ni son | **à demander** (§1 bis) |

### 1 bis. Ce qui n'est pas reconnu : on demande

Décision de l'utilisateur : un fichier qu'on ne sait pas classer n'est pas rangé au hasard.

- Le téléchargement s'arrête **avant l'import**, le fichier gardé dans le dossier d'arrivée : état `paused`, code `needs_choice`, « Film ou série ? ProtoFlix n'a pas su le dire d'après le nom. » Rien de nouveau dans la base : un téléchargement en pause sait déjà attendre et reprendre.
- La ligne propose deux actions, sur le site et sur la TV (surface `downloads.queue`) : **« C'est un film »**, **« C'est une série »**. Le titre est celui lu dans le nom ; saison et épisode viennent du nom quand il les porte, sinon `Saison 1`. (Un champ pour corriger le titre avait été envisagé ; il demanderait une colonne de plus, et le titre lu suffit en pratique : écarté au codage, le 2026-11-08.)
- Le choix fixe la bibliothèque (la plus ancienne de cette sorte où le propriétaire peut télécharger) et reprend le téléchargement (`PATCH /downloads/{id}` avec `action: classify`, `kind: movie|series`). Pour une archive ou un torrent de plusieurs fichiers, on ne demande qu'une fois, avant le premier import : le choix vaut pour toute la suite du téléchargement.
- **L'identifiant TMDB, si on veut** (demande de l'utilisateur, 2026-11-08 : « il faut pouvoir ignorer ça »). Au même moment, on peut donner le numéro TMDB de l'œuvre ou son lien themoviedb.org. Sur le site, c'est un champ facultatif à côté des deux boutons ; sur la TV, une troisième action, « Avec l'ID TMDB », ouvre un formulaire (sorte, puis identifiant). Les deux boutons rapides l'ignorent. L'import l'écrit à côté des fichiers, dans le NFO d'une ligne que le catalogue lit déjà (`<fichier>.nfo` pour un film, `tvshow.nfo` dans le dossier de la série), sans remplacer un NFO existant. Il est gardé entre la réponse et l'import dans `downloads.tmdb_id` (migration 00040).
- Ne s'applique qu'en destination « Automatique », et dans une bibliothèque Films ou Séries choisie à la main quand le nom ne dit rien (un film sans année va alors dans `Titre/`, sans demander : la sorte est connue).
- Un son n'est jamais « à demander » pour sa sorte : son extension le dit. Ce qui peut manquer, c'est son album : on le demande aussi (§3 bis), avec le code `needs_album`.

### 2. Choisir la bibliothèque : « Automatique »

- Le formulaire d'ajout propose une destination de plus, **« Automatique »**, choisie par défaut. Le site et la recherche de la TV l'utilisent.
- Le serveur choisit alors, **fichier par fichier**, une bibliothèque de la bonne sorte (`series` pour un épisode, `movies` pour un film, `music` pour un son) parmi celles où ce compte peut télécharger (`MayDownloadTo` : ouvertes aux téléchargements, ou administrateur). S'il y en a plusieurs, c'est la plus ancienne ; l'administrateur ferme les autres aux téléchargements s'il veut en désigner une.
- S'il n'y en a aucune de la bonne sorte, le fichier va dans la première où ce compte peut télécharger, et la ligne le dit.
- Une bibliothèque **choisie à la main** est respectée telle quelle : le rangement suit alors la sorte de cette bibliothèque.
- L'espace privé (« Ma bibliothèque », ADR 0018) n'est jamais choisi automatiquement, et n'est pas réorganisé en V1.
- En base : `downloads.destination_auto` (migration). La bibliothèque provisoire, choisie à l'ajout d'après le nom connu, garde la colonne `library_id` remplie ; elle est remplacée par celle du dernier fichier rangé.

### 3. Ranger dans la bibliothèque

| Sorte de bibliothèque | Chemin |
| --- | --- |
| `series` | `Série (Année)/Saison 2/<nom d'origine>` (un dossier de saison qui existe, « Season 02 » par exemple, est repris) ; saison 0 : `Spéciaux` ; sans année connue : `Série/` |
| `movies` | `Titre (Année)/<nom d'origine>` ; sans année : `Titre/` |
| `music` | `Artiste/Album/<nom d'origine>` (§3 bis) ; un dossier d'artiste ou d'album qui existe est repris |
| `personal`, privée | à la racine, comme aujourd'hui |

- **Un dossier qui existe déjà est repris** : le serveur compare les dossiers du premier niveau par la clé du catalogue (`naming.Key` : casse, accents, ponctuation), et l'année quand les deux en ont une. « the.expanse » ne crée donc pas un deuxième « The Expanse (2015) ».
- **Le fichier garde son nom d'origine** : il porte la qualité, la langue, l'édition, que le scan lit. Seuls les dossiers sont choisis par le serveur. Jamais d'écrasement : « Nom (2).mkv » comme aujourd'hui.
- Les noms de dossiers passent par `storage.SafeName`, segment par segment, et sont créés dans la racine ouverte avec `os.Root` : un titre ne peut pas sortir de la bibliothèque.
- Un pack de saisons (torrent ou archive) range chaque épisode dans sa saison. Pour un épisode, le nom du fichier est lu avant le dossier du pack, qui en dit souvent moins (« Série.S02.2160p »).
- Les *samples* et bandes-annonces d'une archive ne sont pas importés.
- **Fait le 2026-11-08** (§3) : `storage.ImportInto` crée les dossiers dans la racine ouverte avec `os.Root` et refuse un lien sur le chemin, essayé sur Linux.

### 3 bis. La musique : par album (2026-11-10)

L'utilisateur (2026-11-10) : la destination « Automatique » doit aussi reconnaître la musique et ranger un album dans une bibliothèque de musique, même quand le nom du téléchargement ne dit presque rien (`Lova-Wawacity.top.rar`, un album entier) : à partir du contenu, et en demandant plutôt que deviner.

**Ce qui dit l'album, dans l'ordre :**

1. **Les étiquettes du son.** ffprobe les lit déjà à la vérification de chaque fichier (`checkMedia`), avant l'import : artiste de l'album (sinon artiste ; « Artistes variés » pour une compilation) et album. Les deux présents : c'est sûr, quel que soit le nom du fichier ou du dossier.
2. **Les dossiers où il est arrivé**, nettoyés : nom du site retiré (`-Wawacity.top`, `[www.site.com]`, `site.top - `), crochets de rip retirés (`[MP3 320]`, `(FLAC 24bit)`, `[2023]`), dossier de disque sauté (`CD 2`). Sûr : `Artiste/Album/`, `Artiste - Album (Année)/`, un nom de scène (`Daft_Punk-Discovery-WEB-2001-GRP`). Seulement probable : un seul dossier, qui est presque toujours le nom du téléchargement (`Lova`), ou deux dossiers du même nom (`Lova/Lova/`).
3. **MusicBrainz, au besoin** : un album seulement probable est cherché auprès de la source d'albums active (MusicBrainz intégré, sinon un module du rôle « music », carton `event.music_search`). Il est retenu s'il y a une parution de ce titre exactement, score 90 ou plus, de l'artiste connu s'il y en a un, **avec autant de pistes que le téléchargement a de sons**, et qu'aucun autre artiste n'a d'album de ce nom. L'artiste et le titre sont alors ceux de MusicBrainz. Sans artiste connu, la recherche porte sur le titre seul.
4. **Sinon, on demande** : le téléchargement s'arrête avant l'import du premier son, état `paused`, code `needs_album`, « Quel album ? ». Le site et la TV (surface `downloads.queue`, action « Indiquer l'album ») proposent deux champs, artiste (facultatif : « Artiste inconnu ») et album, préremplis d'après le nom du téléchargement nettoyé. La réponse (`PATCH /downloads/{id}`, `action: classify`, `kind: music`, `artist`, `album`) reprend le téléchargement.

**Un album, un dossier.** L'album du premier son rangé est gardé sur le téléchargement (`downloads.music_artist`, `music_album`, migration 00045), comme la réponse à la question. Un son suivant qui ne dit rien de sûr le suit ; un son dont les étiquettes nomment le même album prend l'artiste gardé, pour qu'un invité (« Lova feat. Niska ») ne crée pas un deuxième dossier. Un son dont les étiquettes ou les dossiers nomment sûrement un autre album va dans le sien : une discographie se range album par album. On ne demande donc qu'une fois, et MusicBrainz n'est appelé qu'une fois par téléchargement.

**Où l'on peut demander.** Une archive (elle reste jusqu'à la fin : un son est extrait une fois de plus après la réponse), un lien direct (le fichier reste dans le dossier d'arrivée), un client (il garde sa copie). Pas un torrent du module BitTorrent : ses fichiers ont déjà quitté le module à ce moment ; le meilleur nom probable est pris, ou la racine s'il n'y en a aucun.

**Aussi dans une bibliothèque de musique choisie à la main** : le rangement par album et la question valent de même, la sorte étant connue.

**Le nom du site** est aussi retiré du nom du conteneur pour les films et les séries (`Film.2020-Site.top.zip`), et `.rar`, `.7z` le sont comme `.zip`.

**RAR (2026-11-10).** Un RAR est extrait par le module téléchargeable « Archives RAR » (ADR 0035, §6), et ce qu'il en sort suit exactement le chemin d'un fichier de ZIP : `checkMedia`, puis `place` avec la même arrivée (chemin dans l'archive, étiquettes, nombre de sons, question permise). Le cas de l'utilisateur (`Lova-Wawacity.top.rar`) se range donc `Artiste/Album/pistes` comme un ZIP. Seule différence : les fichiers d'un RAR sont pris dans l'ordre de l'archive, pas dans l'ordre des noms. Sans ce module, un RAR est reconnu à ses octets et refusé avec `archive_unsupported` (« installez et activez le module Archives RAR »), le fichier gardé dans le dossier d'arrivée.

### 4. Dans la file

- `imported_as` devient le chemin relatif (`Severance/Saison 02/Severance.S02E01….mkv`).
- La ligne dit où le fichier a été rangé : « Rangé dans Séries › Severance › Saison 02 ». Pour un pack, « 10 fichiers · Séries › Severance ».

### État (2026-11-08)

Tout est codé : rangement (§3) pour toutes les routes, « Automatique » par défaut dans le formulaire du site, question film/série sur le site et la TV. La colonne `destination_auto` vient de la migration 00039. Tests : `organize_test.go`, `auto_test.go`, `storage/importinto_test.go` (lien symbolique essayé sur Linux).

**Musique (2026-11-10).** Codé : `music.go` (lecture de l'album, nom du site, MusicBrainz, question), migration 00045, question sur le site et la surface (TV). Tests : `music_test.go` (noms trompeurs, étiquettes absentes ou vides, scène, compilation, invité, dossier existant, confirmation et refus de MusicBrainz, question puis réponse, bibliothèque choisie à la main, RAR sans son module), `musicbrainz_test.go` (recherche sans artiste), `rar_test.go` (un album en RAR rangé `Lova/Wawacity/`). **Essayé sur le Pixel le 2026-11-10** : le RAR de l'utilisateur, en « Automatique », est allé dans Musique, rangé `Superbus/Lova Lova/` (13 pistes) par les étiquettes, sans question : le nom `Lova-Wawacity.top` ne disait ni l'artiste ni l'album entier.

## Alternatives

| Option | Pour | Contre | Décision |
| --- | --- | --- | --- |
| Renommer aussi les fichiers (`Série - S02E01.mkv`) | Plus uniforme | Perd la qualité et l'édition du nom ; une erreur de lecture renomme mal ; rien à gagner pour le scan | Écarté |
| Attendre la fiche TMDB pour nommer les dossiers | Titre exact | Dépend du module de métadonnées et du réseau ; l'import attendrait | Écarté : la clé du catalogue reprend déjà le bon dossier |
| Musique : ranger à la racine et laisser le catalogue grouper par étiquettes | Rien à coder | Un album sans étiquettes devient « Sans album » ; la bibliothèque en vrac | Écarté (2026-11-10) |
| Musique : renommer les pistes d'après MusicBrainz | Noms uniformes | Même raison que pour les films ; une mauvaise parution renomme tout | Écarté |
| Musique : toujours demander à MusicBrainz | Orthographe exacte | Réseau à chaque import, une requête par seconde au plus ; les étiquettes suffisent presque toujours | Seulement quand ni les étiquettes ni les dossiers ne sont sûrs |
| Garder le choix manuel, sans « Automatique » | Rien à changer | C'est ce que l'utilisateur ne veut plus faire | Écarté |

## Conséquences

- (+) Une saison complète, un film en ZIP ou un lien direct arrivent rangés, sans choisir la bibliothèque.
- (+) Le scan les reconnaît mieux : le dossier de la série et de la saison sont ceux qu'il attend.
- (−) Une migration (`destination_auto`) et un changement du contrat d'ajout (`destination` peut valoir `auto`).
- (−) Un nom mal lu met un fichier au mauvais endroit : le rangement suit ce que le scan comprendrait de toute façon.

## Ordre

1. Ce texte, accepté.
2. Rangement dans la bibliothèque (§3) pour toutes les routes, puis « Automatique » (§2) : serveur, migration, contrat, site, surfaces.
3. Essai sur le Pixel avec l'archive ZIP de l'ADR 0035 et un pack de saison.
