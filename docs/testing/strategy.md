# Stratégie de tests

> **État au 2026-11-05 :** aucun test backend n'existe encore. Ce document définit ce qui sera exigé à chaque phase. Règle du brief (§20) : un test n'est déclaré réussi que s'il a été exécuté ; un mock ne remplace pas un test d'intégration requis.

## 1. Niveaux de tests

| Niveau | Cible | Outils | Où ça tourne |
|---|---|---|---|
| **Unitaire** | Règles métier pures : décision de lecture, transitions d'état de session et de job, matching et scoring, politiques d'accès, parsing des noms, validation de configuration, sécurité des chemins | `go test`, tests en table, `testing/quick` ou fuzzing natif (`go test -fuzz`) pour les parseurs et la décision | Toujours, sans dépendance externe |
| **Intégration** | Vraie base SQLite sur fichier temporaire (migrations, requêtes `sqlc`, file de jobs, contraintes, PRAGMA effectifs, WAL), stockage sur système de fichiers réel (répertoires temporaires, liens symboliques, permissions), processus FFmpeg réel | `go test` avec une base créée par les migrations réelles dans `t.TempDir()` (pas de `:memory:`, qui ne reproduit ni le WAL ni le verrouillage), binaires ffmpeg et ffprobe épinglés. Docker n'est plus nécessaire pour la base | CI et local |
| **Contrat API** | Conformité des réponses à `api/openapi.yaml` : schémas, codes d'erreur, en-têtes | Validation de la spec (linter OpenAPI, outil à choisir), tests Go qui valident chaque réponse contre la spec avec une bibliothèque compatible OpenAPI 3.1 (à choisir et vérifier) | CI |
| **Médias** | Analyse ffprobe, plans de traitement, sorties HLS, sous-titres, HDR et audio sur le [corpus](media-corpus.md) | `go test` taggé `media`, ffprobe sur les sorties, comparaison au manifeste attendu | CI (sous-ensemble rapide) et nocturne (complet) |
| **End-to-end** | Scan → catalogue → négociation → lecture (Range ou HLS) → progression → arrêt | Binaire réel (base SQLite incluse) + corpus ; client HTTP de test en Go ; navigateur piloté (Playwright, à confirmer) pour la lecture web réelle | Nocturne |
| **Résilience** | Arrêt brutal pendant un scan, un job, un transcodage ou une écriture en base (base intègre au redémarrage : `PRAGMA integrity_check`) ; source démontée ; FFmpeg tué ; disque de `DATA_DIR` plein ; worker distant tué ou coupé du réseau ; coordinateur arrêté pendant que des workers distants travaillent ; réseau coupé côté client | Scénarios scriptés (kill -9, montage factice démonté, quota tmpfs, proxy réseau défaillant) | Nocturne, Linux |
| **Performance** | Latence API, temps de négociation, temps jusqu'au premier segment, seek, débit de scan, concurrence de transcodage, **charge d'écriture concurrente sur SQLite** (scan + progressions + jobs simultanés : attente du verrou d'écriture P95, aucun `SQLITE_BUSY` remonté à l'utilisateur), pilote `modernc.org/sqlite` comparé à un pilote cgo | Benchmarks Go (`testing.B`) pour le code chaud ; générateur de charge HTTP (outil à choisir) ; métriques OpenTelemetry du serveur | Machine de référence, à la demande et avant release |
| **Sécurité** | Permissions par objet (BOLA), traversée de chemins, liens symboliques, SSRF des fournisseurs, injection dans les arguments FFmpeg, limites de ressources, fichiers médias hostiles | Tests Go dédiés, fuzzing des entrées (noms de fichiers, requêtes de négociation, playlists), `govulncheck`, revue OWASP API Top 10 | CI + revue de phase 6 |

Règles transverses :

- `go test -race` sur toute la suite unitaire et d'intégration en CI.
- Pas de `time.Sleep` dans les tests : horloge injectée (`platform/clock`) et synchronisation explicite.
- Les tests d'intégration ne partagent pas d'état : un fichier SQLite par test ou par paquet de tests, dans `t.TempDir()`, créé par les migrations réelles.
- **Suite de conformité commune pour `jobs.Source` (ADR 0020)** : la même suite (réclamation, heartbeat, expiration du lease, complétion idempotente, échec et backoff, annulation, résultat rejeté par la validation) est exécutée contre l'implémentation locale et contre l'implémentation distante (client HTTP vers l'API interne servie par `httptest`). Même principe pour `transcoding.Engine` (local ou distant) dès que l'adaptateur distant existe.
- Pas de secret ni de donnée personnelle dans les fixtures.

## 2. CI proposée

À mettre en place en phase 1 (fournisseur de CI à choisir quand le dépôt sera hébergé).

| Étape | Déclencheur | Contenu | Bloquant |
|---|---|---|---|
| `lint` | chaque push | `gofmt`/`goimports`, `go vet`, `golangci-lint` (configuration versionnée), lint OpenAPI, `sqlc vet`, test d'architecture (les handlers de jobs n'importent pas la persistance) | oui |
| `unit` | chaque push | `go test -race ./...` hors tags | oui |
| `integration` | chaque push | Base SQLite sur fichier temporaire, migrations up/down/up, sauvegarde `VACUUM INTO` puis restauration, tests taggés `integration` | oui |
| `contract` | chaque push | Validation spec + tests de contrat | oui |
| `media-fast` | chaque push | Sous-ensemble du corpus (fixtures de moins de 2 s), ffmpeg épinglé | oui |
| `build` | chaque push | Binaires linux/amd64 et linux/arm64, `-trimpath`, métadonnées de build | oui |
| `security` | chaque push + quotidien | `govulncheck`, audit des dépendances, SBOM | oui sur vulnérabilité exploitable connue |
| `nightly` | quotidien | Corpus complet, e2e, résilience (dont panne de worker distant), charge d'écriture concurrente SQLite | non (rapport) |
| `web` | push touchant `web/` ou `api/` | `npm run api:check` (types générés à jour), `npm run build`, `npm run lint`, `npm test` (Vitest) — `.github/workflows/web.yml` | oui |

Base de données : la version de SQLite est celle qu'embarque le pilote `modernc.org/sqlite` épinglé dans `go.mod`. Toute montée de version du pilote passe par la suite d'intégration complète et la charge d'écriture concurrente. Matrice FFmpeg : version épinglée de référence ; une version plus récente en nocturne.

## 3. Critères d'acceptation par phase

Les phases suivent le brief (§19). Chaque critère doit être vérifié par un test exécuté ou une mesure publiée.

### Phase 0 — Audit et cadrage

- Dossier d'architecture, ADR et backlog présents dans `docs/`.
- Décisions requérant une validation humaine listées et tranchées, ou explicitement reportées.
- Aucun document ne décrit un composant inexistant comme opérationnel.

### Phase 1 — Fondation backend

- `protoflix` démarre, valide sa configuration (échec explicite sur combinaison invalide) et s'arrête proprement sur SIGTERM dans un délai borné (test).
- `/readyz` reflète l'état réel de la base : base illisible, verrouillée ou en lecture seule ⇒ non prêt (test d'intégration). Démarrage refusé si `DATA_DIR` est sur un montage réseau (test avec système de fichiers simulé, au minimum sur la fonction de détection).
- Sauvegarde `backup create` pendant des écritures, puis restauration : `integrity_check` correct et données comparées (test).
- Migrations up/down/up sans erreur sur base vide (test).
- Authentification : création de l'administrateur initial, connexion, déconnexion, révocation, rejet après expiration (tests) ; mots de passe en Argon2id.
- Erreurs au format du contrat, avec identifiant de corrélation (tests de contrat).
- Logs JSON avec trace ID, sans secret (test de redaction).
- CI verte : lint, unit, integration, contract, build.

### Phase 2 — Bibliothèques et catalogue

- Scan du corpus : nombre d'items, de fichiers et de pistes égal au manifeste (test).
- Renommage et déplacement dans la bibliothèque : identité et progression conservées (test).
- Source démontée : aucun titre supprimé ; état `unavailable` ; restauration au retour (test de résilience).
- Fichier en cours de copie : non analysé avant stabilisation (test).
- Lien symbolique sortant de la racine : non suivi (test de sécurité).
- Interruption du scan (kill -9) puis reprise sans doublon (test).
- Correspondance ambiguë : mise en attente, non appliquée (test).
- Recherche : accents, casse et titres localisés (tests).

### Phase 3 — Lecture directe

- Décision Direct Play correcte sur toutes les fixtures compatibles du profil testé (test en table).
- Range : `206`, `Content-Range`, `416` hors limites, `ETag`/`If-Range` (tests de contrat).
- Accès refusé à un média d'une bibliothèque non autorisée (test BOLA).
- Progression idempotente ; un événement ancien n'écrase pas une position plus récente (test).
- Lecture réelle dans au moins un navigateur du banc pour au moins une fixture (e2e).

### Phase 4 — Remux et premier transcodage logiciel

- Aucun réencodage d'une piste compatible : vérifié par ffprobe sur la sortie (test média).
- Playlists HLS conformes ; segments alignés sur des keyframes (test média).
- Annulation : processus terminé, répertoire supprimé, ressources libérées (test).
- Redémarrage brutal pendant un transcodage : orphelins tués, sessions en `failed`, répertoires nettoyés (test de résilience).
- Si les workers distants sont livrés (phase 5) : worker tué pendant un job ⇒ lease expiré et job repris ailleurs ; worker de transcodage perdu ⇒ session `stalled`, puis renégociation réussie (tests de résilience).
- Diagnostic : chaque transcodage a au moins une raison stable (test).
- Mesures publiées : temps jusqu'au premier segment et latence de seek, P50/P95, sur la machine de référence.

### Phase 5 — Matériel et qualité avancée

- Chaque backend matériel déclaré `validated` a ses résultats publiés dans la matrice (§6 de la [matrice](../media/compatibility-matrix.md)).
- Repli logiciel vérifié quand le matériel échoue (test avec périphérique indisponible).
- Tone mapping validé visuellement et objectivement sur les mires du corpus, par backend.
- Resource Manager : refus ou dégradation contrôlée au-delà du budget, sans saturation machine (test de charge).

### Phase 6 — Durcissement et exploitation

- Modèle de menace revu ; tests d'intrusion automatisés (traversée, BOLA, SSRF) sans aucune lecture hors bibliothèque.
- Sauvegarde puis restauration **exécutée** sur une machine vierge (test documenté).
- Installation systemd et Docker Compose vérifiée sur une machine propre.
- Benchmark Jellyfin/Emby exécuté et publié selon le [protocole](media-corpus.md#5-protocole-de-comparaison-jellyfin--emby).

## 4. Objectifs non fonctionnels

Aucun seuil n'est fixé avant le choix de la **machine de référence** (CPU, RAM, GPU, stockage, OS, version de pilote) et de la **configuration réseau de test** (LAN gigabit ; liaison distante simulée avec débit, latence et pertes paramétrées). Ces choix font l'objet d'un ADR en phase 1.

| Objectif | Métrique | Scénario | Outil | Seuil |
|---|---|---|---|---|
| Fiabilité | Sessions ou jobs orphelins non détectés | Kill -9 pendant scan, job et transcodage, et perte d'un worker distant, ×N | Scénario de résilience + requêtes d'état | 0 (exigence) ; délai de détection à fixer |
| Lecture | Réencodages évitables | Corpus complet × profils validés | Test média (ffprobe sur la sortie) | 0 (exigence) |
| Qualité | Perte de résolution, fréquence, profondeur ou canaux non justifiée par une raison | Idem | Comparaison ffprobe source/sortie | 0 (exigence) |
| Démarrage | Négociation, premier segment, première image (client) P50/P95 | Direct Play, remux, transcode 1080p et 2160p | Traces OTel + mesure client | à fixer après machine de référence |
| Seek | Délai de repositionnement P50/P95 | Seek avant et arrière, dans et hors zone produite | Mesure client | à fixer |
| Concurrence | Sessions de transcodage simultanées sans dégradation | Montée progressive 1080p logiciel puis matériel | Générateur de charge + métriques | à fixer par classe de machine |
| Ressources | CPU, GPU, RAM, I/O par session | Mêmes scénarios | Métriques hôte + OTel | à fixer ; plafonds configurables vérifiés |
| Scan | Fichiers par minute ; reprise après arrêt | Corpus agrandi synthétiquement (N fichiers) | Métriques du scanner | à fixer |
| API | Latence et erreurs P50/P95/P99 | Navigation catalogue simulée, pendant un scan complet | Générateur de charge | à fixer |
| Base | Attente du verrou d'écriture P95/P99, durée des transactions d'écriture | Scan complet + N lectures en cours (progressions) + jobs | Métriques `protoflix_db_write_*` | à fixer ; c'est le critère de retour à une base serveur (ADR 0019) |
| Sécurité | Lectures hors bibliothèque autorisée | Suite d'intrusion automatisée | Tests de sécurité | 0 (exigence) |
| Reprise | Restauration complète | Sauvegarde → machine vierge → restauration | Procédure scriptée | Réussite complète (exigence) ; durée mesurée |

Si une cible n'est pas atteinte, le rapport indique le goulot d'étranglement mesuré et une amélioration proposée, elle aussi mesurable (brief §18).

## Mise en œuvre (lot 1f, 2026-11-05)

- Point d'entrée unique : `server/scripts/check.sh` (contrôles rapides) et `--full` (en plus : `-race`, détection d'écart sqlc, validation du contrat). C'est le même script en local et en CI.
- Gardes structurelles : `internal/archtest` vérifie les règles de dépendances sur le graphe d'imports, et un test de contrat vérifie que toute route servie figure dans `api/openapi.yaml`. Chaque garde a été validée par mutation : une violation introduite exprès le fait échouer.
- Analyse : `staticcheck` et `govulncheck`. Ce dernier n'échoue que sur une vulnérabilité atteignable depuis notre code.
- CI : `.github/workflows/server.yml`, à activer avec le dépôt distant.

