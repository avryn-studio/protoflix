# ADR 0031 — Migration depuis Jellyfin, Emby et Plex

- **Statut** : Accepté. Lot 1 implémenté le 2026-11-08 (Jellyfin par son API : état de lecture et favoris). Le 2026-12-11 : Plex par son API locale et les métadonnées verrouillées des trois sources (une partie du lot 3). Le reste demeure proposé, voir « Lots ».
- **Date** : 2026-11-08
- **Voir aussi** : [ADR 0022](0022-catalogue-de-modules.md) (modules intégrés), [ADR 0024](0024-modules-telechargeables.md) (modules externes), [ADR 0014](0014-modele-catalogue.md) (catalogue), [ADR 0009](0009-authentification-sessions-opaques.md) (comptes)

## Contexte

L'objectif est de faire mieux que le Jellyfin modifié de l'utilisateur sur le Pixel 6, puis d'équiper les serveurs maison sous Linux. Presque tous ces foyers ont déjà un serveur : Jellyfin, Emby ou Plex. Ils ne changeront pas s'ils perdent ce qu'ils ont construit, surtout « où j'en suis » et « ce que j'ai vu ». La migration doit donc être simple, sûre, et ne jamais abîmer l'ancien serveur, qui reste en place tant que le foyer hésite.

Les deux serveurs tourneront souvent côte à côte, sur les **mêmes fichiers** et parfois sur la même machine. Les chemins diffèrent pourtant : un conteneur voit `/media/films`, l'hôte voit `/srv/disque1/films`.

## Décision

### Ce qu'on reprend

| Donnée | Jellyfin et Emby | Plex | Chez ProtoFlix | Lot |
|---|---|---|---|---|
| **État de lecture** : vu, position de reprise, date | `UserData` : `Played`, `PlaybackPositionTicks`, `LastPlayedDate` | `viewCount`, `viewOffset` (ms), `lastViewedAt` | `playback_progress` (terminé ou position), `watch_history` (une lecture datée) | 1 (Jellyfin) |
| **Favoris** | `UserData.IsFavorite` | non : Plex n'a pas de favoris, seulement la *Watchlist* de plex.tv | « Ma liste » (`account_lists`), pour les films et les séries | 1 (Jellyfin) |
| **Comptes et droits** | `/Users` : nom, `IsAdministrator`, `IsDisabled`, `EnableAllFolders`, `EnabledFolders`, `EnableRemoteAccess`, `MaxParentalRating` | comptes gérés et amis de plex.tv | une **invitation** préremplie (rôle, bibliothèques, accès distant, limite d'âge). L'état de lecture attend son acceptation | 2 |
| **Bibliothèques et chemins** | `/Library/VirtualFolders` : nom, type, `Locations` | `/library/sections` : `Location@path` | proposition de bibliothèques (nom, type, dossiers réécrits), créées par l'administrateur, puis analysées | 2 |
| **Listes** | listes de lecture (`/Playlists`) | `/playlists` | listes de lecture : celles de ProtoFlix ne prennent que des pistes (migration 34). Pour les vidéos, il faudra d'abord élargir le schéma | 2 |
| **Corrections de métadonnées verrouillées** | `LockData` (tout) et `LockedFields` (`Name`, `Overview`, `Genres`…), lus avec `Fields=Settings` | attributs `Field name=… locked="1"` | `metadata_values` en source `manual`, `is_locked = 1` : titre, titre original, année, résumé, genres | 3 |
| **Images verrouillées** | image principale ou fond choisis, si l'élément est verrouillé | `thumb` et `art` choisis et verrouillés | choix d'image (migration 19), copie du fichier dans le cache | 3 |
| **Collections** | `BoxSet` | collections (`type=18`) | `collections` avec `source = jellyfin`, `emby` ou `plex`. Une œuvre n'y a qu'une collection (clé de `item_collections`) : la première l'emporte, les autres sont signalées | 3 |
| **Sous-titres externes** | pistes `IsExternal` avec `Path` | `Stream` à `key` externe | les fichiers posés à côté du média sont déjà trouvés par l'analyse. Ceux que la source garde dans son propre dossier de données sont copiés parmi les sous-titres enregistrés | 3 |

### Ce qu'on ne reprend pas

- **Les mots de passe.** Aucune source ne les rend par son API. Jellyfin et Emby n'en gardent qu'une empreinte PBKDF2, dans un format que ProtoFlix ne vérifie pas. Plex délègue les comptes à plex.tv. Chaque personne choisit son mot de passe en acceptant son invitation.
- Les codes PIN et mots de passe simplifiés, les sessions, les appareils et les clés d'API : ce sont des secrets, ou des choses propres à un serveur.
- Les extensions et leurs réglages, les réglages de transcodage et de réseau : ils ne veulent rien dire ici.
- La TV en direct et les enregistrements (ADR 0021 a ses propres sources).
- Les images de chapitres et les aperçus de la barre de lecture : ProtoFlix les refait.
- Les notes que les personnes donnent aux œuvres, les journaux d'activité, les statistiques : ProtoFlix n'a pas d'endroit pour elles.
- Pour l'instant, **la musique** : son état de lecture viendra avec le module Musique (ADR 0025), quand il saura le recevoir.

### Comment on lit chaque source

Formats vérifiés le 2026-11-08 dans le code de Jellyfin (étiquette `v10.11.0` et branche `master`), dans la documentation d'Emby et dans celle de Plex, et dans python-plexapi. Ce qui n'a pas pu être vérifié est marqué *non vérifié* : on le vérifiera sur un vrai serveur avant d'ouvrir le lot concerné.

#### Jellyfin, par son API (lot 1)

- **Authentification** : `Authorization: MediaBrowser Token="<clé>", Client=…, Device=…, DeviceId=…, Version=…`, avec une **clé d'API** que l'administrateur crée dans le tableau de bord de Jellyfin. C'est la seule forme que les versions à venir garderont. `X-Emby-Token`, `X-MediaBrowser-Token` et `api_key` ne passent que si `EnableLegacyAuthorization` est actif : vrai par défaut en 10.11, faux sur `master` (`AuthorizationContext.cs`, `ServerConfiguration.cs`).
- `GET /System/Info` : `Id`, `ServerName`, `Version`.
- `GET /Users` : `Id`, `Name`, `Policy` (`IsAdministrator`, `IsDisabled`, `EnableAllFolders`, `EnabledFolders`, `EnableRemoteAccess`, `MaxParentalRating`…).
- `GET /Library/VirtualFolders` : `Name`, `Locations`, `CollectionType` (`movies`, `tvshows`, `music`…), `ItemId`.
- `GET /Items?Recursive=true&IncludeItemTypes=Movie,Series,Episode&Fields=Path,ProviderIds&StartIndex=…&Limit=500` : tout le catalogue une fois, page par page (`Items`, `TotalRecordCount`). `Path` et `ProviderIds` n'arrivent que demandés. Les clés de fournisseurs sont `Tmdb`, `Imdb` et `Tvdb`. Les épisodes portent `SeriesId`, `ParentIndexNumber` et `IndexNumber`.
- Puis, pour chaque utilisateur, `GET /Items?userId=…&Filters=IsPlayed`, `IsResumable` et `IsFavorite` : seulement les éléments qui ont un état, avec leur `UserData`. `/Users/{id}/Items` est obsolète depuis la 10.9. Avec une clé d'API, `userId` doit être donné explicitement.
- Les durées sont en *ticks* de 100 ns : 10 000 par milliseconde.

#### Jellyfin, hors ligne (lot 4)

Pour un serveur qui ne démarre plus, ou qu'on a déjà arrêté :

- **10.11 et après** : `jellyfin.db` (Entity Framework), avec les tables `BaseItems` (`Id`, `Type`, `Path`, `Name`, `ProductionYear`, `SeriesId`, `ParentIndexNumber`, `IndexNumber`), `BaseItemProviders` (`ItemId`, `ProviderId`, `ProviderValue`), `UserData` (`ItemId`, `UserId`, `Played`, `PlaybackPositionTicks`, `PlayCount`, `IsFavorite`, `LastPlayedDate`), `Users`, `Permissions` (`Kind`, `Value`) et `Preferences`. En passant à la 10.11, Jellyfin a **jeté** les états dont la clé ne correspondait plus à aucun élément. Ils ne restent que dans `library.db.old`.
- **10.10 et avant** : `library.db`. Son `UserDatas` est indexé par `key` (la `UserDataKey` de `TypedBaseItems`) et par l'identifiant **entier** de l'utilisateur, pas par son GUID.
- La base est ouverte **en lecture seule, sur une copie**, jamais sur le fichier d'un serveur en marche.

#### Emby (lot 2)

- La forme de l'API est celle d'avant la séparation de Jellyfin. L'en-tête est `X-Emby-Token`, et l'adresse peut porter le préfixe `/emby`, que l'administrateur colle avec l'URL. L'état de chaque utilisateur se lit par `/Users/{id}/Items`. Le lecteur est celui de Jellyfin. **Vérifié le 2026-11-09 contre Emby 4.10.2** : bibliothèque reconnue, 4 films retrouvés par leur chemin, et pour deux comptes, films vus, positions et favoris importés, puis gardés tels quels à un second import. Ouvert depuis ce jour. Attention, Emby ignore `IsFavorite` envoyé par `/Users/{id}/Items/{id}/UserData` : un favori s'y pose par `/Users/{id}/FavoriteItems/{id}`, mais il se relit bien par `UserData`.
- Hors ligne : `library.db` et `users.db` dans le dossier `data` (*non vérifié* : forums seulement).

#### Plex (lot 3)

- **Jeton** : `X-Plex-Token`. L'administrateur le trouve avec « Voir le XML » dans Plex Web. Le jeton expire si l'on change le mot de passe ou si l'on déconnecte les appareils.
- Réponses en JSON seulement avec `Accept: application/json`. Pagination par `X-Plex-Container-Start` et `X-Plex-Container-Size`.
- `GET /identity`, puis `GET /library/sections` (`key`, `type`, `title`, `Location@path`), puis `GET /library/sections/{key}/all?type=1|4&includeGuids=1`. Chaque élément porte `Guid@id` (`imdb://…`, `tmdb://…`, `tvdb://…`), `Media/Part@file`, `viewCount`, `viewOffset` (en millisecondes) et `lastViewedAt`.
- **Les autres comptes** : le jeton du serveur ne donne que l'état de l'administrateur. Pour les comptes gérés et les amis, il faut leur jeton, que **plex.tv** délivre à l'administrateur (`/api/servers/{machineId}/shared_servers`). C'est un appel à un service extérieur : il sera annoncé dans la page avant l'import, et rien ne partira sans l'accord de l'administrateur.
- **Fait le 2026-12-11, sans plex.tv** : `/identity` d'abord, sans jeton, pour dire qu'un autre serveur n'est pas un Plex (`source_not_plex`). Puis `/`, `/library/sections`, `/library/sections/{key}/all?type=1|2|4&includeGuids=1` par pages de 500, `/accounts` et `/status/sessions/history/all`. Le propriétaire (compte local 1) a son état par les listes. Chaque autre compte a, par l'historique du serveur, ses films et épisodes vus, avec leur dernière date et leur nombre, mais pas ses positions. Ces comptes portent `partial` dans le rapport. Les identifiants viennent de `Guid` (agents actuels) ou de l'ancien `guid` (`com.plexapp.agents.imdb`, `themoviedb`, `thetvdb`). Vérifié sur le N100 (Plex 1.43.6) : une liste n'a ni les éléments `Field` (les verrous), ni le dossier d'une série, et seulement une partie des genres. Films et séries sont donc relus en entier par `/library/metadata/{k1},{k2},…`, par lots de 100 ; les épisodes non. Plex 1.43 ne propose plus les anciens agents : leur `guid` n'a été vérifié que contre le faux Plex. Sur accord coché dans la page (décision du propriétaire du 2026-12-11 : « si c'est gratuit »), un seul `GET https://plex.tv/api/servers/{machineId}/shared_servers` avec le jeton du propriétaire donne l'`accessToken` de chaque ami (`userID` = identifiant local du compte). L'état de l'ami se lit alors comme celui du propriétaire, positions comprises. C'est gratuit (partager avec des amis ne demande pas de Plex Pass), rien n'est écrit chez plex.tv, et les jetons ne vivent que le temps de la lecture. Les utilisateurs gérés (Plex Home) n'y sont pas : leur jeton ne vient que de `POST /api/home/users/{id}/switch`, une écriture chez plex.tv qu'on n'envoie pas. Un refus ou un silence de plex.tv n'arrête pas la migration (`plex_tv` du rapport). La base SQLite reste à faire.
- **Hors ligne** : `com.plexapp.plugins.library.db`, sous `Plug-in Support/Databases` (sous Linux, dans `/var/lib/plexmediaserver/Library/Application Support/Plex Media Server/`). L'état se trouve dans `metadata_item_settings` (`account_id`, `guid`, `view_offset`, `view_count`, `last_viewed_at`), les fichiers dans `media_parts.file`. Plex ne publie pas ce schéma, qui ne vient que des forums. Plex modifie aussi son SQLite : seules ses tables ordinaires se lisent, en lecture seule, sur une copie. Le lecteur vérifiera les colonnes dont il a besoin et refusera une base qu'il ne reconnaît pas.

### Comment on fait correspondre les fichiers et les œuvres

Dans cet ordre, du plus sûr au moins sûr. Un élément ambigu reste **sans correspondance** : ProtoFlix ne devine jamais.

1. **Le chemin**, après réécriture de sa racine. L'administrateur donne des paires `de → vers`, et le plus long préfixe s'applique. Pour chaque dossier de la source qu'il laisse de côté, le serveur propose la réécriture évidente : le seul dossier de bibliothèque ProtoFlix qui porte le même nom de dernier dossier (`/media/films` → `/srv/disque1/films`). Les barres obliques inverses deviennent des barres simples, pour qu'une source sous Windows se compare avec un serveur Linux. Le fichier est alors cherché dans `media_files`, par sa source et son chemin relatif. Pour une série, c'est le dossier qui compte, s'il ne contient qu'une seule œuvre.
2. **Les identifiants des fournisseurs**. Pour un film : TMDB, puis IMDb, puis TVDB, portés par une seule œuvre de ce type (`external_ids`, posés par la curation du catalogue). Pour un épisode : sa série, trouvée par ses identifiants ou par son dossier, puis la saison et le numéro.
3. **Le nom du fichier**, s'il n'apparaît qu'une fois dans tout le catalogue, et avec la même taille quand la source la connaît (lectures hors ligne).

On ne calcule pas d'**empreinte du contenu**. Il faudrait relire chaque fichier de la source, soit des téraoctets, pour un cas que le chemin couvre déjà dès que ProtoFlix peut lire ces fichiers. L'empreinte rapide de ProtoFlix (`quick_fingerprint`) reste réservée à ses propres déplacements de fichiers.

Les bibliothèques privées (ADR 0018) ne sont jamais une cible.

### Comment l'administrateur conduit l'opération

Une page `/admin/migration` mène l'opération en quatre temps :

1. **La source** : le type, l'adresse et la clé. La page dit où créer la clé.
2. **L'aperçu à blanc** (`POST /api/v1/admin/migration/preview`) : il lit tout et n'écrit rien. Il montre :
   - les dossiers de la source et où ils tombent ici ;
   - les réécritures proposées ;
   - chaque utilisateur avec son compte ProtoFlix, trouvé par le nom ou choisi ;
   - les éléments comptés par manière de correspondre ;
   - **le rapport de ce qui n'a pas trouvé de correspondance** : les 500 premiers éléments avec le chemin cherché, plus le total.
3. **Les ajustements** : l'administrateur corrige les réécritures et les comptes, puis relance l'aperçu.
4. **L'import** (`POST …/import`) : il relit la source et écrit, compte par compte. Le rapport dit ce qui a été écrit et ce qui a été gardé.

Garanties :

- **Aucune modification de la source.** Le lecteur n'envoie que des `GET`. Le faux serveur des tests fait échouer tout autre verbe. Les bases hors ligne s'ouvrent en lecture seule, sur une copie.
- **Reprise possible**, parce que chaque écriture est idempotente, et un import interrompu se relance tel quel :
  - la position et le « vu » ne remplacent un état ProtoFlix que s'ils sont plus récents (`client_event_at`) ;
  - l'historique n'ajoute pas deux fois la même lecture (même compte, même œuvre, même date) ;
  - « Ma liste » ignore ce qu'elle contient déjà.
- **Rien n'est perdu côté ProtoFlix** : un état plus récent est gardé et compté (`written.kept`).
- La clé de la source arrive avec chaque requête. Elle n'est ni conservée, ni journalisée, ni renvoyée.
- Une seule migration à la fois (`409 migration_running`).
- L'import est inscrit au journal d'audit (`migration.imported`), sans la clé.
- Un utilisateur sans compte ProtoFlix est laissé de côté au lot 1, et le rapport le dit. Au lot 2, il recevra une invitation.

Au lot 1, la requête d'import est synchrone. Elle lit le catalogue une fois, puis écrit une transaction par compte. Pour une grosse source (Plex et ses dizaines de milliers d'épisodes), l'import deviendra au lot 4 un job durable (ADR 0006), avec sa progression en événements et sa reprise automatique.

### Où vit le code : intégré au serveur

`internal/migration` est **intégré au serveur**. Ce n'est ni un module externe, ni un module du catalogue :

- **Pas un module externe (ADR 0024)** : la migration écrit dans les tables du cœur (états de lecture de chaque compte, et demain comptes, bibliothèques, métadonnées). ADR 0024 interdit justement à un module externe d'atteindre la base. Une API qui lui permettrait d'écrire l'état de n'importe quel compte serait un privilège plus large que tout ce qu'on accorde à un module.
- **Pas un module du catalogue (ADR 0022)** : rien ne tourne en fond, aucune route ne s'expose sans administrateur, aucun appel réseau ne part tant que l'administrateur n'a pas tapé une adresse. Il n'y a donc rien à activer ni à désactiver. C'est un outil d'administration, comme la sauvegarde.
- Le code est petit, en Go et sa bibliothèque standard, sans dépendance : le pilote SQLite déjà présent suffira aux lectures hors ligne.

Disposition :

- `migration.go` : modèle neutre (`Snapshot`), service, rapport ;
- `match.go` : correspondance ;
- `jellyfin.go` : lecteur Jellyfin et Emby ;
- `sqlstore/` : index du catalogue et écritures ;
- `jellyfintest/` : le faux Jellyfin des tests ;
- `plex.go` : lecteur Plex (API locale), et `plextest/` : le faux Plex des tests ;
- les lecteurs hors ligne viendront à côté. Chacun rend le même `Snapshot`, si bien que la correspondance, l'aperçu et l'import restent communs.

## Lots

| Lot | Contenu | État |
|---|---|---|
| 1 | Jellyfin par l'API : vu, reprise, historique, favoris ; correspondance par chemin, identifiants et nom ; aperçu, import, page ; faux Jellyfin | **Fait** (2026-11-08) |
| 2 | Comptes → invitations avec l'état en attente ; bibliothèques proposées puis créées ; listes de lecture vidéo (schéma à élargir) ; essai sur un vrai Emby, puis ouverture | Proposé |
| 3 | Plex par l'API et plex.tv ; métadonnées et images verrouillées ; collections ; sous-titres gardés par la source | **En partie** (2026-12-11) : Plex par l'API locale sans plex.tv ; métadonnées verrouillées (titre, titre original, titre de tri, année, résumé, genres) pour Jellyfin, Emby et Plex. Restent : plex.tv, images, collections, sous-titres |
| 4 | Lectures hors ligne (`jellyfin.db`, `library.db`, base de Plex) ; import en job durable | Proposé |

Le lot 1 n'a été essayé que contre le faux Jellyfin. Il reste à l'essayer contre le Jellyfin du Pixel. Avant cet essai, prévenir les sessions qui déploient sur `protoflix-test`.

## Alternatives écartées

- **Un module externe confiné** : voir plus haut, il lui faudrait écrire dans la base.
- **Un outil en ligne de commande à part** : il demande un terminal, ce que l'ADR 0027 veut éviter aux propriétaires de serveurs maison. Il lui faudrait aussi ouvrir la base pendant que le serveur tourne, alors qu'il n'y a qu'un écrivain (ADR 0019).
- **Passer par les fichiers NFO** que Jellyfin peut écrire : ils ne portent l'état « vu » que si l'option est active, et jamais la position ni les favoris.
- **Passer par un service tiers de synchronisation** (Trakt) : un compte extérieur, l'historique du foyer envoyé à un tiers, et pas de position de reprise fiable.
- **Marquer dans la source ce qui a été repris** : contraire à « aucune modification de la source ».

## Conséquences

- (+) Un foyer garde ce qu'il a vu et où il en est, sans toucher à son ancien serveur, et il peut relancer l'import autant qu'il veut.
- (+) Un seul modèle neutre : chaque nouvelle source n'est qu'un lecteur de plus.
- (−) Un fichier que ProtoFlix n'a pas encore analysé n'a pas de correspondance. Il faut analyser les bibliothèques avant d'importer, et la page le rappelle.
- (−) Les formats hors ligne et celui de Plex ne sont pas documentés par leurs auteurs. Ils peuvent changer, et chaque lecteur devra vérifier ce qu'il ouvre.
