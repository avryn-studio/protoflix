# ADR 0012 — Observabilité

- **Statut** : Accepté (implémenté au lot 1c, 2026-11-05)
- **Date** : 2026-11-05

## Décision

- **Logs** : `log/slog`, en JSON par défaut et en texte en développement. Chaque requête et chaque job portent un `correlation_id`, ainsi que `trace_id` et `span_id` quand les traces sont actives. Les secrets, jetons et chemins sont masqués : les chemins ne figurent que dans les logs de niveau administrateur.
- **Traces et métriques** : SDK OpenTelemetry Go. Les métriques sont exposées au format Prometheus sur `/metrics`, servi sur une adresse d’écoute d’administration séparée (`PROTOFLIX_ADMIN_ADDR`, désactivée par défaut).
- **Export OTLP désactivé par défaut**, conformément à la règle « pas de télémétrie externe non consentie ». L'administrateur l'active en configurant un endpoint.
- Les labels de métriques sont à cardinalité bornée : mode de lecture, code de raison, type de job, backend d'encodage. Jamais d'identifiant d'objet, de titre ou de chemin.
- Les profils `pprof` sont servis uniquement sur l'adresse d'écoute d'administration.

## Alternatives

- **Logs non structurés** : inexploitables pour le diagnostic.
- **Client Prometheus direct sans OTel** : plus simple pour les métriques seules, mais deux API d'instrumentation à maintenir si les traces arrivent ensuite.

## Conséquences

Le SDK OTel ajoute plusieurs dépendances, à auditer et à épingler. On l'ajoute au deuxième incrément de la phase 1, après le squelette.

## Sources

<https://opentelemetry.io/docs/languages/go/> ; <https://pkg.go.dev/log/slog>.

## Implémentation (lot 1c, 2026-11-05)

- **Versions** : OpenTelemetry Go v1.47.0 (SDK traces et métriques), exportateur Prometheus v0.69.0, exportateur OTLP/HTTP traces v1.47.0, `prometheus/client_golang` v1.25.0.
- **Écoute d'administration** : `PROTOFLIX_ADMIN_ADDR`, vide par défaut. Elle sert `/metrics` et `/debug/pprof/` sans authentification ; le serveur avertit si elle n'est pas sur loopback.
- **HTTP instrumenté par un middleware maison** plutôt que par `otelhttp` : le label `http.route` y est le motif du `ServeMux`, relu après le routage. Les valeurs sont donc bornées, et un chemin brut (qui pourra contenir un jeton de lecture) n'est jamais un label. Le journal d'accès écrit `route` au lieu du chemin ; le chemin, tronqué, n'apparaît que pour les requêtes non routées.
- **Traces** : sans `PROTOFLIX_OTLP_ENDPOINT`, le fournisseur est un no-op et aucun span n'est enregistré. Avec, échantillonnage à 100 % et export par lots. `traceparent` n'est accepté que d'un proxy de confiance.
- **Coût mesuré** : l'exportateur OTLP/HTTP lie `grpc` et `protobuf` dans le binaire. Il fait 21,8 Mo (linux/amd64, `-s -w`) au lieu de 16,3 Mo sans OTLP, soit +5,5 Mo. On l'accepte : un seul binaire sans variante de build, et ce surcoût restera faible face à FFmpeg. À revoir si la taille devient un critère (par exemple une variante sans OTLP par étiquette de build).
- **Remarque de développement** : sous Windows, l'horloge monotone de Go a une résolution d'environ 0,5 ms, donc les durées très courtes y apparaissent nulles. Ce n'est pas le cas sous Linux, la cible serveur.
