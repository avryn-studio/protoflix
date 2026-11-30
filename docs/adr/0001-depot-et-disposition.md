# ADR 0001 — Disposition du dépôt

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

Le dépôt contient déjà le client web (`web/`, React 19 + Vite) en évolution active, la maquette et `PRODUCT.md`. Le brief (§3.3) suggère `cmd/` et `internal/` à la racine. Plusieurs clients (web, puis mobile et TV natifs) partageront un même contrat d'API.

## Décision

```text
api/            contrat OpenAPI partagé par le serveur et tous les clients
server/         module Go (cmd/, internal/, migrations/, queries/, testdata/)
web/            client web (inchangé)
deploy/         systemd, Docker Compose
docs/           architecture, ADR, API, média, sécurité, exploitation, tests
```

## Alternatives

1. **Module Go à la racine** (comme le suggère le brief) : `go ./...` parcourrait aussi `web/node_modules`, et l'outillage Node et Go se mélangerait à la racine.
2. **Dépôts séparés** : le contrat se désynchronise facilement entre serveur et clients, et on perd les changements atomiques API + client.

## Raisons

- Le contrat `api/` reste à la racine, il n'appartient ni au serveur ni au web : c'est le principe « un contrat, plusieurs clients ».
- `server/` isole l'outillage Go et le cache de build.
- Aucun déplacement de `web/`, donc aucun impact sur le travail de design en cours.

## Conséquences

- (+) La CI peut filtrer par chemin (`server/**`, `web/**`, `api/**`).
- (−) Les commandes Go se lancent depuis `server/`.

## Risques

Faibles, car une réorganisation reste peu coûteuse tant que le code est petit.

## Sources

Brief §3.3 et `PRODUCT.md`.
