# ADR 0030 — Les surfaces des modules dans les clients

- **Statut** : Accepté le 2026-11-08 par l'utilisateur (« Accepté, lance la TV »), après relecture des sessions Architecture, Modules et Android TV.
- **Date** : 2026-11-08
- **Précise** : ADR 0022 (catalogue), ADR 0024 (modules téléchargeables, « Clients »), ADR 0023 (client Android TV).

## Contexte

L'utilisateur veut que les modules s'ajoutent comme les plugins d'un serveur Minecraft : on installe le module, il apparaît, sans mettre à jour l'application TV ni le site. Certains gros modules demanderont toujours une mise à jour, mais la plupart doivent passer par une base commune.

Il veut aussi que **chaque module ait ses propres données à afficher sur la TV, et puisse s'y afficher ou non**. Son exemple : le module Téléchargements aurait une interface TV désactivée par défaut. Une fois activée, elle montre les téléchargements en cours et leur historique, ceux du compte, ou de tous les comptes pour un administrateur. On ne télécharge pas depuis la TV : on regarde où en sont les choses.

Deux règles existantes cadrent la réponse :

- **Un module n'envoie aucun code aux clients** (ADR 0024, « Clients ») : l'application Android TV ne pourrait pas l'exécuter, et ce serait une porte vers le XSS. Il déclare des données que tous les clients savent afficher.
- **Un module ne reçoit ni session ni identité** (ADR 0024) : le noyau applique les droits avant de l'appeler.

Le document « ProtoFlix modules et extensions.md » (recommandation 7) dit la même chose : des clients génériques, des modules qui déclarent une rangée d'accueil, un formulaire, des données.

## Décision

### Une surface, des blocs

Un module (intégré ou externe) déclare des **surfaces**. Une surface est un endroit d'un client où il apparaît (une page, une rangée d'accueil…), rempli de **blocs** : un petit vocabulaire fixe et versionné, que chaque client dessine avec son propre design. La TV le dessine à la télécommande et selon ses préréglages d'effets, le site selon `DESIGN.md`. Le module décrit ce qu'il montre, jamais comment.

Un module qui n'utilise que ce vocabulaire apparaît dans les clients **sans mise à jour d'eux**. Un module qui a besoin d'un bloc nouveau attend la version de client qui le sait dessiner, livrée par le serveur pour la TV (ADR 0027 et `docs/tv/produit.md`).

### Les emplacements

| Emplacement | Où | Contexte reçu | Exemples |
| --- | --- | --- | --- |
| `nav` | une entrée du rail (TV) ou du menu (web), qui ouvre une page | aucun | Téléchargements, Demandes, Bilan de l'année |
| `home` | une rangée de l'accueil | aucun | « Ce qu'il me manque », liste Trakt |
| `title` | une section de la fiche d'un film, d'une série ou d'un épisode | `item_id` | « Où j'en étais ? », notes, alerte du contrôle qualité |
| `title.action` | un bouton de la fiche | `item_id` | « Générer des sous-titres », « Demander la suite » |
| `player` | une ligne dans un panneau du lecteur | `item_id`, `position_ms` arrondi par le noyau à 10 s (une surface peut déclarer plus fin) | « Qui est à l'écran ? », « Scène après le générique » |

Une surface n'a qu'un emplacement. Un module peut en avoir plusieurs. Une page (`nav`) peut ouvrir d'autres pages du même module (`open_surface`).

### Les blocs (version 1)

| Bloc | Contenu | Rendu TV |
| --- | --- | --- |
| `section` | `title`, `subtitle`, `blocks` | titre de page ou d'étage |
| `list` | lignes : `title`, `detail`, `value` (à droite), `progress` 0..1, `tone`, `image`, `action` | une ligne par élément, la progression en barre fine |
| `cards` | cartes : `image`, `title`, `subtitle`, `badge`, `progress`, `tone`, `action` ; `shape` `poster`, `wide`, `square` | rangée de cartes, focus et zoom comme les autres |
| `stats` | chiffres : `label`, `value`, `tone` | une ligne de chiffres |
| `text` | `text` court, sans balisage | paragraphe |
| `actions` | boutons : `label`, `icon`, `style`, `action` | rangée de boutons |
| `form` | champs typés des réglages (ADR 0022) : `bool`, `int`, `text`, `choice` ; `submit` | lignes de réglages, clavier de la recherche pour un texte |
| `empty` | `title`, `text` | l'état vide de l'app |
| `notice` | `text`, `tone` | une ligne d'avertissement |

`tone` vaut `neutral`, `ok`, `progress`, `warning` ou `error` : la couleur et le sens restent au client, et le texte dit toujours l'état en toutes lettres (jamais la couleur seule).

`icon` est pris dans une liste fixe publiée avec le contrat (les icônes lucide que la TV et le site ont déjà). Une icône inconnue devient une icône neutre.

`image` est soit `{ "item_id": … }` (l'image d'une œuvre du catalogue, servie et redimensionnée par le serveur), soit `{ "asset": "nom" }` (un fichier du module, lu par le noyau dans le seul dossier du module avec `os.Root`, servi par lui : PNG, JPEG ou WebP, 512 Kio au plus, type vérifié sur les octets). **Jamais une adresse extérieure** : la TV ne parle qu'à son serveur.

### Les actions

| Action | Effet |
| --- | --- |
| `open_item` | ouvre la fiche d'une œuvre du catalogue |
| `play` | lance la lecture d'une œuvre, comme depuis sa fiche |
| `open_surface` | ouvre une autre page du même module, avec des paramètres |
| `invoke` | appelle une action du module, par le noyau ; `confirm` (texte) demande une confirmation avant ; `destructive` la marque |

La réponse d'un `invoke` est l'un de : `toast` (un message), `refresh` (la surface est relue), `open_surface`, `open_item`, `form` (un formulaire à remplir, puis l'action est rappelée avec ses valeurs). Rien d'autre.

### Qui voit quoi : trois réglages

1. **Le module propose.** Son manifeste déclare chaque surface, ses clients (`tv`, `web`, `mobile`), son emplacement, son public et son **défaut par client**. Téléchargements déclare sa page TV désactivée par défaut, sa page web active.
2. **L'administrateur dispose.** Dans la fiche du module, une partie « Dans les applications » montre chaque surface et permet, par client, de l'afficher ou non, et d'en restreindre le public. Ce choix est gardé par le noyau, sans migration : dans la table `settings`, sous `module.<id>.surface.<nom>.<client>.*`, comme les réglages des modules. L'effacement d'un module l'emporte avec lui.
3. **Le noyau filtre.** Il ne donne une surface qu'à un compte de son public : `everyone`, `admins`, ou une permission (`downloads_allowed`, `live_tv_allowed`…). Un module désactivé n'a plus aucune surface.

Un compte ne choisit pas pour l'instant ce qu'il voit : la question reste ouverte pour une version suivante (masquer une entrée de son rail).

### Les données : toujours au nom du compte, jamais son identité

Le client demande une surface **à son serveur**. Le noyau vérifie le public, puis :

- pour un **module intégré**, il calcule les blocs lui-même avec le compte (Téléchargements : les siens, ou tous pour un administrateur, avec le nom du propriétaire) ;
- pour un **module externe**, il appelle `surface.render` avec seulement : le nom de la surface, ses paramètres, le contexte de l'emplacement, la langue du compte, `audience` (`admin` ou `member`), et `subject`, un pseudonyme stable propre à ce module et à ce compte : HMAC de l'identifiant du compte avec une clé tirée pour chaque module installé, **gardée par le noyau, jamais par le module**. Le module peut ainsi garder des données par personne (une liaison Trakt) sans savoir qui elle est. Jamais de jeton, d'adresse e-mail ni de nom.

La purge d'un module efface sa clé : ses pseudonymes ne désignent alors plus personne, et ce qu'il gardait sous eux part avec son dossier. La suppression d'un compte est annoncée aux modules qui l'ont vu (`subject.forget`), pour qu'ils effacent ses données.

Le noyau **valide** la réponse contre le schéma du bloc avant de la donner au client : texte coupé (titre 120 caractères, texte 600), 200 éléments au plus par bloc, 256 Kio au plus, pas de bloc ni de champ inconnu de la version annoncée. Une réponse invalide devient un bloc `notice` « Ce module n'a pas pu s'afficher », et l'erreur est journalisée pour l'administrateur.

### Efficacité

- **Deux niveaux.** `GET /api/v1/surfaces?client=tv` donne, en une fois, la liste des surfaces visibles par ce compte sur ce client (module, nom, emplacement, libellé, icône, `refresh_s`), sans leurs données. Le client la lit au démarrage et quand les modules changent (`modules.updated`). Les données d'une surface ne sont demandées que lorsqu'elle est à l'écran.
- **Fraîcheur déclarée.** Chaque réponse porte `refresh_s` (5 s au moins ; 0 : jamais) et un `ETag`. Un client ne relit qu'à l'écran et au premier plan, avec `If-None-Match` (304 sans corps). La page Téléchargements de la TV se relit toutes les 5 s, une rangée d'accueil toutes les 5 min.
- **Cache du noyau.** Une réponse d'un module externe est gardée `refresh_s` pour la même clé (module, surface, paramètres, contexte, langue, audience, subject). Deux TV sur la même page ne font qu'un appel. Pour l'emplacement `player`, la position entre dans la clé arrondie à sa tranche : sans cela, chaque instant ferait un appel nouveau. `surface.render` répond en 2 s au plus, sinon la dernière réponse valide est servie, marquée `stale`. Une seule demande à la fois par module et par clé de cache : les autres attendent sa réponse.
- **Événement.** `surface.updated` (module, surface) sur le flux SSE pour le web ; la TV, qui n'a pas de flux, se fie à `refresh_s`.

### Versions et compatibilité

- Le client annonce la version des blocs qu'il sait dessiner (`blocks=1`). Le noyau ne lui donne pas de surface qui en exige une plus récente.
- Les ajouts sont **additifs** : un client ignore un champ inconnu. Un bloc nouveau est marqué `since` ; un client plus ancien le saute, ou affiche « Mettez l'application à jour pour voir ceci » si le module l'a marqué `essential`.
- Le vocabulaire et ses exemples vivent dans le dépôt, à côté du contrat : `api/surfaces/schema.json` et `api/surfaces/examples/*.json`. Les tests du noyau, du site et de la TV lisent **les mêmes exemples** : un client se construit avant le serveur, et ne s'en écarte pas.

### Sécurité

- Aucune adresse, aucun HTML, aucun Markdown, aucun script : rien qu'un client puisse exécuter.
- Une action `invoke` passe par `POST /api/v1/surfaces/{module}/{surface}/actions/{action}` : session et CSRF du noyau, public revérifié, 30 appels par minute et par compte (10 au départ, relevé en version 2 : mettre en pause six lignes de suite doit passer), `Idempotency-Key` accepté. Le module reçoit `surface.action` avec les mêmes informations que `surface.render`, plus les valeurs du formulaire, typées et bornées par le noyau.
- Le module ne peut afficher que ce que ses capacités lui ont permis d'obtenir : une surface n'ouvre aucun accès nouveau.

## Version 2 des blocs : des surfaces aussi belles qu'une page faite main (2026-11-08)

L'utilisateur trouve le rendu générique pauvre à côté de la vraie page Téléchargements du site, et veut pouvoir tout faire depuis une surface, télécharger compris. Entre des écrans faits main pour les gros modules et un vocabulaire plus riche, il a choisi le second (« Surfaces plus riches »). La session Frontend a proposé les blocs à partir de la page Téléchargements, la session Android TV a dit ce que la TV de référence peut en faire, et la session Architecture a tranché les formes : `api/surfaces/schema.json` (version 2) et ses exemples `downloads-v2.json`, `search.json`, `live.json`, `action-request-file.json`.

| Ajout | Forme retenue | Sur la TV |
| --- | --- | --- |
| `header` | titre, sous-titre, icône, image de fond (`art`), couleur prise dans une palette fermée (`accent`, x-accents), 6 chiffres, 4 actions | avec les décors de l'app ; flou seulement en Cinéma |
| Lignes et cartes enrichies | `actions` (4 au plus), `meta` (6 paires), `media` (affiche ou fond d'une œuvre), `progress_label`, `live` | OK sur la ligne ouvre un panneau latéral de ses actions |
| `feature` | une grande carte : fond, affiche, progression, détails, actions | comme l'étage du haut de l'accueil |
| `tabs` | un choix qui règle un paramètre de la page (`p.<param>`) | comme les onglets de la TV en direct |
| `search` | une requête relue comme paramètre de la page, au repos de la frappe ou à la validation ; les résultats sont les blocs suivants | clavier de l'app à gauche, résultats à droite |
| `input` | un champ, un choix, un bouton : « Coller un lien » et sa bibliothèque ; un champ `file` (extensions et 2 Mio au plus, envoyé encodé dans la même requête) | réservé au site (`clients`) |
| `chart` | une courbe de 120 points au plus, à pas régulier | une ligne simple, pas plus d'une fois toutes les 2 s, sans animation en Léger |
| `clients` | sur tout bloc et tout champ : le serveur retire ce qui n'est pas pour ce client | — |
| Le direct | `live_s` (2 s au moins) et `GET …/live` : les seuls changements des éléments `live`, par id, avec ETag ; `reload` quand la page a changé au-delà | la TV, sans flux, le relit à l'écran ; le site aussi |

Règles :

- **Compatibilité.** Le serveur ne donne rien de la version 2 à un client qui annonce `blocks=1` : il retire ces blocs et ces champs, et un bloc `essential` devient un avis « Mettez l'application à jour ». Une app TV ancienne ne voit donc jamais un bloc qu'elle ne sait pas dessiner.
- **Le direct est calculé par le serveur**, pas par le module : il relit la page au plus toutes les `live_s` secondes (une seule fois pour tous les écrans, comme pour la page) et n'envoie que ce qui a changé. Aucun appel nouveau au protocole des modules.
- **Télécharger depuis la TV** passe par une recherche, un résultat et son action « Télécharger ». Le lien collé et le fichier `.torrent` restent au site.
- **Les images des œuvres** (`media`, `item_id` côté module) sont résolues par le serveur en image du catalogue visible du compte ; à brancher avec la version 2.
- **Relecture du site** (même jour), tranchée ainsi :
  - une action `destructive` porte toujours sa question (`confirm`), et le serveur refuse l'une sans l'autre ;
  - un patch du direct ne retire rien : une progression qui s'arrête, une ligne qui sort ou qui arrive viennent avec `reload` ;
  - l'id d'un élément `live` est unique sur toute la page, et le serveur le vérifie ; les chiffres du bloc `stats` peuvent aussi être en direct ;
  - un `input` dont le champ principal n'est pas pour ce client disparaît en entier ; un `choice` qui ne l'est pas disparaît seul ;
  - le corps d'une action peut faire 3 Mio (un fichier de 2 Mio encodé), et la limite passe à 30 actions par minute et par compte ;
  - `media.shape` prend les mots de `cards.shape` : `poster`, `wide`, `square`.
- **La page Téléchargements faite main du site reste** : `downloads.queue` devient désactivée par défaut sur le site aussi, et prend les blocs de la version 2 sur la TV.

Ordre : le schéma et les exemples (fait, à relire par les sessions Frontend et Android TV), puis le serveur (validation v2, retrait selon `blocks` et `clients`, `/live`, fichiers, images des œuvres, `downloads.queue` en v2), le protocole des modules (`clients` et `file` dans le manifeste et les valeurs), et les rendus.

## Les premiers usages au-delà du pilote

- **Sous-titres générés par une IA (lot 6 de l'ADR 0024)** passent par les surfaces, sans API à part : un `title.action` « Générer des sous-titres » (`invoke`), puis une `notice` ou une progression dans la surface `title` du même module, et enfin une piste de plus, comme les sous-titres gardés. Les clients n'ont rien de propre à coder (proposé par la session Modules ; le lot 6 est mis de côté par l'utilisateur le 2026-11-08).

## Le pilote : Téléchargements sur la TV

C'est le premier usage, intégré au noyau, sans attendre le protocole externe.

- **Surface** `downloads.queue`, emplacement `nav`, clients `web` (activée) et `tv` (**désactivée par défaut**), public `downloads_allowed` et administrateurs, `refresh_s` 5.
- **Contenu** : un bloc `stats` (en cours, en attente, débit total), puis `section` « En cours » avec un `list` (nom, état en toutes lettres, progression, débit, temps restant, bibliothèque de destination, et pour un administrateur le compte), puis `section` « Historique » (terminés et échoués des 30 derniers jours, 50 au plus, date, taille, raison d'un échec).
- **Portée** : les siens, ou tous pour un administrateur, avec un paramètre `scope` (`mine`, `all`) proposé par un bloc `actions` à l'administrateur seulement.
- **Lecture seule sur la TV.** Une ligne terminée mène au titre importé (`open_item`) quand il est connu. Mettre en pause ou relancer peut venir plus tard par `invoke`, réservé aux administrateurs.

## Le partage du travail

| Partie | Session | Contenu |
| --- | --- | --- |
| Noyau et contrat | Architecture | acceptation de l'ADR avec l'utilisateur ; `api/surfaces/schema.json`, exemples, routes OpenAPI ; registre des surfaces, réglages de l'administrateur (table `settings`), filtrage du public, validation, cache, limites, `surface.updated` ; la surface `downloads.queue` ; tests |
| Protocole des modules | Modules | `surfaces` dans le manifeste (avec chaînes `fr`/`en`), `surface.render`, `surface.action`, `asset.get`, le pseudonyme `subject` ; `docs/api/module-protocol.md` ; un module de démonstration `exemple.surfaces` qui utilise chaque bloc et chaque emplacement, dans le dossier de développement ; garde-fous contre un module lent ou bavard |
| Site | Frontend | rendu web des blocs et des emplacements (`nav`, `home`, `title`, `title.action`, `player`) selon `DESIGN.md` ; partie « Dans les applications » de la fiche d'un module (par surface et par client : afficher, public) ; tests sur les exemples partagés |
| TV | Android TV | rendu TV des blocs, au focus et à la télécommande, dans les trois préréglages ; emplacements `nav` (rail), `home` (étage), `title`, `title.action`, `player` ; relecture selon `refresh_s` avec `ETag` ; actions, confirmations et formulaires ; tests sur les exemples partagés ; mesure sur la TV de référence |

## Ordre

1. **Ce texte, accepté par l'utilisateur.**
2. **Le contrat** (Architecture, relu par Frontend et TV) : schéma, exemples, routes. Dès qu'il existe, le site et la TV avancent en parallèle sur les exemples.
3. **Le noyau et le pilote Téléchargements** (Architecture) ; **les rendus** (Frontend, TV).
4. **Le protocole externe et le module de démonstration** (Modules).
5. **Essai de bout en bout** sur le Pixel et la TV : le module de démonstration installé apparaît sur la TV et le site sans mise à jour d'eux ; l'administrateur coupe sa page TV et elle disparaît en moins d'une minute.

## Critères d'acceptation

1. Un module externe qui n'utilise que les blocs de la version 1 apparaît sur la TV et le site sans nouvelle version de l'un ni de l'autre.
2. Une surface désactivée pour la TV n'y apparaît pas ; activée par l'administrateur, elle apparaît en moins d'une minute, et seulement pour son public.
3. La page Téléchargements de la TV montre les téléchargements du compte, ou de tous pour un administrateur, et se met à jour toutes les 5 s quand elle est à l'écran, jamais en arrière-plan.
4. Aucune donnée d'identité n'atteint un module ; aucune adresse extérieure n'atteint un client.
5. Une réponse de module invalide, lente ou absente ne casse aucune page : un bloc `notice` la remplace.
6. Une TV plus ancienne ignore un bloc qu'elle ne connaît pas, sans erreur.
7. Sur la TV de référence, une page de 200 lignes reste fluide en Léger, mesurée comme dans `docs/tv/mesures.md`.

## Alternatives

| Option | Pour | Contre | Décision |
| --- | --- | --- | --- |
| Pages web d'un module dans une vue web de la TV | Tout est possible | Code étranger exécuté, XSS, aucune cohérence, lent sur un Mali-G31, contraire à l'ADR 0024 | Écarté |
| Un écran codé dans chaque client pour chaque module | Le plus beau | Une mise à jour des clients par module : l'inverse de la demande | Seulement pour les gros modules |
| Un langage d'interface riche (mise en page libre) | Flexible | Lourd à valider, à dessiner et à rendre accessible ; chaque client le dessinerait mal | Écarté : un vocabulaire court, élargi version par version |

### L'application mobile (2026-11-08)

L'application du téléphone (ADR 0033) est un troisième client, `mobile`. Un module qui ne la nomme pas y montre ce qu'il montre au site, dans sa déclaration comme dans les listes `clients` de ses blocs : le téléphone est le petit écran du site, et les modules écrits avant lui y paraissent sans nouvelle version. L'administrateur peut ensuite l'afficher ou non sur les téléphones, comme pour la TV et le site. Les emplacements : un onglet de la barre du bas (`nav`, la barre défile quand ils ne tiennent plus), une rangée de l'accueil (`home`), une section et un bouton de la fiche (`title`, `title.action`), un bouton du lecteur qui ouvre un panneau (`player`).

Une action vide le cache de toutes les pages de son module, pas seulement de celle d'où elle vient : ce qu'elle a fait se voit souvent sur une autre, que sa réponse ouvre ensuite (`open_surface`).

## Conséquences

- (+) La plupart des modules apparaissent partout sans mise à jour des clients.
- (+) L'administrateur choisit, module par module et client par client, ce qui s'affiche.
- (+) Un même module a le même sens sur la TV et le site, dessiné par chacun à sa façon.
- (−) Ce que peut montrer un module est borné par le vocabulaire : un besoin hors de lui demande une version de plus des blocs, donc des clients.
- (−) Le noyau porte un validateur de plus, à garder simple et bien testé.
- (−) Le pseudonyme `subject` est une donnée à purger avec le compte et le module.

## Questions ouvertes

- Un compte pourra-t-il masquer une entrée de son rail ? (Proposé : plus tard.)
- Les actions d'administrateur depuis la TV (pause, relance d'un téléchargement) : utiles, ou réservées au site ?
- La TV écoutera-t-elle le flux SSE un jour, ou `refresh_s` suffit-il ?
