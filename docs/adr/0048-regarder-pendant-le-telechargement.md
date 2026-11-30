# ADR 0048 — Regarder un film pendant son téléchargement

- **Statut** : **Accepté** le 2026-11-11 par l'utilisateur (« Accepted, code it »). Serveur et site faits le même jour (migration 47) ; TV et mobile à faire par leurs sessions. Ce qui a changé en codant est dans « Mise en œuvre », à la fin.
- **Date** : 2026-11-11
- **Précise** : ADR 0017 (téléchargements), ADR 0035 §7 (le dossier `.protoflix` et le fichier qui grandit), ADR 0036 (rangement), ADR 0047 (dépôts), ADR 0011 (livraison HLS fMP4), ADR 0028 (le service média qui lance FFmpeg).

## Contexte

Un téléchargement direct, par un débrideur ou par un dépôt s'écrit **dès son premier octet** dans `<racine de la bibliothèque>/.protoflix/<id>.part`, sur le disque où il finira (`newPart`). La bibliothèque est choisie dès le début d'après le nom (`libraryFor`). À la fin seulement, `place` lie le fichier à sa place définitive, puis le scan l'analyse et l'identifie (`IdentifySource`). Pendant tout le téléchargement, le film n'existe donc pas pour ProtoFlix : rien au catalogue, rien à lire.

Or la plupart des films arrivent bien plus vite qu'ils ne se regardent : à 20 Mo/s, un film de 4 Go met 3 minutes et demie, à 5 Mo/s un quart d'heure. Les octets arrivent **dans l'ordre**, du début à la fin, sauf pour un torrent tiré par un client local, qui reçoit ses morceaux dans le désordre.

Ce qui existe et sert ici :
- `growing` et `follow` (`downloads/early.go`) : un fichier qui grandit, et un lecteur qui attend ses octets. Ils servent déjà à extraire les archives pendant leur arrivée ;
- la livraison HLS fMP4 en liste **event** (ADR 0011) : la liste grandit pendant que FFmpeg produit, et les lecteurs (Media3, hls.js, Safari) savent la suivre ;
- l'identification par le nom (`catalog/naming`), et le numéro TMDB que le propriétaire a pu donner (`Download.TMDB`).

## Décision

### 1. Ce qui se regarde pendant l'arrivée

- **Un fichier vidéo seul**, d'un téléchargement direct, d'un débrideur (torrent compris : le débrideur le sert en HTTP, dans l'ordre) ou d'un dépôt. Un film ou un épisode.
- **Pas les archives** (ZIP, RAR) : leurs fichiers sortent pendant l'arrivée mais ne sont rangés qu'à la fin (ADR 0035 §7). À reprendre plus tard sur le même modèle.
- **Pas un torrent tiré par un client local** : ses morceaux arrivent dans le désordre. Il faudrait lui demander un téléchargement séquentiel ; c'est hors de cet ADR.
- **Selon le conteneur**, vu à l'analyse :
  - **MKV, WebM, MPEG-TS** : lisibles en flux, l'en-tête est au début ;
  - **MP4 et MOV** : seulement si l'index (`moov`) est au début (« faststart »). Sinon, ils se lisent à la fin du téléchargement, et le catalogue le dit ;
  - **AVI** : index à la fin, à la fin du téléchargement.

### 2. Le film entre au catalogue dès qu'on sait ce qu'il est

- **Dès les premiers mégaoctets** (quelques Mio, assez pour l'en-tête), le service des téléchargements analyse le `.part` avec ffprobe, comme il le fait déjà pour vérifier un fichier, et demande au catalogue de l'**enregistrer comme fichier « en arrivée »** : une ligne `media_files` avec une présence nouvelle, `arriving`, et un chemin relatif dans `.protoflix`.
- **L'identification est la même** qu'au scan : le nom du téléchargement passe par `catalog/naming`, et le numéro TMDB du propriétaire vaut un NFO. Elle crée l'œuvre, l'édition et la version comme pour n'importe quel fichier. Un nom non reconnu donne la question habituelle, posée dès le début et non plus à la fin.
- **À la fin**, `place` lie le fichier à sa place définitive et, **dans la même transaction**, le catalogue change le chemin de la ligne et la passe en `present`. Ce n'est ni un nouveau fichier ni une nouvelle identification : la reprise de lecture, les sous-titres trouvés et les images de la barre restent. Le scan qui suit voit un fichier déjà connu.
- **Si le téléchargement échoue ou est supprimé**, la ligne est retirée, et l'œuvre avec elle si elle n'a pas d'autre fichier, comme pour un fichier effacé du disque.
- Le scanner continue d'ignorer `.protoflix` : seul le service des téléchargements y déclare des fichiers.

### 3. Qui le voit, et comment

- **Ceux qui voient la bibliothèque**, avec les mêmes droits et la même limite d'âge que pour tout film.
- L'œuvre porte un **état d'arrivée** : `arriving` avec le pourcentage reçu, et une **heure à partir de laquelle on peut regarder sans attendre** (§4). Sur les fiches et les rangées : « En cours de téléchargement · 34 % · à regarder dès maintenant » ou « … dans 6 min ».
- **Les notifications** (« Nouveau film ») partent à la fin du téléchargement, pas à l'arrivée en catalogue : un film qui pourrait échouer ne s'annonce pas.

### 4. Quand on peut commencer

- Le serveur sait le débit du téléchargement (`RateBps`), la taille totale, la durée et le débit du film (en-tête). On peut commencer sans rattraper l'arrivée quand le temps qu'il reste à télécharger est inférieur à la durée du film, avec une marge : **`(total − reçu) / débit_téléchargement ≤ durée × 0,8 − 2 min`**.
- Sinon, le catalogue donne l'heure où ce sera vrai, et le bouton Lecture reste possible. On regarde alors ce qui est arrivé, et le lecteur attend si on rattrape l'arrivée.
- **En pause, ou sans octet depuis un moment**, le film reste au catalogue avec « téléchargement en pause » ; on peut regarder ce qui est arrivé.

### 5. La lecture ne va jamais au-delà de ce qui est arrivé

- **Un fichier en arrivée se lit toujours par HLS**, même quand il se lirait tel quel : par remux (vidéo copiée) quand le client lit les pistes, par conversion sinon, avec les règles habituelles (`Decide`). La lecture directe par plages d'octets est exclue : un lecteur demande la fin du fichier pour y chercher un index, et il faudrait le faire attendre des minutes ou lui répondre une erreur.
- **FFmpeg lit le fichier en le suivant** : les lectures attendent les octets, comme `follow` le fait pour les archives, et la fin du fichier n'arrive qu'avec la fin du téléchargement. Deux façons sont à départager par un essai : l'option `follow=1` du protocole `file` de FFmpeg (le service média ne voit qu'un chemin, mais il faut alors arrêter la lecture à la fin du téléchargement), ou un tube que le serveur remplit lui-même depuis le `.part` (exact, mais il faut passer ce tube au service média).
- **La liste HLS grandit** au rythme de l'arrivée. C'est la liste event qui existe déjà : rien ne change pour les lecteurs, sinon qu'elle grandit moins vite qu'une conversion. La durée affichée reste celle du film.
- **Un saut au-delà de ce qui est arrivé est ramené** au dernier point sûr : **`(reçu / total) × durée − 1 min`**, puisque les octets ne disent pas exactement les secondes. La réponse donne une raison nouvelle et stable, **`not_arrived_yet`**, avec la position atteignable. Les clients la montrent (« Pas encore téléchargé : lecture à 41 min ») et peuvent griser la barre au-delà.
- **Le cache de lecture anticipée** (ADR 0029) ne lit pas au-delà de ce qui est arrivé.

### 6. Les clients

- Le contrat ajoute à l'œuvre et à la version l'état d'arrivée (`arrival` : pourcentage, débit, heure « sans attendre », en pause), et la raison `not_arrived_yet` au plan de lecture.
- **TV, mobile et web** affichent le badge, l'heure, la barre grisée au-delà de l'arrivée, et la raison. Le lecteur lui-même ne change pas : il suit déjà une liste HLS qui grandit.
- Chaque application est faite par sa session, à partir du contrat.

## Alternatives

- **Attendre la fin, comme aujourd'hui.** Simple, mais un film de 4 Go à 5 Mo/s fait attendre un quart d'heure ce qu'on pourrait commencer tout de suite.
- **Lecture directe par plages, en faisant attendre le lecteur.** Moins de conversions, mais Media3 et les navigateurs lisent la fin du fichier à l'ouverture (index, Cues d'un MKV) et abandonnent après quelques secondes d'attente. Et aucun moyen de dire jusqu'où l'on peut sauter.
- **Écrire directement à la place définitive.** Le scan verrait le fichier, mais il le prendrait pour un fichier en copie, ou pour un fichier abîmé, et la place définitive dépend parfois d'une réponse du propriétaire (« film ou série ? »).
- **Une entrée « à venir » à part, hors du catalogue.** Il faudrait tout refaire pour elle (fiche, droits, limite d'âge, lecture), puis basculer vers la vraie œuvre à la fin, en perdant la reprise.

## Conséquences

- Une **présence nouvelle**, `arriving`, dans le catalogue, et une migration pour la permettre. Elle concerne `media_files`, et donc la session des modules (`downloads`), à prévenir.
- **Le service des téléchargements parle au catalogue** pendant l'arrivée, et plus seulement à la fin, par une interface étroite : déclarer, mettre à jour l'arrivée, finir au chemin définitif, retirer.
- **Plus de conversions sur le serveur** : un film qui se serait lu tel quel est remuxé pendant son arrivée. C'est peu coûteux (vidéo copiée) ; une conversion complète n'a lieu que si elle aurait eu lieu de toute façon.
- Les **identifications ratées** se voient plus tôt (la question est posée au début), et un film peut apparaître au catalogue puis disparaître s'il échoue.

## Ordre

1. **Essai** : FFmpeg qui suit un `.part` en cours (MKV et MP4 faststart), par `follow=1` puis par tube ; débit, saut, et fin propre à la fin du téléchargement. Le choix est consigné ici.
2. **Catalogue** : présence `arriving`, déclaration par le service des téléchargements, identification au début, fin au chemin définitif, retrait. Migration.
3. **Lecture** : HLS imposé pour un fichier en arrivée, entrée suivie, saut ramené avec `not_arrived_yet`, lecture anticipée bornée.
4. **Contrat** et **web** ; puis TV et mobile par leurs sessions.

## Critères d'acceptation

- Un MKV de 4 Go téléchargé par Mega-Debrid apparaît au catalogue, identifié, moins d'une minute après le début du téléchargement. On le regarde depuis la TV pendant qu'il arrive, sans coupure tant que le téléchargement va plus vite que le film.
- Un saut au-delà de ce qui est arrivé lit au dernier point sûr et le dit, sans erreur ni écran noir.
- À la fin, le film est à sa place dans la bibliothèque, la reprise de lecture est gardée, et aucun doublon n'apparaît après le scan.
- Un téléchargement supprimé en cours retire le film du catalogue ; une lecture en cours s'arrête avec un message clair.
- Un MP4 sans faststart et une archive apparaissent à la fin, comme aujourd'hui, et le catalogue dit pourquoi.
- Rien ne change pour un fichier déjà complet.

## Mise en œuvre (2026-11-11)

**L'essai** (ordre, point 1), sur OVH, avec un MKV et des MP4 qui grandissent à 8 Mo/s, convertis en HLS comme le fait le serveur :
- **Le protocole `fd` de FFmpeg**, celui du serveur, n'a pas d'option « suivre ». Le protocole `file` l'a, mais il attend sans fin à la fin du fichier.
- **Retenu : le tube rempli par le serveur** (`transcoding/ffmpeg/follow.go`). Le serveur passe déjà le fichier à FFmpeg comme descripteur 3 : il passe à la place l'entrée d'un tube, qu'il remplit depuis le `.part`. Le tube se ferme à la taille totale, ou quand le catalogue ne dit plus le fichier en arrivée (fini, échoué, supprimé).
- **Mesures :** MKV et MP4 « faststart » donnent leur premier segment en 0,2 s, la liste grandit avec le fichier et se termine proprement (`ENDLIST`). Un MP4 dont l'index est à la fin échoue, comme prévu.
- **Les sauts, corrigés le même jour :** relire le film depuis le début jusqu'au point visé prenait plus que les 30 s d'une requête pour un film 4K sur le Pixel : chaque saut et chaque reprise échouait. Pour un MKV, le serveur coupe lui-même : il donne à FFmpeg l'en-tête du fichier puis enchaîne sur le cluster qui précède la position, trouvé par dichotomie dans ce qui est arrivé (`transcoding/ffmpeg/splice.go`). FFmpeg compte le temps à partir de ce cluster, et `-ss` ne jette plus que l'écart. Un saut à 4 min d'un film 4K rend ses premiers segments en 0,1 s. Les autres formats (MP4, MPEG-TS) relisent encore depuis le début.
- **Les sauts, d'abord :** un tube ne se parcourt pas. `-ss` avant l'entrée est cassé en MKV ; placé après, FFmpeg lit depuis le début et jette ce qui précède, à plus de 1,4 Go/s depuis le cache (0,2 s pour sauter à 4 min d'un film 4K). La vidéo copiée repart d'une image clé. La limite de débit de lecture est alors retirée, sinon il faudrait le temps réel pour arriver au point visé.

**Différences avec la décision :**
- **Pas de présence nouvelle :** SQLite ne change pas la contrainte de `presence` sans reconstruire `media_files`. Le fichier en arrivée garde `settling` (« en cours d'écriture »), et une petite table `media_arrivals` porte ce qui est propre au téléchargement : le nom, le numéro TMDB, la taille totale, ce qui est reçu, le débit et la pause. Le scanner ignore ces fichiers (`LiveFiles`), l'analyse et l'identification les prennent. La disponibilité vue par les clients est bien `arriving`.
- **Les fichiers qui ne se lisent pas en flux** (MP4 sans faststart, AVI…) ne sont pas déclarés : ils apparaissent à la fin, comme avant, sans message au catalogue.
- **Le seuil de déclaration** est de 8 Mio.
- **Les sous-titres texte du fichier** ne sont pas extraits pendant l'arrivée : leur extraction lit le fichier entier et garde le résultat. Ils viennent à la fin ; l'incrustation d'un sous-titre image reste possible.
- **À la fin**, le fichier est analysé à nouveau, entier : sur un fichier partiel, le débit moyen calculé par ffprobe est faux.

**Ce qui reste :**
- **Clients :** la TV et le mobile affichent la disponibilité `arriving`, l'état `arrival` de la version et les raisons `file_arriving` et `not_arrived_yet`. Le site les affiche déjà (fiche et textes des raisons).
- **Dépôts et archives :** les dépôts du site (ADR 0047) passent par un autre chemin que `fetch` et ne sont pas encore déclarés. Les archives restent à part (§1).
- **Le Pixel :** rien n'y est déployé ; la migration 47 demandera le script complet de déploiement.
