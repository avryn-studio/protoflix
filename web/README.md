# ProtoFlix — Web

Client web de ProtoFlix : interface spectateur et espace de gestion du serveur. L'architecture, son état et la suite des travaux sont décrits dans [`docs/architecture/frontend.md`](../docs/architecture/frontend.md).

## Démarrage

```bash
npm install
npm run dev        # http://localhost:5173 ; l'API est relayée vers le serveur Go (port 8096)
npm run build      # vérification des types + build de production
npm run lint
npm test           # tests unitaires (Vitest)
npm run api:types  # régénère src/api/schema.d.ts depuis api/openapi.yaml
npm run api:check  # échoue si src/api/schema.d.ts ne correspond plus au contrat
npm run lint:css   # cliquet de dette CSS : aucune valeur en dur de plus (DESIGN.md)
npm run e2e        # lecture de bout en bout : vrai serveur, vrais fichiers, Chrome (voir plus bas)
```

Sans serveur, le client tourne sur ses données de démonstration. Avec un serveur et une session ouverte, il n'affiche que ce que le serveur renvoie.

## Tests de bout en bout

`npm run e2e` lance Playwright (`e2e/*.e2e.ts`) contre le vrai serveur :

- le serveur est compilé (`go build`) et démarré sur le port 8098 avec un dossier de données jetable, supprimé à la fin ; Vite tourne sur 5174. Le serveur de développement (8096) n'est pas touché ;
- les films d'essai sont générés par FFmpeg à partir de sources synthétiques (`e2e/media.ts`) dans `e2e/.media/`, gardés d'une exécution à l'autre ;
- le navigateur est Google Chrome installé sur la machine (`E2E_CHANNEL=msedge` pour Edge) : le Chromium de Playwright ne décode ni le H.264 ni l'AAC.

`E2E_SERVER_BIN` donne un binaire déjà construit au lieu de compiler l'arbre de travail. Il faut Go et FFmpeg : `PROTOFLIX_FFMPEG_PATH` et `PROTOFLIX_FFPROBE_PATH`, sinon `ffmpeg` et `ffprobe` dans le PATH. Scénarios : lecture directe, remux, transcodage, saut, sous-titres texte, reprise ; téléchargements (ajout d'un lien direct, refus d'une adresse locale, bibliothèques fermées aux téléchargements).

## Stack

React 19 · Vite · TypeScript 7 · React Router 7 · CSS Modules · lucide-react · hls.js (chargé par le lecteur et la TV) · police Geist. Tests : Vitest.

Les types de l'API sont générés par `openapi-typescript` depuis le contrat. Il s'appuie sur l'API JavaScript de TypeScript 5, absente de TypeScript 7 : le script le lance dans son propre environnement `npx`, aux versions figées.

## Organisation

```text
src/
  api/
    schema.d.ts          # GÉNÉRÉ depuis api/openapi.yaml : ne pas éditer
    errors.ts            # codes d'erreur et raisons de plan → texte pour une personne
    store.ts             # couche de données : ressources, cache, flux d'événements unique
    resources/           # ressources déclarées (gestion…)
  components/            # coquille (barre latérale, recherche…), médias, interface de base
  features/              # une page par dossier (home, browse, title, player, admin…)
  lib/                   # accès serveur par domaine, session, utilitaires
  data/                  # données de démonstration (mode sans serveur)
  styles/tokens.css      # jetons de design
```

### Données

Une donnée du serveur se déclare une fois comme **ressource** (`api/store.ts`, `resource({ name, fetch, fresh, events, poll })`), puis se lit avec `useResource(...)`. Ce qu'apporte la couche :

- **Partage** : deux écrans qui lisent la même donnée ne font qu'une requête.
- **Mise à jour** : un seul flux d'événements serveur pour l'application. Un événement porteur d'une vue complète l'applique au cache ; un événement partiel ne fusionne que les champs déclarés ; un simple signal provoque une relecture.
- **Reprise** : rattrapage après coupure (`Last-Event-ID`, `resync`), et relecture périodique tant que le flux est coupé.
- **Changement de compte** : le cache est vidé.

En développement, `?debug` dans l'adresse expose `window.__protoflixData` (entrées, lecteurs, âge, état du flux).

### Erreurs

Tout refus du serveur s'affiche par `describeError(e, contexte)` ou `errorText(e, contexte)` (`api/errors.ts`). Le texte brut du serveur n'est jamais affiché.

## Images de démonstration

`public/media/` contient des visuels récupérés sur TMDB et convertis en WebP, pour la démo seulement :

| Usage | Tailles générées |
|---|---|
| Fond du bandeau | 1920 / 3840 px (sources 4K) |
| Vignette « Reprendre » | 800 / 1600 px |
| Logo-titre | 760 / 1520 px |
| Affiche | 400 / 800 px |

Pour régénérer ou ajouter des titres, éditer la liste dans le script, puis :

```bash
node scripts/fetch-demo-media.mjs <dossier-temporaire-hors-dépôt>
```

Ces images appartiennent à leurs ayants droit et servent **uniquement au développement local**. Elles ne doivent pas être distribuées avec le produit (`PRODUCT.md`) ; leur exclusion du build de production est prévue au lot F8.

Sur un vrai serveur, les images viennent de `/api/v1/artwork/{id}`. Un titre sans image a une scène dessinée qui lui est propre (`artFor`).
