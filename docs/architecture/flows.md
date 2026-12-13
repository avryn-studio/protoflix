# Flux principaux

> **Statut : planifié.** Ces flux décrivent la cible. Chacun deviendra un test d'intégration ou de bout en bout (voir `docs/testing/strategy.md`).

## 1. Ajout d'une bibliothèque

```mermaid
sequenceDiagram
  actor A as Admin
  participant API
  participant LIB as library
  participant ST as storage
  participant J as jobs
  A->>API: POST /api/v1/libraries {name, kind, sources[]}
  API->>LIB: Create(principal admin)
  LIB->>ST: ValidateRoot(path) — existe, lisible, hors chemins interdits, liens symboliques
  ST-->>LIB: OK | permission_denied | not_found
  LIB->>LIB: transaction : library + sources (state=online)
  LIB->>J: enqueue scan.full (clé d'idempotence = source)
  API-->>A: 201 + library (sans chemin brut hors vues admin)
```

Un test d'accès (`POST /api/v1/libraries/test-path`) permet de valider un chemin avant la création.

## 2. Scan initial et réconciliation périodique

> **Implémenté (lot 2b)**, avec ces précisions : la stabilisation repose sur l'âge de la date de modification (2 min) ; le rapprochement après un déplacement se fait par taille et empreinte rapide (SHA-256 de la taille, des 64 premiers et des 64 derniers Kio), **au sein d'une même source**, et seulement quand il n'existe qu'un candidat. Un déplacement d'une source à une autre est aujourd'hui vu comme une suppression suivie d'un ajout (limite connue). Deux garde-fous s'ajoutent : un scan s'interrompt si la racine ne liste plus rien alors que des fichiers étaient connus, ou si plus de la moitié des fichiers (au moins 10) disparaissent d'un coup, sauf scan forcé par l'admin. La reprise après interruption consiste à relancer le scan (un scan coûte une lecture du répertoire, sans point de reprise).

1. `scan.full` parcourt la source par lots (`fs.WalkDir` via `storage`), en conservant un **point de reprise** (dernier répertoire traité dans `scan_runs`) pour reprendre après une interruption.
2. Pour chaque fichier média candidat : on cherche par (`source`, `rel_path`) → inchangé (taille et mtime identiques) : rien ; modifié : marqué pour réanalyse ; nouveau : passe en **stabilisation**.
3. **Fin de parcours** : les fichiers connus non vus passent à `missing_unconfirmed`, **jamais à `deleted`**. Ils deviennent `deleted` seulement après la fenêtre de confirmation (proposée : 2 scans complets et 72 h), et seulement si la source est en ligne pendant toute la période.
4. La **réconciliation complète** est planifiée (par défaut toutes les 24 h) et reste la source de vérité. La surveillance du système de fichiers (`fsnotify`) ne fait que déclencher un scan incrémental de la source, 20 s après le dernier changement.

   **Implémentée (2026-11-06)** sous Linux, pour les sources sur disque local. Sous Windows, un dossier surveillé ne peut plus être renommé par son propriétaire ; sous macOS, chaque fichier surveillé coûte un descripteur : ces systèmes gardent le scan quotidien ou manuel. Un partage réseau n'est pas surveillé : les événements n'y arrivent pas de façon fiable, et interroger régulièrement empêcherait un NAS de se mettre en veille. Au-delà de 20 000 dossiers, ou de la limite du système, la source n'est plus surveillée et un avertissement est journalisé. Dans ces cas, les nouveautés apparaissent au scan quotidien ou manuel. Une source est aussi scannée quand la surveillance commence, au démarrage ou à son retour en ligne, pour rattraper ce qui a changé entre-temps.

## 3. Découverte d'un fichier et analyse technique

```mermaid
flowchart LR
  N[Nouveau fichier] --> S{Taille et mtime stables<br/>sur N secondes ?}
  S -- non --> W[Réessayer plus tard] --> S
  S -- oui --> X{Extension temporaire<br/>.part .!qB .crdownload ?}
  X -- oui --> W
  X -- non --> F[Empreinte rapide] --> M{Rapprochement<br/>avec un fichier missing ?}
  M -- "certain : taille + empreinte" --> R[Réattacher : même identité, historique conservé]
  M -- ambigu --> P[Proposition à valider]
  M -- aucun --> C[Créer MediaFile] --> A[job analysis.probe]
  R --> A
  A --> V[Pistes, chapitres, couleurs, durée ; analysis_version] --> MT[job metadata.match]
```

L'analyse est invalidée si la taille, la mtime ou l'empreinte change, ou si `analysis_version` augmente (évolution du parseur).

## 4. Identification et enrichissement des métadonnées

1. Parsing du chemin et du nom (titre, année, `SxxEyy`, édition, qualité).
2. Lecture des métadonnées locales (NFO, métadonnées du conteneur).
3. Recherche de candidats auprès des providers **activés**, avec cache et limites de débit.
4. **Score** : titre normalisé, année (±1), durée comparée, identifiants présents dans le NFO.
5. Résolution automatique seulement si `score ≥ seuil strict` **et** si l'écart avec le deuxième candidat dépasse une marge. Sinon, `match_state = pending_review` : le cas apparaît dans la file d'arbitrage de l'administrateur (compteur `pendingMatches` du web).
6. La décision est mémorisée (`external_ids`, `metadata_values`). Un rafraîchissement ne réécrit jamais une valeur verrouillée.

## 5 à 7. Demande de lecture, négociation, choix du mode

```mermaid
sequenceDiagram
  participant C as Client
  participant API
  participant PB as playback
  participant DV as device
  participant TR as transcoding
  C->>API: POST /api/v1/playback/sessions {item_id, capabilities, preferences} + Idempotency-Key
  API->>PB: Negotiate(principal, req)
  PB->>PB: droits (bibliothèque, âge, accès distant, qualité max à distance)
  PB->>DV: Normalize(capabilities) ∩ profil connu → profil effectif
  PB->>PB: Decide(version candidates, profil effectif, politique, capacités serveur) — fonction pure
  alt Direct Play
    PB-->>API: plan{mode: direct_play, url: /api/v1/media/s/{jeton}/file}
  else Remux / transcodage
    PB->>TR: Reserve(plan) — Resource Manager
    TR-->>PB: OK | resources_exhausted
    PB->>TR: Start(job) — playlist HLS servie avant la fin
    PB-->>API: plan{mode, manifest_url, reasons[]}
  end
  API-->>C: 201 session {id, mode, delivery, tracks, reasons, expires_at}
```

Choix de la version : parmi les versions présentes, on préfère celle qui permet un Direct Play à la meilleure qualité compatible, puis celle qui demande le moins de transformation. Le détail est dans `docs/media/playback-decision.md`.

## 8. Cycle de vie d'une session

```mermaid
stateDiagram-v2
  [*] --> created
  created --> negotiating
  negotiating --> ready : plan accepté
  negotiating --> failed : no_compatible_profile / resources_exhausted
  ready --> playing : premier heartbeat ou progression
  playing --> paused : client signale une pause
  paused --> playing
  playing --> seeking : seek (transcodage : redémarrage au point)
  seeking --> playing
  playing --> stalled : pas de heartbeat depuis T1
  stalled --> playing
  stalled --> expired : pas de heartbeat depuis T2
  playing --> completed : seuil de complétion atteint et arrêt
  playing --> stopped : DELETE session
  paused --> stopped
  ready --> expired
  failed --> [*]
  completed --> [*]
  stopped --> [*]
  expired --> [*]
```

Seul le serveur fait passer une session d'un état à l'autre, à partir des événements du client (heartbeat, progression, seek, stop) ; le client ne peut pas imposer un état. T1 et T2 sont configurables (proposés : 30 s et 5 min).

## 9. Mise à jour de la progression

- Requête `PUT /api/v1/playback/sessions/{id}/progress {position_ms, state, client_event_at, seq}`.
- On ignore un événement si `seq` ou `client_event_at` est plus ancien que la valeur enregistrée : l'idempotence est garantie.
- La progression de session est en mémoire et écrite en base au plus toutes les 10 s. La **progression durable** (`playback_progress`) est écrite à la pause, à l'arrêt, au seek et périodiquement.
- Complétion : à partir d'un seuil configurable (proposé : 90 %, ou générique de fin détecté plus tard).
- Plusieurs appareils sur le même titre : **la dernière position atteinte l'emporte, à l'heure du serveur** (l'horloge d'un appareil peut être fausse ; `client_event_at` ne sert qu'à ordonner les événements d'une même session). Une lecture en pause, fermée plus tard, garde la date de sa pause. La reprise propose la position la plus récente.

## 10. Indisponibilité ou démontage d'un stockage

```mermaid
flowchart TD
  P[Sonde périodique de la source<br/>+ erreurs d'E/S remontées] --> Q{Racine accessible ?}
  Q -- non : ENOENT racine ou montage absent --> U[source.state = unavailable<br/>fichiers → source_offline]
  Q -- EACCES --> D[permission_denied]
  Q -- EIO --> E[io_error]
  U & D & E --> N[Aucune suppression · scans suspendus<br/>titres visibles avec « indisponible » · alerte admin]
  Q -- oui --> R[Retour en ligne : réconciliation ciblée<br/>source_offline → present]
```

Un fichier n'est jamais supprimé quand sa source n'est pas en ligne. Une racine vide alors qu'elle contenait des fichiers est traitée comme **suspecte** (montage probablement absent) : passage à `unavailable` sans aucune suppression.

## 11. Annulation de lecture et nettoyage

`DELETE /api/v1/playback/sessions/{id}` → état `stopped` → `Engine.Stop(job)` (SIGTERM, puis SIGKILL après un délai) → suppression du répertoire de travail → libération de la réservation dans le Resource Manager → écriture de la progression durable. Un nettoyeur périodique supprime les répertoires de travail sans session active (TTL).

## 12. Redémarrage du serveur pendant un transcodage

1. Au démarrage, le watchdog lit `transcode_jobs` à l'état `running` pour ce `host_id`.
2. Pour chacun : si le PID existe encore **et** que sa ligne de commande correspond au répertoire de travail du job (contre la réutilisation de PID), on le tue. Le job passe ensuite à `interrupted` et la session à `stalled`.
3. Le client qui renvoie un heartbeat reçoit le code `session_interrupted`. Il renégocie avec la position courante : un nouveau plan et un nouveau job sont créés, puis la lecture reprend.
4. On supprime les répertoires de travail orphelins.

Sous systemd, `KillMode=control-group` garantit en plus qu'aucun processus FFmpeg ne survit au service.
