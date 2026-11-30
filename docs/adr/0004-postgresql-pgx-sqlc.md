# ADR 0004 — PostgreSQL, pgx et sqlc

- **Statut** : **Remplacé par l'[ADR 0019](0019-sqlite-embarque.md)** (SQLite embarqué), le 2026-11-05. Conservé pour l'historique.
- **Statut initial** : Proposé
- **Date** : 2026-11-05

## Contexte

PostgreSQL est la source de vérité (décision du brief). Il reste à choisir la version minimale, le pilote et la façon d'écrire les requêtes.

## Décision

- **PostgreSQL 18 minimum.** PostgreSQL 19 était en RC1 le 15 octobre 2026 et sa sortie finale n'a pas été confirmée lors de la vérification. Il sera ajouté à la matrice CI dès sa disponibilité générale. On choisit la version 18 pour `uuidv7()` natif, les E/S asynchrones et parce que c'est la version stable la plus récente.
- **`github.com/jackc/pgx/v5` ≥ 5.9.2**, avec `pgxpool`. La version 5.9.2 corrige la CVE-2026-41889 (injection SQL via le protocole simple). Le protocole simple n'est pas utilisé.
- **`sqlc`** génère du Go typé à partir de fichiers `.sql` explicites (`server/queries/`). Les requêtes dynamiques, comme les filtres de catalogue, sont construites à la main avec des paramètres liés et ne concatènent jamais de valeurs.
- Les transactions sont ouvertes par la couche service, aux frontières métier, via un petit helper `WithTx(ctx, fn)`.
- Les adaptateurs PostgreSQL vivent dans `internal/<domaine>/postgres` ou `internal/repository`, jamais dans le code métier.

## Alternatives

- **ORM (GORM, ent)** : il masque les transactions et les plans d'exécution, ce que le brief exclut.
- **`database/sql` + `lib/pq`** : `lib/pq` n'est qu'en maintenance, et on perdrait les types PostgreSQL natifs ainsi que `COPY` et `LISTEN`.
- **`sqlx`** : moins sûr que `sqlc`, car les erreurs n'apparaissent qu'à l'exécution.

## Conséquences

- (+) Les erreurs SQL sont détectées à la génération, et les requêtes restent lisibles et analysables avec `EXPLAIN`.
- (−) `sqlc` ajoute une étape de génération en CI, et le code généré est versionné.

## Risques

`sqlc` peut ne pas reconnaître une syntaxe récente de PostgreSQL. Dans ce cas, on écrit la requête à la main avec pgx.

## Sources (2026-11-05)

- <https://www.postgresql.org/about/news/postgresql-19-beta-1-released-3313/> ; page d'accueil postgresql.org (RC1 du 15 octobre 2026) ;
- <https://ubuntu.com/security/CVE-2026-41889> ; <https://tracker.debian.org/pkg/golang-github-jackc-pgx-v5> (5.10.0 en amont) ;
- <https://docs.sqlc.dev/>.

La dernière version de `sqlc` n'a pas pu être confirmée : à vérifier lors de l'ajout de la dépendance.
