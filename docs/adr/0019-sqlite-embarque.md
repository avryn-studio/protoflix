# ADR 0019 — SQLite embarqué comme base de données

- **Statut** : Accepté (choix de l'utilisateur, 2026-11-05), **implémenté au lot 1b**. **Remplace l'ADR 0004** (PostgreSQL, pgx, sqlc).
- **Date** : 2026-11-05

## Contexte

Le brief retenait PostgreSQL. Mais ProtoFlix est installé par des personnes qui n'ont jamais lu le code, sur un mini-PC ou un NAS (principe 4 de `PRODUCT.md`). PostgreSQL leur impose un deuxième service à installer, sécuriser et superviser. Surtout, il impose des **montées de version majeure** (`pg_upgrade` ou export puis réimport), une source connue de pannes chez les auto-hébergeurs.

On a écarté l'idée d'embarquer PostgreSQL en le pilotant comme processus enfant. ProtoFlix porterait alors les mises à jour majeures de PostgreSQL sur des machines tierces, livrerait chaque correctif de sécurité du moteur et devrait produire des binaires pour chaque architecture.

Les produits comparables (Plex, Jellyfin, Emby) utilisent SQLite.

## Décision

- **SQLite embarqué**, version 3.53.x au moment de la vérification. Le fichier de base est placé dans `PROTOFLIX_DATA_DIR`, par défaut `protoflix.db`.
- **Pilote `modernc.org/sqlite`** v1.61.1 (SQLite 3.54.1 embarqué), en Go pur sans cgo : binaire unique et compilation croisée simple vers ARM64. **Mesuré au lot 1b** face à `mattn/go-sqlite3` (cgo) : coût équivalent pour une transaction d'écriture validée, de 20 à 50 % plus lent sur le travail CPU (gros parcours, tris), avec des valeurs absolues de l'ordre de la microseconde par ligne. On garde `modernc`. Détails et protocole : [`docs/testing/benchmarks/sqlite-drivers/`](../testing/benchmarks/sqlite-drivers/README.md). La bascule reste possible derrière `database/sql`.
- **`sqlc`** 1.31.1 (moteur SQLite, tables `STRICT` reconnues), lancé par son image Docker officielle (`server/scripts/sqlc.sh`), pour les requêtes typées en SQL explicite. Les requêtes dynamiques sont écrites à la main avec des paramètres liés.
- **Règles d'usage obligatoires** :
  1. `journal_mode=WAL`, `synchronous=NORMAL`, `foreign_keys=ON`, `busy_timeout` à 5 s, appliqués à **chaque** connexion ;
  2. **une seule connexion d'écriture**, avec transactions `BEGIN IMMEDIATE`, et un groupe de connexions en lecture seule ;
  3. des transactions d'écriture **courtes** : aucun appel réseau, ni FFmpeg, ni E/S de fichier média pendant qu'elles sont ouvertes ;
  4. des écritures regroupées par lots pour les flux volumineux (résultats de scan, progressions) ;
  5. des tables `STRICT`, des contraintes `CHECK`, `NOT NULL` et des clés étrangères ;
  6. la base **sur un disque local**. Au démarrage, le serveur refuse un système de fichiers réseau (SMB, NFS) pour `DATA_DIR`, avec un message explicite. Le verrouillage de SQLite n'y est pas fiable.
- **Types** :
  - identifiants UUIDv7 générés en Go et stockés en `BLOB` de 16 octets ;
  - dates en `INTEGER` (millisecondes Unix UTC) ;
  - JSON en `TEXT` validé par `json_valid`, ou en JSONB binaire SQLite quand c'est utile ;
  - booléens en `INTEGER` contraints à 0 ou 1.
- **Recherche** : FTS5 avec le tokenizer `unicode61 remove_diacritics 2`, et trigrammes FTS5 pour la tolérance aux fautes (ADR 0015 révisé).
- **Sauvegarde** : `VACUUM INTO` ou l'API de sauvegarde en ligne, avec l'application démarrée, vers un fichier cohérent (voir `docs/operations/backup-restore-upgrade.md`). Une sauvegarde automatique précède chaque migration.
- **Seul le processus coordinateur** (rôle `api`, voir ADR 0020) ouvre la base. Aucun autre processus ni aucune autre machine n'y accède directement.

## Alternatives

| Option | Pourquoi elle est écartée |
|---|---|
| PostgreSQL séparé (ADR 0004) | Deuxième service et mises à jour majeures à la charge de l'administrateur |
| PostgreSQL piloté par ProtoFlix | Les mises à jour majeures et les correctifs du moteur deviennent notre charge, sans filet |
| Proposer les deux bases | Requêtes, migrations, file de jobs et recherche à écrire et tester deux fois |
| Bases clé-valeur (bbolt, Pebble) | Pas de SQL, de contraintes ni de recherche plein texte : le modèle catalogue en souffrirait |

## Conséquences

- (+) Un seul binaire et un seul fichier de données. Mises à jour sans migration de moteur, sauvegarde et restauration simples à tester. Empreinte mémoire minimale.
- (−) Un seul écrivain à la fois, ce qui impose la discipline ci-dessus, vérifiée en revue de code et par un test de charge d'écriture.
- (−) La base n'est pas partageable entre processus ou machines. Les workers séparés passent donc par une API (ADR 0020).
- (−) Moins de types natifs : la validation est faite côté Go et par des `CHECK`.

## Critères pour revenir à PostgreSQL (nouvel ADR requis)

- l'attente sur le verrou d'écriture dépasse la cible P95 de façon répétée sur la machine de référence, **après** optimisation (lots, index) ;
- ou un besoin de plusieurs coordinateurs actifs : haute disponibilité, plusieurs instances `api` derrière un équilibreur.

Les domaines n'accèdent aux données que par leurs interfaces (`ports`), et le SQL reste majoritairement standard. Une migration resterait donc un projet circonscrit à la couche persistance et au script de transfert des données.

## Sources (vérifiées le 2026-11-05)

- <https://sqlite.org/> (3.53.3 du 2026-06-26 sur la page officielle ; 3.53.4 du 2026-07-24 selon versio.io, à confirmer) ;
- <https://sqlite.org/wal.html>, <https://sqlite.org/useovernet.html>, <https://sqlite.org/fts5.html>, <https://sqlite.org/stricttables.html> ;
- `modernc.org/sqlite` : <https://gitlab.com/cznic/sqlite> (v1.49.0 apporte SQLite 3.53.0, 2026-04-17 ; versions ultérieures à confirmer avec `go list -m -versions`) ;
- sqlc : moteur SQLite basé sur `modernc.org/sqlite` depuis v1.25.0 (<https://github.com/sqlc-dev/sqlc/releases>) ;
- goose : dialecte `sqlite3` pris en charge.
