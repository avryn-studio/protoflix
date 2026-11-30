# Architecture de ProtoFlix — vue d'ensemble

> État au 2026-11-05 : **phase 0 (cadrage) terminée en première version, phase 1 commencée.** Seul un squelette Go est implémenté : configuration, cycle de vie, `/livez`, `/readyz` et `/api/v1/server/info`. Tout le reste de ce dossier est **planifié** et non implémenté.

## Sommaire

| Document | Contenu |
|---|---|
| [domains.md](domains.md) | Domaines, responsabilités, frontières et dépendances autorisées |
| [data-model.md](data-model.md) | Modèle conceptuel et tables SQLite proposées |
| [flows.md](flows.md) | Les 12 flux du brief en diagrammes de séquence |
| [roadmap.md](roadmap.md) | Lots livrables et critères d'acceptation |
| [risks.md](risks.md) | Risques, licences et décisions soumises à validation humaine |
| [frontend.md](frontend.md) | Client web : état des lieux, architecture cible, pages, composants et lots de travail |
| [../adr/](../adr/README.md) | Décisions architecturales |
| [../api/](../api/conventions.md) | Conventions d'API ; contrat dans [`/api/openapi.yaml`](../../api/openapi.yaml) |
| [../media/](../media/) | Décision de lecture, moteur de transcodage, matrice de compatibilité |
| [../security/](../security/) | Modèle de menace, authentification, durcissement du transcodeur |
| [../operations/](../operations/) | Déploiement, sauvegarde, observabilité |
| [../testing/](../testing/) | Stratégie de tests et corpus média |

## 1. Vision et hypothèses

ProtoFlix est un serveur multimédia auto-hébergé, à usage personnel et non commercial (voir [`PRODUCT.md`](../../PRODUCT.md)). Sa valeur propre se mesure sur quatre points :

- une **décision de lecture expliquée** ;
- des **capacités déclarées seulement une fois testées** ;
- une **bibliothèque qui ne disparaît pas** ;
- des **comparaisons reproductibles**.

Hypothèses retenues, réversibles :

| Hypothèse | Conséquence |
|---|---|
| Une seule machine domestique, Linux x86_64 | Monolithe modulaire, un binaire, base SQLite embarquée (ADR 0019) |
| De 1 à environ 20 comptes, quelques lectures simultanées | Pas de distribution ni de cache partagé ; limites de ressources plutôt que montée en charge horizontale |
| Bibliothèques de 1 à 100 To, de 1 000 à 100 000 fichiers, souvent sur NAS | Scanner incrémental et réconciliation, états de stockage explicites, aucune suppression implicite |
| Workers séparés possibles plus tard (GPU, proximité du NAS) | Coordinateur unique détenteur de la base, workers par API interne (ADR 0020) |
| Clients : web desktop d'abord, natifs ensuite | Contrat REST unique, HLS fMP4 et HTTP Range |
| Accès distant via reverse proxy HTTPS | En-têtes de proxy de confiance configurés explicitement, droits d'accès distant par compte |

**Écarts avec le brief d'origine** : le brief mentionne un frontend Svelte ; le client réel est en React 19 (`web/`). Le brief parle de « profils » ; le produit a retenu des **comptes individuels** (ADR 0009). Le brief impose PostgreSQL ; il est remplacé par SQLite embarqué pour la simplicité d'installation (ADR 0019), avec des workers séparables via une API interne (ADR 0020). Le brief ne mentionne ni téléchargements ni bibliothèque privée ; ils sont ajoutés par les ADR 0017 et 0018. La musique et la TV en direct sont maquettées côté web, mais **sans partie serveur** en V1.

## 2. Architecture cible

```mermaid
flowchart LR
  subgraph Clients
    W[Client web React]
    N[Apps natives — futures]
  end
  RP[Reverse proxy HTTPS]
  subgraph P["protoflix (binaire unique)"]
    direction TB
    API["rôle api<br/>transport/httpapi · SSE"]
    WK["rôle worker<br/>jobs durables"]
    SC["rôle scanner<br/>découverte · réconciliation"]
    subgraph D[Domaines]
      ID[identity] --- LIB[library] --- CAT[catalog]
      MD[metadata] --- MA[mediaanalysis] --- PB[playback]
      TR[transcoding] --- JB[jobs] --- ST[storage]
      DL[downloads] --- SR[search] --- AD[admin]
    end
    API --> D
    WK --> D
    SC --> D
  end
  PG[(SQLite embarqué<br/>disque local)]
  RW["worker distant — optionnel<br/>(GPU, proche du NAS)"]
  RW -. "API interne /internal/v1<br/>jobs.Source · Engine distant" .-> API
  FF[[ffmpeg / ffprobe<br/>processus enfants]]
  FS[(Disques locaux<br/>montages SMB/NFS)]
  TMP[(Cache · segments<br/>quotas)]
  EXT{{Fournisseurs de<br/>métadonnées — optionnels}}
  W & N --> RP --> API
  D --> PG
  TR --> FF
  MA --> FF
  ST --> FS
  TR --> TMP
  MD -.client sortant protégé SSRF.-> EXT
```

Lecture du schéma :

- Les clients ne parlent qu'au rôle `api`.
- Le processus qui porte le rôle `api` est le **coordinateur** : seul à ouvrir la base SQLite, il détient la file de jobs, les sessions et le catalogue. Les rôles `worker` et `scanner` du même processus passent par les mêmes interfaces (`jobs.Source`, `transcoding.Engine`) qu'un worker distant, qui lui parle au coordinateur par une API interne et ne voit jamais la base (ADR 0020).
- FFmpeg ne tourne jamais dans le processus Go. Ce sont des processus enfants supervisés, aux entrées limitées par la couche `storage`.
- Aucun appel sortant n'a lieu sans configuration explicite de l'administrateur.

## 3. Arborescence du dépôt

```text
api/openapi.yaml                 contrat partagé (ADR 0007)
server/
  cmd/protoflix/                 point d'entrée : serve | migrate | config | version
  internal/
    app/                         assemblage, cycle de vie, rôles
    platform/                    config, logging, buildinfo, apierror, telemetry, clock
    transport/httpapi/           routage, middlewares, handlers, SSE
    identity/                    comptes, invitations, appareils, sessions, politiques
    library/                     bibliothèques, sources, états de stockage
    catalog/                     œuvres, éditions, versions, fichiers, pistes
    scanner/                     découverte, stabilisation, réconciliation
    mediaanalysis/               interface Prober + adaptateur ffprobe
    metadata/                    providers, matching, arbitrage, provenance
    storage/                     racines autorisées, chemins sûrs, accès fichiers
    device/                      profils de capacités client
    playback/                    moteur de décision, sessions, progression
    transcoding/                 plans, Resource Manager, Engine + adaptateur ffmpeg
    subtitles/                   découverte, extraction, conversion
    jobs/                        file durable (coordinateur), interface Source locale ou distante
    downloads/                   (ADR 0017, désactivé par défaut)
    search/                      recherche SQLite FTS5
    admin/                       diagnostics, actions d'exploitation
    sqlitedb/                    ouverture (PRAGMA), écrivain unique, lecteurs, transactions, code sqlc généré
    workerapi/                   API interne coordinateur ↔ workers (planifié, ADR 0020)
  migrations/                    SQL goose embarqué
  queries/                       sources SQL pour sqlc
  testdata/                      fixtures légales et contrats
deploy/{systemd,docker}/
docs/
web/                             client web (hors périmètre backend)
```

Un dossier n'est créé qu'au moment où il reçoit du code. L'arborescence ci-dessus est la cible, pas l'état actuel.

## 4. Règles de dépendance

Détail dans [domains.md](domains.md). En résumé :

1. Les domaines définissent leurs interfaces (« ports ») là où ils en ont besoin. Les adaptateurs (`sqlitedb`, `ffmpeg`, `ffprobe`, providers HTTP) les implémentent.
2. `transport/httpapi` dépend des services de domaine, jamais l'inverse.
3. Seul `storage` ouvre des fichiers de bibliothèque. Seul `transcoding/ffmpeg` et `mediaanalysis/ffprobe` lancent des processus.
4. Pas de package `utils` ni `common`. Les types partagés vivent dans `platform`, en petit nombre et avec un propriétaire clair.
5. Les règles sont vérifiées en CI par un test d'architecture qui analyse les imports (`go list -deps`).

## 5. Réponses aux questions du brief (§21)

| # | Question | Réponse | Référence |
|---|---|---|---|
| 1 | Binaire unique ou plusieurs ? | Un binaire, plusieurs rôles | ADR 0002 |
| 2 | Routeur HTTP ? | `net/http.ServeMux` standard | ADR 0003 |
| 3 | `pgx` + `sqlc` ? | PostgreSQL écarté au profit de SQLite embarqué (`modernc.org/sqlite` + `sqlc`) pour la simplicité d'installation et de mise à jour | ADR 0019 (remplace 0004) |
| 4 | Migrations ? | `goose` v3 embarqué, SQL uniquement | ADR 0005 |
| 5 | File de jobs sans contention ? | Coordinateur seul écrivain, lease + heartbeat + backoff, workers locaux ou distants ; benchmark défini | ADR 0006, 0020 |
| 6 | Quels endpoints en REST, HTTP direct ou HLS ? | REST pour les commandes, HTTP Range pour Direct Play, HLS pour remux et transcodage | ADR 0011 |
| 7 | Protocole de base ? | HLS fMP4 une rendition ; exceptions : Direct Play | ADR 0011 |
| 8 | Profils de capacités client ? | Profils nommés versionnés ∩ déclaration validée, profil prudent par défaut | `docs/media/playback-decision.md` |
| 9 | Modèle œuvre, édition, version, fichier, piste ? | Hiérarchie en couches | ADR 0014, [data-model.md](data-model.md) |
| 10 | Matching sans faux positifs ? | Seuil strict et file de validation humaine | [flows.md](flows.md) §4 |
| 11 | GStreamer ? | Non en V1, réévalué sur cas mesuré | ADR 0010 |
| 12 | GPU officiellement supportés ? | **Aucun avant validation sur banc**. Candidats : Intel VA-API/QSV, NVIDIA NVENC | `docs/media/transcoding-engine.md` |
| 13 | FFmpeg face aux fichiers hostiles ? | Processus isolé, liste blanche de protocoles, rlimits, compte dédié | `docs/security/transcoder-hardening.md` |
| 14 | Accès distant sans exposer l'administration ? | Reverse proxy, droits d'accès distant par compte, adresse d'écoute admin séparée pour métriques et pprof | `docs/security/` |
| 15 | Quand ajouter Redis ? | Critères mesurés | ADR 0013 |
| 16 | Quand séparer en services ? | Dégradation P95 mesurée ou hôte GPU distinct → workers distants ; plusieurs coordinateurs → retour à une base serveur | ADR 0002, 0019, 0020 |
| 17 | Licences ? | Audit FFmpeg et SBOM ; fournisseurs de métadonnées et BitTorrent soumis à validation humaine | ADR 0010, 0016, 0017 |
| 18 | Comparaison avec Jellyfin et Emby ? | Protocole publié | `docs/testing/media-corpus.md` |
