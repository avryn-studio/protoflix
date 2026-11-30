# ADR 0003 — Version de Go et routage HTTP

- **Statut** : Proposé
- **Date** : 2026-11-05 (vérifié avec la chaîne locale : `go1.27.0`)

## Contexte

Le brief demande d'évaluer `net/http` seul ou un routeur léger comme `chi`.

## Décision

- **Go 1.27**, en suivant les deux dernières versions majeures supportées par l'équipe Go.
- **`net/http.ServeMux` standard** : depuis Go 1.22, il gère les motifs méthode + chemin (`GET /api/v1/items/{id}`) et `r.PathValue`. Les middlewares sont de simples fonctions `func(http.Handler) http.Handler`.
- Les entrées et sorties JSON passent par `encoding/json`. `encoding/json/v2` sera réévalué dès qu'il ne sera plus expérimental.

## Alternatives

- **`chi` v5** : il apporte surtout des groupes de routes et des middlewares prêts à l'emploi, que quelques fonctions remplacent.
- **Echo, Gin, Fiber** : ce sont des frameworks complets. Fiber n'utilise même pas `net/http`. Ils ne sont pas justifiés ici.

## Raisons

Aucune dépendance de routage, une API stable garantie par la compatibilité Go 1, et une compatibilité directe avec `httptest` et `http.ServeContent` (requêtes Range).

## Conséquences

- (+) Moins de dépendances à auditer.
- (−) Le regroupement et le montage de sous-routeurs sont écrits à la main, en une centaine de lignes au plus.

## Risques

Aucun bloquant. Le passage à `chi` resterait mécanique, car celui-ci est compatible avec `net/http`.

## Sources

<https://pkg.go.dev/net/http#ServeMux> et notes de version de Go 1.22.
