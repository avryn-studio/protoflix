# ADR 0071 — Module Demandes

- **Statut** : proposé (2026-12-22). Serveur, site, TV et téléphone faits ; Radarr et Sonarr étudiés, pour un lot suivant (§ 9).
- **Complète** : ADR 0022 (catalogue de modules), 0024 (modules téléchargeables), 0016 (TMDB), 0034 (notifications).

## Contexte

Un proche veut un film ou une série que le serveur n'a pas. Il le demande aujourd'hui par message, l'administrateur oublie, et personne ne dit quand le titre arrive. Le module Demandes tient cette conversation dans ProtoFlix : demander, répondre, prévenir.

Trois morceaux existent déjà et servent ici : « Mes envies » (une liste privée, que l'administrateur ne voit pas), les notifications de l'ADR 0034, et TMDB.

## Décision

### 1. Intégré au binaire, éteint d'office

Le module `requests` est **compilé dans le serveur** et activable dans le catalogue (ADR 0022). Le catalogue d'idées le classait « Module » sans trancher ; un programme séparé (ADR 0024) ne convient pas :

| Ce que le module fait | Programme séparé | Intégré |
|---|---|---|
| Dire si un titre est là **pour ce compte** (bibliothèques, âge, espace privé) | Il faudrait lui livrer le catalogue et les droits de chacun | Le catalogue répond sous les droits du compte |
| Montrer à l'administrateur qui demande | Un module ne connaît que des pseudonymes (ADR 0030) | Les comptes sont là |
| Voir un titre arriver | Il faudrait ouvrir le catalogue aux modules, capacité qui n'existe pas | L'événement du catalogue |
| Raisons habituelles d'un module séparé : code réseau risqué, composant lourd, service qui change | Aucune ne s'applique : TMDB passe par la source de métadonnées du serveur | — |

Le jour où Radarr et Sonarr viendront, **eux** parleront à un service extérieur : ce sera un module séparé (§ 9).

Éteint, toutes ses routes répondent `403 module_disabled`, rien n'est cherché ni détecté, et ses données restent. Il lui faut une source de films et séries (TMDB, ou un module dans ce rôle) : sans elle, il est « à configurer ».

### 2. Une demande, plusieurs demandeurs

Deux tables. `title_requests` est la demande : œuvre (`movie` ou `series`, identifiant TMDB), saison ou série entière, état, mot du refus. `title_request_askers` dit qui la fait, avec son mot à lui.

- **Le même titre demandé deux fois rejoint la demande ouverte** (index unique sur l'œuvre et la saison, tant qu'elle est ouverte). La série entière et une saison sont deux demandes distinctes.
- Le titre, l'année, l'affiche et l'âge viennent de TMDB, lus par le serveur. Le client n'envoie qu'un identifiant.
- Un compte retire sa demande quand il veut ; elle disparaît de la liste de l'administrateur quand plus personne ne la porte.
- La demande d'un administrateur est acceptée d'office : il n'a personne à convaincre.

**Limite par compte**, réglable (`waiting_max`, 10 d'office) : les demandes **en attente de réponse**. Une réponse rend la place, donc un administrateur lent ne punit personne deux fois. S'y ajoute une borne fixe de 30 demandes par 24 heures, retraits compris. Les administrateurs n'ont pas de limite.

### 3. États

`pending` → `accepted` ou `refused` (avec un mot, 280 caractères), et l'arrivée. L'administrateur peut revenir sur sa réponse tant que le titre n'est pas arrivé. Un titre refusé peut être redemandé par le même compte après 30 jours ; un autre compte peut le demander tout de suite, dans une nouvelle demande.

Une demande refusée n'est plus suivie : si le titre arrive quand même, il se voit dans le catalogue, sans notification.

### 4. L'arrivée est celle du demandeur

**Un titre est arrivé pour un compte quand ce compte peut l'ouvrir** : dans une bibliothèque partagée (ou reçue d'un serveur lié) qu'il voit, sous sa limite d'âge, avec un fichier entier. L'arrivée se note donc par demandeur, et la demande se ferme quand tous l'ont.

Sans cela, un titre rangé dans une bibliothèque fermée à un compte lui serait annoncé, avec un lien vers une page introuvable. L'administrateur, lui, voit « déjà là, mais Léa ne le voit pas » et ouvre la bibliothèque ou refuse.

- Un fichier encore en téléchargement (ADR 0048) n'est pas une arrivée.
- La série entière est arrivée à son premier épisode, une saison à son premier épisode à elle.
- **Un espace privé ne compte jamais**, même le sien : ni « déjà là », ni arrivée. L'administrateur n'apprend donc rien de ce qu'il contient.

### 5. La détection, partagée avec « Prévenez-moi quand il arrive »

Deux morceaux, sans rien des demandes dedans :

- `catalog.Service.Held(ctx, compte, œuvres)` : parmi ces œuvres (sorte, identifiant TMDB, saison), celles que ce compte peut ouvrir, avec leur fiche ;
- `arrivalwatch.Watcher` : suit `catalog.changed`, attend que la rafale passe, puis appelle ses abonnés un par un ; il les rappelle aussi au démarrage et toutes les heures, pour des droits changés ou un événement manqué.

Peu importe d'où vient le fichier : téléchargement, copie à la main, dépôt sur le site ou serveur lié, le catalogue change et TMDB lui donne son identifiant.

**« Prévenez-moi quand il arrive »** (feuille de route) n'est pas construit ici. Il aura sa propre table (compte, œuvre), un deuxième abonné du même `Watcher` et le même `Held`. Les deux se distinguent ainsi :

| | Demandes | Prévenez-moi |
|---|---|---|
| Ce qu'on veut | que l'administrateur ajoute le titre | savoir quand il est là |
| Qui le voit | l'administrateur | personne d'autre |
| Module | oui, éteint d'office | non, comme « Mes envies » |

Les deux envoient la même notification, `title.arrived`, avec la même clé (`arrived:<compte>:<œuvre>:<jour>`). Qui a demandé un titre et coché « Prévenez-moi » n'est donc prévenu qu'une fois.

### 6. Droits

- **Comptes limités en âge** : la recherche ne montre que les titres dont TMDB donne l'âge et que la limite permet. Un titre sans classification est caché, comme dans le catalogue. Demander un titre au-dessus de la limite répond comme un titre inconnu (`404`), et une limite abaissée ensuite cache les demandes déjà faites.
- **Déjà là** : la recherche mène à la fiche seulement si le compte peut l'ouvrir. Sinon le titre se présente comme absent, et peut être demandé : dire « il est là, pas pour vous » révélerait une bibliothèque fermée. L'administrateur voit la situation.
- **Un compte ne sait pas qui d'autre a demandé.** Il reçoit l'identifiant de sa propre demande (`ask_…`), jamais celui de la demande commune, dont l'horodatage trahirait une demande plus ancienne. Rejoindre une demande déjà acceptée la montre acceptée tout de suite : on peut en déduire que quelqu'un l'avait demandée, pas qui.
- Le mot du demandeur n'est lu que par l'administrateur ; le mot du refus, par ceux qui avaient demandé.
- Les routes de gestion exigent un administrateur au mot de passe confirmé, comme les autres.
- L'export d'un compte contient ses demandes et ses mots, avec le nom du titre, sans les autres demandeurs. Les demandes partent avec le compte.

### 7. Notifications

| Sorte | Pour qui | Paramètres |
|---|---|---|
| `request.new` | administrateurs, une fois par demande | `from`, `title`, `year`, `season` |
| `request.accepted`, `request.refused` | chaque demandeur | `title`, `year`, `season` |
| `title.arrived` | le demandeur, quand il peut l'ouvrir | `title`, `year`, `season`, `item` |

`request.new` peut aussi partir vers Discord, Telegram, ntfy ou un webhook, si l'administrateur coche cette sorte : le titre, l'année et la saison, jamais le nom du demandeur.

La cloche du site était vide sur un vrai serveur. Elle montre maintenant ces quatre sortes (ce qui est lu se retient dans le navigateur) ; les autres (gardien, tâches, téléchargements) restent à y brancher.

### 8. Rien ne se télécharge tout seul

Accepter ne lance rien. Depuis une demande acceptée, « Chercher à télécharger » ouvre la recherche existante avec le titre et l'année (`/telechargements?q=…`), si le module de recherche est actif. L'administrateur choisit.

### 9. Radarr et Sonarr : étudiés, pas faits

Lu dans leurs descriptions OpenAPI v3, branche `develop`, le 2026-12-22. Rien n'a été essayé contre un vrai serveur.

| | Radarr | Sonarr |
|---|---|---|
| Authentification | en-tête `X-Api-Key` | en-tête `X-Api-Key` |
| Trouver l'œuvre | `GET /api/v3/movie/lookup/tmdb` | `GET /api/v3/series/lookup` |
| Identifiant | `tmdbId` | `tvdbId` d'abord (`tmdbId` existe aussi) |
| Ajouter | `POST /api/v3/movie` : `qualityProfileId`, `rootFolderPath`, `monitored`, `addOptions.searchForMovie` | `POST /api/v3/series` : pareil, `seasons[].monitored`, `addOptions.searchForMissingEpisodes` |
| À faire choisir | `GET /api/v3/qualityprofile`, `/rootfolder` | les mêmes |

Ce que le lot suivant devra respecter :

- **Un module séparé** (ADR 0024) : un hôte local, une clé d'API scellée, un service qui change de version. Il recevrait une demande acceptée et la transmettrait.
- **Un geste de l'administrateur**, « Envoyer à Radarr » sur une demande acceptée. L'envoi automatique à l'acceptation serait un réglage, éteint d'office.
- L'identifiant TVDB est déjà lu chez TMDB (`Details.IDs`).
- **L'arrivée ne change pas** : Radarr et Sonarr écrivent dans un dossier, le scan voit le fichier, § 5 fait le reste. Aucun webhook n'est nécessaire.

## Interface

- **Site** : « Demandes » (`/demandes`) dans le menu du compte, pour chercher, demander et suivre ; une porte depuis une recherche du catalogue. Pour l'administrateur, « Demandes » dans la gestion (`/admin/demandes`), avec le nombre en attente.
- **TV et téléphone** : demander et suivre. Répondre se fait sur le site. Sur la TV, pas de mot avec la demande : une télécommande n'est pas un clavier. Ses demandes y sont un onglet de Ma liste ; sur le téléphone, une page ouverte depuis le compte ou la recherche.
- **Saisons** : la source de films et séries donne la liste. Si elle ne la connaît pas (un module dans ce rôle), le site laisse écrire un numéro ; la TV et le téléphone ne proposent alors que la série entière.

API : `GET` et `POST /me/requests`, `DELETE /me/requests/{askId}`, `GET /me/requests/search`, `GET /me/requests/titles/{titleId}` et `/poster` ; `GET /admin/requests`, `PATCH /admin/requests/{requestId}`. Refus propres au module, tous en `409` : `request_already_here`, `request_limit_reached`, `request_refused`, `request_closed`, `request_open_elsewhere`, `metadata_source_off`. Événement `requests.changed`, sans donnée, aux administrateurs et au compte concerné.

## Alternatives

- **Étendre « Mes envies »** : elles sont privées, et le promettent. Les montrer à l'administrateur trahirait celles déjà notées. Écarté.
- **Un vote ou un compteur visible de tous** : utile à plus de monde, mais il dirait ce que les autres demandent. Écarté.
- **Fermer la demande dès que le titre entre au catalogue** : plus simple, mais faux pour un compte qui ne voit pas la bibliothèque. Écarté.
- **Rapprocher par titre et année quand l'identifiant TMDB manque** : deux films homonymes de la même année donneraient une fausse arrivée. Un fichier mal reconnu passe par « À identifier », puis l'arrivée est vue.

## Conséquences

- (+) La détection d'arrivée et `title.arrived` servent telles quelles à « Prévenez-moi quand il arrive ».
- (+) Aucune dépendance nouvelle, aucun appel réseau de plus que TMDB.
- (−) Pour un compte limité en âge, chaque titre trouvé demande sa fiche à TMDB : la première recherche prend quelques secondes (dix titres au plus, gardés un jour en mémoire).
- (−) Un titre que TMDB ne reconnaît pas ne se demande pas, et un fichier sans identifiant TMDB n'est pas vu comme arrivé.
