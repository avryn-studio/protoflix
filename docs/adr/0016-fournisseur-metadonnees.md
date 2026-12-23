# ADR 0016 — Fournisseurs de métadonnées

- **Statut** : Adaptateur TMDB implémenté (lot 2e) ; **validation humaine requise** sur l'usage commercial (modèle de distribution indécis, voir `PRODUCT.md`)
- **Date** : 2026-11-05
- **Remplacé en partie** par l'[ADR 0074](0074-tmdb-integre.md) (2026-12-22) : une version officielle porte la clé TMDB du projet, et TMDB y est en marche d'office

## Contexte

Le brief (§4.3) rappelle que TMDB distingue usage commercial et non commercial. `PRODUCT.md` laisse ouvert le modèle de distribution de ProtoFlix : gratuit, payant ou autre. Les visuels TMDB présents dans `web/public/media/` servent uniquement au développement.

## Décision provisoire

- `internal/metadata` définit une interface `Provider` (recherche de candidats, détails, images), avec un contexte de requête pour la langue et les limites de débit.
- Adaptateurs livrés en V1 :
  1. **Local** : NFO, conventions de nommage et métadonnées intégrées au conteneur ;
  2. **Manuel** : saisie dans l'administration.
- Les adaptateurs externes (TMDB, TheTVDB, MusicBrainz…) sont **désactivés par défaut** et configurés par l'administrateur avec **sa propre clé API**. C'est l'administrateur qui accepte les conditions du fournisseur, et l'interface affiche l'attribution requise.
- Toutes les requêtes sortantes passent par un client HTTP commun : liste de destinations autorisées, protection SSRF (adresses privées refusées sauf configuration), timeouts, limites de débit et backoff.

## Orientation donnée par le porteur du projet (2026-11-05)

Uniquement des fournisseurs **gratuits** :

- **TMDB** (films et séries) ;
- **MusicBrainz** et **Cover Art Archive** (musique, pochettes) ;
- **AcoustID** (empreintes audio).

Aucun service payant. Ils restent des adaptateurs activés par l'administrateur, avec sa propre clé là où le service en exige une (TMDB, AcoustID). La question commerciale ci-dessous reste ouverte pour TMDB : la gratuité de l'API ne règle pas l'usage commercial.

L'identification **locale** (noms, dossiers, NFO) est faite au lot 2d (`docs/media/naming.md`). Les identifiants TMDB, IMDb et TVDB des NFO sont déjà conservés (`external_ids`) pour le futur adaptateur.

## Implémentation (lot 2e)

- `internal/platform/outbound` est le client sortant commun. Il ne contacte que les hôtes déclarés. Les adresses privées, locales ou de type CGNAT sont refusées **après** la résolution DNS. Il n'utilise aucun proxy d'environnement, ne suit pas les redirections hors liste et refuse le HTTP en clair. La taille des réponses est limitée, les requêtes sont espacées, et un 429 est retenté une fois. Une clé dans l'URL n'apparaît jamais dans les erreurs.
- `internal/metadata` est l'interface `Provider`, et `internal/metadata/tmdb` son adaptateur. Il accepte une clé v3 ou un jeton v4, fait environ 4 requêtes par seconde et prend la classification du pays de la langue (FR, puis US).
- TMDB est une **source de métadonnées** (`metadata.tmdb`), réglée sous `/admin/metadata-sources` depuis le 2026-11-08, avec les garanties d'un module (ADR 0022). Il est désactivé par défaut, avec la clé de l'administrateur chiffrée au repos et l'attribution TMDB affichée dans sa description. Son niveau de support reste `experimental` tant qu'il n'a pas été validé avec une vraie clé.
- **Rapprochement** (job `metadata.match` par bibliothèque, après chaque identification, plus une passe quotidienne) :
  - si un identifiant est connu (NFO), il est utilisé directement ; un identifiant IMDb ou TVDB passe par `/find` ;
  - sinon, recherche par titre et année, avec un score combinant titre (70 %) et année (30 %) ;
  - le rapprochement est automatique si le score dépasse 0,85 avec 0,15 d'écart sur le suivant ;
  - entre 0,5 et ce seuil : file de validation (`match_candidates`, `GET /api/v1/admin/catalog/review`, choix par `POST /api/v1/admin/items/{id}/match`) ;
  - en dessous : non trouvé, redemandé après 30 jours.
- Les valeurs TMDB (`provider:tmdb`) passent **après** les NFO et les corrections manuelles.
- Les saisons et les épisodes d'une série reçoivent titres, résumés et images. Un nouvel épisode fait redemander la série.
- **Images** : seule la référence est stockée (`artwork_assets`). Le serveur télécharge l'image au premier affichage, la met en cache dans `CACHE_DIR/artwork` et la sert après contrôle des droits. Les clients ne contactent jamais TMDB. Le SVG est refusé.

## Validation réelle (2026-11-05)

Parcours complet exécuté contre le vrai TMDB, avec une vraie clé v3, en français, sur un petit corpus :

- film trouvé par son année (Dune 2021, pas celui de 1984), nom de release, titre avec apostrophe ;
- série avec saisons, titres et vignettes d'épisodes ;
- classification française, genres, affiche réelle servie par le serveur ;
- cas ambigu (Solaris sans année) mis en validation puis résolu par un choix admin ;
- titre inconnu laissé tel quel.

La clé reste chiffrée : elle n'apparaît en clair ni dans la base, ni dans le journal WAL, ni dans les logs.

Le niveau de support reste `experimental` : le corpus est petit, et le jeton v4 n'a pas été essayé contre le vrai service.

Ajout du 2026-11-06 : un administrateur peut chercher une œuvre chez le fournisseur, choisir parmi ses images et laisser une œuvre telle quelle. Une image choisie est verrouillée : un nouveau rapprochement ne la remplace pas. Toute image passe par le serveur, sans adresse du fournisseur envoyée au navigateur, et seuls ses chemins d'image sont acceptés. Une autre image reçoit une autre URL, car les URL d'image sont déclarées immuables. Le dossier d'images est borné à 2 Gio, les plus anciennes partant d'abord.

## Ce qui doit être validé par un humain

1. Le modèle de distribution de ProtoFlix. Si ProtoFlix est vendu, l'usage de TMDB par l'éditeur devient probablement commercial (à vérifier juridiquement).
2. Le choix éventuel d'un fournisseur activé par défaut, et sous quel contrat.

## Sources

<https://developer.themoviedb.org/docs/faq> (à relire au moment de la décision).
