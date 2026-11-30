# ADR 0015 — Recherche

- **Statut** : Accepté (lot 2f, 2026-11-05). Révisé le 2026-11-05 pour SQLite (ADR 0019).
- **Date** : 2026-11-05

## Décision

- **SQLite FTS5**, intégré au pilote `modernc.org/sqlite` (à vérifier au lot 1b).
- Une table virtuelle `search_fts` est **alimentée par l'application**, pas par des triggers, pour garder la logique visible. Elle couvre le titre, le titre original, les titres localisés, les personnes et les genres, avec le tokenizer `unicode61 remove_diacritics 2` : accents et casse ignorés. Pas de racinisation par langue en V1, car les bibliothèques mélangent les langues.
- Une deuxième table FTS5 utilise le tokenizer `trigram` sur les titres normalisés, pour les recherches partielles et la tolérance aux fautes de frappe.
- **Les droits sont filtrés dans la requête** par jointure sur les bibliothèques visibles et la limite d'âge, jamais après coup.
- Le classement est stable : `bm25`, puis titre, puis identifiant, ce qui permet une pagination déterministe.

## Mise en œuvre (lot 2f)

- La table `search_words` (unicode61, accents retirés) indexe le titre, le titre original et les genres. La table `search_trigrams` (trigram, accents retirés) indexe les titres pour chercher des fragments. Les deux sont alimentées à chaque recalcul des métadonnées affichées d'une œuvre de premier niveau, et la migration a rempli l'existant.
- **Requête** : tous les mots doivent figurer, le dernier sert de préfixe. Chaque mot est mis entre guillemets : aucun opérateur FTS5 ne peut être injecté. Les résultats par mots (bm25, le titre compte le plus) passent avant les résultats par fragment (3 caractères au moins).
- **Droits** : bibliothèques visibles, limite d'âge et existence d'un fichier vivant, appliqués dans la requête.
- Les **personnes** ne sont pas encore indexées (pas de table `people`).
- Les requêtes FTS5 sont écrites à la main (`catalog/sqlstore/search.go`), car sqlc ne comprend pas `MATCH`.
- Mesure sur 50 000 œuvres : `docs/testing/benchmarks/search/README.md`.

## Alternatives

- Meilisearch ou OpenSearch : voir les critères d'entrée de l'ADR 0013.

## Critères d'acceptation

Sur une bibliothèque synthétique de 50 000 œuvres, le P95 doit rester sous un seuil fixé une fois la machine de référence choisie. À mesurer en phase 2.

## Sources

<https://sqlite.org/fts5.html> (tokenizers `unicode61` et `trigram`, fonction `bm25`).
