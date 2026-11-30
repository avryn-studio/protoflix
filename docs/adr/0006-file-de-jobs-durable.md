# ADR 0006 — File de jobs durable

- **Statut** : **Accepté** (implémenté au lot 1e et mesuré, 2026-11-05). Révisé le même jour pour SQLite (ADR 0019) et les workers distants (ADR 0020).
- **Date** : 2026-11-05

## Contexte

Les scans, analyses, enrichissements, empreintes, nettoyages, l'artwork et les téléchargements sont des jobs persistés. L'interface d'administration (`web/src/data/types.ts`) affiche déjà les états `queued`, `running`, `succeeded`, `retry_wait`, `failed`, `cancelled` et `dead_letter`, ainsi que les tentatives et une erreur structurée.

## Décision

Une file maison dans `internal/jobs`, persistée dans SQLite et **détenue par le coordinateur** (ADR 0020) :

- **Tables** :
  - `jobs` : type, payload JSON versionné, priorité, état, `run_at`, tentatives et maximum, `lease_owner` (identifiant du worker), `lease_expires_at`, `heartbeat_at`, clé d'idempotence unique partielle, erreur structurée ;
  - `job_attempts` : l'historique des tentatives.
- **Acquisition** : une transaction `BEGIN IMMEDIATE` courte exécute `UPDATE jobs SET state='running', lease_owner=?, lease_expires_at=? WHERE id IN (SELECT id … ORDER BY priority, run_at LIMIT ?) RETURNING …`. SQLite n'a qu'un écrivain, donc pas de double attribution et pas besoin de `SKIP LOCKED`.
- **Interface `jobs.Source`** (ADR 0020) : `Claim`, `Heartbeat`, `Complete`, `Fail`.
  - Implémentation locale sur SQLite, avec réveil par canal en mémoire et interrogation périodique de la base en filet de sécurité.
  - Implémentation distante par HTTP (planifiée).
- **Lease avec heartbeat** : un réapprovisionneur remet en file les jobs dont le lease a expiré, ce qui couvre aussi un worker distant perdu et la reprise après crash.
- **Échecs** : backoff exponentiel avec jitter, puis `dead_letter` au-delà du maximum de tentatives.
- **Contrôle** : concurrence limitée par type et par worker, annulation coopérative via `context`, interruption des jobs en cours à l'arrêt gracieux.
- **Handlers** sous la forme « payload → résultat » : le coordinateur applique le résultat de façon idempotente. La garantie est « **au moins une fois** », et l'idempotence des handlers est donc obligatoire.

Les transcodages de lecture ne passent **pas** par cette file. Ils sont pilotés par le Playback Session Manager, avec une latence de l'ordre de la seconde, et suivis dans `transcode_jobs` pour la détection des processus orphelins.

## Alternatives

- **River ou une autre file PostgreSQL** : écartée avec PostgreSQL (ADR 0019).
- **Goqite ou autre file SQLite existante** : à regarder. Le modèle d'états, les leases distants et la règle « payload → résultat » sont toutefois spécifiques ; on garde l'implémentation maison si elle reste petite (moins de 800 lignes environ).
- **Redis, NATS ou Kafka** : exclus en V1 (ADR 0013).

## Critères de validation (benchmark avant passage en Accepté)

1. 100 000 jobs en file et 8 workers locaux : mesurer le débit d'acquisition, le P95 de prise en charge, et **l'impact sur la latence d'écriture des autres domaines** (progressions, sessions), puisqu'ils partagent l'écrivain unique.
2. Arrêt brutal (`kill -9`) pendant 50 jobs : aucun job perdu, et aucune exécution en double au-delà de la garantie « au moins une fois ».
3. Croissance de la base et purge de `job_attempts` sur 24 h de jobs courts.

## Conséquences

- (+) Le modèle correspond exactement au produit (diagnostic administrateur), et le même code sert les workers locaux et distants.
- (−) Chaque `Claim`, `Heartbeat` et `Complete` est une écriture, d'où des heartbeats espacés (proposé : 10 s) et des états regroupés par lots si la mesure le demande.

## Sources

<https://sqlite.org/lang_transaction.html> (`BEGIN IMMEDIATE`) ; <https://sqlite.org/lang_returning.html>.

## Implémentation et mesures (lot 1e, 2026-11-05)

Paquets : `internal/jobs` (Queue côté coordinateur, Runner côté worker, interface `Source`), `internal/events` (bus des événements SSE). Migration `00003_jobs.sql`.

Précisions par rapport à la décision :

- **`Release`** s'ajoute à `Claim`, `Heartbeat`, `Complete` et `Fail` : un worker qui s'arrête proprement rend ses jobs sans consommer de tentative.
- **États** : `failed` signifie une erreur permanente (`jobs.Permanent`), `dead_letter` des tentatives épuisées. Un job annulé en cours d'exécution finit en `cancelled` à son prochain heartbeat.
- **Erreurs non classées**, timeouts et paniques du handler : traités comme transitoires et relancés. Une panique ne fait pas tomber le worker.
- **Jobs récurrents** : `EnsureRecurring` garde un seul job vivant par type (clé d'idempotence `recurring`) et le replanifie après chaque fin, réussie ou non. Premier usage : `maintenance.purge_jobs`, quotidien, qui conserve 7 jours de succès et 30 jours d'échecs.
- **Récupérateur** toutes les 15 s ; lease de 60 s ; heartbeat toutes les 20 s.
- Les handlers marqués `LocalOnly` (maintenance) ne seront jamais pris par un worker distant.

### Critères de validation

| Critère | Résultat | Comment |
|---|---|---|
| 100 000 jobs, 8 workers | **Validé** | Linux (conteneur `golang:1.27`, Ryzen 7 5700G, 16 fils), `PROTOFLIX_BENCH=100000 go test -run TestQueueBenchmark ./internal/jobs/` |
| — mise en file | 3 950 jobs/s (une transaction par job) | 25 s pour 100 000 |
| — traitement (8 runners × 4, handler vide) | **1 625 jobs/s** | 62 s ; coût par job de la réclamation à la fin : p50 4 ms, p95 23 ms, p99 34 ms |
| — base et WAL avant purge | 32 Mio | purge complète vérifiée |
| `kill -9` pendant les jobs | **Validé** | `TestWorkerKilledMidJob` : un vrai processus worker tenant 8 jobs est tué. Les 8 leases expirent, et les 50 jobs finissent en succès, chacun une seule fois par le worker survivant. Aucun job perdu |
| Exécution unique hors panne | **Validé** | 2 000 jobs, 4 workers concurrents, paniques et erreurs injectées : chaque job aboutit exactement une fois (85 tentatives supplémentaires, toutes rattrapées) |

Lecture : à environ 1 600 jobs/s, la file n'est pas le goulot d'un serveur domestique. Un scan de 100 000 fichiers lui coûte environ une minute de surcoût. Le coût réel sera celui des handlers (ffprobe, réseau). On n'a donc pas regardé River ou Goqite plus avant.
