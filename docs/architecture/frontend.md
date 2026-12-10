# Architecture front-end et plan de travail

Plan du client web (`web/`) : où il en est, l'architecture visée et l'ordre des travaux pour y arriver. Ce plan couvre l'esthétique, les écrans manquants, l'ergonomie des composants et l'architecture qui les porte.

- **Audit** : établi le 2026-11-06 sur `c61a6a1`, par lecture du code, du contrat `api/openapi.yaml`, des routes réellement servies, d'un build de production et de captures en 1920×1080 contre un vrai serveur.
- **Sources** : chaque chiffre vient d'une mesure dont la commande est donnée en annexe A.
- **Ordre de lecture** : §1 état des lieux, §2 principes, §3 architecture cible, §4 pages, §5 composants, §6 lots de travail, §7 décisions à prendre, §8 règles de contribution.

---

## 1. État des lieux

### 1.1 Socle

| Élément | Valeur |
|---|---|
| Stack | React 19, Vite 8, TypeScript 7, React Router 7, CSS Modules, lucide-react, hls.js (chargé à la demande), police Geist |
| Code | 20 674 lignes TS/TSX, 24 133 lignes de CSS, 58 feuilles CSS |
| Routes | 12 côté spectateur plus la 404, 7 côté gestion, 3 en plein écran (connexion, invitation, lecteur) |
| Tests | aucun test côté web ; la CI web se limite à `npm run build` et `npm run lint` (`docs/testing/strategy.md`) |
| Bundle | `index` 425,8 kB (136,5 kB gzip) ; `hls` 578 kB (180 kB gzip), chargé seulement par le lecteur |
| README web | obsolète : annonce la police Outfit et une arborescence d'avant la gestion et le lecteur réel |

### 1.2 Deux modes de données, sans frontière claire

Le client fonctionne en **mode démo** (données factices, aucun serveur) ou en **mode serveur** (API réelle). Les deux coexistent dans les mêmes composants, et la bascule est écrite de quatre façons différentes :

- **Composants doublés** : `DashboardPage` → `LiveDashboard` / `DemoDashboard`, `ServerPage` → `LiveServerPage` / `DemoServerPage`, `SessionsPage` → `LiveSessions` / `DemoSessions`, `HomePage` → `ServerHome` / `Home`, `MusicPage` → `NotYet` / `DemoMusicPage`…
- **Tests en ligne** dans les composants : `useOnServer()`, `session.state === 'signed_in'`, `catalogue === null`.
- **Hooks qui renvoient `null` sans serveur** : `useServerJobs`, `useServerLibraries`, `useServerDownloads`, `useHomeCatalogue`.
- **Données mélangées** : `useCatalog` construit un catalogue de modules factice quand l'API ne répond pas.

**Fichiers qui importent la démo** (`data/*` ou `lib/household`) : **48**. Six d'entre eux sont dans la coquille commune, donc chargés partout : `AppShell`, `SideNav`, `SearchBubble`, `NotificationsPanel`, `UserMenu`, `adminIndex`.

**Fuites de démo encore visibles sur un vrai serveur** (constatées) :

| Endroit | Ce qui s'affiche |
|---|---|
| Recherche de la gestion (`adminIndex.ts`) | bibliothèques, tâches et lectures de `data/mock` |
| Assistant de bibliothèque, tuiles Films et Séries | affiches TMDB de démo |
| Compte › aperçu des sous-titres | image de démo (*Severance*) |
| Fiche titre › bandes-annonces | liste YouTube codée en dur pour 5 titres de démo (inactive sur un titre serveur, mais présente dans le bundle) |
| Curseur du lecteur › aperçu au survol | un recadrage de l'image du titre présenté comme la vignette du moment : faux sur un vrai fichier |
| Page 404, connexion | illustrations de démo (décor, acceptable) |

`PRODUCT.md` interdit de livrer les visuels TMDB de `public/media` : aujourd'hui, rien ne les exclut du build de production.

### 1.3 Couche de données

- **Client HTTP** : `lib/api.ts`, propre (CSRF, `ApiError` typée, `Retry-After`). À garder.
- **Types** : écrits à la main dans 9 fichiers (`serverAdmin`, `library`, `downloads`, `adminSessions`, `livetv`, `accounts`, `catalog`, `serverSession`, `serverPlayback`), sans lien vérifié avec `openapi.yaml`. Un champ renommé côté serveur ne casse pas la compilation.
- **Lecture et cache** : cinq mécanismes indépendants :
  - `useServer` (SSE et sondage périodique) ;
  - `useServerProbe` (sondage) ;
  - les caches de module `catalogueCache` et `titleCache` ;
  - `useAdminSessions` et `useAdminSignals` (sondage toutes les 5 et 15 s) ;
  - `useMegaDebrid`.

  Aucune déduplication : la barre latérale et le tableau de bord interrogent `/admin/sessions` chacun de leur côté.
- **Traduction des erreurs** : éclatée entre `explainDownload`, `explainPlayback`, `errMsg` (Bibliothèques), `browseError` et `folderReason`.
- **Stockage local** : huit clés `protoflix.*`. Deux d'entre elles portent des données que le serveur garde ou gardera : `list` (servie par `/me/list`) et `prefs` (`/me/preferences`, à venir). `catalog.v1`, `modules.v2`, `accounts.v2`, `tv` et `session` sont propres à la démo.

### 1.4 Couverture du contrat d'API

Routes servies par le serveur sans écran web :

| Route | Écran à créer |
|---|---|
| `GET /admin/catalog/review`, `POST /admin/items/{id}/match` | file d'identification (« À identifier ») ; le tableau de bord y renvoie vers `/admin/bibliotheques`, où rien ne l'affiche |
| `PATCH /admin/items/{id}` | correction des métadonnées d'une œuvre |
| `GET /jobs/{id}/attempts` | détail d'une tâche et de ses tentatives |
| `GET /tv/recordings`, `GET /tv/recordings/{id}/file` | enregistrements de la box |
| `GET/PUT /me/list`, `DELETE /me/list/{id}`, `GET /me/continue`, `GET/DELETE /me/history` | servies depuis le 2026-11-06 (migration 00018) : Ma liste, Reprendre (épisodes compris) et Historique daté ; le web les déduit encore de `progress` ou du navigateur |

Le serveur sert désormais les routes que le web attendait : les préférences de lecture (`GET/PUT /me/preferences`), l'envoi reprenable vers « Ma bibliothèque » (`/me/library/uploads`), et `next_episode_id` est calculé pour Reprendre (2026-11-08).

### 1.5 Système de design

- **Jetons** : `styles/tokens.css` (129 lignes) couvre les couleurs, la typographie, les espacements, les rayons, les ombres et deux courbes d'animation. La règle écrite en tête (« jamais de valeurs brutes ») n'est pas tenue :
  - 159 couleurs hexadécimales brutes dans les CSS Modules ;
  - 48 tailles de police en `px` et 17 en `rem` hors jetons ;
  - `cubic-bezier(0.16, 1, 0.3, 1)` écrit 107 fois en dur, sans jeton ;
  - `--ease-out` (`0.22, 1, 0.36, 1`) n'est utilisé qu'une partie du temps, et 32 fois en dur ;
  - les `z-index` ne suivent aucune échelle (de -2 à 60, dix valeurs différentes).
- **Primitives recopiées au lieu d'être partagées** :

| Primitive | Copies |
|---|---|
| Interrupteur (`.switch`) | 10 feuilles |
| Boutons `.primary`, `.ghost` | 13 feuilles, alors que `components/ui/Button` existe (utilisé par 9 fichiers seulement) |
| Animation `rise` | 16 définitions |
| Animations `ping`, `pop`, `fade`, `spin`, `card-in` | 8, 7, 7, 6 et 5 définitions |
| Modale | `Sheet` (dans `LibraryWizard.tsx`), panneau latéral `Detail` (Modules), `scrim` ad hoc (lecteur, TV), soit 9 `role="dialog"` |
| Commutateur segmenté | `Segmented` vit dans `features/admin/ui.tsx` et sert aussi au spectateur (Titre, Ma liste) |

- **Taille des feuilles** : quatre dépassent 1 000 lignes (`Player` 2 062, `Downloads` 1 714, `TitlePage` 1 351, `Me` 1 063).

### 1.6 Accessibilité, langue, robustesse

| Sujet | Constat |
|---|---|
| Modales | aucune ne piège le focus ni ne le rend à l'élément d'origine ; deux gestionnaires d'Échap concurrents (panneau Modules et modale d'activation) réglés au cas par cas |
| Titre de page | `document.title` vaut « ProtoFlix » partout (0 occurrence de mise à jour) |
| Annonces | 5 `aria-live` dans tout le client |
| Animations réduites | 51 des 58 feuilles prévoient `prefers-reduced-motion` |
| Langue | toutes les chaînes sont écrites en dur en français ; la langue et les préférences audio et sous-titres sont gardées dans le navigateur et limitées au français et à l'anglais. `PRODUCT.md` exige le français et l'anglais dès la V1, et chaque compte doit pouvoir choisir sa langue (§3.8) : **écart majeur** |
| Erreurs de rendu | aucun `ErrorBoundary` ni `errorElement` de route : une exception blanchit l'écran entier |
| Grandes bibliothèques | `useServerCatalogue` charge toutes les œuvres (jusqu'à 20 pages de 200) et les grilles rendent tout, sans pagination ni virtualisation. **Corrigé** : les grilles lisent des pages filtrées par le serveur, et depuis le 2026-12-10 la recherche par titre passe par `GET /items?q=` ; `useServerCatalogue` n'existe plus |

### 1.7 Ce qui est solide (à préserver)

- **Le lecteur réel** (`serverPlayback.ts`) : sessions, HLS avec décalage de timeline, saut hors de la partie produite, WebVTT, progression, fermeture par `pagehide`. Testé contre le serveur.
- **L'honnêteté** de la gestion et des pages spectateur sur un vrai serveur : rien d'inventé.
- **La couche de conversion** `lib/library.ts` : elle convertit les œuvres serveur vers les modèles de vue existants. C'est elle qui a permis de brancher le catalogue sans réécrire les pages.
- **L'identité visuelle** : fond sombre neutre, teinte d'ambiance tirée de l'œuvre, scènes dessinées par titre, mouvements « cinéma ».

---

## 2. Principes

1. **Prouver avant d'afficher** (`PRODUCT.md`). Un écran branché sur un serveur n'affiche que ce que le serveur renvoie. Une capacité absente est dite, jamais simulée.
2. **Un contrat, plusieurs clients.** Les types viennent de `api/openapi.yaml`. Aucune règle métier propre au web : le web affiche les décisions du serveur (plan de lecture, droits, états).
3. **La démo est un adaptateur, pas un mode des composants.** Les pages ne savent pas d'où viennent leurs données.
4. **Un composant par besoin.** Une primitive (interrupteur, modale, bouton, état vide) existe une fois, dans `src/design/`.
5. **Les jetons sont la seule source des valeurs visuelles.** Une valeur brute dans un CSS Module est une dette signalée par l'outillage.
6. **Opérer, lire, vivre.** La gestion est un outil (mode *Operate* : densité, constance, lisibilité). Le spectateur est une expérience (mode *Experience* : l'œuvre au premier plan, l'interface en retrait).
7. **Accessible par construction.** Les primitives portent le focus, le rôle et l'annonce : une page ne peut pas les oublier.

---

## 3. Architecture cible

### 3.1 Arborescence

```text
web/src/
  app/                    # point d'entrée, routeur, providers, garde des routes, ErrorBoundary
  api/
    schema.d.ts           # GÉNÉRÉ depuis api/openapi.yaml (ne pas éditer)
    client.ts             # l'actuel lib/api.ts (CSRF, ApiError)
    errors.ts             # code d'erreur → message (FR/EN), unique pour tout le client
    queries/              # une fonction par route : librariesQuery, itemQuery, startSession…
  sources/
    types.ts              # interfaces par domaine : CatalogSource, AdminSource, MeSource…
    server/               # implémentations sur l'API
    demo/                 # implémentations sur data/* (exclues du build serveur, §3.4)
  design/
    tokens.css            # l'actuel styles/tokens.css, complété (§3.7)
    motion.css            # keyframes partagées (rise, fade, pop, spin, ping)
    primitives/           # Button, IconButton, Switch, Segmented, Field, Select, Dialog, Sheet,
                          # SidePanel, Toast, EmptyState, Skeleton, Tooltip, Pill, Meter, Progress
    media/                # Photo, Artwork, PosterCard, Shelf, TechBadge
  i18n/
    fr.ts, en.ts          # dictionnaires typés ; fr.ts est la référence
    index.ts              # t(), formateurs Intl (dates, durées, octets, pluriels)
  features/               # inchangé dans l'esprit : une page = un dossier
  lib/                    # utilitaires sans React ni données (motion, media, store)
```

Migration progressive : chaque lot (§6) déplace ce qu'il touche, sans « grand renommage » d'un coup.

### 3.2 Couche d'accès à l'API

- **Types générés** : `npm run api:types` exécute `openapi-typescript ../api/openapi.yaml -o src/api/schema.d.ts`.
  - C'est une nouvelle dépendance de développement (décision D1, §7).
  - La CI web vérifie qu'un fichier régénéré est identique à celui committé, comme le contrôle de dérive sqlc côté serveur.
- **Une fonction par route** dans `api/queries/`, typée par `schema.d.ts`. Les composants n'écrivent plus d'URL.
- **Erreurs** : `api/errors.ts` réunit tous les codes du contrat (`FolderReason`, `PlanReason`, les codes de lecture, de téléchargement et de module).
  - Ils sont traduits par `t()`.
  - Un code inconnu affiche un message générique et le code en petit, jamais un texte anglais du serveur.
  - Cela remplace `explainDownload`, `explainPlayback`, `errMsg`, `browseError`, `folderReason` et `reasonText` (en double dans `adminSessions.ts` et `serverPlayback.ts`).

### 3.3 Données serveur : une couche maison, pilotée par le flux d'événements

**Décision D2 (2026-11-06) : couche maison** plutôt que TanStack Query. Elle est taillée pour trois particularités de ProtoFlix qu'une bibliothèque généraliste ignore :

1. **Le serveur pousse souvent la ressource elle-même.** Le bus (`server/internal/events`) diffuse une vue à chaque changement :
   - `jobs.updated` porte la tâche ;
   - `downloads.updated` porte le téléchargement (`ToView`), `downloads.deleted` porte `{id}` ;
   - `libraries.updated` porte la bibliothèque avec ses vrais compteurs (depuis `c2f3277`), y compris quand un scan ou une identification les fait bouger ; `libraries.deleted` porte `{id}`.

   Il garde aussi un anneau d'événements pour le rattrapage (`Last-Event-ID`), et envoie `resync` quand l'écart est trop grand. Quand la vue est complète, la couche **l'applique** dans le cache sans recharger ; sinon elle ne fusionne que les champs sûrs, ou relit.
2. **Deux sources** (démo et serveur, §3.4) derrière les mêmes ressources.
3. **Des droits par compte** : changer de compte vide tout, pour qu'aucune donnée d'un autre compte ne s'affiche.

Les sessions de lecture restent hors de cette couche : elles ont leur propre cycle de vie dans `useServerPlayback`, avec battement, renouvellement de jeton et fermeture.

Les noms de fichiers et de fonctions ci-dessous sont des propositions, à confirmer à l'implémentation.

#### Modèle

**Ressource** : déclarée une fois, dans `api/resources/` :

```ts
const job = resource({
  key: (id: string) => ['job', id],
  fetch: (id, signal) => api.jobs.get(id, { signal }),
  fresh: 30_000,                       // au-delà, relue en arrière-plan à la prochaine lecture
  events: {
    'jobs.updated': (current, ev) => (ev.data.id === current?.id ? ev.data : current),
  },
})

const jobs = collection({               // liste paginée par curseur
  key: (filter: JobFilter) => ['jobs', filter],
  page: (filter, cursor, signal) => api.jobs.list({ ...filter, cursor }, { signal }),
  id: (j) => j.id,
  accepts: (filter, j) => matches(filter, j),        // un événement entre-t-il dans cette liste ?
  order: (a, b) => b.created_at.localeCompare(a.created_at),
  events: { 'jobs.updated': 'upsert' },
})
```

**Magasin** (`api/store.ts`) :
- une `Map` de clés vers des entrées (`data`, `error`, `status`, `fetchedAt`, abonnés, requête en cours) ;
- lue par `useSyncExternalStore` (React 19), sans contexte React qui ferait re-rendre toute l'application.

**Lectures** :

| Appel | Sert à |
|---|---|
| `useResource(job, id)` | renvoie `{ data, error, status, refresh }` |
| `useCollection(jobs, filter)` | renvoie en plus `{ items, hasMore, loadMore }` |
| `peek(job, id)` | lecture sans abonnement, pour un affichage instantané depuis une liste |

#### Comportements

| Comportement | Règle |
|---|---|
| Déduplication | deux composants qui lisent la même clé partagent une requête et une entrée |
| Données gardées | une entrée sans abonné vit encore 5 min (retour arrière instantané), puis elle est libérée |
| Fraîcheur | une donnée plus vieille que `fresh` s'affiche tout de suite et se relit en arrière-plan (*stale-while-revalidate*) |
| Application d'un événement | chaque événement déclaré l'est avec sa **complétude** : `full` (la vue remplace l'entrée : `upsert` / `remove` dans les collections, avec `accepts` et `order`), `merge: [champs]` (seuls ces champs sont recopiés, le reste est gardé), ou `signal` (l'entrée est relue). Par défaut, un événement est un `signal` : on n'applique une vue que si sa complétude est vérifiée dans le code serveur et couverte par un test du contrat. Les événements sont regroupés par image (`requestAnimationFrame`) pour qu'une rafale de scan ne déclenche qu'un rendu |
| Rattrapage | reconnexion automatique de `EventSource` avec `Last-Event-ID` ; sur `resync`, relecture des seules entrées abonnées aux sujets concernés |
| Flux unique | un seul `EventSource` pour l'application, ouvert sur l'union des sujets des ressources affichées, rouvert (300 ms de délai) quand cette union change |
| Flux coupé | état `connected` / `reconnecting` / `down` exposé (`useStream()`) ; pendant `down`, les ressources à sujet passent en relecture périodique (`poll`), et la coquille affiche une puce discrète « Connexion au serveur perdue » |
| Ressources sans sujet | catalogue, `/me/*`, sessions admin, état du serveur : fraîcheur, relecture au retour sur l'onglet, invalidation par les mutations, `poll` seulement tant qu'une vue abonnée est visible |
| Onglet caché | relectures périodiques suspendues (`visibilitychange`), reprise et relecture des entrées périmées au retour |
| Mutations | `mutate({ run, optimistic, invalidates })` : mise à jour optimiste appliquée puis annulée si le serveur refuse ; erreurs traduites par `api/errors.ts` ; les clés listées sont relues |
| Annulation | chaque lecture reçoit un `AbortSignal` ; une page quittée annule ce qu'elle seule attendait |
| Changement de compte | connexion, déconnexion ou changement de compte : magasin vidé et flux rouvert |
| Copie hors ligne | option `persist` pour quelques petites ressources (préférences, modules actifs) : premier rendu immédiat depuis `localStorage`, puis relecture |
| Démo | la ressource appelle la source active (§3.4) ; le magasin ne sait pas d'où viennent les données, et la démo émet ses propres événements simulés |
| Outil de développement | `?debug=data` en développement : clés, état, abonnés, âge, derniers événements reçus |

#### Correspondance événements → cache

Établie d'après ce que le serveur publie au 2026-11-06 :

| Événement | Contenu | Complétude | Effet |
|---|---|---|---|
| `jobs.updated` | la tâche (`ToView`, même vue que `GET /jobs`, vérifié dans le code) | `full` | `upsert` dans les listes de tâches, remplacement de `job/{id}` ; si c'est un scan terminé, `libraries` et `items` marqués périmés |
| `libraries.updated` | la bibliothèque avec ses vrais compteurs depuis `c2f3277` (même vue que `GET /libraries`), aussi quand un scan ou une identification les change (`deb255d`) | `full` | `upsert` ; la fin d'un job `library.scan` ou `catalog.identify` relit encore `libraries` (effet `RELOAD`), par prudence |
| `libraries.deleted` | `{id}` | `full` (suppression) | `remove` ; `items` relus |
| `downloads.updated`, `downloads.deleted` | le téléchargement (`ToView`), `{id}` | `full` | `upsert`, `remove` |
| `modules.updated` | — | `signal` | relecture de `modules` et `active-modules` |
| `tv.freebox.status` | l'état de la box | à vérifier, puis `full` | remplacement de `tv/freebox` |
| `sessions.updated` | la lecture (`AdminPlaybackSession`, même vue que `GET /admin/sessions`), au démarrage, à chaque changement d'état et toutes les 10 s environ | `full` | `upsert` dans `admin-sessions` ; le sondage de 5 s ne tourne plus que flux coupé |
| `sessions.ended` | `{id, state}` | `full` (suppression) | `remove` |
| `catalog.changed` | `{library_id}`, au plus un toutes les 5 s par bibliothèque | `signal` | relecture, sous les droits du compte, de l'index, des pages filtrées, des facettes, de la recherche, des fiches ouvertes, de « Ma liste » et de « Reprendre » |
| `resync` | — | `signal` | relecture des entrées abonnées (aussi après un redémarrage du serveur) |

D5 bis est livré (`deb255d`, branché côté web le 2026-11-06).

#### Taille et qualité

- **Taille** : moins de 4 kB gzip, aucune dépendance.
- **Tests Vitest à 100 %** du magasin, avec un `EventSource` simulé : déduplication, fraîcheur, application selon la complétude (`full`, `merge`, `signal`), rattrapage, `resync`, flux coupé, mutations optimistes et annulation, changement de compte.
- **Contrat des événements** : le contenu de chaque événement déclaré `full` est vérifié par un test côté serveur (vue égale à celle de `GET`) ; sans ce test, l'événement reste `merge` ou `signal`.
- **Mécanismes remplacés** : `useServer`, `useServerProbe`, `catalogueCache`, `titleCache`, `useAdminSessions`, `useAdminSignals` et les `EventSource` ouverts par `TvSources` et `useCatalog`.

### 3.4 Démo et serveur : des sources, pas des branches

- **Une interface par domaine** dans `sources/types.ts` : `CatalogSource` (items, détail, enfants, recherche), `PlaybackSource`, `MeSource` (liste, historique, reprise, préférences), `AdminSource`, `TvSource`, `DownloadsSource`.
- **Un provider choisit la source** une fois, à l'ouverture de la session : serveur si une session existe, démo sinon. Les pages appellent `useCatalog().items(...)` sans tester le mode.
- **Fin des composants doublés** : `LiveDashboard` / `DemoDashboard` deviennent un seul tableau de bord. Ce que la démo ne sait pas fournir, elle le déclare (`capabilities`) et la page affiche l'état « non disponible », comme sur un vrai serveur.
- **Build sans démo** : `VITE_DEMO=false` (valeur par défaut du build de production) exclut `sources/demo/`, `data/` et `public/media/`.
  - **Fait en F8 (2026-11-06)**, sans attendre les sources : le build remplace `data/*.ts` par `data/none/*.ts` (mêmes noms, aucun contenu) et retire `dist/media`. Les fixtures de démo des téléchargements sont exclues de la même façon. Sans serveur, le build de production affiche « Le serveur ne répond pas ». Restent dans le bundle, faute de sources : les comptes de démo de `lib/household` et les appareils de démo du compte.
  - Cela règle l'interdiction de livrer les visuels TMDB (`PRODUCT.md`).
  - Gain estimé : le chunk `mock` (13 kB) et la part de démo du chunk `index`, à mesurer.
  - La démo reste le mode du serveur de développement (`npm run dev`) et d'une éventuelle vitrine publique.

### 3.5 Routage

- **Gardes** : la branche `/admin` exige un compte administrateur. Aujourd'hui chaque page de gestion teste elle-même et se replie sur la démo ; demain, un compte non administrateur est redirigé avec un message.
- **`errorElement` par branche** (spectateur, gestion, plein écran) : la page d'erreur propose de recharger et de revenir, et montre le code de corrélation renvoyé par le serveur.
- **Titre de page** : chaque route déclare son titre (`handle: { title }`), appliqué par l'application à `document.title` (« Les Rivages · ProtoFlix »).
- **Restauration du défilement** (`ScrollRestoration`) : retour aux grilles à la même position.
- **Préchargement** : survoler une carte charge le chunk et la fiche (`loader` de route ou préchargement du cache).
- **Nouvelles routes** : voir §4.

### 3.6 État côté client

| Donnée | Aujourd'hui | Cible |
|---|---|---|
| Session et compte | `serverSession` | inchangé |
| Langue d'interface | `prefs.language` (navigateur) | `me.locale` (`PATCH /me`), déjà servi (§3.8) |
| Préférences de lecture | `protoflix.prefs` (navigateur) | `GET/PUT /me/preferences` (langues audio et sous-titres ordonnées, mode de sous-titres) dès que le serveur l'implémente ; le navigateur ne garde ensuite qu'une copie hors ligne |
| Ma liste | `protoflix.list` | `/me/list` ; au premier chargement, un `PUT /me/list/{id}` par entrée `itm_…` locale (404 et 422 ignorés), puis suppression de la clé |
| Historique et reprise | déduits de `progress` | `/me/history`, `/me/continue` (épisodes compris) |
| Rail déplié, appareil mémorisé | navigateur | inchangé (propre à l'appareil) |
| Modules (démo) | `protoflix.catalog.v1`, `protoflix.modules.v2` | démo seulement (`sources/demo`) |

### 3.7 Système de design

**Jetons à ajouter**, puis valeurs brutes remplacées lot par lot :

```css
--ease-cine: cubic-bezier(0.16, 1, 0.3, 1);   /* les 107 occurrences */
--ease-out:  cubic-bezier(0.22, 1, 0.36, 1);  /* existe ; les 32 occurrences en dur */
--ease-in:   cubic-bezier(0.4, 0, 1, 1);
--z-base: 0; --z-raised: 2; --z-sticky: 20; --z-rail: 30; --z-overlay: 50; --z-modal: 60; --z-toast: 70;
--fs-2xs: 0.6875rem;                           /* remplace les tailles en px des badges */
--hue-movies, --hue-series, --hue-music, --hue-personal, --hue-module-*  /* teintes répétées en dur */
```

**Primitives** à extraire dans `design/primitives/`, chacune avec ses états (repos, survol, focus, désactivé, chargement, erreur) :

| Primitive | Remplace | Exigences |
|---|---|---|
| `Switch` | 10 copies de `.switch` | `role="switch"`, libellé obligatoire, teinte par variable |
| `Button`, `IconButton` | 13 jeux `.primary/.ghost/.danger` | variantes primary, secondary, ghost, danger, tone ; tailles sm, md, lg ; état `busy` |
| `Dialog` | `Sheet`, `scrim` ad hoc | focus piégé, focus rendu, Échap empilé (seule la modale du dessus le reçoit), `aria-modal`, défilement du fond bloqué |
| `SidePanel` | `Detail` (Modules), panneaux du lecteur | mêmes garanties que `Dialog` |
| `Segmented` | `features/admin/ui.tsx` | rendu au clavier (flèches) en plus du clic |
| `Field`, `Select`, `TextInput`, `PasswordInput` | champs recopiés (Modules, Mega-Debrid, connexion, compte) | libellé, aide, erreur liée par `aria-describedby` |
| `EmptyState` | 6 variantes (tâches, bibliothèques, liste, historique, accueil vide, NotYet) | icône, titre, texte, action |
| `Toast` | 2 implémentations (lecteur, Ma liste) | file, `role="status"`, annulation |
| `Skeleton` | `aria-busy` sur des pages vides | formes poster, ligne, carte |
| `Pill`, `Meter`, `Progress`, `Tooltip` | déjà partiels dans `admin/ui` | remonter dans `design` |

**Outillage** : `npm run lint:css` signale les couleurs hexadécimales, `cubic-bezier`, tailles en `px` et `z-index` littéraux hors de `design/tokens.css`. Un script de 40 lignes suffit, ou Stylelint si D1 est accepté. Aucun nouveau cas n'est accepté ; les anciens disparaissent avec les lots.

**DESIGN.md** : l'écrire une fois les primitives extraites (fin du lot F2). Il décrit le monde visuel (ambiance, scènes dessinées, mouvement) et sert de référence aux prochaines pages.

### 3.8 Langues : chaque compte choisit la sienne

**Principe (décidé le 2026-11-06).** Le serveur n'impose pas de langue : il en propose une par défaut, et chaque compte reste libre de choisir :

1. sa **langue d'interface** ;
2. ses **langues audio préférées**, dans l'ordre ;
3. ses **langues de sous-titres préférées**, dans l'ordre, et quand les afficher.

Ces trois choix appartiennent au compte : ils le suivent d'un appareil à l'autre. Ce ne sont pas des réglages du navigateur.

#### État actuel

| Point | Aujourd'hui | Écart |
|---|---|---|
| Langue d'interface | `prefs.language` dans le navigateur, `fr` ou `en` ; toutes les chaînes écrites en dur en français | ne suit pas le compte ; aucune traduction possible |
| Langue du compte côté serveur | `me.locale` existe ; `PATCH /me {locale}` est implémenté et validé (BCP 47) ; le premier lancement envoie `locale: 'fr'` en dur | le web ne lit ni n'écrit `me.locale` |
| Préférences audio et sous-titres | `prefs.audio` ∈ {VO, `fr`, `en`} et `prefs.subtitles` ∈ {auto, `fr`, `en`, aucun}, dans le navigateur | limitées à deux langues ; le lecteur choisit les pistes en comparant des libellés (« Français », « Anglais »), pas des codes de langue |
| Contrat | `PlaybackPreferences` : `audio_languages[]` et `subtitle_languages[]` (BCP 47, ordonnées), `subtitle_mode` ∈ {off, forced_only, always, hearing_impaired} | `GET/PUT /me/preferences` non implémenté côté serveur |
| Langue par défaut du serveur | aucun réglage | à créer côté serveur (D3 bis) |

#### Résolution de la langue d'interface

Par ordre de priorité :

1. `me.locale` du compte connecté, s'il est renseigné et que le client a ce dictionnaire ;
2. la **langue par défaut du serveur** (`GET /server/info`, champ à ajouter, lisible avant la connexion pour l'écran de connexion) ;
3. la première langue du navigateur que le client sait afficher ;
4. le français, langue de référence des dictionnaires.

Le choix s'applique sans recharger la page. `<html lang>` suit, et les formats (dates, nombres, durées, octets) suivent la même langue via `Intl`. Une langue choisie mais sans dictionnaire complet affiche ce qui est traduit et le reste dans la langue par défaut du serveur, sans clé brute visible.

#### Choix des pistes au lancement d'une lecture

Le lecteur lit les préférences du compte et les **codes de langue** des pistes, jamais leurs libellés.

**Normalisation obligatoire.** Les langues des pistes ne sont pas en BCP 47 :
- `language` (dans `versions[].audio`, `versions[].subtitles` et `delivery.subtitles`) vient de ffprobe tel que le fichier l'a étiqueté, en général en ISO 639-2 : `fre` ou `fra`, `eng`, `ger` ou `deu`…
- il est vide quand la piste n'est pas étiquetée (souvent `und`) ;
- les sous-titres externes sont normalisés par le serveur en 639-2/B (`fre`).

Les préférences du compte sont, elles, en BCP 47 (`fr`, `pt-BR`). Une fonction unique `normLanguage(code)` (`i18n/languages.ts`) ramène toutes les formes à la même langue :
- 639-1 ↔ 639-2/B ↔ 639-2/T (`fr` ↔ `fre` ↔ `fra`, `de` ↔ `ger` ↔ `deu`, `zh` ↔ `chi` ↔ `zho`, etc.) ;
- la partie région est ignorée pour la correspondance (`pt-BR` trouve `por`) ;
- un code vide ou `und` donne « langue inconnue » : une telle piste n'est jamais choisie par préférence, seulement comme piste par défaut du fichier.

La table couvre les 20 couples 639-2/B et 639-2/T qui diffèrent (la norme les liste), plus les correspondances 639-1 ↔ 639-2 des langues courantes. Elle est testée par Vitest. Si le serveur normalise un jour lui-même (décision non prise), la fonction reste, mais devient triviale.

Règles de choix :

- **Audio** : la première langue d'`audio_languages` présente dans le fichier. À défaut, la piste par défaut du fichier (« version originale »).
- **Sous-titres**, selon `subtitle_mode` :
  - `off` : aucun ;
  - `forced_only` : la piste forcée dans la langue de l'audio choisi, s'il y en a une ;
  - `always` : la première langue de `subtitle_languages` présente dans le fichier, sauf si elle est identique à la langue de l'audio choisi (dans ce cas, seulement une éventuelle piste forcée) ;
  - `hearing_impaired` : comme `always`, en préférant les pistes SDH (`hearing_impaired`).
- **Changement manuel en cours de lecture** : il vaut pour ce titre. Il ne modifie pas les préférences du compte, sauf si la personne le demande (« Toujours utiliser cette langue »).

#### Écrans concernés

| Écran | Changement |
|---|---|
| Compte › Langue | liste des langues d'interface disponibles (dictionnaires présents), enregistrée par `PATCH /me {locale}` |
| Compte › Lecture | **audio** et **sous-titres** : listes ordonnables (ajouter, retirer, monter, descendre) de n'importe quelle langue, avec un nom affiché par `Intl.DisplayNames` dans la langue de l'interface ; mode de sous-titres en quatre choix ; enregistrées par `PUT /me/preferences` |
| Lecteur › Pistes | pistes nommées par leur langue et leurs attributs (forcés, SDH, image, externe) ; action « Toujours utiliser cette langue » |
| Premier lancement | la langue choisie à l'écran de création du premier compte devient aussi la langue par défaut du serveur |
| Gestion › Serveur | réglage « Langue par défaut » : celle des nouveaux comptes et de l'écran de connexion |
| Gestion › Utilisateurs, invitations | la langue d'un compte invité est pré-remplie avec celle du serveur ; la personne la change ensuite elle-même |

#### Traduction de l'interface

- **Dictionnaires** : toutes les chaînes vont dans `i18n/fr.ts` (référence) et dans un fichier par langue (`i18n/en.ts` pour commencer). Les clés sont typées : une clé manquante dans une langue **livrée** casse la compilation, et une langue ajoutée en cours de traduction est signalée incomplète au lieu de casser le build.
- **Outil** : aucune dépendance (décision D3). `Intl` pour les pluriels, nombres, dates et listes, et une fonction `t(clé, valeurs)`. Cela suffit pour plusieurs langues. Basculer vers Lingui seulement si des besoins de traduction externe l'imposent (fichiers PO, outil des traducteurs).
- **Formateurs uniques** dans `i18n/index.ts` : `formatBytes`, `formatDuration`, `formatClock`, `formatDate`, `formatRelative`, `languageName`. Ils remplacent les copies actuelles (`fmtBytes` dans `admin/format.ts`, `bytes` dans `LiveDashboard` et `LiveServerPage`, `runtime`, `fmtClock`, `fmtTime`, `ago`, `uptime`, `language` dans `lib/library.ts`).
- **Messages du serveur** : le web n'affiche jamais un texte serveur s'il a le code (`api/errors.ts`). Les échecs de téléchargement ont tous un `error.code` stable, que le web traduit ; seul un refus rédigé par Mega-Debrid (`debrid_refused`) garde le texte du service, présenté comme tel (« Mega-Debrid indique : … »).
- **Ordre** : chaque lot externalise les chaînes des écrans qu'il touche. Le lot F7 termine le reste, livre l'anglais complet et branche les préférences de langue de bout en bout.

### 3.9 Accessibilité

- **Primitives** : focus, rôles et annonces portés par elles (§3.7).
- **Modales** : focus sur le premier élément utile, ou sur le titre si le dialogue n'a pas de champ.
- **Annonces** : les changements d'état asynchrones (scan lancé, téléchargement terminé, erreur de lecture) passent par une région `aria-live` unique de l'application.
- **Lecteur** : les commandes ont toutes un raccourci annoncé (aide `?`), le curseur de temps est un `slider` avec `aria-valuetext` (« 12 min 30 sur 1 h 40 »), et les sous-titres respectent taille et fond choisis.
- **Contrastes** : texte courant ≥ 4,5:1 sur les fonds `--surface-*` et sur les scènes dessinées. Les voiles sombres sous le texte sont obligatoires sur toute image ou scène (déjà fait sur la fiche, à généraliser).
- **Audit** : axe-core lancé par les tests de bout en bout sur chaque page (§3.11).

### 3.10 Performance

**Budgets** (vérifiés en CI à partir de `vite build`) :

| Mesure | Budget |
|---|---|
| JS initial (accueil) | ≤ 175 kB gzip (`npm run size`). Mesuré après F8 : 171 kB, contre 206 avant. L'objectif de 120 kB n'est pas tenable avec React, React DOM et React Router, qui pèsent à eux seuls environ 95 kB |
| Chunk d'une page | ≤ 30 kB gzip |
| hls.js | uniquement sur le lecteur et la TV ; le lecteur charge `hls.light` (115 kB gzip au lieu de 180) |

Mesures :
- **Catalogue paginé** : les grilles chargent 60 œuvres, puis la suite au défilement. Au-delà de 300 cartes, la grille passe en rendu virtualisé (les seules lignes visibles). Fini le chargement de toute la bibliothèque à l'ouverture (`allPages`).
- **Images** : le serveur ne sert qu'une taille par image (`/api/v1/artwork/{id}`). Demander au serveur un paramètre `?w=` (360, 720, 1440, 2880) pour retrouver le comportement `srcset` de la démo. C'est une demande à la session serveur (D5).
- **hls.js** : le lecteur charge la variante `hls.light` depuis F8 (−36 %) : les listes de lecture du serveur n'ont ni piste audio alternative ni sous-titres. La TV en direct garde la version complète, car ses flux viennent d'une source externe.
- **Dictionnaires** : seul le français est dans le premier chargement ; une autre langue est un chunk chargé à la demande (`en` : 24 kB gzip).
- **Préchargement** : survol des cartes (§3.5).
- **Animations** : `transform` et `opacity` seulement. Le flou d'arrière-plan (`backdrop-filter`) est limité aux surfaces flottantes ; il est déjà largement utilisé, à vérifier sur machine modeste.

### 3.11 Qualité et tests

| Niveau | Outil | Portée | Quand |
|---|---|---|---|
| Unitaires | Vitest | `api/errors`, `i18n`, conversions de `sources/server`, `parseVtt`, calcul de position HLS, `artFor` | chaque push |
| Composants | Vitest + Testing Library | primitives (focus de `Dialog`, clavier de `Segmented`, `Switch`) | chaque push |
| Bout en bout | Playwright contre le vrai binaire et le corpus (`docs/testing/media-corpus.md`) | connexion, création de bibliothèque, scan, fiche, lecture directe, transcodage, saut, sous-titres, reprise, Ma liste, gestion | nocturne, comme prévu dans `strategy.md` |
| Accessibilité | axe-core dans Playwright | chaque page visitée | nocturne |
| Visuel | captures Playwright 1920×1080 et 1280×800 | pages clés en mode serveur avec données de corpus | à la demande, avant une version |

Nouvelles dépendances de développement : décision D4.

---

## 4. Pages

État : **S** = branchée sur le serveur, **D** = démo seulement, **S/D** = les deux, **—** = à créer.

### 4.1 Spectateur

| Page | Route | État | Travail prévu | Lot |
|---|---|---|---|---|
| Accueil | `/` | S/D | « Reprendre » sur `/me/continue` (épisodes compris) ; rangées par genre quand les métadonnées existent ; squelettes au chargement | F3 |
| Films, Séries | `/films`, `/series` | S/D | pagination et virtualisation ; filtres masqués s'ils ne filtrent rien (4K, HDR sans titre concerné) ; tri serveur (`sort=`) au lieu du tri local. Depuis le 2026-11-06, genre, année, qualité, tri et total viennent du serveur (`GET /items`, `/items/facets`), page par page au défilement. Seule la recherche par titre lit encore l'index entier, `/items` n'ayant pas de recherche texte | F3 |
| **Recherche** | `/recherche?q=` | — | page de résultats sur `/search` : films, séries, épisodes et personnes quand le serveur les indexera. « Tous les résultats » de la bulle y mène, au lieu de `/films?q=` qui ignore les séries | F3 |
| Fiche | `/titre/:id` | S/D | versions multiples (sélecteur), pistes détaillées, chapitres réels quand le serveur les expose (`analysis` les lit déjà), bandes-annonces serveur quand `trailers` sera alimenté ; corriger la barre collante qui chevauche le logo au défilement | F3 |
| Lecteur | `/lecture/:id` | S/D | voir §5.1 | F4 |
| TV en direct | `/tv` | S/D | **Enregistrements** : nouvel onglet sur `/tv/recordings` | F6 |
| Musique | `/musique` | D | rien tant que le serveur n'a pas de musique (écran `NotYet` en mode serveur) | — |
| Ma bibliothèque | `/ma-bibliotheque` | D | rien tant que les envois ne sont pas décidés (ADR 0018) | — |
| Téléchargements | `/telechargements` | S/D | découper la page (968 lignes) en file, ajout, en-tête et réglages ; sélecteur de destination sur `accepts_downloads` (fait) | F5 |
| Ma liste | `/ma-liste` | S (navigateur) | `/me/list` et migration des entrées locales | F3 |
| Historique | `/historique` | S (déduit) | `/me/history` daté (une œuvre revue apparaît deux fois) ; « Effacer l'historique » réel (`DELETE /me/history`), en disant que la position et la marque « vu » restent ; pas de suppression ligne par ligne (le serveur ne la propose pas) | F3 |
| Compte | `/compte` | S/D | langue d'interface sur `me.locale` ; langues audio et sous-titres ordonnables et mode de sous-titres sur `/me/preferences` (§3.8) ; aperçu des sous-titres sur une scène dessinée au lieu de l'image de démo | F3 et F7 |
| Connexion, premier lancement, invitation | `/connexion`, `/invitation/:code` | S/D | chaînes externalisées ; écran d'appareil mémorisé déjà en place | F7 |
| Erreur | `errorElement` | — | voir §3.5 | F1 |
| 404 | `*` | S/D | scène dessinée au lieu de l'image de démo | F2 |

### 4.2 Gestion

| Page | Route | État | Travail prévu | Lot |
|---|---|---|---|---|
| Vue d'ensemble | `/admin` | S/D | une seule page depuis F8 : `overview.ts` donne la même forme, remplie par le serveur ou par la démo, et la démo ne montre que ce qu'un serveur donnerait ; activité du jour quand le serveur publiera des statistiques (pas avant) | F8 |
| Lectures en cours | `/admin/sessions` | S/D | lien vers la fiche, durée de la session, « Arrêter » si le serveur ajoute la route | F6 |
| Bibliothèques | `/admin/bibliotheques` | S/D | carte : nombre de titres à identifier relié à la nouvelle page ; détail d'un scan (fichiers ajoutés, déplacés, disparus) quand le résultat du job l'expose | F6 |
| **À identifier** | `/admin/identifier` | — | file `GET /admin/catalog/review` : pour chaque œuvre, ses candidats (titre, année, score) ; « Choisir », « Chercher autrement », « Laisser tel quel » ; `POST /admin/items/{id}/match`. Le tableau de bord y renvoie | F6 |
| **Corriger une fiche** | panneau depuis la fiche (admin) | — | `PATCH /admin/items/{id}` : titre, année, synopsis, verrouillage des champs corrigés (le serveur les protège déjà de l'écrasement) | F6 |
| Tâches | `/admin/taches` | S/D | **détail d'une tâche** (panneau) : tentatives (`/jobs/{id}/attempts`), erreurs, durées, relance | F6 |
| Utilisateurs | `/admin/utilisateurs` | S/D | primitives (Switch, Select) ; texte d'aide sur le quota | F2 |
| Serveur | `/admin/serveur` | S/D | la TV en direct quitte cette page pour un module (comme Mega-Debrid) quand le serveur déclarera `livetv.freebox` comme module ; l'accélération matérielle s'affichera quand le serveur la testera | F6 |
| Modules | `/admin/modules` | S/D | primitives ; guide d'activation déjà en place | F2 |
| Recherche de la gestion | bulle | S/D (fuite) | `adminIndex` construit depuis le cache serveur (bibliothèques, comptes, tâches) au lieu de `data/mock` | F1 |

---

## 5. Composants : ergonomie

Défauts relevés pendant les essais du 2026-11-05 et du 2026-11-06, avec la correction prévue.

### 5.1 Lecteur

| Défaut | Correction | Lot |
|---|---|---|
| Aperçu du curseur : recadrage de l'image du titre présenté comme l'image du moment | sur un vrai fichier, afficher seulement l'heure et le chapitre tant que le serveur ne produit pas de vignettes (trickplay) | F4 |
| Pas de chapitres réels (une seule plage) | chapitres de l'analyse (`ffprobe` les lit) dès que l'API les expose | F4 |
| « Passer l'intro » et générique de fin désactivés en mode serveur | marqueurs d'intro et de générique quand le serveur les détecte ; d'ici là, rien | — |
| Épisode suivant : seulement à la fin réelle du fichier | compte à rebours de 10 s sur l'écran de fin (pas sur le générique, inconnu) | F4 |
| `PlayerPage.tsx` : 666 lignes, deux horloges (démo et vidéo) dans le même composant | séparer la vue (`PlayerView`) du moteur (`useServerPlayback` / moteur de démo) derrière la même interface `Engine` | F4 |
| Aucun retour visuel pendant un saut hors de la partie produite | spinner sur la vignette du curseur, position cible affichée | F4 |
| Raccourcis non documentés | panneau `?` listant les raccourcis | F4 |
| Panneaux (pistes, qualité, infos) : pas de piège à focus | `SidePanel` (§3.7) | F2 |

### 5.2 Navigation et recherche

| Défaut | Correction | Lot |
|---|---|---|
| Bulle de recherche : vignette vide sans image | scène dessinée du titre | F3 |
| « Tous les résultats » mène à `/films?q=` (séries ignorées) | page `/recherche` | F3 |
| Barre latérale : badges calculés par `useAdminSignals` (5 requêtes toutes les 15 s) | lecture de la couche de données (§3.3), aucune requête propre | F1 |

### 5.3 Cartes et grilles

| Défaut | Correction | Lot |
|---|---|---|
| `PosterCard` : liens de genre et de qualité toujours vers `/films`, même pour une série | lien selon le type de l'œuvre | F3 |
| Filtres 4K et HDR affichés quand aucun titre ne les porte | masqués s'ils ne réduisent rien | F3 |
| Grilles sans squelette (page vide, puis cascade) | `Skeleton` aux dimensions des cartes | F3 |
| Fiche : barre collante qui chevauche le logo au défilement | décalage sous la zone du logo, apparition après le héros | F3 |

### 5.4 Gestion

| Défaut | Correction | Lot |
|---|---|---|
| Assistant de bibliothèque : affiches de démo sur les tuiles Films et Séries | scènes dessinées par type (`artFor('kind-movies')`) | F1 |
| Panneau des modules et modale d'activation : deux gestionnaires d'Échap | pile de dialogues (`Dialog`) | F2 |
| Bibliothèques : chemins longs tronqués sans moyen de les copier | bouton « Copier le chemin » | F6 |
| Tâches : 191 tâches automatiques dans la liste, filtrées côté client | filtre côté serveur (`type`, `state`) et pagination par curseur | F6 |
| Téléchargements : page de 968 lignes | découpage (§4.1) | F5 |

---

## 6. Lots de travail

Chaque lot est livrable seul, se termine par `npm run build`, `npm run lint` (et les tests dès F1) et une vérification visuelle en 1920×1080, puis donne lieu à un commit propre.

| Lot | Contenu | Critères d'acceptation | Taille | Dépend de |
|---|---|---|---|---|
| **F1 — Socle** | `api/` (types générés, `errors.ts`) ; couche de données maison avec ses tests, flux d'événements unique (§3.3) ; `errorElement` et titres de page ; garde `/admin` ; Vitest installé avec les premiers tests (`errors`, `parseVtt`, conversions) ; fuites de démo restantes fermées (recherche de la gestion, assistant, aperçu du compte, 404) ; README web à jour | contrôle de dérive des types vert ; une exception dans une page n'efface plus l'application ; aucune requête en double (vérifié dans l'onglet réseau) ; aucun import de `data/` depuis la coquille | M | D1, D4 |
| **F2 — Système de design** | jetons complétés (§3.7) ; `design/primitives` (Switch, Button, Dialog, SidePanel, Segmented, Field, Select, EmptyState, Toast, Skeleton) avec tests de focus ; `motion.css` ; `lint:css` ; remplacement dans la gestion (Modules, Utilisateurs, Bibliothèques, Téléchargements) ; DESIGN.md | `lint:css` ne signale plus rien dans les dossiers migrés ; plus aucune copie de `.switch` ni de boutons ; focus piégé et rendu dans toutes les modales (test) | L | F1 |
| **F3 — Catalogue et « moi »** | sources `CatalogSource` et `MeSource` (§3.4) ; `/me/list` (avec migration du navigateur), `/me/history`, `/me/continue` ; `/me/preferences` dès qu'il existe ; page Recherche ; pagination et virtualisation ; corrections des §5.2 et §5.3 | 5 000 œuvres de test : la page Films s'ouvre en moins d'une seconde sur la machine de référence, défilement fluide ; Ma liste suit le compte d'un navigateur à l'autre ; reprise d'un épisode depuis l'accueil | L | F1 (routes `/me` servies depuis le 2026-11-06) |
| **F4 — Lecteur** | séparation vue et moteur ; aperçu honnête du curseur ; écran de fin et épisode suivant ; panneau des raccourcis ; chapitres dès l'API ; tests e2e de lecture (direct, remux, transcodage, saut, sous-titres, reprise) | scénarios e2e verts sur le corpus ; aucun aperçu inventé ; `PlayerPage` sous 250 lignes | M | F1, F2 |
| **F5 — Téléchargements** | découpage de la page ; `DownloadsSource` ; messages d'erreur via `errors.ts` | page sous 300 lignes par fichier ; parcours e2e (lien direct, refus, destination fermée) | M | F1, F2 |
| **F6 — Gestion avancée** | `AdminSource` et fusion des pages doublées de la gestion (Vue d'ensemble, Serveur, Lectures) ; À identifier ; Corriger une fiche ; détail d'une tâche ; enregistrements TV ; filtres serveur des tâches ; « Copier le chemin » | une œuvre ambiguë du corpus est identifiée depuis l'interface et sort de la file ; une correction manuelle survit à un nouveau scan | L | F2 ; routes déjà servies |
| **F7 — Langues** | toutes les chaînes dans `i18n/fr.ts` ; `en.ts` complet ; formateurs uniques ; résolution de la langue (§3.8) ; préférences de langue du compte (interface, audio, sous-titres) de bout en bout ; choix des pistes par codes de langue dans le lecteur ; langue par défaut du serveur | aucune chaîne française en dur hors `i18n/` (contrôle automatique) ; deux comptes du même serveur, l'un en français et l'autre en anglais, voient chacun leur langue sans rien changer à l'autre ; un compte qui préfère l'audio japonais et les sous-titres français obtient ces pistes dès le lancement sur un fichier qui les contient | L | F2 (les primitives d'abord) ; `/me/preferences` et langue par défaut du serveur (D3 bis) |
| **F8 — Build sans démo et budgets** | `VITE_DEMO` ; exclusion de `data/`, `sources/demo` et `public/media` en production ; budgets de taille en CI ; évaluation de `hls.light` | le build de production ne contient aucun fichier de `public/media` ni aucune chaîne de `data/mock` ; JS initial ≤ 120 kB gzip | S | F3 (sources en place) |

Ordre recommandé : **F1 → F2 → F3 → F4**, puis F5, F6 et F7 dans l'ordre que tu choisis, et **F8 en dernier** (il suppose que plus aucune page ne lit `data/` directement). F7 peut avancer en parallèle de F3 à F6 : chaque lot externalise ce qu'il touche.

---

## 7. Décisions à prendre

| # | Décision | Recommandation | Pourquoi |
|---|---|---|---|
| D1 | Générer les types depuis `openapi.yaml` (`openapi-typescript`, dépendance de dev) | **oui** | neuf fichiers de types écrits à la main divergent sans que la compilation le voie ; le serveur applique déjà la même discipline (sqlc) |
| D2 | Cache de données | **Tranché le 2026-11-06 : couche maison** (§3.3) | appliquer directement les événements que le serveur pousse, servir démo et serveur par les mêmes ressources, vider le cache au changement de compte ; aucune dépendance |
| D3 | Outil de traduction (la traduction elle-même est acquise : chaque compte choisit sa langue, §3.8) | **aucune dépendance** (`Intl` + dictionnaires typés), Lingui si une traduction externe l'impose | une clé manquante dans une langue livrée doit casser la compilation ; `Intl` couvre pluriels, dates, nombres et noms de langues |
| D3 bis | Demander au serveur : `GET/PUT /me/preferences`, et une langue par défaut du serveur (réglage admin, exposée par `/server/info`) | **oui** | sans eux, les préférences ne suivent pas le compte et l'écran de connexion ne connaît pas la langue du serveur ; les messages serveur n'ont pas besoin d'être traduits côté serveur : le web traduit leurs codes |
| D3 ter | Normaliser côté serveur la langue des pistes (BCP 47 ou 639-1) | facultatif | le web normalise de toute façon (`normLanguage`) ; une normalisation serveur simplifierait les autres clients (natifs) |
| D4 | Outils de test : Vitest, Testing Library, Playwright, axe-core (dev) | **oui** | aucun test web aujourd'hui ; Playwright est déjà envisagé dans `docs/testing/strategy.md` |
| D5 | Demander au serveur des tailles d'images (`/artwork/{id}?w=`) | **oui** | une seule taille servie : affiches lourdes dans les grilles, floues en 4K |
| D5 bis | Demander au serveur des événements complets pour `libraries`, et les sujets `sessions` et `catalog` | **livré** (`deb255d`) | des compteurs justes sans relecture ; suppression des derniers sondages périodiques (Lectures en cours, catalogue après un scan) |
| D6 | Démo en production (vitrine publique) ou démo réservée au développement | **développement seulement**, sauf projet de vitrine | `PRODUCT.md` interdit de livrer les visuels de démo ; la démo rend aussi le bundle plus lourd |

---

## 8. Règles de contribution front

À vérifier avant chaque commit touchant `web/` :

1. **Données** : aucune URL d'API dans un composant ; aucun import de `data/` hors de `sources/demo` (dès F1).
2. **Honnêteté** : sur un vrai serveur, rien n'est affiché qui ne vienne du serveur ; une absence est dite.
3. **Erreurs** : tout code d'erreur affiché passe par `api/errors.ts` ; jamais de texte serveur brut, jamais de chemin pour un non-administrateur.
4. **Design** : valeurs visuelles par jetons ; primitives de `design/` plutôt qu'une copie locale ; `lint:css` propre.
5. **Accessibilité** : libellé sur chaque contrôle, modales par `Dialog`, `prefers-reduced-motion` respecté.
6. **Langue** : chaînes dans `i18n/` (dès qu'un fichier est touché après F2).
7. **Vérification** : build, lint, tests ; capture en 1920×1080 des écrans modifiés, en mode serveur avec des données réelles, puis données de test supprimées.
8. **Taille** : un composant au-delà de 400 lignes ou une feuille au-delà de 800 lignes se découpe avant d'ajouter une fonction.

---

## Annexe A. Mesures

Commandes lancées depuis `web/src`, sauf mention contraire.

| Mesure | Commande |
|---|---|
| Lignes de code | `find . -name "*.ts*" \| xargs wc -l` |
| Imports de la démo | `grep -rln "data/mock\|data/titles\|data/music\|data/tv\|data/history\|lib/household" --include=*.ts --include=*.tsx .` |
| Copies de l'interrupteur | `grep -rln "^\.switch {" --include=*.css .` |
| Animations recopiées | `grep -rhoE "@keyframes [a-z-]+" --include=*.css . \| sort \| uniq -c` |
| Couleurs brutes | `grep -rhoE "#[0-9a-fA-F]{3,8}\b" --include=*.module.css . \| wc -l` |
| Courbes d'animation | `grep -rho "cubic-bezier([^)]*)" --include=*.css . \| sort \| uniq -c` |
| Bundle | `npx vite build` (depuis `web/`) |
| Routes servies | `grep -rhoE 'HandleFunc\("[A-Z]+ /api/v1/[^"]+' server/internal/transport/httpapi/*.go` (depuis la racine) |
