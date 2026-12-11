# Observabilité et diagnostic

> Statut au 2026-11-05 (lot 1c) : **implémentés et testés** : `/livez`, `/readyz` (contrôle de la base), logs JSON avec `correlation_id`, `trace_id` et `span_id`, métriques HTTP, base de données, build et runtime sur l'écoute d'administration, traces OpenTelemetry exportables en OTLP/HTTP, `pprof`. **Planifiés** : métriques de lecture, de jobs, de scan et de workers (elles arrivent avec leurs domaines), diagnostics admin `/api/v1/admin/*`. Décision associée : ADR 0012.

L'observabilité fait partie du produit : un administrateur qui n'a jamais lu le code doit pouvoir comprendre pourquoi un titre démarre lentement, pourquoi un transcodage échoue et ce qui limite une session.

## 1. Santé

| Endpoint | Rôle | Authentification |
|---|---|---|
| `GET /livez` | Le processus répond (pas de dépendance vérifiée) | Aucune |
| `GET /readyz` | Prêt à servir : base SQLite ouverte et accessible en écriture, migrations à jour, rôles démarrés. Sur un worker distant : coordinateur joignable | Aucune ; réponse minimale (`ok` / `not ready`), sans détail |
| `GET /api/v1/server/info` | Nom, version publique de l'API | Aucune ; aucune information sensible (pas de version FFmpeg, OS, chemins) |
| `GET /api/v1/admin/health` | État détaillé des dépendances, stockages, accélérateurs | Admin |

`/livez` et `/readyz` ne doivent jamais renvoyer de détail exploitable par un attaquant.

## 2. Logs

- `log/slog` avec gestionnaire JSON en production, texte en développement (`PROTOFLIX_LOG_FORMAT`).
- Sortie sur stdout/stderr, pour journald ou le pilote Docker ; depuis la V2, aussi dans des fichiers tournants du dossier de données (voir plus bas).
- Niveaux : `debug` (développement), `info` (événements métier notables : démarrage, scan terminé, session démarrée/terminée), `warn` (dégradation récupérable : source injoignable, retry), `error` (échec nécessitant attention).
- Champs communs : `time`, `level`, `msg`, `correlation_id`, `trace_id` et `span_id` (ajoutés automatiquement quand le contexte porte un span valide, implémenté) ; selon le contexte `user_id` (opaque), `playback_session_id`, `job_id`, `job_type`, `library_id`.
- **Correlation ID** : `X-Request-ID` accepté depuis un proxy de confiance s'il est bien formé, sinon généré ; renvoyé dans la réponse et dans chaque erreur structurée (`request_id`), propagé aux jobs créés par la requête.
- Redaction : voir `docs/security/secrets-and-privacy.md` §3. Jamais de jeton, cookie, mot de passe, corps d'authentification ; chemins système seulement dans les événements destinés à l'admin.

### Retrouver une erreur (implémenté le 2026-11-28)

Le paquet `platform/logging` ajoute de lui-même, à toute ligne écrite **avec un contexte** (`ErrorContext`, `WarnContext`…), ce que le contexte porte :

- pour une requête : `correlation_id`, puis `account_id` et `session_id` une fois l'appelant authentifié (identifiants opaques de l'API, jamais un nom) ;
- pour un job : `job_id` et `job_type`.

Une clé déjà présente sur la ligne n'est jamais répétée.

À partir de `warn`, s'ajoutent :

- `source` : `{function, file, line}`, l'endroit du code ;
- `error_detail`, quand l'erreur en a. Un échec de FFmpeg y met la commande (`file:<input>` à la place du chemin), son `exit_code` et les 20 dernières lignes de `stderr`.

Une requête qui échoue côté serveur écrit une ligne `request failed`. Elle est en `error` pour un 500, en `warn` pour un 5xx codé. Elle porte :

- `method`, `route` et les identifiants de la route (`route.itemId`… ; jamais un paramètre qui n'est pas un identifiant) ;
- `status`, `code`, `error` et `error_types` (les types Go de la chaîne de causes) ;
- en `source`, le handler qui a abandonné.

L'utilisateur voit le même `correlation_id` dans la réponse d'erreur :

```sh
journalctl -u protoflix -o cat | grep '"correlation_id":"4f2a…"'
```

Sans `journalctl`, `GET /api/v1/admin/errors` (administrateur) rend les lignes `warn` et `error` depuis le démarrage :

- regroupées par niveau, composant, message et endroit du code, avec un compte et les 5 dernières lignes de chaque groupe ;
- filtrées par `?level=error` ou `?correlation_id=…` ;
- vidées par `DELETE`.

Le tout est borné à 200 groupes, avec des valeurs coupées à 4 Kio et les clés de secrets masquées. La page Gestion › Serveur › Erreurs récentes les montre.

Le rapport d'une erreur pour l'équipe ProtoFlix est construit par liste blanche, sans rien de personnel (`GET /api/v1/admin/errors/{groupId}/report`, ADR 0053). Une fenêtre le propose à l'administrateur à chaque erreur importante. Il se copie. Si l'administrateur a activé l'envoi dans les paramètres du serveur (désactivé par défaut), il peut aussi être envoyé au projet, sur un « Envoyer » ou automatiquement s'il l'a choisi. `PROTOFLIX_ERROR_REPORTS_URL` change l'adresse ; `off` retire le choix. Une erreur 5xx montre à l'utilisateur « Référence : » suivie des 12 premiers caractères du `correlation_id` ; la page des erreurs récentes la retrouve.

### Format, niveau, plantages et erreurs des applications (2026-11-29)

- **Format.** `PROTOFLIX_LOG_FORMAT=text` écrit des lignes lisibles, pour le développement ; `json` reste le défaut, pour journald.
- **Niveau changé pour un temps.**
  - `PUT /api/v1/admin/logging {"level":"debug","minutes":60}` (admin) écrit tout le détail. Au bout du temps (60 min par défaut, un jour au plus), le journal revient seul au niveau de `PROTOFLIX_LOG_LEVEL`.
  - La page Erreurs récentes l'offre en un clic : « Détaillé pendant 1 h ».
  - Les avertissements et les erreurs restent gardés pour cette page, même si le journal est réglé sur `error`.
- **Contexte des requêtes et des jobs.** Une ligne écrite pendant une requête ou un job porte son `correlation_id`, son `account_id` ou son `job_id`, si elle est écrite avec le contexte (`InfoContext`, `WarnContext`…). 188 lignes du serveur sont passées à ces variantes le 2026-11-29. Une ligne nouvelle écrite là où un `ctx` ou une requête est à portée doit faire de même : le test `TestLogLinesKeepTheirContext` (`server/internal/archtest`) refuse un avertissement ou une erreur qui l'oublie.
- **Plantages.**
  - Une panique que rien ne rattrape (une goroutine hors des handlers HTTP et des jobs) arrête le serveur. Go écrit alors sa pile dans `DATA_DIR/crash.log` (`debug.SetCrashOutput`).
  - Au démarrage suivant, le serveur écrit une erreur « server crashed (previous run) ». Elle est regroupée par l'endroit du code qui a planté (la première trame hors du runtime), et porte la raison et la pile.
  - L'administrateur la voit dans les erreurs récentes et la fenêtre des rapports.
- **Une réponse 5xx** fait passer la ligne d'accès `http request` en avertissement.
- **Erreurs des applications** (`POST /api/v1/me/client-errors`).
  - Le web, la TV et le téléphone signalent ce qu'ils ont vu de leur côté. C'est écrit au journal sous `app.web`, `app.tv` ou `app.mobile` : en erreur si l'application s'est arrêtée, en avertissement sinon.
  - Le regroupement se fait par type d'erreur et par écran. L'écran est envoyé comme un modèle : `/titre/{x}`, jamais l'adresse avec ses valeurs.
  - **Web** : les exceptions que rien ne rattrape et les promesses rejetées (hors refus du serveur, déjà journalisés de son côté) partent en avertissements. Une page qui n'a pas pu s'afficher part en erreur.
  - **TV et téléphone** : un plantage est noté sur l'appareil (`crash-note.json`), puis envoyé au démarrage suivant, une fois connecté.
  - Limites : 30 par minute et par session ; la même erreur une fois par minute depuis le web.

### Fichiers, diagnostic, erreurs qui se répètent et source maps (2026-12-11, V2)

- **Fichiers sur disque.** Les lignes du journal sont aussi écrites dans `DATA_DIR/logs/`, en JSON quel que soit `PROTOFLIX_LOG_FORMAT`. Le journal systemd ou Docker continue comme avant.
  - `protoflix.log` reçoit les lignes. Il est mis de côté à 10 Mio ou au bout de 24 h, puis compressé (`protoflix-<heure UTC>.log.gz`).
  - Les fichiers mis de côté partent au bout de `PROTOFLIX_LOG_KEEP_DAYS` (14 jours), et les plus anciens d'abord quand le dossier dépasse `PROTOFLIX_LOG_MAX_MIB` (200 Mio).
  - `PROTOFLIX_LOG_DIR` change le dossier ; `off` n'écrit aucun fichier. Un dossier qui refuse l'écriture laisse un avertissement au démarrage, et le journal continue.
- **Paquet de diagnostic** (`GET /api/v1/admin/diagnostic`, bouton dans Erreurs récentes : « Copier » ou « Télécharger »).
  - Il contient la version et le commit, le système, le moteur, les dossiers du serveur (par leur identifiant), les chaînes de conversion, les modules, les disques (sans nom ni numéro de série), les erreurs récentes en rapports, et les 400 dernières lignes du journal.
  - Tout passe par le réducteur des rapports d'erreur. Chaque ligne du journal est reconstruite par liste blanche : heure à la seconde, niveau, message, composant, endroit du code ; erreur réduite ; nombres, booléens et mots simples. Les identifiants, et toute clé qui nomme un lieu, une personne, un titre ou un secret, n'y entrent pas.
- **Une erreur qui se répète** prévient les administrateurs (notification `errors.repeated`, téléphone compris) :
  - 10 lignes d'une même erreur (même groupe des erreurs récentes, niveau `ERROR`) en une heure ;
  - une notification par erreur et par jour, une au plus toutes les 30 minutes ; les autres erreurs qui se répètent en même temps y sont comptées (`others`) ;
  - ne comptent pas les avertissements, ni les lignes d'une requête que son client a abandonnée (contexte annulé, `canceled`, ou connexion fermée pendant une requête : `EPIPE`, `ECONNRESET`).
- **Source maps du web.** La construction de production les fait sans le commentaire qui les signale, et les sort de `dist/` vers `web/dist-maps/`. Le serveur ne sert jamais un `.map`. `deploy/package/build.sh` les garde dans `dist/protoflix-<version>-web-sourcemaps.tar.gz`, qui n'est pas publié. `node web/scripts/unmap.mjs <dossier des maps> [pile.txt]` relit la pile d'une erreur `app.web` : chaque `assets/<nom>.js:<ligne>:<colonne>` est suivi de sa place dans les sources.

## 3. Métriques

Instrumentation OpenTelemetry, exposée au format Prometheus sur l'**écoute d'administration** (`PROTOFLIX_ADMIN_ADDR`, désactivée par défaut, typiquement `127.0.0.1:9096`). Cette écoute n'a pas d'authentification : elle reste sur loopback ou sur un réseau privé, et n'est jamais publiée via le reverse proxy. Le serveur avertit au démarrage si elle écoute au-delà de loopback. L'écoute publique ne sert jamais `/metrics` (testé).

**Règle de cardinalité** : les labels ont des valeurs **bornées et connues**. Jamais de nom de fichier, chemin, titre, identifiant d'utilisateur, identifiant de session ou URL brute en label. Les routes HTTP sont étiquetées par le **motif** choisi par le routeur (`/api/v1/items/{itemId}`) ; toute requête non routée tombe sous l'unique valeur `unmatched`, et les méthodes inconnues sous `_OTHER`. Un test envoie des chemins arbitraires et vérifie que l'ensemble des labels reste borné.

Les noms ci-dessous sont ceux exposés en Prometheus. **Implémentées** (lot 1c) :

| Métrique | Type | Labels |
|---|---|---|
| `http_server_request_duration_seconds` | histogramme | `http_request_method`, `http_route`, `http_response_status_code` (convention sémantique OpenTelemetry) |
| `http_server_active_requests` | jauge | — |
| `protoflix_db_write_wait_seconds` | histogramme | — : attente de l'écrivain unique et de son verrou (`BEGIN IMMEDIATE`). C'est l'indicateur principal de l'ADR 0019 |
| `protoflix_db_write_duration_seconds` | histogramme | — : durée pendant laquelle une transaction tient l'écrivain |
| `protoflix_db_write_transactions_total` | compteur | `outcome` (`committed`, `rolled_back`, `begin_failed`, `commit_failed`) |
| `protoflix_db_connections_in_use` | jauge | `pool` (`writer`, `reader`) |
| `protoflix_db_connections_waits_total` | compteur | `pool` |
| `protoflix_build_info` | jauge (toujours 1) | `version` |
| `protoflix_jobs_live` | jauge | `type`, `state` (`queued`, `running`, `retry_wait`) |
| `protoflix_jobs_oldest_ready_age_seconds` | jauge | `type` : âge du plus vieux job prêt, c'est-à-dire la latence de la file |
| `protoflix_jobs_finished_total` | compteur | `type`, `state` (terminal) |
| `protoflix_jobs_attempt_duration_seconds` | histogramme | `type`, `outcome` (`succeeded`, `failed`, `cancelled`, `released`, `lease_lost`) |
| `go_*`, `process_*` | divers | collecteurs Prometheus standard (mémoire, goroutines, GC, CPU, descripteurs) |

**Planifiées**, à ajouter avec leur domaine (noms indicatifs) :

| Métrique (nom indicatif) | Type | Labels autorisés |
|---|---|---|
| `protoflix_playback_sessions_active` | jauge | `mode` (`direct_play`, `remux`, `transcode`), `network` (`local`, `remote`) |
| `protoflix_playback_negotiation_duration_seconds` | histogramme | `mode` |
| `protoflix_playback_time_to_first_segment_seconds` | histogramme | `mode`, `accel` (`none`, `vaapi`, `qsv`, `nvenc`…) |
| `protoflix_playback_decisions_total` | compteur | `mode`, `reason` (énumération fermée : `video_codec`, `audio_codec`, `container`, `bitrate`, `resolution`, `subtitle_burn_in`, `hdr_tonemap`, `policy`…) |
| `protoflix_transcode_engine_start_duration_seconds` | histogramme | `accel` |
| `protoflix_transcode_speed_ratio` | histogramme | `accel`, `video_codec_out` |
| `protoflix_engine_errors_total` | compteur | `category` (`driver`, `codec`, `filter`, `input`, `resource`, `timeout`, `crash`) |
| `protoflix_jobs` | jauge | `type`, `state` |
| `protoflix_job_duration_seconds` | histogramme | `type`, `outcome` |
| `protoflix_job_retries_total` | compteur | `type` |
| `protoflix_job_queue_oldest_age_seconds` | jauge | `type` |
| `protoflix_downloads_active` | jauge | `kind` (`http`, `bittorrent`) |
| `protoflix_private_storage_used_bytes` | jauge | — (total, pas par compte) |
| `protoflix_storage_source_state` | jauge (0/1) | `state` (compte par état, pas par source) |
| `protoflix_scan_files_total` | compteur | `outcome` (`discovered`, `changed`, `removed_confirmed`, `error`) |
| `protoflix_disk_free_bytes` | jauge | `area` (`data`, `cache`, `transcode`) |
| `protoflix_auth_failures_total` | compteur | `kind` (`password`, `quick_code`, `invitation`, `token`) |
| label `op` sur les métriques d'écriture | — | énumération fermée (`catalog`, `jobs`, `progress`, `auth`…), quand ces domaines existeront |
| `protoflix_db_size_bytes` | jauge | `file` (`main`, `wal`) |
| `protoflix_workers` | jauge | `kind` (`local`, `remote`), `state` (`online`, `offline`) |
| `protoflix_worker_jobs_active` | jauge | `worker` (nom donné à l'enrôlement, nombre borné par l'administrateur), `type` |
| `protoflix_job_leases_expired_total` | compteur | `type`, `kind` (`local`, `remote`) |
| `protoflix_internal_api_requests_total` | compteur | `route`, `status_class` |
| `protoflix_segment_relay_duration_seconds` | histogramme | — (relais coordinateur → worker de transcodage distant) |

L'état **par source** de bibliothèque (identifiant, chemin) est exposé dans le diagnostic admin, pas en métrique. Les métriques runtime Go standard (mémoire, goroutines, GC) sont incluses.

CPU, mémoire, I/O et GPU de l'hôte : relevés pour le diagnostic admin et le Resource Manager ; pour un monitoring complet de l'hôte, l'administrateur utilise ses propres outils (node_exporter, etc.).

## 4. Traces

- OpenTelemetry Go, **export désactivé par défaut** : sans destination, les spans ne sont même pas enregistrés. Activation par `PROTOFLIX_OTLP_ENDPOINT` (OTLP/HTTP, par exemple `http://collector:4318`, `/v1/traces` ajouté si besoin) vers une destination choisie par l'administrateur. Un test vérifie qu'aucun span n'est produit sans destination, et que l'export atteint un collecteur configuré.
- **Implémenté** : span serveur par requête API, nommé `MÉTHODE /motif`, en erreur pour les réponses 5xx. Les sondes `/livez` et `/readyz` ne sont pas tracées.
- Spans principaux : requête API, décision de lecture, accès base (par requête nommée sqlc), création de job, exécution de job, lancement du moteur, génération du manifeste, premier segment disponible.
- Propagation W3C `traceparent` acceptée seulement depuis les proxies de confiance (**implémenté et testé**) : un client direct ne peut pas choisir l'identifiant de trace.
- Attributs interdits : jetons, cookies, corps, chemins complets, noms de fichiers.
- Échantillonnage : **100 %** quand l'export est activé (implémenté), ce qui convient au volume d'un foyer. Un échantillonnage configurable (par exemple 10 % des requêtes, 100 % des erreurs et des négociations de lecture) est planifié si le volume l'exige.

## 5. Diagnostics administrateur

Exposés sous `/api/v1/admin/*` (rôle admin) et dans l'espace admin du client web :

- version et build du serveur, version du schéma, version de SQLite embarquée, taille de `protoflix.db` et du fichier `-wal` ;
- workers enregistrés (local ou distant), version, capacités annoncées, dernier heartbeat, leases en cours ;
- FFmpeg : version, options de compilation, encodeurs/décodeurs, et pour chaque accélérateur l'état **détecté / expérimental / validé / non supporté** (jamais « supporté » sur simple détection) ;
- capacité de l'hôte : CPU, mémoire, GPU, charge ;
- sources de bibliothèques : état (`online`, `unavailable`, `permission_denied`, `io_error`), dernière vue, chemin (admin uniquement) ;
- sessions actives avec **plan de lecture** : ce qui est lu tel quel, copié, réencodé, et pourquoi (un fichier de bibliothèque privée apparaît comme « Contenu privé », sans titre) ;
- occupation des quotas de bibliothèques privées par compte (volume seulement, jamais les fichiers) ; téléchargements en cours et en échec si le module est activé ;
- jobs actifs, en échec, en dead-letter, avec erreur structurée et action de relance ;
- erreurs récentes regroupées par catégorie ;
- espace disque et quotas des répertoires ;
- diagnostic de configuration (clés présentes, valeurs non sensibles, avertissements).

Le flux temps réel des sessions et jobs pour l'admin passe par SSE (ADR 0007).

## 6. Profilage

`net/http/pprof` (`/debug/pprof/`) est servi uniquement sur l'écoute d'administration, donc désactivé tant que `PROTOFLIX_ADMIN_ADDR` est vide, et jamais sur l'écoute publique (**implémenté**). Les profils sont enregistrés sur un routeur dédié, pas sur `http.DefaultServeMux`.

## 7. Critères d'acceptation (à transformer en tests)

- Toute réponse d'erreur contient un `request_id` retrouvable dans les logs.
- Aucune métrique n'a de label hors de la liste autorisée (test d'inventaire). **Fait pour les routes HTTP** ; inventaire complet à étendre avec chaque domaine.
- Aucune ligne de log ne contient un jeton ou un cookie (test sur la sortie de la suite d'intégration).
- `/readyz` passe à « non prêt » quand la base est arrêtée, et revient sans redémarrage.
