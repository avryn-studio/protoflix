# ADR 0032 — Gardien de la bibliothèque

- **Statut** : Proposé (premier lot implémenté : sommes, disques, rapport de perte, page d'administration)
- **Date** : 2026-11-08

## Contexte

« La bibliothèque est sacrée » : ProtoFlix ne touche jamais aux fichiers des bibliothèques, et le scanner refuse de tout effacer quand un disque disparaît (`flows.md` §2 et §10). Mais rien ne le montre, et rien ne le vérifie. Un fichier peut se corrompre sans bruit : un secteur qui lâche, un câble USB fatigué, une copie interrompue. On ne le découvre qu'à la lecture, des mois plus tard, quand la sauvegarde a déjà recopié le fichier abîmé. Un disque peut aussi mourir, et l'administrateur ne sait pas ce qu'il perdrait.

Le document « ProtoFlix : modules et extensions » range le gardien parmi les fonctions **intégrées et indispensables**, aux côtés de la sauvegarde. Il n'est pas un module : il lit les disques, la base et le catalogue, et la sauvegarde s'appuiera sur lui pour vérifier ses copies.

Il apporte trois choses :

1. des **sommes de contrôle** des fichiers, pour voir une corruption silencieuse ou un fichier modifié sans raison ;
2. la **santé des disques** : SMART quand c'est possible, place libre, disque absent ou passé en lecture seule ;
3. la liste de **ce qu'on perdrait si un disque mourait** : les œuvres et les versions qui n'existent que sur ce disque, et celles qui ont une copie ailleurs.

Les machines visées sont un Pixel 6 sous Debian arm64 avec un disque externe en USB, puis des serveurs maison sous Linux : disques durs qui se mettent en veille, quelques SSD, parfois du RAID logiciel, mergerfs, btrfs ou ZFS.

## Décision

### 1. Quelle somme

**SHA-256 du fichier entier**, par la bibliothèque standard (`crypto/sha256`).

- Elle est accélérée par le matériel là où ProtoFlix tourne : extensions SHA2 d'ARMv8 sur le Pixel 6 (plus de 1 Go/s sur un cœur), SHA-NI sur les processeurs x86 récents. Au débit plafonné ci-dessous, elle coûte moins de 2 % d'un cœur. C'est le disque qui limite, jamais le calcul.
- Elle sert plus tard à autre chose : vérifier une copie de sauvegarde, reconnaître un fichier en double, comparer avec un `sha256sum` lancé à la main. Une somme faible comme CRC32 ou xxHash suffirait contre la corruption, mais pas contre un remplacement délibéré, et ne servirait pas ailleurs.
- BLAKE3 est plus rapide, mais demande une dépendance, et le calcul n'est pas le goulot.

L'empreinte rapide du scanner (`quick_fingerprint`, quelques blocs) reste ce qu'elle est : elle sert à suivre un fichier déplacé, pas à garantir son contenu.

### 2. À quel rythme

Le gardien lit tout, mais lentement, et s'efface devant la lecture.

- **Une tâche de fond** `guardian.checksum`, relancée chaque heure, priorité la plus basse de la file (10), exécutée dans le processus du coordinateur, une à la fois. Une passe dure au plus 50 minutes, puis rend la main. La suivante reprend où elle en était.
- **Débit plafonné** : 25 Mio/s par défaut (`PROTOFLIX_GUARDIAN_RATE_MIB`). `0` arrête le gardien. 4 To se lisent en deux jours environ, étalés sur les heures creuses.
- **Ordre** : d'abord les fichiers jamais lus, une fois stables (`presence = 'present'`, jamais `settling`). Puis ceux dont la taille ou la date a changé depuis la dernière lecture. Enfin les vérifications dues, les plus anciennes d'abord : chaque fichier est relu tous les **90 jours** (`PROTOFLIX_GUARDIAN_VERIFY_DAYS`). Une source hors ligne est sautée.
- **Jamais pendant une lecture ni une conversion** : avant chaque bloc de 4 Mio, le gardien demande si quelqu'un regarde quelque chose (sessions de lecture vivantes, chaînes TV en cours, comme pour les mises à jour automatiques, ADR 0027). Si oui, il se met en pause, garde le fichier ouvert et son calcul, et reprend quand la lecture s'arrête. Sur une petite machine, un seul disque sert tout : même une lecture directe ne doit pas ralentir.
- **Ne pas user ni encombrer** : sous Linux, le fil de lecture passe en classe d'entrées-sorties `idle` (`ioprio_set`) et en priorité 19 (`setpriority`), le temps du calcul. Il prévient le noyau après chaque bloc (`posix_fadvise(DONTNEED)`) : relire la bibliothèque ne chasse pas du cache ce que l'on regarde. Une lecture séquentielle n'use pas un disque dur ; une relecture tous les 90 jours d'un SSD non plus.
- **Disques en veille** : sans vérification due, le gardien ne lit que la base, et ne réveille aucun disque. Les vérifications dues sont groupées : un disque se réveille pour une série de fichiers, pas pour un seul par heure.

### 3. Où la stocker

Dans la **base SQLite**, table `file_checksums`, une ligne par fichier (`media_files.id`, effacée avec lui) :

- algorithme et somme (32 octets) ;
- taille, date de modification (en nanosecondes) et date de changement d'inode (`ctime`), telles qu'elles étaient au moment du calcul ;
- dates du calcul et de la dernière vérification ;
- état : `ok`, `mismatch` (contenu différent à taille et date égales), `unreadable` (erreur de lecture), avec la somme lue si elle diffère.

Les faits marquants vont dans `guardian_events` : corruption, illisible, remplacé, réécrit, accepté, disque absent, disque en lecture seule, place faible, SMART en échec. Chaque événement a une gravité, et l'administrateur le marque comme vu.

Rien n'est écrit dans les bibliothèques : ni attribut étendu, ni fichier `.sha256` à côté. Ce serait toucher à ce qu'on protège, et tous les systèmes de fichiers ne gardent pas les attributs étendus (exFAT et partages SMB, par exemple). La base est déjà sauvegardée avant chaque migration (ADR 0005), et la sauvegarde la reprendra. Pour vérifier sans ProtoFlix, la route `sha256sums` rend la liste d'une source au format de `sha256sum -c`.

### 4. Fichier remplacé ou fichier corrompu

À chaque vérification, le gardien relit l'état du fichier (`stat`) avant son contenu.

| Ce qui a changé | Conclusion | Ce qui se passe |
|---|---|---|
| Taille ou date de modification | **Remplacé** volontairement : nouvelle version, sous-titres remuxés, nouvelle copie | Nouvelle somme de référence, événement `replaced` d'information, aucune alerte |
| Ni taille ni date, mais `ctime` a changé, et le contenu diffère | **Réécrit en gardant la date** (`cp -p`, `rsync -a`, un outil de balises) : un programme a écrit dans le fichier | Avertissement `rewritten`, nouvelle somme de référence. La corruption ne touche jamais `ctime`, qu'aucun programme ne peut fixer |
| Rien, et le contenu diffère | **Corruption** probable | Le gardien relit une seconde fois. Si la seconde lecture donne la même somme, c'est une **corruption** (`mismatch`, alerte critique). Si les deux lectures diffèrent entre elles, c'est la lecture qui flanche, pas le fichier (câble, mémoire, pont USB) : alerte `unstable` |
| Une erreur de lecture | **Illisible** (`unreadable`) | Alerte critique : souvent le premier signe d'un disque qui meurt |

Une alerte de corruption garde l'ancienne somme : l'administrateur peut remettre une copie saine et la faire vérifier, ou accepter le contenu actuel comme nouvelle référence s'il sait d'où vient le changement. Le scanner, de son côté, voit déjà les changements de taille et de date : il continue de relancer l'analyse, et le gardien recalcule la somme de ces fichiers en priorité.

Sous Windows, poste de développement seul, `ctime` n'existe pas : un changement sans taille ni date différentes y est toujours une corruption.

### 5. Santé des disques, sans droits root

ProtoFlix tourne sous un compte sans privilèges (ADR 0028) et ne demandera pas root pour cela. Il lit ce que Linux donne à tous :

- **`/proc/self/mountinfo`** : pour chaque source, son point de montage, son type de système de fichiers, ce qui est monté (`/dev/sdb1`, `nas:/films`), et l'option `ro` du système de fichiers lui-même, pas celle du montage. Sous `ProtectSystem=strict` ou `ReadOnlyPaths=`, systemd monte les chemins du service en lecture seule alors que le disque ne l'est pas : seules les options du superbloc (après le `-`) disent qu'il a basculé. Un ext4 qui passe en lecture seule après une erreur (`errors=remount-ro`) est un signe classique de panne.
- **`/sys/dev/block/MAJ:MIN`** : du numéro de périphérique de la source au disque physique. On remonte d'une partition à son disque, d'un volume LVM ou d'un RAID logiciel à ses disques (`slaves/`). On y lit le modèle, la taille, si le disque est rotatif ou amovible, s'il est en lecture seule (`ro`), le compteur d'erreurs d'entrées-sorties des disques SCSI et USB (`device/ioerr_cnt`), et pour un RAID logiciel son niveau et ses disques manquants (`md/level`, `md/degraded`).
- **`/dev/disk/by-id`** : un nom stable du disque (modèle et numéro de série), qui survit à un redémarrage où `sdb` devient `sdc`.
- **`statfs`** : place libre et totale.

**SMART demande des droits** que le compte n'a pas : `CAP_SYS_RAWIO` pour un disque SATA ou USB, `CAP_SYS_ADMIN` pour un NVMe. ProtoFlix ne lance donc pas `smartctl`. Il lit des rapports déposés :

- `deploy/smart/` fournit un service et un minuteur systemd **optionnels**, qui tournent en root une fois par heure. Ils lancent `smartctl --json -x` (paquet `smartmontools`) sur chaque disque, et déposent le résultat dans `/var/lib/protoflix/smart/` (ou `PROTOFLIX_SMART_DIR`), lisible par le serveur. Pour un pont USB, ils essaient `-d sat`.
- Le gardien n'en garde que l'essentiel : verdict global, température, heures de fonctionnement, secteurs réalloués, en attente et non corrigibles, erreurs média et usure d'un NVMe. Un rapport de plus de deux jours est signalé comme ancien.
- Sans ce service, la page le dit : « SMART non lu » et la commande pour l'installer. Tout le reste marche sans lui.

Le serveur ne gagne ainsi aucun droit, et `os/exec` reste réservé aux moteurs média (`archtest`).

### 6. Des sources aux disques

Une tâche `guardian.disks`, toutes les 10 minutes, relie chaque source de bibliothèque à son volume et à ses disques. Elle enregistre :

- `guardian_disks` : chaque disque vu, avec sa clé stable (nom `by-id`, sinon `wwid`, sinon modèle et série ; pour un partage réseau, `net:` et ce qui est monté ; sous Windows, la lettre du volume), son libellé, et sa dernière santé lue ;
- `guardian_source_disks` : pour chaque source, les disques dont elle dépend, et si son volume est **redondant** (RAID 1, 5, 6 ou 10 logiciel).

Ce lien reste en base quand le disque disparaît. C'est ce qui permet de dire, le jour où il ne répond plus, ce qui était dessus. Un disque connu qui n'est plus vu, et dont les sources sont hors ligne, devient **absent** (alerte).

Quand le lien est inconnu (mergerfs, autre FUSE, btrfs ou ZFS sur plusieurs disques), le volume est rapporté tel quel : « disques sous-jacents inconnus ». Il est traité comme un seul disque non redondant, et la page le dit.

### 7. Ce qu'on perdrait

Pour chaque disque, sur les fichiers présents :

- un fichier a une **copie** s'il existe un autre fichier présent, sur un autre disque, avec la même version du catalogue (ADR 0014 : des copies identiques partagent une version) ou la même somme SHA-256 ;
- une **version** est perdue si aucun de ses fichiers ne survit ailleurs ; une **œuvre** (un film, un épisode) est perdue si toutes ses versions le sont. Elle est **affaiblie** si elle perd une version mais en garde une autre ;
- un disque d'un volume redondant ne fait rien perdre seul ;
- les fichiers hors catalogue (bonus, fichiers non reconnus) sont comptés à part, en nombre et en taille.

Le rapport donne, par disque : les œuvres perdues (une série est regroupée, avec le nombre d'épisodes perdus), les œuvres affaiblies, le nombre d'œuvres qui ont une copie ailleurs, et la taille totale.

### 8. Ce que voit l'administrateur

Une page **Gestion › Serveur › Gardien de la bibliothèque** (`/admin/serveur/gardien`), ouverte depuis la page Serveur et la recherche de la console. Elle n'a pas sa propre entrée dans le rail : le premier chargement du web est à quelques octets de son budget. Elle montre :

- en tête, une phrase d'état : « Tout va bien : 12 840 fichiers vérifiés, aucune anomalie », ou l'alerte la plus grave ;
- les **alertes ouvertes**, de la plus grave à la moins grave, chacune avec ce qu'il faut faire : remettre une copie, vérifier le câble, accepter le contenu ;
- les **disques** : nom, point de montage, place libre, état (présent, absent, lecture seule), SMART, et « Si ce disque mourait » : œuvres perdues et œuvres à l'abri, avec le détail en dépliant ;
- les **sommes de contrôle** : fichiers lus et vérifiés, ce qui reste, le débit, et si le gardien est en pause parce que quelqu'un regarde. Un bouton « Vérifier maintenant » lance une passe.

**Alertes** : une alerte critique (corruption, illisible, lecture instable, disque absent, en lecture seule, SMART en échec) est aussi écrite dans le journal du serveur au niveau `WARN`, et publiée en direct (`guardian.updated`, SSE, administrateurs seuls). Un avertissement couvre la place faible (moins de 10 %, critique sous 3 %), un SMART ancien, une réécriture ou des secteurs réalloués en hausse. Le serveur n'a pas encore de notifications sortantes (courriel, push) : elles viendront avec elles, et le tableau de bord pourra reprendre le compte d'alertes.

### 9. Routes d'API

Toutes réservées aux administrateurs :

| Route | Rôle |
|---|---|
| `GET /api/v1/admin/guardian` | État : sommes (compteurs, débit, pause), alertes ouvertes, disques avec leur santé et le résumé de perte |
| `GET /api/v1/admin/guardian/disks/{diskId}/loss` | Détail de ce qu'on perdrait avec ce disque |
| `GET /api/v1/admin/guardian/files` | Fichiers en anomalie (`mismatch`, `unreadable`) |
| `POST /api/v1/admin/guardian/verify` | Relève les disques et lance une passe maintenant |
| `POST /api/v1/admin/guardian/files/{fileId}/accept` | Accepte le contenu actuel comme nouvelle référence |
| `POST /api/v1/admin/guardian/alerts/{alertId}/acknowledge` | Marque une alerte comme vue |
| `GET /api/v1/admin/guardian/sources/{sourceId}/sha256sums` | Sommes d'une source, au format de `sha256sum -c` |

### 10. Limites

**Pixel 6** :

- Le disque externe passe par un pont USB. Beaucoup de ponts relaient SMART avec `-d sat`, d'autres non : la page dit alors que SMART est indisponible à travers ce boîtier. Le compteur `ioerr_cnt` et la lecture seule restent lisibles.
- Le noyau utilise `mq-deadline` ou `none` : la classe `idle` y est peu suivie, c'est le plafond de débit qui protège la lecture. 25 Mio/s laissent largement la place à un film 4K en lecture directe, qui demande moins de 10 Mo/s, mais le gardien s'arrête de toute façon pendant qu'on regarde.
- Le stockage interne (UFS) est presque plein sur l'unité d'essai (93 % le 2026-11-08) : l'alerte de place faible s'y verra dès le premier jour.
- Le calcul ne chauffe pas le téléphone : moins de 2 % d'un cœur à ce débit.

**Serveur maison** :

- Une première passe complète prend du temps : environ 12 heures par To à 25 Mio/s, pendant les heures creuses. On peut relever le plafond.
- mergerfs et autres FUSE cachent leurs disques : le rapport de perte y regroupe tout en un volume, sans dire quel disque porte quoi. Lire les branches de mergerfs viendra dans un lot suivant.
- btrfs et ZFS ont déjà leurs propres sommes (`scrub`) : le gardien les double sans les remplacer. Leur redondance n'est pas lue, et ces volumes sont comptés comme non redondants.
- Un NAS monté en NFS ou SMB : ni SMART ni disque physique, seulement place libre et présence. La santé du NAS se lit sur le NAS.
- Un disque en veille qui doit être vérifié est réveillé. Les vérifications sont groupées, une fois par période de 90 jours.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| BLAKE3 ou xxHash | Plus rapides | Dépendance ; le disque limite, pas le calcul ; xxHash ne résiste pas à un remplacement délibéré | Écarté |
| Sommes dans des fichiers à côté des médias, ou en attributs étendus | Suivent le fichier | Écrivent dans la bibliothèque ; attributs perdus sur exFAT ou SMB | Écarté |
| Lancer `smartctl` depuis le serveur, avec `sudo` ou une capacité | Rapports frais à la demande | Donne des droits au serveur ; `os/exec` hors des moteurs média | Écarté : service root optionnel qui dépose des rapports |
| Lire SMART par ioctl en Go | Pas de `smartctl` | Mêmes droits ; des centaines de formats propres aux fabricants | Écarté |
| Vérifier à chaque scan | Simple | Relit toute la bibliothèque chaque jour : usure, bruit, lectures gênées | Écarté |
| Compter sur btrfs ou ZFS | Sommes par bloc, réparation | Rares sur les machines visées, et absents du Pixel | Complémentaire |

## Conséquences

- (+) La promesse devient visible : l'administrateur voit ce qui a été vérifié, quand, et ce qu'il risque.
- (+) Une corruption est vue avant que la sauvegarde ne la recopie : la sauvegarde pourra refuser de recopier un fichier en `mismatch`.
- (+) Aucun droit de plus pour le serveur, aucune dépendance.
- (−) La base grossit d'environ 120 octets par fichier.
- (−) Une première passe lit toute la bibliothèque, lentement.
- (−) Un remplacement qui garde taille, date et `ctime` est impossible sans droits root. Seule une corruption les garde tous trois : c'est donc bien elle qui est signalée.

## Sources

- `crypto/sha256` : accélération ARMv8 et SHA-NI dans la bibliothèque standard de Go.
- `ioprio_set(2)`, `setpriority(2)`, `posix_fadvise(2)` ; `Documentation/block/ioprio.rst` du noyau Linux.
- `Documentation/ABI/stable/sysfs-block` (`ro`, `removable`, `queue/rotational`, `slaves`, `md/*`) et `sysfs-bus-scsi` (`ioerr_cnt`).
- smartmontools : sortie `--json`, option `-d sat` pour les ponts USB.
- Mesures sur `protoflix-test` (Pixel 6) le 2026-11-08 : `/proc/self/mountinfo`, `/sys/block`, `/dev/disk/by-id` lisibles sans root ; `smartctl` absent.
