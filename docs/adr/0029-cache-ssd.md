# ADR 0029 — Le tampon de lecture pour les disques lents

- **Statut** : Accepté le 2026-11-08. Étapes 1 et 2 faites (voir « Ce qui est fait ») ; la mesure (étape 3) décide de la suite. Remplace la première version du même jour (copie complète des films), jugée trop gourmande en place pour ce qu'elle apportait.
- **Date** : 2026-11-08

## Contexte

Beaucoup de serveurs domestiques ont leur système sur un SSD, et leurs films sur un disque mécanique ou un disque USB. Le débit de ces disques suffit : un remux 4K demande 10 à 12 Mo/s, et un disque mécanique en lit 150 à 250 en continu. Ce qui gêne vraiment :

1. **Le réveil.** Un disque en veille met 3 à 10 s à repartir, et la lecture l'attend.
2. **Les allers-retours.** Chaque déplacement de la tête coûte environ 10 ms. Deux lectures, une analyse et une conversion en même temps, et le disque passe son temps à sauter d'un fichier à l'autre. Il lit alors 10 fois moins vite qu'en continu.
3. **Les disques USB** : des accès aléatoires lents, des ponts USB qui ralentissent ou coupent sous la charge.

**Le but** : un tampon de **taille fixe et petite** (quelques Go) sur le SSD, qui règle l'essentiel de ces trois problèmes, sans que l'administrateur ait plus qu'un interrupteur à toucher.

### Comment le serveur lit un fichier aujourd'hui

- **Lecture directe** : le client demande des morceaux du fichier (requêtes Range), et le serveur les envoie lui-même avec `http.ServeContent`. Il peut donc les prendre où il veut.
- **Conversion** : le serveur ouvre le fichier et donne le descripteur à FFmpeg (`-fd 3 -i fd:`, ADR 0028), directement ou par le service média. Le descripteur partage sa **position de lecture** avec la copie que garde le serveur. Le serveur sait donc à tout moment où FFmpeg en est, sans rien lui demander. FFmpeg lit en continu, à 1,5 fois le temps réel après une première salve (`-readrate 1.5`).
- **Analyse** (ffprobe, vignettes, planches) : quelques lectures courtes, après chaque scan.

## Décision proposée

Un **tampon de lecture**, fonction du serveur réglée dans les Bibliothèques (ADR 0022). Il a trois étages, du plus simple au plus délicat. Chacun sert seul, et le suivant ne s'ajoute que si la mesure du précédent le justifie.

### Étage 1 — La lecture anticipée, pour tout

Pour chaque lecture en cours sur un disque lent, un lecteur du serveur lit **devant** le spectateur ou FFmpeg, par **gros blocs** : 16 Mo d'un coup, jusqu'à une fenêtre de 64 à 256 Mo devant la position. Le système garde ces octets dans sa mémoire de fichiers, et la lecture réelle les y trouve au lieu d'aller au disque.

- **Il n'y a rien à recoller.** C'est le même fichier, simplement déjà lu. Ça marche aussi pour FFmpeg, et pour le service média.
- **Ça règle les allers-retours.** Au lieu de milliers de petites lectures entremêlées, le disque fait une grosse lecture continue par flux, toutes les quelques secondes, puis il est libre pour les autres. C'est là que le gain est le plus grand quand plusieurs choses lisent en même temps.
- **La position est connue sans rien demander.** En lecture directe, par la dernière requête Range. En conversion, par la position partagée du descripteur (`lseek(fd, 0, SEEK_CUR)` sur la copie du serveur).
- **Les bornes** : une seule lecture anticipée à la fois par disque physique, pour ne pas recréer les allers-retours qu'on veut éviter. Une fenêtre en mémoire bornée en tout (256 Mo par défaut, moins sur une petite machine). La lecture anticipée cède le pas à une vraie lecture.
- **Pas de SSD** à cet étage : c'est la mémoire de fichiers du système, qui s'efface d'elle-même.

### Étage 2 — Le tampon SSD et les amorces, pour la lecture directe

Un dossier sur le SSD, d'une taille fixe, par défaut **8 Go**, découpé en **morceaux de 4 Mo**. Chaque morceau est repéré par le fichier d'origine (identifiant, taille, date de modification, inode) et sa place dans le fichier. Le serveur sert un morceau depuis le SSD s'il l'a, et va chercher l'original sinon : c'est un lecteur qui recolle les morceaux, branché sous `http.ServeContent`, donc invisible pour le client.

Ce tampon garde deux choses :

1. **La fenêtre glissante d'une lecture en cours** : les morceaux lus d'avance à l'étage 1 sont aussi écrits sur le SSD. Les minutes à venir (par défaut 3 min, soit environ 2 Go pour un remux 4K) et la minute passée y restent : un retour de 30 s ou un saut d'une minute se lisent sans le disque. Le reste s'efface au fur et à mesure.
2. **Les amorces** : le début de chaque film qu'on va probablement lancer, plus son index s'il est à la fin du fichier (la table `moov` d'un MP4, les `Cues` d'un MKV). L'amorce couvre **le temps de réveil du disque avec de la marge** : 15 s de lecture, soit 20 Mo pour un 1080p courant, 150 Mo pour un remux 4K. On appuie sur Lecture, ça démarre depuis le SSD pendant que le disque se réveille, et la fenêtre glissante prend le relais.
   - Sont amorcés : les « Reprendre » de chaque compte (au point de reprise, pas au début), l'épisode suivant de ce qu'on regarde, puis les ajouts récents, tant que la place le permet.
   - Les amorces se préparent pendant les heures creuses, et quand le disque est déjà réveillé pour autre chose : jamais un réveil pour rien.

**Le partage des 8 Go** : les fenêtres des lectures en cours d'abord, les amorces avec ce qui reste. Une centaine d'amorces tiennent dans 4 Go. Le morceau le moins utile part en premier, jamais un morceau en cours de lecture.

**Le réveil discret.** Quand quelqu'un ouvre la fiche d'un film ou d'une série sur un disque lent, le serveur lit un bloc du fichier en arrière-plan. Le disque se réveille pendant qu'on lit le résumé. Ça ne coûte rien, et ça sert même sans tampon.

### Étage 3 — Le tampon SSD pour les conversions

FFmpeg lit un vrai descripteur, qu'on ne peut pas recoller à la volée sans intermédiaire. Deux voies, à choisir après la mesure des étages 1 et 2 :

- **Démarrer sur l'amorce, relayer sur l'original.** L'amorce est écrite comme un fichier creux de la taille de l'original : le début et l'index à leur place, des trous ailleurs. FFmpeg démarre dessus, et les premiers segments sortent aussitôt. Le serveur, qui suit sa position, relance FFmpeg sur l'original au même instant avant qu'il atteigne un trou, comme pour un saut. Le lecteur de conversion sait déjà relancer à une position. C'est simple, mais un trou lu par erreur donnerait une image fausse : il faut une marge sûre et des tests sur de vrais fichiers.
- **Faire lire FFmpeg par le serveur.** Le service média ouvrirait, dans son propre espace réseau, un petit relais HTTP local vers le serveur. FFmpeg lirait `http://127.0.0.1/…` avec ses requêtes Range, et le serveur répondrait depuis le tampon. C'est complet, mais c'est un intermédiaire de plus dans la partie la plus surveillée (ADR 0028).

L'étage 1 couvre déjà les conversions en cours. L'étage 3 ne sert qu'au démarrage d'une conversion sur un disque endormi.

### Quels disques

Sous Linux, pour le dossier d'une source :

- **Disque mécanique** : `/sys/dev/block/<maj:min>/queue/rotational` vaut 1 (en remontant de la partition au disque) ;
- **USB** : le chemin du périphérique dans `/sys/dev/block/<maj:min>` passe par `usb` ;
- **Partage réseau** : déjà reconnu (`fsinfo`). Un NAS dort aussi, et le tampon l'aide de la même façon. On le traite comme un disque lent, sauf l'étage 1 sur un partage très lent, à mesurer.

La page Bibliothèques le dit pour chaque source (« disque mécanique », « USB », « partage réseau »), et propose d'activer le tampon pour ces bibliothèques-là. Il reste désactivé tant que l'administrateur n'a pas dit oui. Ailleurs (SSD, NVMe), rien ne change.

### Les réglages

Un interrupteur par bibliothèque. En réglages avancés, avec des valeurs par défaut qui doivent suffire :

- la taille du tampon (8 Go) et son dossier (`CACHE_DIR/tampon`) ; le serveur refuse un dossier sur un partage réseau ou sur un disque lent ;
- les heures creuses pour les amorces (les mêmes que celles des mises à jour).

L'écran montre ce que le tampon fait : sa place utilisée, les amorces prêtes, ce qu'il a évité au disque, ce qu'il a écrit sur le SSD.

### Les garanties

- **Toujours juste.** Un morceau n'est servi que si l'original n'a pas changé (taille, date, inode). Sinon, tous les morceaux de ce fichier sont oubliés. Un morceau est écrit sous un nom temporaire, puis renommé : un morceau interrompu ne sert jamais.
- **« Ma bibliothèque »** : ses morceaux sont rangés à part par compte, en `0700`, et effacés avec le compte (ADR 0018). Ses fichiers ne sont pas amorcés à l'avance, seulement mis en fenêtre pendant la lecture de leur propriétaire.
- **La sécurité** : le service média reçoit toujours un descripteur ouvert par le serveur (ADR 0028). Le tampon ne lui donne aucun droit de plus.
- **L'usure du SSD** : au plus ce qu'on regarde, plus les amorces. Une centaine de Go par jour reste loin de l'endurance d'un SSD courant. L'écran affiche ce qui a été écrit.
- **La priorité** : la lecture anticipée et l'écriture des morceaux passent après la lecture réelle (`ionice` classe « au mieux », basse). Elles s'arrêtent si le disque ne suit plus.
- **Un nettoyage complet**, sur confirmation : il vide le dossier et oublie tout.

## Alternatives

| Option | Pour | Contre | Verdict |
| --- | --- | --- | --- |
| Copie complète des films (première version) | Simple, sert la conversion comme la lecture directe | Des dizaines de Go par film, et ne règle pas le réveil | Remplacée |
| Cache par blocs du système (`lvmcache`, `bcache`) | Transparent | Reformater, droits root, rarement possible sur un disque USB plein, aveugle à ce qui sera regardé | Documenté, pas fait par ProtoFlix |
| Système de fichiers virtuel (FUSE) qui recolle tout | Sert aussi FFmpeg, sans relance | Un montage et des droits de plus dans le service, une dépendance, des blocages si le serveur s'arrête | Écarté |
| **Lecture anticipée, puis tampon SSD et amorces, puis conversion** | Petit, utile tout de suite, chaque étage mesuré avant le suivant | Trois étages à tenir | **Retenu** |

## Étapes

1. **Reconnaître les disques** (mécanique, USB, réseau) et l'afficher sur les sources. Ajouter le réveil discret à l'ouverture d'une fiche.
2. **Étage 1** : lecture anticipée pour la lecture directe et pour les conversions, une par disque, bornée en mémoire.
3. **Mesure** sur un vrai disque mécanique et un disque USB : démarrage disque endormi, saut, deux lectures et une conversion en même temps. On compare avec et sans.
4. **Étage 2** : morceaux sur le SSD, fenêtre glissante et amorces, lecteur qui recolle les morceaux pour la lecture directe, réglages et écran.
5. **Étage 3**, si la mesure montre que le démarrage d'une conversion sur un disque endormi pèse encore : une des deux voies, choisie à ce moment-là.

## Ce qui est fait

**Étape 1 — reconnaître les disques.** `fsinfo` lit le disque sous un dossier dans `/sys/dev/block/<maj:min>` : de la partition au disque, `usb` dans le chemin du périphérique, sinon `queue/rotational`. Un volume LVM ou RAID vaut le plus lent de ses disques. Un système de fichiers sans périphérique à lui (btrfs, overlay, tmpfs) reste « inconnu ». La source garde la réponse dans son champ `filesystem` (`local (hdd)`, `local (usb)`, `local (ssd)`, `network (nfs)`), sans migration, et l'API la donne dans `disk` : `ssd`, `hdd`, `usb`, `network` ou `unknown`.

**Le réveil discret.** Ouvrir la fiche d'un film lit, en arrière-plan, 1 Mio au début de son fichier et 4 Kio au milieu, qui n'est presque jamais dans le cache : le disque se réveille. Pour une série, c'est l'épisode suivant. Une fois par dossier de source toutes les 30 s au plus, et seulement sur un disque lent.

**Étape 2 — la lecture anticipée** (`platform/readahead`), sans réglage à toucher :

- **Lecture directe** : chaque requête du lecteur dit où il lit. Un suivi par session de lecture, oublié deux minutes après la dernière requête.
- **Conversion** : le serveur garde un double du descripteur donné à FFmpeg, et lit sa position partagée.
- **Par disque** (par périphérique), un seul fil lit, à tour de rôle pour chaque lecture, par blocs de 16 Mio, en priorité disque la plus basse de la classe « au mieux » (`ioprio`). Un bloc lu à moins de 4 Mo/s : il s'arrête 2 s, les vraies lectures d'abord.
- **La borne** : 256 Mio devant toutes les lectures ensemble, partagés entre elles, jamais moins de deux blocs chacune. `PROTOFLIX_READAHEAD_MIB` la change ; `0` arrête tout, pour mesurer avec et sans.
- Les partages réseau sont traités comme les disques lents. La mesure dira s'il faut les exclure.

Le tampon sur le SSD (étage 2 de la décision) et son interrupteur par bibliothèque viendront après la mesure.

## Conséquences

- Un interrupteur par bibliothèque, proposé seulement là où il sert. Des réglages avancés qu'on ne devrait pas avoir à toucher.
- Toute ouverture d'un fichier de bibliothèque pour la lecture passe par un seul endroit, qui choisit entre le tampon et l'original. Un test d'architecture le vérifiera.
- Le tampon est un cache : le perdre ne perd rien, et le serveur lit l'original.
