# Banc : pilote SQLite pur Go ou cgo

Ce banc répond à la question ouverte de l'ADR 0019 : quel est le coût du pilote pur Go `modernc.org/sqlite` (sans cgo) face au pilote cgo `mattn/go-sqlite3` ?

Il s'agit d'un module Go séparé, qui ne fait pas partie du produit et n'ajoute aucune dépendance à `server/`.

## Reproduire

Depuis ce dossier, il faut un compilateur C pour le pilote cgo. Le plus simple est le conteneur Go officiel :

```bash
docker run --rm -v "$PWD:/b" -w /b -e CGO_ENABLED=1 golang:1.27 go test -run x -bench . -benchtime 2s -count 3 -benchmem
```

Les deux pilotes utilisent les mêmes réglages que le serveur : WAL, `synchronous=NORMAL`, clés étrangères, `busy_timeout`, `BEGIN IMMEDIATE`. Ils travaillent sur une table `STRICT` de 100 000 lignes de progression de lecture (20 comptes).

## Résultats du 2026-11-05

Conditions : AMD Ryzen 7 5700G (16 fils), Docker Desktop sous Windows (WSL2), système de fichiers du conteneur. `modernc.org/sqlite` v1.61.1 (SQLite 3.54.1) contre `mattn/go-sqlite3` v1.14.53. Chaque valeur est la médiane de 3 exécutions.

**Ce n'est pas la machine de référence** : ces chiffres servent à comparer les deux pilotes entre eux, pas à fixer des objectifs.

| Scénario | Pur Go (modernc) | cgo (mattn) | Écart |
|---|---|---|---|
| Une mise à jour de progression par transaction | 55 µs | 64 µs (48 à 72, bruité) | équivalent : le coût est dominé par l'écriture du WAL |
| Insertion par lots de 1 000 (par ligne) | 5,3 µs | 4,0 µs | pur Go environ 30 % plus lent |
| Lecture par clé, 8 lecteurs parallèles | 6,0 µs | 5,0 µs | pur Go environ 20 % plus lent |
| Lecture de 5 000 lignes triées (sans index de tri) | 12,0 ms | 7,9 ms | pur Go environ 50 % plus lent |

## Conclusion

- Sur ce qui compte le plus pour l'écrivain unique, c'est-à-dire le coût d'une transaction d'écriture validée, les deux pilotes sont équivalents.
- Sur le travail purement CPU dans le moteur SQLite (gros parcours, tris), le pilote pur Go est de 20 à 50 % plus lent. En absolu, cela reste de l'ordre de la microseconde par ligne. À titre d'exemple, un scan qui découvre 100 000 fichiers en lots de 1 000 passerait environ 0,5 s en écritures SQLite, contre 0,4 s avec cgo.
- **Décision** : on garde `modernc.org/sqlite`. Il permet un binaire statique sans cgo, une compilation croisée triviale vers ARM64 et une image Docker `distroless/static`.
- On réévaluera si un profil (`pprof`) sur la machine de référence montre que le CPU passé dans SQLite limite une opération visible par l'utilisateur. La bascule reste confinée à `internal/sqlitedb`, car tout passe par `database/sql`.
