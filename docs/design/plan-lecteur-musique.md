# Plan : un vrai lecteur de musique

Demandé le 2026-11-29 par l'utilisateur, après une écoute sur la TV : la musique s'est arrêtée au bout de trois titres, à la fin de la rangée d'où elle était partie (ADR 0051, « L'enchaînement »). Il veut, pour les trois clients (TV, téléphone, web) :

> « De base, la musique ne continue pas spécialement la rangée choisie, mais part dans de la lecture aléatoire, tout en restant dans les mêmes goûts. Un peu comme le fait déjà YouTube. Sauf si c'est une playlist créée par l'utilisateur (YouTube ou ProtoFlix) : là, on ne lit que la playlist. Et il faut pouvoir activer ou désactiver lecture auto, lecture aléatoire et tout. »

Le but : mieux que YouTube Music et Spotify réunis. Ce qu'ils n'ont pas, et que ProtoFlix peut avoir :
- **une seule file pour tout** : ses propres fichiers, souvent sans perte, et le catalogue de YouTube Music, mêlés dans la même écoute ;
- **une radio qui connaît les deux** : ce qu'on écoute ici et sur YouTube ;
- **chaque choix expliqué**, comme le plan de lecture des films (« Parce que vous écoutez Nekfeu ») ;
- **la musique suit la personne** d'un appareil à l'autre, sur son propre serveur, sans publicité, sans rien envoyer ailleurs.

## 1. Ce qui est décidé (règles de l'utilisateur)

| Ce qu'on lance | Ce qui suit, par défaut |
| --- | --- |
| Un titre seul (rangée, recherche, page d'artiste, « Pour vous ») | **la radio** de ce titre : mêmes goûts, dans un ordre mêlé, sans fin |
| Un album | l'album dans l'ordre, puis la radio de son dernier titre si la lecture auto est active |
| Une playlist **créée par l'utilisateur** (ProtoFlix, ou YouTube du compte) | **la playlist seule**, puis rien. Pas de radio, même avec la lecture auto |
| Une playlist de YouTube qui n'est pas celle du compte (éditoriale, mix, ou créée par quelqu'un d'autre) | la playlist, puis la radio si la lecture auto est active (décidé le 2026-11-29) |
| Une page d'artiste, « Tout lire » | ses titres les plus écoutés, puis la radio de l'artiste |

**Les réglages**, gardés sur le serveur pour le compte et changeables depuis le lecteur :
- **Lecture auto** (activée par défaut) : la radio prend le relais quand ce qu'on a lancé se termine. Désactivée : la musique s'arrête à la fin.
- **Aléatoire** (désactivé par défaut) : mélange l'album ou la playlist en cours. La radio, elle, est toujours mêlée.
- **Répétition** : non, tout (l'album ou la playlist recommence), ou un titre.

Les règles de l'ADR 0051 restent valables :
- **Seul le titre choisi entre dans la bibliothèque.** Ce que la radio apporte de YouTube est « de passage », sauf « Ajouter à ma musique ».
- **Un invité ne voit rien du compte YouTube** : sa radio ne part que de ce qu'il écoute ici.
- **Un seul titre est préparé d'avance**, pour ne pas solliciter YouTube.

## 2. Le principe : la file est sur le serveur

**Décidé par l'utilisateur le 2026-11-29 : une file par appareil, avec une reprise par compte.** La file est tenue par le serveur, mais chaque appareil a la sienne : le téléphone dans la voiture et la TV du salon ne se font pas avancer l'un l'autre. « Reprendre la musique » propose la dernière file active du compte, d'où qu'elle vienne, et « Écouter sur… » transfère une file d'un appareil à l'autre. Là où ce plan dit « une file par compte » plus bas, il faut lire « une file par appareil du compte ».

**Décidé par l'utilisateur le 2026-11-29 : « J'aime » reste dans ProtoFlix.** Il range le titre dans les « Titres aimés » de ProtoFlix et oriente la radio ; rien n'est écrit sur le compte YouTube, que le module continue de lire seulement.

Aujourd'hui, chaque client tient sa propre file :
- la TV : `MusicPlayback.YtQueue` ;
- le téléphone : `YtQueue` / `MusicQueue` ;
- le web : sa propre version.

Chaque client a donc ses règles, ses écarts et ses défauts : celui de la TV en est un.

**Proposition : une file par compte, tenue par le serveur.** Les clients la montrent et la jouent ; le serveur décide ce qui vient ensuite. C'est le principe du produit, « un contrat, plusieurs clients ». Ce que ça permet :
- **le même comportement** sur la TV, le téléphone et le web, réglé à un seul endroit ;
- **reprendre sur un autre appareil** là où on en était, à la manière de Spotify Connect, en s'appuyant sur l'API `remote/devices` qui existe déjà ;
- **une radio calculée une fois** sur le serveur, qui voit l'historique du compte, la bibliothèque et le module ;
- **des clients plus minces**, donc plus simples à garder justes.

Une file se compose de trois parties, lues dans cet ordre :
1. **« À suivre »** : ce que la personne a ajouté à la main (« Lire ensuite », « Ajouter à la file »). Toujours en premier, jamais mélangé.
2. **Le contexte** : l'album, la playlist, l'artiste ou le titre lancé, mélangé si l'aléatoire est actif.
3. **La suite automatique** : la radio, seulement si la lecture auto est active et que le contexte n'est pas une playlist de l'utilisateur. Le serveur la complète par petits paquets (10 titres) à mesure qu'on avance.

## 3. La radio « mêmes goûts »

Une source commune, `GET /api/v1/music/radio?seed=…`, qui part d'un titre de la bibliothèque, d'un titre YouTube, d'un artiste ou d'un album. Elle mêle trois sources :
- **YouTube Music** : la radio du titre (`RDAMVM<videoId>`). Le module sait déjà la tirer (`radio()` dans `server/modules/ytmusic/catalog.go`, utilisé pour « Pour vous ») ; il faut l'exposer.
- **La bibliothèque du serveur** :
  - les titres du même artiste et de l'album ;
  - les artistes voisins, tirés de ce que le compte écoute à la suite (historique des sessions) ;
  - le même genre ou la même époque, d'après les étiquettes.
  - Sans le module, la radio ne vient que de là.
- **Les goûts du compte** : les poids de l'ADR 0051 (historique 3, écoute ici 3, titre aimé 1). Ils orientent sans enfermer : 1 titre sur 5 au plus vient d'un artiste jamais écouté.

**Les règles du mélange** (ce que les autres font mal) :
- jamais deux titres du même artiste à la suite, ni le même titre deux fois dans une écoute ;
- **ce qui est dans la bibliothèque passe d'abord**, quand il convient : il démarre aussitôt, sans perte, sans rien demander à YouTube ;
- un titre passé dans les 30 premières secondes compte comme un « pas celui-là » : la radio s'en écarte pour le reste de l'écoute ;
- **« Pas ce titre »** retire le titre et apprend au compte à l'éviter ; **« J'aime »** le range dans « Titres aimés » et pèse sur la suite ;
- **chaque titre de la radio dit pourquoi il est là** (« Même artiste », « Souvent écouté après X », « Radio YouTube de X »), dans la file et sur l'écran de lecture.

## 4. Le lecteur, au-delà de la file

Ce qu'il faut pour dépasser YouTube Music et Spotify, par ordre d'importance :

1. **La file visible et modifiable** : la voir, retirer un titre, le déplacer, « Lire ensuite », vider ce qui vient.
2. **Les commandes partout** : contrôles du système et des écouteurs (MediaSession sur Android, Media Session API sur le web) ; touches lecture et suivant de la télécommande sur la TV, même hors de l'écran de lecture.
3. **Le son** :
   - **enchaînement sans blanc** sur un album (Media3 le fait si les titres sont dans la même liste) ;
   - **volume égalisé** par ReplayGain, dont les valeurs sont déjà gardées (ADR 0025, « Pas dans ce lot ») : au niveau du titre en radio, de l'album sur un album ;
   - **fondu enchaîné** réglable de 0 à 12 s, coupé sur un album sans blanc ;
   - **la qualité dite** : format, débit, « Sans perte ».
4. **Les paroles** :
   - synchronisées quand on les a : `.lrc` à côté du fichier, étiquette du fichier, puis l'onglet paroles de YouTube Music par le module ;
   - en grand sur la TV, en défilant sur le téléphone et le web.
5. **Reprendre** : la file et la position se gardent sur le serveur. Le lendemain, ou sur un autre appareil, « Reprendre la musique » repart au même endroit.
6. **Passer d'un appareil à l'autre** : depuis le téléphone, « Écouter sur la TV » envoie la file en cours, et inversement. On s'appuie sur la télécommande à distance qui existe déjà.
7. **Minuterie de sommeil** : à la fin du titre, ou dans 15, 30 ou 60 min, avec un fondu.
8. **Hors ligne sur le téléphone** : les albums et playlists téléchargés se lisent avec la même file ; la radio s'en tient alors à ce qui est sur le téléphone.
9. **Mixes du jour** : sur l'accueil Musique, trois ou quatre radios prêtes, tirées des goûts du compte. C'est « Pour vous », mais à écouter d'un appui.

## 5. Le contrat (à figer dans un ADR)

Esquisse, à préciser par l'ADR. Toutes les routes sont pour le compte connecté.

| Route | Rôle |
| --- | --- |
| `GET /api/v1/music/queue` | la file : ce qui joue, « À suivre », le contexte, la suite automatique (avec la raison de chaque titre), les réglages, la position |
| `POST /api/v1/music/queue` | lancer : `{context: {kind: track\|album\|playlist\|yt_playlist\|artist\|radio, id}, start, shuffle?}`. Remplace la file |
| `POST /api/v1/music/queue/advance` | le client a fini ou passé un titre (`{reason: ended\|skipped\|previous, at_ms}`) ; le serveur répond avec le suivant, prêt à lire (session de lecture, ou adresse de passage), et le titre d'après à préparer |
| `POST /api/v1/music/queue/items` | « Lire ensuite » ou « Ajouter à la file » |
| `DELETE /api/v1/music/queue/items/{id}`, `PUT /api/v1/music/queue/order` | retirer, déplacer |
| `PATCH /api/v1/music/queue` | `autoplay`, `shuffle`, `repeat` (`off\|all\|one`), pour cette écoute |
| `GET/PUT /api/v1/me/music-settings` | réglages par défaut : lecture auto, aléatoire, répétition, fondu, volume égalisé, sans blanc |
| `GET /api/v1/music/radio?seed=` | la radio seule, pour « Mixes du jour » et les essais |
| `POST /api/v1/music/feedback` | `like`, `unlike`, `not_this` sur un titre (bibliothèque ou YouTube) |
| `GET /api/v1/music/youtube/radio/{videoId}` | ce que le module ajoute : la radio YouTube d'un titre, normalisée |

Les événements de la file passent par `GET /api/v1/events`, déjà là. Ainsi, le téléphone qui pilote la TV voit le titre changer.

### Points que l'ADR doit trancher

Relevés par la session du site le 2026-11-29 :

1. **À qui appartient la file** : au compte, ou à une écoute (une file par appareil, avec un passage de l'une à l'autre) ? Que fait un deuxième appareil qui se met à jouer, par exemple le téléphone en voiture pendant que le navigateur joue à la maison ? Avec une file par compte, un `advance` sur l'un déplacerait la file de l'autre.
2. **Modifications simultanées** : la file porte une version (`ETag` / `If-Match` sur `PUT order`, `PATCH`, `items`). Une modification faite sur une version dépassée reçoit 409, au lieu de gagner en silence.
3. **La position** : une route la rapporte, par exemple `PATCH /music/queue {position_ms, item_id}` ou un champ de `advance`. Le client l'envoie au plus toutes les 10 s, et aussi à la pause et quand l'écran se cache. La reprise et le passage d'un appareil à l'autre en dépendent.
4. **Le titre préparé d'avance** : sa session est créée avant la fin du titre en cours, pour l'enchaînement sans blanc. Elle fonctionne comme le titre suivant d'une vidéo (`nextUp.ts` sur le site) : réservée pour un temps, et libérée par le serveur si le titre est passé.
5. **« Précédent »**, défini une fois pour les trois clients : dans les 3 premières secondes, on revient au titre d'avant ; après, on reprend le titre au début.
6. **Un titre suivant indisponible** (source hors ligne, titre de passage disparu) : `advance` le passe sans rien dire et en donne la raison sur la ligne de ce titre, plutôt qu'une erreur.
7. **Hors ligne** (téléchargements du téléphone) : la file du serveur n'avance pas sans réseau. Le téléphone garde une suite locale et la renvoie au serveur au retour du réseau : à écrire dans l'ADR, pas à découvrir pendant le développement.
8. **Les événements** : un nom d'événement sur `/events`. Il porte un numéro de version, et le client relit la file par `GET` ; il ne porte pas toute la file.

Relevés par la session du téléphone le 2026-11-29 :

9. **`advance` ne bloque jamais le titre suivant.** Sur le téléphone, le suivant part souvent sans l'app à l'écran : écouteurs, Android Auto, écran éteint, réseau faible. La file donne donc une **fenêtre de titres à venir** (5 par exemple), que le lecteur a déjà dans sa liste. `advance` devient un compte rendu, que le client peut envoyer en retard ou en lot au retour du réseau, comme la progression hors ligne. Le serveur reste maître de la suite.
10. **Hors ligne** : une petite règle locale, écrite dans l'ADR pour être la même partout. On finit la fenêtre reçue, puis on joue les titres gardés de l'album ou de la playlist. La TV n'en a pas besoin.
11. **Chaque titre de la fenêtre porte son identité stable** (`item_id` ou `video_id`), sa pochette, ses métadonnées et sa raison. La notification et Android Auto les affichent avant toute lecture ; « J'aime » et « Pas ce titre » marchent depuis la notification sans appel de plus.

Relevés par la session du module YouTube Music le 2026-11-29 :

12. **La radio d'un titre de la bibliothèque** qui n'est pas venu de YouTube n'a pas d'identifiant de vidéo. Le module le cherche d'abord par artiste et titre : `GET /music/youtube/radio?video=…`, ou `?artist=…&title=…`, qui renvoie aussi l'identifiant trouvé.
13. **La bibliothèque d'abord, côté serveur** : beaucoup de titres d'une radio YouTube sont déjà dans la bibliothèque. `advance` les reconnaît, par la même vidéo ou par le même artiste et le même titre à moins de 5 s d'écart de durée (`FileWithTags`, catalog/sqlstore/tagged.go). Il les lit alors en session de bibliothèque, pas en passage.
14. **Rien que de la musique** : la radio passe par le filtre `onlyMusic` du module, qui écarte les vidéos non musicales. C'est l'enchaînement « musique → vidéo de jeu » que l'utilisateur a déjà eu.
15. **Un seul titre de passage préparé d'avance** : chaque passage est un téléchargement complet, et YouTube repère vite les rafales. Cela se concilie avec le point 9 :
    - dans la fenêtre, un titre de la bibliothèque est prêt (session réservée) ;
    - un titre de passage n'y porte que ses métadonnées, et seul le prochain d'entre eux est préparé.
    - Sans réseau, la fenêtre s'arrête donc au premier titre de passage non préparé.
16. **Les invités** (adultes qui peuvent télécharger, sans être administrateurs) : leur radio et leurs goûts ne partent que de leurs écoutes sur le serveur, jamais du compte YouTube du module.
17. **Ce qui existe déjà, à garder au même endroit** :
    - lire `…/passing/{id}/audio` fait apparaître le titre dans les lectures en cours ;
    - la 3e écoute dans le mois l'ajoute tout seul à la bibliothèque (`PassagePlayed`). « J'aime » peut compter dans le même sens.

**Ce qui ne change pas** :
- une piste de la bibliothèque se lit par une session de lecture, comme aujourd'hui ;
- un titre de passage se lit par `…/passing/{videoId}/audio`, comme aujourd'hui.

## 6. Les lots, et qui les fait

Chaque lot se termine par une mesure, dans le README de la musique ou dans les mesures du client.

| Lot | Contenu | Qui | Mesure |
| --- | --- | --- | --- |
| **0. ADR** | figer les règles du §1 et le contrat du §5 | session Architecture | relu par les quatre sessions |
| **1. Serveur** | file par compte, réglages, `advance`, radio de la bibliothèque, radio YouTube exposée par le module, retours `like` et `not_this`, événements | Architecture et session Module YouTube Music | temps de `advance` < 300 ms quand le suivant est prêt ; aucun doublon ni deux titres du même artiste d'affilée sur 200 titres de radio |
| **2. Comportement dans les clients** | jouer la file du serveur ; lecture auto, aléatoire et répétition dans le lecteur ; playlist de l'utilisateur sans radio ; « J'aime » et « Pas ce titre » ; la raison de chaque titre | TV (cette session), téléphone, web | 2 h d'écoute sans arrêt sur la TV ; le suivant démarre en < 1 s |
| **3. La file et les commandes** | file visible et modifiable ; commandes du système et des écouteurs ; touches de la télécommande partout | les trois clients | — |
| **4. Le son** | sans blanc, volume égalisé, fondu, qualité affichée | les trois clients ; ReplayGain servi par le serveur | 0 ms de blanc entre deux titres d'un album live ; écart de volume < 1 dB entre deux titres de radio |
| **5. Appareils et reprise** | reprendre la musique, passer d'un appareil à l'autre, minuterie | serveur, puis les trois clients | reprise au bon titre et à 2 s près sur un autre appareil |
| **6. Paroles et mixes** | paroles synchronisées, mixes du jour | module, serveur, clients | — |

**L'ordre** : 0 et 1 d'abord, ce sont eux qui débloquent tout. Les clients peuvent préparer leurs écrans en attendant (réglages, boutons, vue de la file), sans logique de file locale nouvelle.

En attendant le lot 1, une correction suffit pour que la musique ne s'arrête plus au bout de la rangée sur la TV. Quand la rangée se termine et que la lecture auto est active, le client lance la radio YouTube du dernier titre, par une route que le module expose (lot 1, première pièce). C'est à jeter dès que la file du serveur existe.

## 7. Questions tranchées par l'utilisateur

Toutes tranchées le 2026-11-29 : voir le tableau du §1 et le §2.

## 8. Où on en est

- **Lot 0** : ADR 0057, accepté par l'utilisateur le 2026-11-29. Le contrat est dans `api/openapi.yaml`.
- **Lot 1** : serveur fait le 2026-11-29 (`server/internal/musicplayer`), mesures dans l'ADR 0057. Le module 1.0.5 expose `ytmusic.radio` et `Page.owned` (publié le 2026-11-29).
- **Lot 2** : les clients peuvent coder contre le contrat.
  - **TV** : sur la file du serveur depuis le lot 1.
  - **Web** : sur la file du serveur le 2026-12-10 (`web/src/lib/musicQueue.ts`, `player.ts`, mini-lecteur). Un album, une playlist de ProtoFlix ou de YouTube, un titre YouTube partent de là ; aléatoire, répétition (non, tout, ce titre), lecture auto, « J'aime », « Pas ce titre », la raison de chaque titre de la radio. Le lecteur joue un titre à la fois, comme la TV, et suit les changements faits ailleurs (`music.queue.changed`) : une file envoyée par « Écouter sur… » reprend au même titre et à la même position, et la musique s'arrête quand elle part ailleurs. Un serveur sans file (avant l'ADR 0057) ou un compte enfant jouent comme avant. Corrigé au passage : le flux d'événements du web demandait le sujet `music` au lieu de `music.queue`.
  - Essayé le 2026-12-10 sur un serveur d'essai local (cinq albums générés) : la radio prend le relais à la fin de l'album, `advance` répond en 15 à 180 ms, « Précédent » dans les 3 s, « Pas ce titre », transfert dans les deux sens. Les titres YouTube n'ont pas été essayés : il faut le module.
  - **Téléphone** : sur la file du serveur (commits 2e0442a8, 0310600c, 74b53e14 de la session des applications) ; suit `music.queue` tant qu'une file joue. Reste : un téléphone sans file en cours ne reçoit pas un transfert.
- **Lot 3** (web, 2026-12-10) : la file visible et modifiable (panneau « File d'attente » du mini-lecteur : monter, descendre, retirer, vider ; « Lire ensuite » sur les titres d'album) et les commandes du système (Media Session : titre, artiste, pochette, touches multimédia). Essayé sur le serveur d'essai local.
- **Lot 4** (serveur et web, 2026-12-10) :
  - **ReplayGain** : le serveur lit les étiquettes `REPLAYGAIN_TRACK_GAIN` et `REPLAYGAIN_ALBUM_GAIN` déjà gardées dans `media_files.tags`, sans migration, et les sert dans `replaygain` (`MusicTrack`, `MusicQueueItem`). Le site joue un titre à `volume × 10^(gain/20)`, jamais au-dessus du volume choisi : le gain de l'album dans son album, celui du titre ailleurs (radio). Un titre sans étiquette est joué tel quel. Mesuré sur un album étiqueté à −4,5 dB : volume 0,4765 pour 0,8 choisi.
  - **Sans blanc** : 30 s avant la fin d'un titre (comme le dit le contrat de `MusicQueueItem`), le site ouvre la session du suivant dans un second `<audio>` et charge son fichier ; à la fin, celui-ci part aussitôt. Seulement pour un fichier lu tel quel (`http_range`). Mesuré sur le serveur d'essai, de `ended` à `playing` : 34 ms et 52 ms, contre une nouvelle session ouverte après la fin auparavant. Pas encore 0 ms : il faudrait Web Audio.
  - **Qualité affichée** : le format du titre en cours dans la file (« FLAC · 16 bits · 44,1 kHz »).
  - **Volume mesuré** (décidé par le propriétaire le 2026-12-10) : la tâche `music.loudness` mesure en tâche de fond les titres sans étiquette ReplayGain (FFmpeg `ebur128=peak=true`, basse priorité, deux fils). Une passe par heure, 20 min de FFmpeg au plus, en pause pendant qu'on regarde ou qu'on écoute. Les mesures vont dans `music_loudness` (migration 00065), liées à la taille et à la date du fichier ; un fichier illisible est noté, pas remesuré avant qu'il change. Le gain servi est `−18 − LUFS`, comme ReplayGain 2.0 ; celui de l'album vient de l'énergie moyenne de ses titres, pondérée par leur durée, une fois tout l'album mesuré. Une étiquette présente l'emporte toujours. Essayé sur trois titres générés : 12 dB d'écart pour un quart d'amplitude, gain d'album entre les deux. Pas encore vu sur le Pixel (il faut y déployer le serveur, avec sa migration).
  - Reste : le fondu enchaîné, et la mesure « écart < 1 dB entre deux titres de radio » sur une vraie bibliothèque.
- **Lot 5** (web, 2026-12-10) :
  - **Reprendre la musique** : au retour sur le site, la file de cet appareil s'affiche dans le mini-lecteur, en pause, au titre et à la place où elle était ; la position part aussi quand la page se ferme. La page Musique propose « Reprendre « titre » (appareil) » quand rien ne joue et qu'un autre appareil a de la musique.
  - **Passer d'un appareil à l'autre** : dans la file, « Vos autres appareils » : « Reprendre ici » (`transfer {from}`) et « Écouter là-bas » (`transfer {to}`, qui arrête la musique ici et envoie la position du moment). Essayé : reprise à 0:09 de l'autre appareil, envoi à 15,9 s pour 0:14 affichée.
  - **Minuterie** : 15, 30, 60 min ou fin du titre, un appui par cran ; la musique baisse sur 8 s puis s'arrête. Essayé : « fin du titre » arrête sans passer au suivant ; le fondu n'a pas été attendu 15 min.
- **Lot 6** (serveur et web, 2026-12-10) :
  - **Paroles** : `GET /music/tracks/{trackId}/lyrics` lit un `.lrc` (synchronisé ; `[offset:]` appliqué) ou un `.txt` posé à côté du titre, du même nom. Rien n'est cherché ailleurs. Le site les montre dans un panneau du mini-lecteur ; la ligne chantée suit la chanson, une ligne touchée y mène.
  - **Mixes du jour** : sur la page Musique, jusqu'à trois mixes, chacun la radio d'un artiste écouté récemment (`kind: radio`, id de l'artiste), qui changent chaque jour. Sans route nouvelle : c'est la radio du lot 1.
  - Reste : des paroles venues du module YouTube Music (publication du module), des mixes calculés par le serveur à partir de tout l'historique, et ces écrans sur la TV et le téléphone (session des applications).
