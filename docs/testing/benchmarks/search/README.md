# Recherche FTS5 sur 50 000 œuvres (ADR 0015)

Mesure du 2026-11-05, lot 2f.

- **Test** : `TestSearchLatency50k` dans `server/internal/catalog/sqlstore`. Il est désactivé par défaut ; pour le lancer : `PROTOFLIX_BENCH=1 go test -run TestSearchLatency50k -v ./internal/catalog/sqlstore`.
- **Données** : une bibliothèque de 50 000 films. Chaque titre est fait de deux mots courants tirés au hasard parmi 24, plus un numéro. Chaque film a un genre et une classification aléatoires, et un fichier présent.
- **Requêtes** : 10 requêtes répétées 20 fois, soit 200 recherches. On y trouve des mots très fréquents (« dune » correspond à environ 4 000 œuvres), deux mots, des fragments (« lumi », « voyag »), un mot absent, un genre et une phrase. Une requête sur deux est faite par un compte enfant limité à 12 ans : le filtre d'âge s'applique dans la requête.
- **Mesure** : temps de `catalog.Service.Search` pour 50 résultats, **fiches résumées comprises** (disponibilité, badges, images).

| Machine | Insertion | P50 | P95 | Max |
|---|---|---|---|---|
| Poste de développement Windows 11 (machine de référence non encore choisie) | 15,6 s | 13,9 ms | 102,7 ms | 144,1 ms |

## Lecture

- Le P95 vient des mots très fréquents et des fragments courts, qui renvoient des milliers d'œuvres. Elles sont toutes classées (bm25), puis filtrées par droits avant la coupe à 50. Un vrai catalogue a des titres bien plus variés que ce corpus volontairement répétitif.
- Le seuil d'acceptation de l'ADR 0015 sera fixé quand la machine de référence sera choisie (décision ouverte, `risks.md`).
- **Pistes si besoin** : borner le nombre de candidats d'un fragment avant le tri, ou exiger au moins 4 caractères pour la recherche par fragment.

## Filtres du catalogue

Même test et mêmes 50 000 films, chacun avec une piste vidéo. Médianes sur 10 appels, sur le poste de développement.

| Appel | Médiane |
|---|---|
| `GET /items`, première page de 50 avec son total | 473 ms |
| Sous un genre et une décennie, compte limité par âge | 51 ms |
| Sous une qualité (`hdr`) | 719 ms |
| `GET /items/facets` | 335 ms |

- Ces temps sont ceux d'un très gros catalogue : ils décroissent avec le nombre d'œuvres.
- Le total n'est calculé que sur la première page, pour ne pas alourdir le parcours des pages suivantes.
- **Piste si besoin** : garder par œuvre le nombre de fichiers présents et ses qualités, au prix d'une mise à jour à chaque scan.
