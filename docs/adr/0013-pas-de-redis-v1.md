# ADR 0013 — Pas de Redis, de broker ni de moteur de recherche externe en V1

- **Statut** : Accepté (décision de référence du brief)
- **Date** : 2026-11-05

## Décision

La V1 fonctionne avec SQLite embarqué (ADR 0019) et la mémoire du processus seulement. Les caches en mémoire sont bornés en taille, possèdent un TTL et sont reconstruits depuis la base au redémarrage. Aucune cohérence du produit ne dépend d'eux.

## Critères d'entrée (chacun exige une mesure et un nouvel ADR)

| Composant | Signal déclencheur |
|---|---|
| Redis | Plusieurs coordinateurs actifs derrière un équilibreur, ce qui impose d'abord de revenir à une base serveur (ADR 0019), **et** un besoin de rate limiting ou de présence partagés |
| Broker (NATS, Kafka) | La file du coordinateur et son API interne saturent avec les workers distants (latence de prise en charge P95 au-delà de la cible, mesurée) |
| Meilisearch, OpenSearch | La recherche FTS5 dépasse la cible P95 sur la bibliothèque de référence, ou un besoin fonctionnel (tolérance aux fautes avancée, multilingue) n'est pas couvert |

## Conséquences

Un seul service à superviser et un seul fichier de base à sauvegarder : l'administrateur installe un binaire, plus FFmpeg.
