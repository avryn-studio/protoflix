# ProtoFlix

Serveur multimédia propriétaire et auto-hébergé, avec ses clients, pour un usage personnel et non commercial. Vision produit : [`PRODUCT.md`](PRODUCT.md). Brief d'architecture : [`PROMPT_ARCHITECTURE_BACKEND_MEDIA_PLATFORM.md`](PROMPT_ARCHITECTURE_BACKEND_MEDIA_PLATFORM.md).

## État (2026-11-05)

| Partie | État |
|---|---|
| Client web (`web/`) | Design avancé, sur données factices |
| Architecture (`docs/`) | Dossier de cadrage, première version : 18 ADR, contrat OpenAPI préliminaire |
| Serveur (`server/`) | **Squelette uniquement** : configuration, cycle de vie, `/livez`, `/readyz`, `/api/v1/server/info` |
| Lecture, transcodage, catalogue, comptes | Planifiés, non implémentés |

Aucune capacité média (codec, HDR, accélération matérielle) n'est déclarée prise en charge à ce stade.

## Organisation

```text
api/openapi.yaml   contrat d'API partagé par le serveur et tous les clients
server/            backend Go (binaire unique « protoflix »)
web/               client web React
apps/              applications natives en Kotlin : core/ (partagé), tv/ (Android TV), mobile/ et mobile-android/ (ADR 0033)
deploy/            systemd, Docker Compose
docs/              architecture, ADR, API, média, sécurité, exploitation, tests
```

Point d'entrée de la documentation : [`docs/architecture/README.md`](docs/architecture/README.md).

## Démarrage local

Prérequis : Go 1.27, Node 22. FFmpeg n'est pas encore nécessaire. La base de données est un fichier SQLite embarqué (ADR 0019) : rien à installer.

```bash
cd server && go run ./cmd/protoflix serve
```

```bash
npm --prefix web run dev
```

Le serveur écoute sur `http://127.0.0.1:8096` et le client web sur `http://localhost:5173`.

## Licence

Propriétaire, texte à définir. Les visuels de `web/public/media/` proviennent de TMDB et servent **uniquement au développement local**.
