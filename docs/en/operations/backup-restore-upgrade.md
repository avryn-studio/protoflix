<!-- translated from docs/operations/backup-restore-upgrade.md sha256:4b1684eff55c371fbda3ca57ca3efc4dde2ae9ba4244f7b2afb69742c1bca78f -->

# Backup, restore and upgrades

> Status as of 2026-11-05 (batch 1b): **the database is covered**. `protoflix backup create`, `backup verify`, `backup restore`, `migrate up` and `migrate status` are implemented and tested (integration tests on a real SQLite file, on Windows and on Linux with `-race`). The archive of the rest of `DATA_DIR`, the `manifest.json` and scheduling remain **planned** (phase 6). A procedure is only valid once it has been **tested end to end**.

## 1. What is backed up

| Item | Included | Method |
|---|---|---|
| SQLite database `protoflix.db` (catalogue, manual corrections, accounts, devices, progress, "My list", history, jobs, audit) | **Yes** | consistent hot copy through `VACUUM INTO` or SQLite's online backup API |
| Private libraries of accounts (`PRIVATE_DIR`) | **To be decided**: potentially large volume; proposed: excluded by default like media, with an option to include them | separate archive if included |
| Rest of `DATA_DIR` (encryption key for secrets, original artwork, local configuration, subtitles kept in `subtitles/`), **excluding** `protoflix.db`, `-wal`, `-shm` and `backups/` | **Yes** | file archive |
| Encryption key `DATA_DIR/protoflix.key` | **Yes, to be copied with the database**: `protoflix backup create` currently copies only the database, so back this file up yourself until the `DATA_DIR` archive exists. Without it, the secrets sealed in the database (Freebox token, debrider tokens, IPTV addresses, second factors, push keys) are lost. The server then refuses to start and says how many secrets are affected: put the key back from its backup, or start once with `PROTOFLIX_NEW_SECRETS_KEY=1` to go on with a new key and enter those secrets again. To change the key (suspected leak): `protoflix secrets rotate`, server stopped (see `docs/en/security/secrets-and-privacy.md` §2). | manual copy, permissions 600 |
| Configuration file and secrets files | **Yes**, separately and protected | encrypted copy by the administrator |
| `CACHE_DIR`, `TRANSCODE_DIR` | No | regenerable |
| **Original media** | **No** | The administrator's responsibility (their volume makes an application-level backup unrealistic). ProtoFlix never claims to back them up. |

Backups contain private data of accounts (history, "My list", possibly private libraries): store them encrypted and with restricted permissions.

The encryption key for secrets (`DATA_DIR`) and the database must be restored **together**; without the key, the secrets stored in the database (provider API keys) cannot be recovered and must be entered again.

## 2. Backup

Command: `protoflix backup create [-o <file>]`, by default `DATA_DIR/backups/protoflix-<timestamp>.db`. It works **with the service running**: it opens its own connection, and in WAL mode reading does not block the server.

**Implemented**:

- `protoflix-<timestamp>.db`: consistent copy of the database through `VACUUM INTO`. It is compact, without `-wal` or `-shm` files, with `0600` permissions, and checked by `PRAGMA integrity_check` before being declared successful. An existing destination is never overwritten.
- `protoflix backup verify <file>` checks the integrity of a backup at any time.

**Planned** (phase 6):

- `protoflix-<timestamp>-data.tar.zst`: the rest of `DATA_DIR` (excluding the database and `backups/`);
- `manifest.json`: server version, schema version, embedded SQLite version, SHA-256 checksums of the files.

**Never copy `protoflix.db` by hand while the service is running**, and never copy or delete `protoflix.db-wal` or `protoflix.db-shm` separately: in WAL mode, committed transactions may exist only in the `-wal`, and a partial copy gives an inconsistent or corrupt database. For a manual backup without the command, you must **stop the service** and then copy `protoflix.db`, `-wal` and `-shm` together.

Manual equivalent, with the service running, using the host's `sqlite3` tool if it is installed:

```bash
sqlite3 /var/lib/protoflix/protoflix.db "VACUUM INTO '/var/backups/protoflix/protoflix-$(date +%Y%m%dT%H%M%S).db'"
```

```bash
tar --zstd -cf protoflix-data.tar.zst -C /var/lib/protoflix --exclude='./protoflix.db*' --exclude='./backups' .
```

Recommendations: a scheduled daily backup (systemd timer or internal job), a retention of 7 daily and 4 weekly backups, and a copy off the machine. Local backups in `DATA_DIR/backups/` do not protect against losing the disk. The backup does not stop the service: `VACUUM INTO` reads a consistent snapshot, and concurrent writes wait at most for the duration of the copy, to be measured on the reference library. The `DATA_DIR` archive may contain an artwork file that is being written, with no consequence for consistency, because it can be downloaded again.

## 3. Restore

Procedure:

1. Install the **same version** of ProtoFlix as the backup's, or a newer one (see §4.2).
2. Stop the service.
3. Run the restore under the service account:

```bash
sudo -u protoflix protoflix backup restore /var/backups/protoflix/protoflix-20261105T030000Z.db
```

   The command (**implemented**):
   - refuses to run if a server is using the data directory (instance lock);
   - checks the integrity of the backup **before** touching anything;
   - **keeps** the current database and its `-wal` and `-shm` files, renamed with the suffix `.before-restore-<timestamp>`. Only the copies of the **last 3** restores stay: each is a whole database, with the data of accounts deleted since (audit V1, 7.1);
   - copies the backup in its place, then checks the result again.

4. Restore the rest of `DATA_DIR` and check owner and permissions (`0750` for the directory, `0600` for `protoflix.db` and the key).
5. Start the service. If the backup has an older schema, the server asks for `protoflix migrate up` (or applies it if `PROTOFLIX_AUTO_MIGRATE=true`, after a new backup). Planned (phase 2): a **reconciliation** of the libraries then checks that the files are present without deleting anything.
6. Check: `protoflix doctor`, number of titles, progress of a test account.

**Tests**: `internal/sqlitedb` already covers backup of an open database → modification → restore → original value found again, as well as the refusal of a corrupt backup. Planned (phase 6): the same scenario on a reference library, comparing accounts and a sample of objects, and a backup taken **during** sustained concurrent writes.

## 4. Migrations

### 4.1 Policy

- Versioned SQL migrations (`goose`, ADR 0005), embedded in the binary, applied at start-up by the **coordinator**, the only process that opens the database (ADR 0019, 0020). The **instance lock** `DATA_DIR/protoflix.lock` (a small SQLite database held under an exclusive lock, released by the system even after an abrupt stop) prevents two coordinators, a migration and a server, or a restore and a server, from working on the same `DATA_DIR` at the same time.
- **Start-up**: a **new** database (schema 0) is initialised directly, since there is nothing to lose. An **existing** database that is behind is migrated only by `protoflix migrate up` or with `PROTOFLIX_AUTO_MIGRATE=true` (the Docker image's value). Otherwise the server refuses to start and gives the command to run. A database **newer** than the binary is always refused.
- **Forward only in production.** `down` migrations exist for development and tests; they are not a rollback strategy.
- **Automatic backup before migration** (implemented): before migrating an existing database, a verified copy is written to `DATA_DIR/backups/pre-migrate-v<version>-<timestamp>.db`. If the backup fails, nothing is migrated. If a migration fails, it is rolled back (one transaction per migration), and the error message gives the path of the backup; the next tries, for a day, keep that first copy instead of adding more. After a successful migration, only the **3 newest** `pre-migrate-v*` copies stay: each holds the whole database, deleted accounts included (audit V1, 7.1). Backups made with `protoflix backup create` are never removed.
- **N-1 compatibility**: a version N must be able to start on a schema migrated by N, and a version N-1 that is shutting down must not break during the migration. In practice, destructive changes (dropping/renaming a column) are made over two versions: addition + double write in N, removal in N+1 (expand/contract pattern).
- Long migrations (reindexing, backfilling): run as background jobs after start-up rather than in the blocking migration, if they exceed a budget of a few seconds on the reference library.
- The SQLite engine is embedded in the binary: there is **no engine version upgrade** for the administrator to manage. The SQLite file format is backward compatible. A driver update that would change the SQLite version is noted in `CHANGELOG.md`.
- The limits of `ALTER TABLE` in SQLite (recreate the table, copy, rename) are handled in the migrations themselves (ADR 0005).

### 4.2 Restoring an old backup on a recent version

Supported: a backup from a version N can be restored under N+k, with the migrations bringing the schema up to date. Not supported: restoring a backup with a **newer** schema than the binary (the server refuses to start with an explicit message).

## 5. Upgrade

Target procedure:

1. Read the release notes (`CHANGELOG.md`): configuration changes, long migrations, API deprecations.
2. Backup (automatic before migration, §4.1).
3. Graceful shutdown: `SIGTERM` ⇒ the server stops accepting new sessions, lets current requests finish (configurable delay, 20 s by default), cleanly stops the FFmpeg processes, returns job leases, performs a WAL checkpoint, then closes the database and exits. Remote workers see the internal API as unavailable and reconnect with backoff. Current playbacks are interrupted; clients resume at the last durable position.
4. Replace the binary or the image.
5. Start: migrations, then `/readyz` switches to ready.
6. Rollback: reinstall the old version **and** restore the pre-migration backup if the schema has changed.

The "Updates" module (ADR 0027) does all of this in one click in the administration, or on its own at night, and rolls back if the new version does not respond within its 5 minutes. The result of the last attempt can be read in `GET /api/v1/admin/updates`, and the details in `journalctl -u protoflix-update`.

## 6. Provenance of binaries

**Checking a package downloaded by hand** (from the release after 2026-12-10). Each release folder (`https://updates.protoflix.club/stable/<version>/`) carries `SHA256SUMS` and its signature `SHA256SUMS.sig`, made with the release key. The public key is in this repository: `deploy/package/release-key.pem`. Take it from GitHub, not from the update server:

```bash
openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum --ignore-missing -c SHA256SUMS
```

`compose.yaml` is there too, covered by the signature. The image is still pulled by its `:latest` tag at the first install: automatic updating then replaces the container with the digest each release signs, and a pinned compose would bring the old image back at the next `docker compose up` (audit V1, 8.1).

Still to do:

- SBOM including the distributed FFmpeg binary and its build options;
- reproducible builds to be evaluated (Go makes them easier; FFmpeg and the base image make them harder).

One-click or automatic updating (ADR 0027) only runs a version signed by the project, verified by the binary already installed. The module that contacts the source is disabled by default (`secrets-and-privacy.md` §7).

The only exception to downloading code, and at the administrator's request: external modules (ADR 0024), signed, confined in their own process and outside the binary. They never modify the server. Their data is in `DATA_DIR/modules/` and **is not yet included in `protoflix backup`**: back it up with `DATA_DIR`.
