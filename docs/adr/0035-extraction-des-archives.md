# ADR 0035 — Extraction des archives téléchargées

- **Statut** : **Accepté** le 2026-11-08 par l'utilisateur (« Accepté, code-le »). Lot ZIP implémenté le même jour. **Lot RAR** (§6) implémenté le 2026-11-10, dans un module téléchargeable ; 7z laissé de côté (§6). **Vitesse et extraction pendant le téléchargement** (§7) le 2026-11-11, à la demande de l'utilisateur.
- **Date** : 2026-11-08
- **Modifie** : ADR 0017 (« les archives ne sont pas extraites en V1 »). **Précise** : ADR 0022 (catalogue), ADR 0024 (modules téléchargeables), ADR 0030 (surfaces).

## Contexte

Pendant un essai, Blender ne servait le film *Big Buck Bunny* qu'en ZIP. Le module Téléchargements l'a refusé : ffprobe ne lit pas un ZIP, et le cœur rejette tout ce qui n'est ni audio ni vidéo (`not_media`). L'ADR 0017 dit qu'un fichier téléchargé n'est jamais exécuté, et qu'une archive n'est pas extraite en V1.

L'utilisateur veut un module qui extrait les archives, avec peu de dépendances : la bibliothèque standard d'abord.

Une archive est un fichier hostile possible : bombe de décompression (quelques Ko qui deviennent des To), noms qui sortent du dossier (`../../etc`, chemin absolu, lien symbolique), milliers de petits fichiers, exécutables déguisés. Le serveur porte la base sur le disque de `DATA_DIR` : un disque plein l'arrête entièrement.

## Décision

### 1. Un module du catalogue, branché comme une étape de `downloads`

- **Module intégré `downloads.archives`** (« Archives »), catégorie `acquisition`, **expérimental, désactivé par défaut**, qui **requiert** `downloads` (ADR 0022). L'administrateur l'active ; tant qu'il est éteint, une archive reste refusée comme aujourd'hui, avec un message qui dit que ce module existe.
- **Une étape du job `downloads.fetch`**, entre l'arrivée du fichier et la vérification ffprobe. Le cœur ne change pas : ce qui sort de l'extraction suit exactement le chemin d'un fichier téléchargé (`checkMedia`, `place`, scan). Il n'y a pas de deuxième job ni de deuxième file : la reprise, la pause, les droits revérifiés chaque minute et la suppression marchent déjà.
- **ZIP seulement, dans le serveur, avec `archive/zip` de la bibliothèque standard.** Aucune dépendance nouvelle. Go est sûr en mémoire, et `archive/zip` et `compress/flate` sont fuzzés en continu par le projet Go : le risque restant est la consommation de ressources, que le §2 borne. Méthodes acceptées : *stored* et *deflate*, les seules que la bibliothèque standard sait lire ; le reste est refusé (`archive_unsupported`).
- **RAR et 7z dans un module téléchargeable à part** (ADR 0024), voir §6 : leurs décodeurs ne sont pas dans la bibliothèque standard, et il n'y a aucune raison de les mettre dans le processus qui détient la base et les secrets.

Pourquoi pas un module externe pour le ZIP aussi : il ajouterait un programme de 7 Mo, un protocole et un confinement pour un code que Go livre déjà, sûr en mémoire. Le risque propre au ZIP (ressources, chemins) se traite dans les deux cas par les mêmes règles, que le serveur devrait de toute façon revérifier.

### 2. Comment il se protège

**On reconnaît une archive à ses octets, pas à son nom.** `PK\x03\x04` (ou `PK\x05\x06`, ZIP vide) au début du fichier. Un `.zip` qui n'en est pas un reste `not_media` ; un film nommé `.zip` n'est pas ouvert.

**Les chemins de l'archive ne servent jamais de chemins.**

- Chaque entrée retenue est écrite dans le dossier d'arrivée sous un nom choisi par le serveur (`<id>.x.part`, créé avec `O_EXCL`), puis importée sous `storage.SafeName(path.Base(nom))`, comme un fichier d'un torrent. L'arborescence de l'archive est aplatie : `../`, `C:\`, `/etc/passwd` ne peuvent rien désigner.
- Une archive qui contient un nom dangereux (absolu, `..`, lecteur Windows, caractère nul : ce que `filepath.IsLocal` refuse, vérifié par le serveur sans dépendre du réglage `GODEBUG=zipinsecurepath`) est **refusée en entier** (`archive_unsafe`) : une archive honnête n'en a pas, et une archive qui en a est fabriquée pour nuire.
- Seules les entrées **fichiers ordinaires** sont lues : un lien symbolique, un dossier, un périphérique sont ignorés. Rien n'est jamais créé à partir des attributs de l'archive (ni droits, ni dates, ni propriétaire) : les fichiers sortent en `0640`, sans bit d'exécution.

**Bornes contre les bombes**, vérifiées avant d'écrire puis pendant l'écriture :

| Borne | Valeur | Code |
| --- | --- | --- |
| Entrées dans l'annuaire de l'archive | 10 000 au plus | `archive_too_many` |
| Fichiers retenus (audio et vidéo) | 500 au plus | `archive_too_many` |
| Taille d'un fichier retenu | `max_file_gib` du module `downloads` (200 Gio), et le reste du quota pour un espace privé | `too_large`, `private_quota_exceeded` |
| Total extrait | `max_file_gib` aussi | `too_large` |
| Rapport total extrait / taille de l'archive | 100 au plus (une vidéo se compresse à peine : un ZIP de film est à 1,0) | `archive_bomb` |
| Écriture réelle d'une entrée | coupée à la taille annoncée + 1 octet ; une entrée qui en donne plus est une bombe | `archive_bomb` |
| CRC et taille finale | vérifiés par `archive/zip` à la fin de chaque entrée | `archive_corrupt` |
| Entrée chiffrée | refusée : la bibliothèque standard ne la lit pas, et le serveur n'a pas de mot de passe | `archive_encrypted` |
| Archive dans l'archive | jamais ouverte : un ZIP n'est pas un fichier audio ou vidéo, il est ignoré | — |

**Place disque.** Avant d'extraire, `checkRoom` du module `downloads` avec la plus grande entrée retenue : le dossier d'arrivée porte l'archive et un seul fichier extrait à la fois. Puis, chaque seconde pendant l'écriture, `checkRoom(0)` garde `min_free_gib` libres (`disk_full`, comme un téléchargement : le fichier partiel est retiré, l'archive gardée pour une reprise). Les bornes sur les tailles annoncées ne sont qu'un premier filtre : ce sont les octets réellement écrits qui comptent.

**Le temps.** La pause et la suppression sont regardées entre deux blocs de 256 Kio, comme pendant un téléchargement ; le droit du compte chaque minute.

### 3. Ce qu'il garde

- **Seulement les fichiers audio et vidéo**, reconnus d'abord par leur nom (`IsMedia`, la liste du scanner), puis par **ffprobe** une fois extraits (`checkMedia`, confiné comme une analyse de scan, ADR 0028), exactement comme un téléchargement. Un fichier qui n'en est pas un ne va pas plus loin.
- **Rien qui s'exécute** : un `.exe`, un `.sh`, un `.lnk`, un `.nfo`, une image, des sous-titres sont ignorés en V1. Les sous-titres (`.srt`, `.ass`) sont une bonne idée pour plus tard, quand l'import saura les poser à côté de leur vidéo.
- **L'archive est supprimée** du dossier d'arrivée une fois tous ses fichiers importés. Si elle ne contient aucun fichier audio ou vidéo, elle y reste, refusée (`not_media`, « L'archive ne contient aucune vidéo ni aucun son »), comme un fichier refusé aujourd'hui, et part avec la suppression du téléchargement.
- **Reprise.** Les fichiers retenus sont pris dans l'ordre de leur nom. `import_done` compte ceux qui sont déjà dans la bibliothèque, comme pour un torrent : après une coupure, l'extraction reprend au suivant, sans doublon.

### 4. Dans la file et sur les surfaces

- **Un état de plus, `extracting`** (« Extraction de l'archive »), entre `downloading` et `importing`. Ajout au contrat (`Download.state`), additif : le site apprend son libellé ; la TV le reçoit déjà en toutes lettres par la surface `downloads.queue`, que le serveur calcule.
- **Progression** : pendant l'extraction, `bytes_total` devient la somme des fichiers retenus et `bytes_done` ce qui est écrit ; le débit et le temps restant suivent. La ligne dit « Extraction : fichier 2 sur 5 ».
- **Historique** : une archive terminée dit « 5 fichiers extraits », le nom de l'archive restant le titre de la ligne. `imported_as` porte le dernier fichier, comme pour un torrent.
- **Les refus** (`archive_unsafe`, `archive_bomb`, `archive_encrypted`, `archive_unsupported`, `archive_too_many`, `archive_corrupt`) ont chacun une phrase écrite pour le propriétaire, sans chemin ni erreur brute ; le détail va dans les journaux.
- **Aucune surface propre au module** : il n'a rien à montrer à part la file, qui appartient à `downloads`. Sa fiche d'administration dit ce qu'il fait et ses bornes.

### 5. Réglages

Aucun en V1 : les bornes du §2 sont des constantes, et la taille et la réserve viennent du module `downloads`. On n'ajoute un réglage que quand un usage le demande.

### 6. RAR et 7z

#### Étude (2026-11-08)

| Format | Décodeur en Go | Licence | Ce qu'il tire | Usage réel |
| --- | --- | --- | --- | --- |
| RAR (1.5 à 5, volumes multiples) | `github.com/nwaples/rardecode/v2` | BSD-2 | rien d'autre | les sorties « scène » des torrents : `.rar` + `.r00…` ou `.part01.rar`, presque toujours en mode *stored* |
| 7z | `github.com/bodgit/sevenzip` | BSD-3 | `ulikunitz/xz`, `klauspost/compress`, `andybalholm/brotli`, `pierrec/lz4`, `bodgit/plumbing`… | rare pour la vidéo |
| les deux, par programme du système | `unrar`, `7z`, `bsdtar` (libarchive) | variées | un paquet à installer ; du C qui lit des données hostiles | — |

Proposition, pour un **deuxième lot** après que le ZIP a fait ses preuves :

- un **module téléchargeable** `downloads.archives.more` (ADR 0024), avec son propre `go.mod` : le serveur ne gagne aucune dépendance ;
- **confiné** sans réseau, sans base, sans clé : il reçoit le dossier de l'archive en lecture et un dossier de sortie vide, et rend la liste de ce qu'il a écrit ;
- le serveur **ne lui fait pas confiance** : il revérifie chaque fichier comme ceux du module BitTorrent (fichier ordinaire, sans lien, taille, nom, ffprobe) et applique les mêmes bornes que le §2, lui-même ;
- les volumes multiples n'arrivent que par un torrent ou un client : ce lot branche aussi l'étape sur les fichiers d'un torrent, aujourd'hui filtrés par leur nom.

Sans RAR, une sortie « scène » reste refusée comme aujourd'hui. 7z vient avec RAR seulement si son coût en dépendances, confinées dans le module, reste raisonnable : à mesurer à ce moment.

#### Deuxième lot, RAR (2026-11-10)

Le cas qui l'a demandé : un album de musique servi en RAR par un hébergeur (`Lova-Wawacity.top.rar`, 1fichier via Mega-Debrid), à ranger par album (ADR 0036, §3 bis).

**Le module.** `downloads.archives.more` (« Archives RAR »), catégorie `acquisition`, expérimental, programme `archives` dans `server/modules/archives/`, avec son propre `go.mod` : une seule dépendance, `github.com/nwaples/rardecode/v2` (BSD-2, rien d'autre), absente du `go.mod` du serveur. Il **requiert** `downloads` et `downloads.archives` : il n'ajoute qu'un format à l'étape d'extraction. Aucune capacité dans son manifeste : ni réseau, ni base, ni clé ; le lanceur le confine comme tout module (Landlock, seccomp, 1 Gio de mémoire, ADR 0024).

**Un écart à la proposition : pas de dossier de sortie.** Le module n'écrit rien. Il lit l'archive par le serveur et rend les octets de chaque fichier au serveur, qui les écrit lui-même :

- `archive.source` (module → serveur, le seul appel qu'il peut faire en plus des appels communs) : au plus 4 Mio de l'archive à un décalage donné, sous une **référence** aléatoire que le serveur a créée pour cette extraction et retire à la fin. Jamais un chemin.
- `archive.list` (serveur → module) : les entrées, par pages de 500, dans l'ordre de l'archive (nom, taille annoncée, fichier ordinaire ou non, chiffrée ou non).
- `archive.read` (serveur → module) : au plus 1 Mio d'une entrée, à un décalage donné ; `eof` quand elle finit, son CRC vérifié par le décodeur.
- `archive.close` : le serveur a fini.

Pourquoi : avec un dossier de sortie, un module hostile ou trompé écrit ce qu'il veut avant toute vérification, et rien ne borne le disque (le lanceur borne la mémoire, pas les fichiers) ; et sur le Pixel, le dossier d'arrivée est sur un autre disque que les données des modules : ni lien ni renommage, il aurait fallu copier l'archive. Ainsi, **les bornes du §2 s'appliquent telles quelles, dans le même code que le ZIP** (`unpack`, `extractOne`) : écriture sous le nom du serveur avec `O_EXCL`, coupée à la taille annoncée + 1 octet, place disque chaque seconde, pause, suppression et droits regardés entre deux blocs. Le prix : les octets passent deux fois par le canal, en base64 dans du JSON (l'archive vers le module, les fichiers vers le serveur), environ 2,7 fois la taille de l'archive. Le canal le supporte (trames de 2 Mio côté serveur) ; pour un album, c'est quelques secondes.

**Ce que le serveur revérifie**, sans rien croire du module :

| Ce que dit le module | Vérification du serveur | Refus |
| --- | --- | --- |
| La liste | numérotée dans l'ordre, au plus 500 par page, une page vide qui annonce une suite refusée, nom de 1 024 octets au plus, taille positive, 10 000 entrées au plus | `archive_corrupt`, `archive_too_many` |
| Les noms | `localName`, puis `storage.SafeName(path.Base(…))`, `IsMedia`, `naming.IsExtra`, comme un ZIP | `archive_unsafe` |
| « Fichier ordinaire » | le seul cas lu ; un lien, un dossier sont ignorés, et rien n'est jamais créé d'après l'archive | — |
| Les tailles | total, rapport de 100, `max_file_gib`, quota privé, `checkRoom`, comme un ZIP | `archive_bomb`, `too_large`… |
| Les octets | coupés à la taille annoncée + 1 ; plus que demandé dans une réponse, ou une réponse ni pleine ni finale, refusés | `archive_bomb`, `archive_corrupt` |
| Le fichier écrit | ffprobe (`checkMedia`), puis `place` avec la même arrivée qu'un ZIP (ADR 0036) | `not_media` |
| Ses lectures de l'archive | une référence vivante, au plus 4 Mio par appel, et au plus 8 fois la taille de l'archive + 64 Mio par extraction | `archive_corrupt` |
| Ses refus | traduits en phrases du serveur ; ses mots ne vont qu'aux journaux | — |

Un module absent, arrêté ou qui tombe en cours de route : nouvel essai plus tard (« Le module Archives RAR ne répond pas »), l'archive gardée. Chaque lecture a un délai (5 min pour la liste, 2 min pour un morceau).

**Dans le module.** Le dictionnaire est borné à 256 Mio (au-delà : `archive_unsupported`, rien n'est alloué) et deux décodeurs au plus vivent à la fois, sous la limite de 1 Gio du lanceur ; la liste saute les données (le décodeur cherche dans l'archive au lieu de la lire) ; un retour en arrière dans une archive repart du début, ce qu'une archive *solide* impose de toute façon. C'est pourquoi les fichiers d'un RAR sont pris **dans l'ordre de l'archive**, et ceux d'un ZIP toujours dans l'ordre des noms ; l'ordre reste le même à chaque reprise (`import_done`).

**Refusé** : archive chiffrée, en-têtes compris (`archive_encrypted`) ; archive en plusieurs volumes (`archive_unsupported`, « continue dans d'autres fichiers ») ; taille inconnue ; variante inconnue.

**Le serveur gagne un point d'extension** : `external.Module.Serve(méthode, gestionnaire)`, pour qu'un module puisse appeler le serveur au-delà des appels communs (`module.hello`, `log.write`, `net.fetch`, qui ne peuvent être repris). Seul le module Archives RAR s'en sert, et seulement pour `archive.source`.

**7z, mesuré et laissé de côté.** `github.com/bodgit/sevenzip` tire 11 modules de plus (`klauspost/compress`, `ulikunitz/xz`, `andybalholm/brotli`, `pierrec/lz4`, `spf13/afero`, `hashicorp/golang-lru`, `go4.org`, `golang.org/x/text`, `bodgit/plumbing`, `bodgit/windows`, `stangelandcl/ppmd`) pour un programme de 5,4 Mio en arm64. C'est trop pour un format rare dans les vidéos et la musique téléchargées ; le protocole ci-dessus le porterait sans changement, s'il le faut un jour.

**Pas dans ce lot** : les volumes multiples (`.part01.rar`, `.r00`) et l'étape branchée sur les fichiers d'un torrent. Un torrent ne garde aujourd'hui que ses fichiers audio et vidéo, par leur nom ; les volumes viennent presque toujours de là. Il faudra que le module BitTorrent garde aussi les `.rar` et que l'extraction lise plusieurs fichiers sous une même référence.

### 7. Vitesse, et extraction pendant le téléchargement (2026-11-11)

**Constat.** Un album FLAC 24 bits / 96 kHz de 2,9 Go en RAR, sur le Pixel : environ 4 Mo/s en tout, une piste de 100 Mo toutes les 25 s. L'utilisateur : « l'extraction d'une archive est très longue, et la reconnaissance et rangement des titres aussi » ; puis « pas moyen de commencer à indexer les fichiers au moment où l'archive commence à se télécharger ? », « et voir si on peut faire pareil avec le ZIP et autres archives ».

Trois causes, mesurées :

1. **Le canal du module.** Les octets passaient deux fois en base64 dans du JSON ; le profil donne près de 60 % du temps à les écrire et à les relire. 100 Mo/s sur un PC, bien moins sur le Pixel.
2. **Une copie de chaque fichier.** Le dossier d'arrivée et Musique sont deux montages du même disque dans l'unité du Pixel (`BindPaths`) : le lien échoue (« Invalid cross-device link », essayé dans l'espace de montage du service), et l'import recopie tout.
3. **L'attente.** L'extraction ne commençait qu'une fois l'archive entière.

**Décisions.**

- **Octets à part dans le protocole des modules.** Une réponse peut porter ses octets bruts dans la trame qui la suit (`"bin": n`), si l'autre côté l'a dit à la présentation (`binary`). Les autres modules ne voient rien changer. Sur un PC : 1 080 Mo/s au lieu de 100 (`BenchmarkChannel`). Décrit dans `docs/api/module-protocol.md`. Module Archives RAR 1.1.0.
- **Extraire à côté de la bibliothèque.** Un fichier d'archive est écrit dans un dossier caché `.protoflix` à la racine de sa bibliothèque, connue d'après son chemin dans l'archive (`libraryFor`), puis y entre par un lien. Le scanner saute les noms à point ; le dossier part quand il est vide. Un `.protoflix` qui n'est pas un vrai dossier (un lien posé là) n'est pas suivi : retour au dossier d'arrivée. La place disque est regardée sur ce disque-là.
- **Extraire pendant le téléchargement.** Le téléchargement écrit l'archive comme avant : une coupure reprend de même. Dès les premiers octets, si c'est un ZIP ou un RAR (module allumé) et que la taille est annoncée, une extraction suit le fichier qui grandit, en attendant les octets qui manquent : chaque fichier sorti va dans `.protoflix`, analysé par ffprobe au passage. **Rien n'est rangé avant la fin** : `unpack` tourne alors comme avant, sur ce que dit l'archive entière, et prend un fichier déjà sorti au lieu de l'extraire si c'est la même entrée (même place dans l'archive, même nom, même taille, et pour un ZIP le même CRC que l'annuaire). La fin ne fait plus que des liens. Toutes les questions (film ou série, album) et toutes les bornes restent celles de la fin.
  - **RAR** : pas d'annuaire, chaque en-tête précède ses données. Le module lit la liste au fur et à mesure (`archive.list` avec `max` : il ne lit pas plus loin que demandé), et le serveur lui donne les octets dès qu'ils sont là.
  - **ZIP** : l'annuaire qui fait foi est à la fin, mais chaque fichier a son en-tête local juste avant ses données. Le serveur lit ces en-têtes au fil de l'eau (bibliothèque standard : `compress/flate`, `hash/crc32`). Un ZIP écrit en flux ne donne tailles et CRC qu'après les données (bit 3) : en *deflate*, le flux dit lui-même où il finit, et les tailles et le CRC qui suivent sont vérifiés ; en *stored*, impossible de savoir où il finit : il attend la fin. Un en-tête local qui ment ne sert à rien : à la fin, l'annuaire décide, et un fichier qui ne correspond pas est extrait de nouveau (essayé : nom changé dans l'en-tête local seulement).
  - **7z** : son annuaire et ses données compressées d'un bloc ne permettent rien avant la fin ; il n'est de toute façon pas lu (§6).
- **Bornes pendant l'extraction anticipée** : les mêmes que la fin, sur ce qui est connu (nombre d'entrées, de fichiers gardés, total au plus 100 fois l'archive annoncée et `max_file_gib`, chaque fichier coupé à sa taille + 1, réserve du disque chaque seconde ; un fichier de taille inconnue est borné par ce qui reste du total, et la réserve est vérifiée encore une fois avec sa taille, quitte à la compter deux fois). Tout écart arrête seulement l'extraction anticipée, en silence : la fin refait le travail avec ses propres refus. Un téléchargement qui échoue, en pause ou supprimé retire ce qui a été sorti.
- **Mesure** : le journal dit, pour chaque fichier, s'il était prêt (`early`) et le temps d'extraction, d'analyse et de rangement.

**Mesuré sur le Pixel le 2026-11-11**, module 1.2.0 installé par le dépôt officiel : *Red Hot Chili Peppers – Greatest Hits* en RAR (507 Mo de FLAC, 16 pistes, Mega-Debrid) a pris **20 s de l'ajout au dernier fichier rangé**, téléchargement compris. Les 16 pistes étaient prêtes avant la fin (`early`) ; la fin n'a plus fait que des liens, 2 à 10 ms par piste. Avant : environ 25 s pour une seule piste de 100 Mo. Aucun `.protoflix` laissé dans Musique.

**Téléchargements simples aussi (2026-11-11).** Un film, un épisode ou un son d'un seul fichier est écrit dès le premier octet dans le `.protoflix` de la bibliothèque que son nom désigne (ou de celle choisie), puis y entre par un lien : plus de copie à la fin. Une reprise retrouve le fichier partiel où qu'il soit (dossier d'arrivée, `.protoflix` d'une bibliothèque partagée ou de l'espace privé du propriétaire) ; la suppression, la purge et le nettoyage des fichiers orphelins y regardent aussi. Un fichier refusé (`not_media`, archive sans module) attend là, caché, jusqu'à la suppression du téléchargement. Les téléchargements par un client et par BitTorrent arrivent encore par le dossier d'arrivée. Tests : `early_test.go` (un film écrit à côté de sa bibliothèque pendant qu'il arrive, reprise depuis là).

## Alternatives

| Option | Pour | Contre | Décision |
| --- | --- | --- | --- |
| Étape de `downloads` derrière un module `downloads.archives` | Un seul chemin pour tout fichier, rien de nouveau dans la file, coupable par l'administrateur | `downloads` grossit un peu | **Retenu** |
| Module externe pour tous les formats, ZIP compris | Un seul mécanisme, hors du processus | Un programme et un protocole pour ce que la bibliothèque standard fait sans risque mémoire ; les bornes restent à revérifier par le serveur | Pour RAR et 7z seulement |
| Toujours extraire, sans module | Plus simple | Change le comportement de tous les serveurs ; l'administrateur ne choisit pas | Écarté |
| Garder l'arborescence de l'archive dans la bibliothèque | Garde les dossiers « Saison 1 » | Toute la difficulté des chemins revient ; le scanner reconnaît les épisodes par leur nom | Écarté en V1 |
| Ranger chaque fichier dès qu'il est sorti, pendant le téléchargement | Les pistes apparaissent plus tôt | Avant la fin, l'annuaire d'un ZIP n'est pas là, ni le nombre de pistes (MusicBrainz), ni toutes les questions : un fichier rangé à tort ne se reprend pas | Écarté : on prépare tout, on range à la fin (2026-11-11) |
| Lire la vidéo dans l'archive sans l'extraire | Pas de place en double | Aucun lecteur ni ffmpeg ne le fait bien ; le seek dans un ZIP compressé est mauvais | Écarté |

## Conséquences

- (+) Le cas *Big Buck Bunny* passe : un lien vers un ZIP de vidéo devient un film dans la bibliothèque.
- (+) Aucune dépendance, aucun programme de plus.
- (+) Un fichier extrait n'a pas plus de droits qu'un fichier téléchargé : même vérification, même import.
- (−) Le temps d'extraction s'ajoute au téléchargement, et le dossier d'arrivée porte un moment l'archive et un fichier extrait.
- (−) Un état de plus dans le contrat, que le site doit apprendre.
- (+) Lot RAR : une dépendance, dans le module seulement ; un module qui n'écrit rien et ne lit que ce qu'on lui donne.
- (−) Lot RAR : les octets traversent deux fois le canal du module ; le serveur gagne un point d'extension (`Serve`).
- (−) Les volumes multiples et les sorties RAR des torrents attendent encore.

## Ordre

1. **Ce texte, accepté par l'utilisateur.**
2. Le module `downloads.archives` et l'étape d'extraction, l'état `extracting` (contrat, surface, site), et des tests contre des archives piégées : `../`, chemin absolu, lien symbolique, bombe (annoncée et cachée), 10 001 entrées, entrée chiffrée, méthode inconnue, CRC faux, archive sans média, reprise après coupure, disque plein.
3. Essai de bout en bout sur le serveur de test du Pixel, après accord pour le déploiement : un ZIP de vidéo arrive dans la bibliothèque.
4. RAR (§6, deuxième lot), dans le module « Archives RAR » : fait le 2026-11-10. **Essayé sur le Pixel le même soir** : `Lova-Wawacity.top.rar` (1fichier par Mega-Debrid, 109 Mo, MP3) extrait en une quarantaine de secondes, 13 pistes rangées `Superbus/Lova Lova/` dans la vraie bibliothèque Musique d'après leurs étiquettes, archive retirée, album au catalogue. Le module était installé en `.pfmod` signé (séquence 1, pas encore publié). Tests : `server/modules/archives/rar_test.go` (RAR5 fabriqués : liste et lecture par morceaux, données sautées à la liste, retour en arrière, CRC faux, archive tronquée, fichier plus court qu'annoncé, fichier chiffré, en-têtes chiffrés, dictionnaire de 4 Gio, volume suivant, 10 001 entrées, nom trop long, pas un RAR, refus du serveur relayé), `server/internal/downloads/rar_test.go` (module hostile : `../`, chemin absolu, lecteur Windows, lien, rien à garder, plus ou moins que la taille annoncée, plus que demandé, réponse vide sans fin, bombe annoncée, entrée chiffrée, trop de fichiers, liste sans fin, page trop longue, numéros dans le désordre, taille négative, refus du module ; module tombé ; lectures de l'archive bornées ; un album rangé par ses étiquettes).
5. Vitesse et extraction pendant le téléchargement (§7) : fait le 2026-11-11. Tests : `early_test.go` (un ZIP en flux et un ZIP stocké dont le premier fichier est sorti avant la seconde moitié, en-tête local menteur, téléchargement coupé qui ne laisse rien, RAR lu par le module pendant qu'il arrive et pas relu à la fin), `archive_test.go` (extraction dans `.protoflix`, lien à sa place refusé), `protocol_test.go` (octets à part seulement si permis, bornés), `server/modules/archives` (première entrée connue avant le reste de l'archive, `BenchmarkChannel`).
6. Plus tard : volumes multiples et torrents (§6), 7z si un usage le demande, les sous-titres.

## Critères d'acceptation

1. Module éteint : un ZIP est refusé comme aujourd'hui, avec un message qui nomme le module Archives.
2. Module allumé : un lien vers un ZIP qui contient une vidéo finit dans la bibliothèque, analysé ; l'archive a quitté le dossier d'arrivée.
3. Aucune archive piégée de la liste du point 2 de l'ordre n'écrit hors du dossier d'arrivée, ni plus que ses bornes, ni ne fait passer le disque sous `min_free_gib`.
4. Rien d'autre que de l'audio et de la vidéo vérifiés par ffprobe n'atteint une bibliothèque.
5. La file montre l'extraction en toutes lettres, avec sa progression, sur le site et sur la TV.
6. RAR : modules Archives et Archives RAR allumés, un lien vers un RAR d'album finit rangé `Artiste/Album/pistes` dans la bibliothèque de musique ; aucun RAR piégé, ni aucun module hostile, n'écrit hors du dossier d'arrivée ni plus que les bornes du §2.
