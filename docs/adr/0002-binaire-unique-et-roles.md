# ADR 0002 — Binaire unique et rôles d'exécution

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

Le brief demande un monolithe modulaire avec des rôles séparables (`server`, `worker`, `scanner`). La cible typique est une seule machine domestique.

## Décision

Un seul binaire, `protoflix`, avec ces sous-commandes :

- `protoflix serve [--roles=api,worker,scanner]` : par défaut, tous les rôles dans un seul processus ;
- `protoflix migrate up|status` ;
- `protoflix config check` (configuration validée, secrets masqués) ;
- `protoflix version`.

Les rôles partagent le code. Le processus qui porte le rôle `api` est le **coordinateur** : il est le seul à ouvrir la base SQLite (ADR 0019). Dans un même processus, les rôles `worker` et `scanner` passent par les mêmes interfaces (`jobs.Source`, `transcoding.Engine`) que des workers distants, qui eux parlent au coordinateur par une API interne (ADR 0020). Aucun rôle `scheduler` séparé : la planification périodique est un job qui se replanifie, exécuté par le rôle `worker`.

## Alternatives

- **Plusieurs exécutables** (`media-server`, `media-worker`) : plus de packaging et de versions à aligner, sans gain sur une machine unique.
- **Microservices** : explicitement exclus par le brief sans besoin démontré.

## Raisons

L'installation reste simple : un binaire, un service systemd. Il reste possible de lancer un `worker` séparé (par exemple sur une machine équipée d'un GPU) sans réécrire les handlers : seul l'adaptateur change (ADR 0020).

## Conséquences

- (+) Un seul artefact à signer et distribuer.
- (−) Les rôles d'un même processus partagent la mémoire : un transcodage lourd peut gêner l'API. Mitigation : FFmpeg tourne dans des processus enfants avec des limites de ressources, et le Resource Manager les arbitre.

## Critères pour séparer en plusieurs processus

On séparera les processus si, mesuré en P95, la latence API se dégrade de façon significative pendant un scan ou un transcodage, ou si un hôte de transcodage distinct est requis. Le coordinateur reste unique : avoir plusieurs coordinateurs actifs imposerait de revenir à une base serveur (critères de l'ADR 0019).

## Sources

Brief §3.1 et §21 (Q1, Q16).
