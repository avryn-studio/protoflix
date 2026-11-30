# ADR 0051 — YouTube Music dans la page Musique

- **Statut** : **Accepté** le 2026-11-28, à la demande de l'utilisateur (« une meilleure intégration de YouTube Music à notre système de musique ») ; site fait et essayé sur le Pixel avec un compte Premium ; téléphone et TV écrits par leurs sessions sur ce contrat.
- **Date** : 2026-11-28
- **Précise** : ADR 0049 (module YouTube Music), ADR 0025 (musique), ADR 0017 (téléchargements).

## Contexte

Le module de l'ADR 0049 ne savait que télécharger un lien collé. L'utilisateur voulait retrouver YouTube dans la musique elle-même : chercher, voir ses playlists, et surtout des suggestions **tirées de ce qu'il écoute** (« plus important que les j'aime »), pas un catalogue générique. Il a précisé : afficher ne télécharge rien ; un titre se télécharge **quand on le lance**.

## Décision

### 1. Un onglet « YouTube Music » de la page Musique, dessiné par chaque client

À côté de « Ma musique », pour les administrateurs et les comptes adultes qui peuvent télécharger, quand le module tourne. Pas une surface (ADR 0030) : des cartes, des pochettes et un lecteur que les blocs génériques ne donnent pas, et que chaque client dessine comme sa propre musique. Trois lectures, servies par le module à travers le serveur :

- `GET /api/v1/music/youtube` : l'accueil ;
- `GET /api/v1/music/youtube/search?q=` : titres, albums, artistes, playlists ;
- `GET /api/v1/music/youtube/pages/{id}` : un album (`MPREb_…`), un artiste (`UC…`), une playlist (`VL…`), dont celles, privées, du compte.

Les suggestions d'un administrateur montrent l'historique du compte YouTube connecté au module, qui est le sien. Les autres comptes qui peuvent télécharger (adultes avec `downloads_allowed` ; jamais un enfant, ce que YouTube contient n'ayant pas de classification, comme la télévision) sont des invités : ils cherchent, ouvrent les pages publiques, lisent et ajoutent, mais ne voient rien du compte YouTube (ni historique, ni titres aimés, ni ses playlists), et leurs suggestions ne partent que de ce qu'ils écoutent ici. Un compte YouTube par utilisateur viendra peut-être.

### 2. Les goûts : ce que le compte écoute d'abord

Le client TV ouvre au compte connecté par code son historique (`FEhistory`), ses titres aimés (`VLLM`) et ses playlists, à partir de sa version 7 (la 5, celle du lecteur, répond 500). Les artistes sont pesés : une écoute de l'historique 3, une écoute sur ce serveur 3 (les artistes des albums écoutés ici, que le serveur passe), un titre aimé 1. Les dix premiers sont cherchés dans YouTube Music : une chaîne qui n'est pas un artiste n'y est pas trouvée, ce qui écarte les vidéos non musicales de l'historique. Des six premiers trouvés :

- **Pour vous** : les radios de YouTube Music de leurs titres les plus écoutés, entremêlées, sans ce que le compte a déjà ;
- **Écoutés récemment sur YouTube**, pour garder ce qu'on y écoute ;
- **Nouveautés de vos artistes** : leurs sorties de l'année et de la précédente ;
- **Artistes à découvrir** : leurs voisins (« Fans might also like »), ceux que plusieurs nomment d'abord, puis chacun à son tour ;
- **Le meilleur de** chacun des deux premiers ;
- **Vos playlists YouTube** et **Vos titres aimés**.

Sans compte, seuls les artistes écoutés ici servent ; sans rien, les nouveautés de YouTube Music. Tirer l'accueil coûte une vingtaine d'appels (10 s sur le Pixel) : le module le garde 30 min, « Nouvelles suggestions » le tire à nouveau.

### 3. Lire, c'est télécharger

Rien n'est téléchargé pour afficher. Lancer un titre crée un téléchargement ordinaire (`POST /downloads`, vers la bibliothèque Musique) ; le client suit son état, puis lit l'album qu'il est devenu (`work.item_id`) dès qu'il y est : 6 s sur le Pixel avec Premium. Un album se lance une fois entier ; une playlist par son premier titre, « Tout ajouter » la télécharge en entier.

**L'enchaînement, de passage** : un titre lancé depuis une rangée ou une page de playlist ou d'artiste emmène la suite de la rangée. À la fin du titre (ou sur « Suivant »), le client lance le titre suivant de la rangée, pas le reste de l'album de la bibliothèque où le titre est arrivé. **Seul le titre choisi entre dans la bibliothèque** ; ceux que l'enchaînement ajoute sont **de passage** (choix de l'utilisateur, qui ne voulait pas « tout enregistrer » en lecture automatique) : le module les récupère comme un téléchargement, le serveur les reprend avec les mêmes contrôles mais les garde hors de toute bibliothèque, dans `passage/` du dossier des téléchargements (`POST /music/youtube/passing/{videoId}` puis `GET …/audio`, Ogg Opus avec Range, sans session ni historique), et les efface un mois après leur dernière écoute (4 Gio au plus, les plus anciens d'abord). « Ajouter à ma musique » sur un titre de passage le télécharge pour de bon ; un titre déjà dans la bibliothèque y est lu. Pendant qu'un titre joue, **le suivant seul** est préparé d'avance : il démarre aussitôt, et YouTube n'est jamais sollicité pour toute une playlist d'un coup. Un titre que YouTube refuse est passé. Mesuré sur le Pixel : « Valerie » cliqué, dans la bibliothèque et lu 5 s après ; « Redis-le moi », le suivant, préparé de passage pendant ce temps, lu dès « Suivant » depuis `passage/`, absent de la bibliothèque. Une vue de téléchargement porte `origin: "youtube"` : la page Musique en tire la rangée « Venus de YouTube ».

### 4. Jamais deux fois le même titre

Demandé par l'utilisateur. Le module écrit dans chaque titre l'étiquette `youtube` (l'identifiant de la vidéo), que le serveur garde avec les autres (`mediaanalysis`). Avant de ranger un titre venu du module, le serveur cherche dans la bibliothèque un fichier de la même vidéo, ou un fichier au chemin exact qu'il prendrait (même artiste, album, numéro et titre : une autre vidéo du même morceau) ; s'il en trouve un, il n'en range pas de second, et le téléchargement désigne celui qui est là. Les titres de passage sont rangés par identifiant de vidéo : un seul fichier par titre. Une vidéo, qui n'a pas d'album, a pour pochette son image recadrée au carré.

### 5. Les images

Les pochettes sont des adresses de Google, chargées directement par les clients (le site les admet déjà, `img-src https:`) : le navigateur de l'administrateur parle à Google, comme quand il ouvre YouTube. Le serveur ne les relaie pas.

## Conséquences

- Le module lit plus de pages de YouTube : chaque changement de leur forme est à reporter (`catalog.go`).
- Le client TV 7.x et ses pages de bibliothèque peuvent être fermés par Google ; l'accueil retombe alors sur les artistes écoutés ici.
- Un titre déjà téléchargé est retrouvé par le site (mémoire du navigateur) ; d'un autre appareil, il serait téléchargé à nouveau.

## Pas encore fait

- Reconnaître côté serveur qu'un titre est déjà dans la bibliothèque.
- Un compte YouTube par utilisateur.

## Noms, doublons et anciens titres (2026-11-28)

- Une vidéo sans album prend un nom de titre, pas celui de la vidéo : sans « (Official Video) », « [Lyrics] » ni « | Clip officiel », sans « Artiste - » devant, ses invités gardés en « (feat. …) ». Un live, un remix, une reprise ou une version restent dans le nom.
- Le même artiste et le même titre ne font le même morceau qu'à moins de 5 s d'écart de durée : un single et le titre de son album, oui ; un live du même nom, non. La même vidéo, toujours.
- Les premiers titres du module ne disaient leur vidéo que dans leur commentaire « YouTube <id> » : l'analyse le lit comme le tag `youtube` quand celui-ci manque.

## Musique seulement, variété, et titres gardés d'eux-mêmes (2026-11-28)

- L'historique, les titres aimés et les playlists du compte YouTube contiennent toutes ses vidéos. Le module ne garde que ce que YouTube Music appelle de la musique (`musicVideoType` ATV, OMV ou source officielle) ; une playlist sans musique n'est pas montrée. La réponse est gardée par vidéo.
- Une page montre un titre une fois : par sa vidéo, et par son artiste et son nom sans ce qui est entre parenthèses. « Pour vous » vient des radios de six artistes au plus, chacune partie d'un de leurs titres tiré au hasard ; le premier titre d'une radio (celui dont elle part), les titres du compte et ceux de la bibliothèque du serveur (le serveur passe leurs vidéos au module) sont écartés ; un titre par artiste déjà écouté, deux par autre artiste. « Le meilleur de » tire deux artistes parmi les six premiers.
- Un titre de passage ne passe pas par une session : il est montré dans les lectures en cours de l'administration tant qu'il joue (estimé depuis son début). Sa troisième écoute dans le mois, par le même compte, le télécharge dans la bibliothèque pour lui. Les comptes sont gardés à côté des titres de passage (`plays.json`) ; un mois sans écoute les oublie.

## Un accueil servi tout de suite (2026-11-29)

Dessiner l'accueil coûte une vingtaine d'appels à YouTube, 14 s sur le Pixel. Le module garde le dernier accueil de chaque sorte de visiteur (le compte, un invité, personne de connecté), sans tenir compte de l'ordre des artistes ni des titres de la bibliothèque, qui changent à chaque écoute. Il le sert aussitôt, et en dessine un autre derrière quand il a plus de 30 min, ou que les artistes écoutés ici ont changé depuis plus de 5 min. Il en dessine un dès son démarrage. « Actualiser » (`fresh`) attend le nouveau.

Le réglage du compte n'est plus une page du menu : c'est une surface `settings`, montrée sur la page du module dans l'administration.
