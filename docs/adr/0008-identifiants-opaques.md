# ADR 0008 — Identifiants

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

`PRODUCT.md` impose des identifiants opaques. Les identifiants ne doivent pas révéler de chemin, de volume ni d'ordre exploitable.

## Décision

- Les clés primaires sont des **UUIDv7** générés en Go et stockés en `BLOB` de 16 octets dans SQLite (ADR 0019) : triables dans le temps et avec une bonne localité d'index.
- À l'API, ils sont exposés sous la forme **`<préfixe>_<26 caractères base32 Crockford>`**, par exemple `itm_01JD8X…`. Préfixes : `acc`, `inv`, `dev`, `lib`, `src`, `itm`, `edn`, `ver`, `fil`, `trk`, `ses`, `job`, `art`, `col`.
- Le préfixe est **vérifié** au décodage : un `job_…` passé à la place d'un `itm_…` donne une erreur 404, pas une confusion d'objet.
- Aucun identifiant séquentiel n'est exposé.

## Alternatives

- **UUID brut** : correct, mais non typé et peu lisible dans les journaux.
- **Entiers séquentiels** : ils fuient le volume de la bibliothèque et facilitent l'énumération (OWASP API1).

## Conséquences

L'horodatage contenu dans un UUIDv7 révèle la date de création de l'objet. C'est acceptable ici : la date d'ajout est déjà affichée dans le produit.

## Sources

RFC 9562 (UUIDv7).
