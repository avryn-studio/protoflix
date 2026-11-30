# ADR 0057 — Le lecteur de musique : une file par appareil tenue par le serveur, et une radio « mêmes goûts »

- **Statut** : **Accepté** le 2026-11-29 par l'utilisateur (lot 0 de `docs/design/plan-lecteur-musique.md`).
- **Date** : 2026-11-29
- **Précise** : ADR 0025 (musique), ADR 0044 (télécommande), ADR 0049 et 0051 (YouTube Music). Remplace « L'enchaînement » de l'ADR 0051 §3 : le client ne continue plus la rangée.

## Contexte

Sur la TV, la musique s'est arrêtée au bout de trois titres, à la fin de la rangée d'où elle était partie. Chaque client tenait sa propre file, avec ses règles et ses défauts. L'utilisateur veut, sur les trois clients, une lecture « dans les mêmes goûts » qui ne s'arrête pas, comme YouTube ; une playlist qu'il a faite lue seule ; et la lecture auto, l'aléatoire et la répétition qu'on active ou non. Il a décidé le 2026-11-29 :

- **une file par appareil, tenue par le serveur**, avec une reprise par compte ;
- **« J'aime » reste dans ProtoFlix** : rien n'est écrit sur le compte YouTube ;
- **une playlist YouTube créée par quelqu'un d'autre** se lit comme une playlist éditoriale : la playlist, puis la radio si la lecture auto est active.

Le plan a été relu par les sessions du site, du téléphone et du module YouTube Music ; ce qui suit tranche leurs 17 points (numérotés §n entre crochets).

## Décision

### 1. Ce qui suit ce qu'on lance

| Ce qu'on lance (`context.kind`) | Ce qui suit |
| --- | --- |
| `track` : un titre seul, d'où qu'il vienne (rangée, recherche, page d'artiste, « Pour vous ») | sa **radio**, sans fin. La rangée n'est plus continuée |
| `album` | l'album dans l'ordre (mélangé si l'aléatoire est actif), puis la radio de son dernier titre si la lecture auto est active |
| `playlist` (ProtoFlix), `liked` (« Titres aimés »), une playlist YouTube **créée par le compte** | la playlist, puis **rien**, même avec la lecture auto |
| `playlist` YouTube éditoriale, ou créée par d'autres | la playlist, puis la radio si la lecture auto est active |
| `artist`, « Tout lire » | ses titres les plus écoutés (ici, ou ceux que donne YouTube Music), puis la radio de l'artiste |
| `radio` | la radio du titre, de l'album ou de l'artiste donné |

Un identifiant de ProtoFlix (`itm_…` pour un titre ou un album, `ars_…` pour un artiste, `pll_…` pour une playlist) désigne la bibliothèque ; les autres sont ceux de YouTube Music (vidéo, `MPREb_…`, `VL…`, `UC…`). Une playlist YouTube est « du compte » quand le module le dit (`owned` de sa page) ; sans cette information, elle est éditoriale. Un invité n'a jamais de playlist YouTube du compte.

### 2. La file

**Une par appareil du compte** (`account_id`, `device_id` de la session), gardée en base : elle survit à un redémarrage. Le téléphone en voiture et la TV du salon ne se font pas avancer l'un l'autre [§1]. Un appareil qui lance de la musique remplace sa propre file, jamais celle d'un autre.

Une file est une liste d'éléments, chacun d'une **partie** :
1. `next_up`, « À suivre » : ajouté à la main. « Lire ensuite » se place juste après le titre en cours ; « Ajouter à la file », après le dernier `next_up`. Jamais mélangé.
2. `context` : l'album, la playlist ou l'artiste lancé.
3. `auto` : la radio. Ajoutée par paquets de **10** quand il reste moins de 5 titres après le titre en cours, si la lecture auto est active et que le contexte l'admet.

Les titres déjà joués restent en tête (200 au plus) : « Précédent » et la reprise en ont besoin. Chaque élément porte un `id` stable dans sa file, sa source (`library` : `track_id` ; `youtube` : `video_id`), titre, artiste, album, durée, pochette, et **sa raison** (§4). Ainsi la notification, Android Auto et l'écran de lecture les affichent avant toute lecture, et « J'aime » ou « Pas ce titre » se font depuis la notification sans autre appel [§11].

**Les réglages d'une écoute** : `autoplay`, `shuffle`, `repeat` (`off`, `all`, `one`). Les changer depuis le lecteur change aussi ceux du compte (§6), comme le font YouTube Music et Spotify, sauf `repeat: one`, qui ne vaut que pour l'écoute.
- **L'aléatoire** mélange le reste du contexte ; le couper rend son ordre au reste. `next_up` n'est jamais mélangé ; la radio l'est toujours.
- **Répéter tout** recommence le contexte à sa fin, au lieu de la radio. **Répéter un titre** : le client le reprend lui-même ; la file n'avance pas.

### 3. La fenêtre, et `advance` qui ne bloque jamais [§9, §15]

`GET /music/queue` donne le titre précédent, le titre en cours et ce qui vient. **Les 5 premiers titres après celui en cours forment la fenêtre** : le lecteur les a déjà dans sa liste (Media3, Media Session) et enchaîne seul, écran éteint, en voiture, réseau faible.

- **Un titre de la bibliothèque** de la fenêtre se lit comme aujourd'hui, par une session de lecture que le client ouvre **30 s avant la fin du titre en cours** (une session sans signe de vie expire au bout de 5 min : l'ouvrir plus tôt la perdrait). Il la ferme (`DELETE`) si le titre est passé [§4].
- **Un titre de passage** n'y porte que ses métadonnées et `ready`. **Le serveur prépare lui-même le prochain titre de passage, et lui seul** (`…/passing/{videoId}`), dès qu'il entre dans la fenêtre : jamais deux à la fois, jamais une rafale vers YouTube. Le client le lit par `…/passing/{videoId}/audio` quand `ready` est vrai ; s'il ne l'est pas encore à la fin du titre en cours, il attend en demandant `POST …/passing/{videoId}`, comme aujourd'hui.
- **`POST /music/queue/advance` est un compte rendu**, pas une demande : « j'ai fini, passé ou quitté tel titre, je joue tel autre ». Le client l'envoie après coup, et en lot au retour du réseau (`reports`, dans l'ordre, chacun avec son heure). Le serveur reste maître de la suite : il en déduit le titre en cours, complète la radio, prépare le passage suivant, et répond par la file. Il ne refuse pas un compte rendu dépassé : il le rapproche de la file (un titre qui n'y est plus est inscrit comme joué hors file).
- **« Précédent »**, le même partout [§5] : dans les 3 premières secondes du titre, le titre d'avant ; après, le titre recommence (le client le fait seul, sans compte rendu).
- **Un titre indisponible** (fichier absent, droit retiré, passage refusé par YouTube) est passé sans rien dire : il reste dans la file avec `unavailable` et sa raison, et la fenêtre va au suivant [§6].
- **Un titre passé dans les 30 premières secondes** compte comme « pas celui-là » pour cette écoute : la radio n'en reprend ni le titre, ni l'artiste dans les 10 titres qui suivent.

### 4. La radio « mêmes goûts »

`GET /music/radio?seed=` et la partie `auto` d'une file viennent du même calcul. Il part d'un titre (bibliothèque ou vidéo), d'un album ou d'un artiste, et mêle :

- **la bibliothèque du serveur**, dans les droits du compte : le même artiste (« Même artiste »), les artistes que ce compte écoute souvent juste après celui-ci (« Souvent écouté après X », d'après ses sessions de lecture), le même genre (« Même genre : Rap »), les artistes qu'il écoute le plus (« Parce que vous écoutez X ») ;
- **la radio de YouTube Music** du titre (`RDAMVM<videoId>`), par le module (`ytmusic.radio`), « Radio YouTube de X ». Un titre de la bibliothèque sans vidéo connue y est d'abord cherché par artiste et titre [§12]. Seulement de la musique : le module applique `onlyMusic` [§14]. La réponse est gardée 30 min par vidéo ;
- **les goûts du compte**, qui pèsent sur le choix : par artiste, 3 par écoute ici et 1 par titre aimé (ADR 0051), et « Pas ce titre » qui retire.

**Les règles du mélange** :
- **la bibliothèque d'abord** : un titre de la radio YouTube qui est déjà dans la bibliothèque y est reconnu (la même vidéo, par l'étiquette `youtube` ; ou le même artiste et le même titre à moins de 5 s d'écart, comme le dédoublonnage de l'ADR 0051) et se lit comme un titre de la bibliothèque, sans perte, sans rien demander à YouTube [§13] ; et un titre de la bibliothèque qui convient passe avant un titre de passage ;
- jamais deux titres du même artiste à la suite, ni deux fois le même titre dans une écoute (la file entière, joués compris) ;
- « Pas ce titre » n'est jamais repris pour ce compte ;
- quand le compte a des goûts (10 artistes écoutés ici au moins), 2 titres sur 10 au plus viennent d'un artiste qu'il n'a jamais écouté ni aimé ; s'il n'y a rien d'autre, la radio continue plutôt que de s'arrêter ;
- **sans le module**, ou pour un compte qui ne peut pas télécharger, la radio ne vient que de la bibliothèque ;
- **un invité** [§16] : sa radio YouTube est demandée sans le compte YouTube du module (`guest`), et ses goûts ne viennent que de ses écoutes et de ses « J'aime » sur ce serveur.

Chaque titre dit pourquoi il est là : `reason.code` (`same_artist`, `listened_after`, `same_genre`, `taste`, `youtube_radio`, `seed`) et `reason.text`, en français, prêt à afficher.

### 5. Les versions et les événements [§2, §8]

Chaque file a une **version**, un entier qui croît à chaque changement (lancement, compte rendu, ajout, retrait, ordre, réglage, transfert). `GET` la donne dans `version` et dans `ETag` (`"q12"`). `PATCH`, `POST items`, `DELETE items/{id}` et `PUT order` acceptent `If-Match` : sur une version dépassée, **409 `queue_conflict`**, avec la file à jour dans la réponse, au lieu de gagner en silence. Sans `If-Match`, la modification s'applique. `advance` et `position` n'en prennent pas : ce sont des comptes rendus.

À chaque changement, l'événement **`music.queue` / `changed`** passe sur `GET /api/v1/events`, pour le compte et pour l'appareil de la file : `{device_id, version, reason}` (`reason` : `started`, `advanced`, `edited`, `settings`, `transferred`, `moved_away`). Il ne porte pas la file : le client la relit par `GET`. Le téléphone qui pilote la TV voit ainsi le titre changer.

### 6. Les réglages du compte

`GET/PUT /api/v1/me/music-settings` : `autoplay` (vrai par défaut), `shuffle` (faux), `repeat` (`off` ou `all`), `crossfade_s` (0 à 12, 0 par défaut), `normalize` (`auto`, `track`, `album`, `off` ; `auto` : du titre en radio, de l'album sur un album), `gapless` (vrai). Une file lancée part de ces réglages. Le fondu, le volume égalisé et le sans-blanc sont appliqués par les clients (lot 4) ; le serveur les garde.

### 7. Reprendre, et écouter ailleurs [§3]

- **La position** : `PUT /music/queue/position {item_id, position_ms}`, au plus toutes les 10 s pendant la lecture, et à la pause, quand l'écran se cache et avant de quitter. Elle ne change pas la version et ne fait pas d'événement.
- **« Reprendre la musique »** : `GET /api/v1/music/queues` liste les files du compte, la plus récente d'abord, avec l'appareil, le titre en cours et la position. Le client propose la plus récente, d'où qu'elle vienne ; `POST /music/queue/transfer {from: <appareil>}` la copie dans la file de cet appareil, au même titre et à la même position. La file d'origine reste.
- **« Écouter sur… »** : `POST /music/queue/transfer {to: <appareil>}` envoie la file de cet appareil vers un autre du compte, ou vers une TV que le compte peut piloter (ADR 0044, `remote/devices`). La file arrive au même titre et à la même position ; l'appareil d'arrivée reçoit `changed` avec `transferred` et se met à jouer ; celui de départ reçoit `moved_away` et s'arrête. Une TV d'un autre compte reçoit une copie dans sa propre file : sa radio suit alors les goûts du compte de la TV.

### 8. Hors ligne, sur le téléphone [§7, §10]

La file du serveur n'avance pas sans réseau ; la règle locale est la même partout :
1. on finit la fenêtre reçue (un titre de la bibliothèque s'y lit par son fichier téléchargé ; la fenêtre s'arrête au premier titre de passage non préparé, ou absent du téléphone) ;
2. puis on joue les titres téléchargés de l'album ou de la playlist du contexte, dans leur ordre, ou mélangés si l'aléatoire est actif ;
3. puis on s'arrête. Pas de radio hors ligne.

Les comptes rendus sont gardés et envoyés en lot au retour du réseau ; un titre joué hors de la file y porte son `track_id`, pas d'`item_id`. Le serveur les inscrit comme joués, puis reprend la file. La TV n'a pas de mode hors ligne.

### 9. « J'aime » et « Pas ce titre »

`POST /api/v1/music/feedback {action, track_id | video_id, item_id?}`, `action` : `like`, `unlike`, `not_this`, `undo_not_this`. Rangé par compte, sur ce serveur seulement.
- **`like`** range le titre dans « Titres aimés » (`GET /api/v1/music/liked`, et `context.kind: liked`) et pèse sur la radio. Sur un titre de passage, il compte aussi comme une écoute vers sa garde dans la bibliothèque (la 3e dans le mois, ADR 0051 : `PassagePlayed`) [§17].
- **`not_this`** le retire de la file (avec `item_id`) et de toute radio de ce compte.

### 10. Ce qui ne change pas

- Une piste de la bibliothèque se lit par une session de lecture ; un titre de passage par `…/passing/{videoId}/audio`, qui le fait paraître dans les lectures en cours [§17].
- Seul le titre choisi entre dans la bibliothèque ; ce que la radio apporte de YouTube reste de passage, sauf « Ajouter à ma musique ».
- Les enfants et les comptes qui ne téléchargent pas n'ont rien de YouTube.

## Le contrat

Toutes les routes sont pour le compte connecté et l'appareil de sa session.

| Route | Rôle |
| --- | --- |
| `GET /api/v1/music/queue?limit=` | la file de cet appareil : `version`, `context`, `settings`, `current` (élément et `position_ms`), `previous`, `upcoming` (100 par défaut, 500 au plus ; les 5 premiers sont la fenêtre), `counts`. 204 sans file |
| `POST /api/v1/music/queue` | lancer : `{context: {kind, id}, start?, shuffle?}` ; `start` est l'identifiant d'un titre du contexte. Remplace la file de cet appareil |
| `PATCH /api/v1/music/queue` | `{autoplay?, shuffle?, repeat?}` pour cette écoute |
| `POST /api/v1/music/queue/advance` | `{reports: [{item_id?, track_id?, video_id?, reason: ended\|skipped\|previous\|jump, played_ms, at, next_item_id?}]}` ; répond par la file |
| `PUT /api/v1/music/queue/position` | `{item_id, position_ms}` |
| `POST /api/v1/music/queue/items` | `{mode: next\|last, tracks: [{track_id} \| {video_id, title, artist, album?, duration_ms?, image?}]}` (50 au plus) |
| `DELETE /api/v1/music/queue/items/{itemId}` | retirer |
| `PUT /api/v1/music/queue/order` | `{item_ids: […]}` : ces éléments à venir, dans cet ordre, en tête de ce qui vient |
| `DELETE /api/v1/music/queue/upcoming` | vider ce qui vient (`?part=next_up\|auto`, tout sinon) |
| `GET /api/v1/music/queues` | les files du compte, pour « Reprendre la musique » et « Écouter sur… » |
| `POST /api/v1/music/queue/transfer` | `{from}` ou `{to}` : un identifiant d'appareil |
| `GET/PUT /api/v1/me/music-settings` | les réglages du compte (§6) |
| `GET /api/v1/music/radio?seed=&limit=` | la radio seule (30 titres par défaut), pour les mixes du jour et les essais ; une vidéo demande aussi `title` et `artist` |
| `POST /api/v1/music/feedback`, `GET /api/v1/music/liked` | §9 |
| `GET /api/v1/music/youtube/radio?video=` ou `?artist=&title=&duration_ms=` | la radio YouTube d'un titre, normalisée, avec la vidéo trouvée (comptes qui téléchargent) |
| événement `music.queue` / `changed` | `{device_id, version, reason}` (§5) |

Le détail des champs est dans `api/openapi.yaml` (schémas `MusicQueue`, `MusicQueueItem`, `MusicSettings`, `MusicSongMeta`). Sur le flux, l'événement s'appelle `music.queue.changed` (filtre `?topics=music.queue`).

## Conséquences

- Les clients perdent leur file locale (`MusicPlayback.YtQueue` sur la TV, `YtQueue` / `MusicQueue` sur le téléphone, celle du site) : ils montrent et jouent celle du serveur. La règle hors ligne du téléphone est la seule logique de suite qui leur reste.
- Le serveur écrit à chaque titre (un compte rendu) : quelques lignes, négligeable même sur le Pixel.
- La radio YouTube dépend de la forme des pages de YouTube (`next`), comme « Pour vous ».
- Les goûts tirés du compte YouTube (historique, titres aimés) ne pèsent que par la radio de YouTube elle-même, personnalisée pour l'administrateur ; le serveur n'en tire pas de liste par titre joué.
- `play_music` de la télécommande (ADR 0044) reste pour les anciens clients ; « Écouter sur… » le remplace.

## Pas dans ce lot

- Le fondu, le volume égalisé, le sans-blanc dans les clients (lot 4), les paroles et les mixes du jour (lot 6).
- « Pas cet artiste ».
- Un compte YouTube par utilisateur.

## Fait (2026-11-29) : le serveur, lot 1

- Le paquet `server/internal/musicplayer` (file, radio, réglages, retours, événements) et `musicplayer/sqlstore` (migration 00054 : `music_queues`, `music_settings`, `music_feedback`, `music_plays`) ; les lectures de la bibliothèque pour la radio dans `catalog/music_radio.go` ; les routes dans `httpapi/music_player_handlers.go` ; le contrat dans `api/openapi.yaml`.
- Les goûts d'un compte viennent de ses comptes rendus (`music_plays`, un an et 5000 au plus) et, avant le premier, de ses sessions de lecture de titres ; « Souvent écouté après X » vient de deux écoutes à moins de 20 min d'écart.
- Une radio qui s'épuise repart des derniers titres joués, plutôt que de s'arrêter.
- Le module 1.0.5 (dépôt officiel, séquence 6, 2026-11-29) expose `ytmusic.radio` (49 titres pour une vidéo ; trouvé par artiste et titre, à moins de 5 s s'il y a une durée ; vide sinon) et `Page.owned` (vrai pour `VLLM` et les playlists créées par le compte, faux pour « The Hit List »). Un module plus ancien laisse la radio à la bibliothèque seule et toute playlist YouTube éditoriale ; un serveur bâti avant ce protocole perd `owned` en relayant la page.
- **Mesuré** (Windows, i7 du poste de développement, bibliothèque et module simulés, `go test ./internal/musicplayer -run TwoHundred`) : 200 titres de radio d'affilée, aucun titre deux fois, jamais deux fois le même artiste à la suite, la fenêtre toujours pleine ; `advance` le plus lent 7,6 à 14,5 ms sur trois essais (but < 300 ms) ; 21 radios YouTube demandées pour 200 titres. À refaire sur le Pixel avec une vraie bibliothèque et le module.
