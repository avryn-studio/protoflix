# ADR 0007 — API REST, OpenAPI et temps réel

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

Plusieurs clients indépendants (web, puis mobile et TV) partagent un contrat. L'interface d'administration affiche des données vivantes : sessions de lecture, progression des scans, jobs.

## Décision

- **REST JSON sous `/api/v1`.** Une rupture de compatibilité impose `/api/v2`. Les ajouts compatibles (nouveaux champs optionnels, nouveaux endpoints) restent en v1, et les clients doivent ignorer les champs inconnus.
- **Contrat : `api/openapi.yaml` en OpenAPI 3.1.** Il est écrit à la main et constitue la source de vérité.
  - Côté serveur, les handlers sont écrits à la main, et des tests de contrat valident les réponses réelles contre le schéma (bibliothèque de validation à choisir parmi celles qui gèrent la 3.1, à évaluer au moment de l'implémentation).
  - Côté web, les types TypeScript sont générés à partir du contrat (outil à choisir, par exemple `openapi-typescript`).
- **OpenAPI 3.2** est sortie en septembre 2025, mais sa prise en charge par les outils reste inégale en novembre 2026. On restera en 3.1 jusqu'à ce que les générateurs et validateurs choisis prennent en charge la 3.2.
- **Erreurs** : format `application/problem+json` (RFC 9457) étendu avec un `code` stable et un `correlation_id`.
- **Pagination** par curseur opaque (`?cursor=&limit=`). L'offset est interdit sur les collections volumineuses.
- **Dates** en RFC 3339 UTC. **Durées** en millisecondes entières (`duration_ms`).
- **Idempotence** : en-tête `Idempotency-Key` sur les commandes réessayables (création de session de lecture, lancement d'un scan).
- **Temps réel** : **SSE** (`GET /api/v1/events`, filtré selon les droits) pour la progression des scans et des jobs, l'état des sessions côté administration et les invalidations de catalogue. Les commandes des clients restent des requêtes REST. **Pas de WebSocket en V1** : aucun besoin bidirectionnel avéré.

## Alternatives

- **Génération serveur (`oapi-codegen`)** : sa prise en charge de la 3.1 est historiquement en retard. À réévaluer, car cela réduirait le code manuel.
- **GraphQL, gRPC** : non justifiés, et ils compliquent le cache HTTP et les clients TV.

## Conséquences

- (+) Le contrat est lisible et revu indépendamment du code ; les tests de contrat empêchent toute dérive.
- (−) Le schéma et les handlers doivent être maintenus en parallèle. Les tests de contrat sont obligatoires en CI.

## Sources (2026-11-05)

- <https://spec.openapis.org/oas/> ; <https://swagger.io/blog/swagger-launches-support-for-openapi-3-2-0/> (avril 2026) ; <https://www.speakeasy.com/openapi/release-notes> ;
- RFC 9457 (Problem Details).
