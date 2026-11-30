# ADR 0020 — Coordinateur et workers distants

- **Statut** : Proposé (architecture prévue dès maintenant, workers distants implémentés seulement au besoin)
- **Date** : 2026-11-05

## Contexte

Avec SQLite (ADR 0019), un seul processus peut détenir la base. L'utilisateur veut pouvoir, si besoin, faire tourner des workers séparés, par exemple :

- une machine avec GPU pour le transcodage ;
- une machine proche du NAS pour l'analyse ;
- un worker isolé pour les téléchargements.

## Décision

### Rôles

- Le **coordinateur** est le processus qui porte le rôle `api`. Il est **le seul à ouvrir la base** et détient la file de jobs, les sessions de lecture et le catalogue.
- Un **worker** (`protoflix serve --roles=worker` ou `scanner`) peut être :
  - **local** : dans le processus du coordinateur, ce qui est le défaut ;
  - **distant** : un autre processus, sur la même machine ou ailleurs, qui parle au coordinateur **uniquement par une API interne** et n'ouvre jamais la base.

### Règle qui rend cela possible dès la V1

Les handlers de jobs et le moteur de transcodage n'accèdent **jamais** à la base. Ils dépendent seulement d'interfaces étroites, identiques pour un worker local ou distant :

```go
// internal/jobs
type Lease struct{ JobID, Type string; Payload []byte; Attempt int; Deadline time.Time }

type Source interface {
    Claim(ctx context.Context, worker WorkerInfo, types []string, max int) ([]Lease, error)
    Heartbeat(ctx context.Context, jobID string, progress *float64) error // renouvelle le lease
    Complete(ctx context.Context, jobID string, result json.RawMessage) error
    Fail(ctx context.Context, jobID string, err JobError) error
}
```

- **En local**, `Source` est implémentée sur SQLite. Le réveil des workers passe par un canal en mémoire, et on interroge la base périodiquement en filet de sécurité.
- **À distance**, `Source` est un client HTTP de l'API interne. Le worker interroge le coordinateur en long polling, sans connexion entrante vers le worker.
- Un handler **ne lit ni n'écrit de données de domaine directement**. Il reçoit un payload autonome et versionné, puis renvoie un **résultat** typé (par exemple un `ProbeResult`). Le **coordinateur** applique ce résultat au catalogue, dans sa propre transaction et de façon idempotente. Le catalogue garde ainsi un seul écrivain, et le même code tourne en local comme à distance.
- **Accès aux fichiers** : les payloads désignent un fichier par `(source_id, rel_path)`, jamais par un chemin absolu. Chaque worker a une **table de correspondance** `source_id → racine locale`, ce qui couvre le même NAS monté à des chemins différents. Il valide les chemins avec la couche `storage` (racines autorisées, `os.Root`). Un worker qui ne voit pas une source **ne réclame pas** les jobs qui la concernent : il annonce ses capacités au moment du `Claim`.

### Transcodage distant

`transcoding.Engine` a deux adaptateurs : `ffmpeg` (local) et `remote`. Le second délègue à un worker de transcodage :

- le worker lit la source par son propre montage, ou par flux HTTP depuis le coordinateur en dernier recours (débit mesuré) ;
- il produit les segments HLS dans son répertoire de travail et les **sert lui-même**. Le coordinateur relaie les requêtes de segments, avec le jeton de lecture vérifié par le coordinateur. Le client ne parle donc qu'au coordinateur, et le worker n'est jamais exposé à Internet ;
- le Resource Manager tient compte des capacités annoncées par chaque worker (encodeurs `validated`, sessions maximales).

### API interne

- Préfixe `/internal/v1/…`, servi sur une **adresse d'écoute distincte**, désactivée par défaut (`PROTOFLIX_INTERNAL_ADDR`). Elle n'est jamais exposée via le reverse proxy public.
- **Authentification** : un jeton par worker, créé par l'administrateur (`protoflix worker enroll` ou depuis l'interface), stocké haché et révocable. TLS obligatoire hors `localhost`. Le mTLS reste optionnel, à évaluer en phase 6.
- **Compatibilité** : le worker annonce sa version, et le coordinateur refuse une version d'API interne incompatible avec un message clair.
- **Endpoints** :
  - `POST /internal/v1/workers/register` et `heartbeat` ;
  - `POST /internal/v1/jobs/claim`, `…/{id}/heartbeat`, `…/{id}/complete`, `…/{id}/fail` ;
  - pour le transcodage : `POST /internal/v1/transcodes` (démarrer), `DELETE …/{id}`, `GET …/{id}/segments/{name}`.

### Configuration d'un worker distant (proposée)

- `PROTOFLIX_ROLES=worker` ;
- `PROTOFLIX_COORDINATOR_URL` : URL de l'adresse interne du coordinateur ;
- `PROTOFLIX_WORKER_TOKEN_FILE` : chemin du fichier qui contient le jeton d'enrôlement ;
- `PROTOFLIX_SOURCE_MAP` : correspondance `source_id=racine locale`.

Détails dans `docs/operations/deployment.md`.

### Pannes

- **Worker perdu** : son lease expire, et le coordinateur remet le job en file ou le confie à un autre worker. Une session de transcodage passe en `stalled`, puis le client renégocie (même flux que le redémarrage serveur, voir `flows.md` §12).
- **Coordinateur perdu** : les workers arrêtent leurs jobs une fois leur lease expiré, sans écrire nulle part, puis se reconnectent avec backoff.

## Alternatives

- **Base partagée entre processus** : impossible proprement avec SQLite, surtout sur un partage réseau.
- **Broker de messages (NATS…)** : une dépendance de plus, alors que le coordinateur fait déjà office de file durable.
- **gRPC pour l'API interne** : rien de nécessaire ici. JSON sur HTTP garde un seul outillage et reste testable avec `httptest`.

## Conséquences

- (+) Le passage à des workers séparés ne demande aucune réécriture des handlers : c'est un adaptateur `Source` HTTP de plus, et un adaptateur `Engine` distant.
- (+) Un seul écrivain du catalogue, donc pas de conflit d'écriture.
- (−) Les handlers doivent être écrits « payload → résultat » dès le départ. C'est une contrainte de conception, vérifiée par le test d'architecture : les packages de handlers n'importent pas la persistance.
- (−) Le coordinateur reste un point unique : pas de haute disponibilité, voir les critères de l'ADR 0019.

## Ordre de livraison

1. **Lot 1e** : interface `Source` et implémentation locale. Les handlers suivent la règle « payload → résultat ».
2. **Phase 5**, si un cas réel le demande : API interne, enrôlement, workers distants d'analyse.
3. **Phase 5 ou plus tard** : transcodage distant, avec mesures de latence du relais de segments.
