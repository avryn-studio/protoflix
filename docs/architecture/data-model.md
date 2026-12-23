# Modèle de données

> **Statut : planifié.** Aucune migration n'existe encore. Base : **SQLite embarqué** (ADR 0019). Ce document sert de base à la conception des migrations de la phase 1 (identité, jobs) puis de la phase 2 (catalogue). Le schéma définitif suivra les requêtes réelles : chaque index devra être justifié par une requête.

Conventions communes :

- tables `STRICT` ; clés primaires UUIDv7 en `BLOB` de 16 octets (ADR 0008) ;
- dates en `INTEGER`, millisecondes Unix UTC (`created_at`, `updated_at`…) ;
- booléens en `INTEGER` contraints par `CHECK (x IN (0,1))` ;
- `NOT NULL` par défaut, contraintes `CHECK` sur les énumérations (types `text` + `CHECK` plutôt que `ENUM`, plus faciles à faire évoluer) ;
- JSON (`TEXT` avec `CHECK (json_valid(x))`) réservé aux payloads versionnés et aux instantanés techniques ; dans les tableaux ci-dessous, « JSON » désigne ce type.

## 1. Identité et accès

```mermaid
erDiagram
  accounts ||--o{ account_sessions : ouvre
  devices ||--o{ account_sessions : porte
  accounts ||--o{ device_unlocks : configure
  devices ||--o{ device_unlocks : lie
  accounts ||--|| account_policies : "est régi par"
  account_policies ||--o{ policy_libraries : autorise
  accounts ||--o{ invitations : "crée (admin)"
  accounts ||--o{ audit_events : déclenche
```

| Table | Colonnes clés | Notes |
|---|---|---|
| `accounts` | `email_normalized` UNIQUE, `password_hash`, `role` ∈ {admin, adult, child}, `display_name`, `color`, `locale`, `state` | On interdit techniquement de retirer le rôle admin au dernier administrateur actif |
| `invitations` | `code_hash` UNIQUE, `created_by`, `role`, `policy_template` JSON, `expires_at`, `accepted_at`, `accepted_account_id` | À usage unique |
| `devices` | `secret_hash` UNIQUE, `name`, `client_kind`, `client_version`, `last_seen_at`, `last_ip_class` (local/remote), `revoked_at` | Pas d'IP brute conservée au-delà de la journalisation courte |
| `account_sessions` | `token_hash` UNIQUE, `account_id`, `device_id`, `state` ∈ {active, locked, revoked}, `last_used_at`, `idle_expires_at`, `absolute_expires_at` | UNIQUE (`account_id`, `device_id`) pour les sessions non révoquées |
| `device_unlocks` | (`account_id`, `device_id`) PK, `quick_code_hash`, `failed_attempts`, `locked_until` | Uniquement si la politique l'autorise |
| `account_policies` | `account_id` PK, `age_limit`, `remote_access`, `remote_max_quality`, `quick_code_allowed`, `private_quota_bytes`, `downloads_allowed`, `all_libraries` bool | |
| `policy_libraries` | (`account_id`, `library_id`) | Utilisée si `all_libraries = false` |
| `audit_events` | `actor_account_id`, `action`, `target_type`, `target_id`, `details` JSON (sans secret), `at` | Rétention configurable |

## 2. Bibliothèques et stockage

| Table | Colonnes clés | Notes |
|---|---|---|
| `libraries` | `name`, `kind` ∈ {movies, series, music, books, personal, private}, `owner_account_id` NULL sauf `private`, `settings` JSON versionné | CHECK : `kind = 'private'` ⇔ propriétaire non nul |
| `library_sources` | `library_id`, `root_path` (admin seulement), `state` ∈ {online, unavailable, permission_denied, io_error}, `state_since`, `last_seen_online_at`, `last_full_scan_at`, `confirm_window` | Mêmes états que `SourceState` côté web |
| `scan_runs` | `library_id`, `source_id`, `kind` (full, incremental, targeted), `phase`, compteurs, `started_at`, `finished_at`, `error` | Alimente la progression de scan affichée |

## 3. Catalogue

```mermaid
erDiagram
  media_items ||--o{ media_items : "parent (série › saison › épisode)"
  media_items ||--o{ editions : a
  editions ||--o{ media_versions : a
  media_versions ||--o{ media_files : "copies"
  library_sources ||--o{ media_files : héberge
  media_files ||--o{ media_streams : contient
  media_files ||--o{ chapters : contient
  media_items ||--o{ metadata_values : décrit
  media_items ||--o{ external_ids : identifie
  media_items ||--o{ artwork_assets : illustre
  media_items }o--o{ collections : regroupe
```

| Table | Colonnes clés | Notes |
|---|---|---|
| `media_items` | `library_id`, `kind` ∈ {movie, series, season, episode, personal_video, photo}, `parent_id`, `index_number` (saison ou épisode), `sort_title`, `year`, `age_rating` normalisé, `match_state` ∈ {unmatched, auto, pending_review, manual}, entrée dans la table FTS5 `search_fts` (ADR 0015) | CHECK sur la cohérence entre type et parent |
| `editions` | `item_id`, `label` (NULL = édition par défaut), `is_default` | |
| `media_versions` | `edition_id`, `label` dérivé (par exemple « 4K HDR10 »), `quality_rank` | Calculée à partir des pistes |
| `media_files` | `version_id`, `source_id`, `rel_path` (relatif à la racine, admin seulement), `size_bytes`, `mtime`, `quick_fingerprint`, `full_fingerprint` NULL, `presence` (voir ADR 0014), `presence_since`, `analysis_version`, `analyzed_at`, `container`, `duration_ms`, `bitrate`, `probe_snapshot` JSON | UNIQUE (`source_id`, `rel_path`) parmi les fichiers non supprimés |
| `media_streams` | `file_id`, `index`, `kind` ∈ {video, audio, subtitle, data}, `codec`, `profile`, `level`, `language`, `title`, `is_default`, `is_forced`, `is_hearing_impaired`, `channels`, `channel_layout`, `width`, `height`, `frame_rate` (rationnel), `bit_depth`, `pix_fmt`, `color_primaries`, `color_transfer`, `color_matrix`, `color_range`, `hdr_format` ∈ {none, hdr10, hdr10plus, hlg, dolby_vision}, `dv_profile`, `external_path` NULL | Une colonne par attribut qui sert à la décision ; le reste va dans `probe_snapshot` |
| `chapters` | `file_id`, `index`, `start_ms`, `end_ms`, `title` | |
| `metadata_values` | `item_id`, `field`, `locale`, `value` JSON, `source` (local, nfo, manual, provider:x), `confidence`, `collected_at`, `is_locked` | La valeur retenue par champ est calculée par la politique d'arbitrage ; une valeur verrouillée (`is_locked`) l'emporte |
| `external_ids` | `item_id`, `provider`, `external_id` | UNIQUE (`provider`, `external_id`, `library_id`) |
| `match_candidates` | `item_id`, `provider`, `external_id`, `score`, `reasons` JSON, `state` | File de validation des ambiguïtés |
| `artwork_assets` | `item_id`, `kind` (poster, backdrop, logo, still, thumb), `source`, `cache_key`, `width`, `height`, `dominant_color`, `focus_x` | Les champs `tint` et `focusX` du web viennent d'ici |
| `media_extras` | `item_id`, `kind` ∈ {trailer, teaser, clip}, `source` ∈ {local, youtube}, `file_id` NULL (local), `external_key` NULL (YouTube), `language` (ISO 639-1, NULL si inconnue), `name`, `official`, `provider` | Les bandes-annonces locales sont détectées au scan (`<titre>-trailer.<ext>`, dossier `trailers/`) et analysées comme tout fichier, sans être des versions de l'œuvre. Les entrées YouTube proviennent du fournisseur de métadonnées s'il est activé ; `media_extras_sync` retient quand il a été interrogé |
| `people`, `credits`, `genres`, `collections` | — | Ajoutés en phase 2 seulement si un écran les consomme |

## 4. Lecture

| Table | Colonnes clés | Notes |
|---|---|---|
| `playback_sessions` | `account_id`, `device_id`, `item_id`, `file_id`, `state` (machine à états, voir `flows.md` §8), `mode` ∈ {direct_play, remux, transcode}, `plan` JSON versionné, `plan_reasons` JSON, `network` ∈ {local, remote}, `position_ms`, `started_at`, `last_activity_at`, `expires_at`, `end_reason` | Le plan est un instantané de décision, c'est donc un usage légitime de JSON |
| `transcode_jobs` | `session_id`, `engine`, `engine_version`, `backend` (software, vaapi…), `work_dir_key`, `pid`, `host_id`, `state`, `started_at`, `heartbeat_at`, `exit_code`, `error_class` | Permet au watchdog de retrouver les orphelins après un redémarrage |
| `playback_progress` | (`account_id`, `item_id`) PK, `position_ms`, `duration_ms`, `completed`, `last_version_id`, `updated_at`, `client_event_at` | Mise à jour idempotente : on ignore un événement plus ancien que `client_event_at` |
| `watch_history` | `account_id`, `item_id`, `watched_at`, `completed` | Supprimable par l'utilisateur ; rétention configurable |
| `account_lists` | `account_id`, `item_id`, `added_at` | « Ma liste », privée |
| `title_requests` | `id`, `kind`, `tmdb_id`, `season`, `title`, `year`, `state`, `reason`, … | « Demandes » (ADR 0071) : une œuvre demandée, une seule demande ouverte par œuvre et saison |
| `title_request_askers` | `id`, `request_id`, `account_id`, `note`, `asked_at`, `arrived_at` NULL | Qui la fait, et depuis quand ce compte peut ouvrir le titre ; part avec le compte |
| `account_advice` | `from_account`, `to_account`, `item_id` UNIQUE, `note`, `sends`, `sent_at`, `dismissed_at` NULL | « Conseillé par un proche ». Les droits du destinataire se vérifient à la lecture ; il part avec l’un des deux comptes ou avec le titre |
| `account_preferences` | `account_id` PK, langues audio et sous-titres préférées, mode des sous-titres, qualité, `version` | Privée |

## 5. Jobs, téléchargements, configuration

| Table | Colonnes clés | Notes |
|---|---|---|
| `jobs` | `type`, `payload` JSON + `payload_version`, `priority`, `state` ∈ {queued, running, succeeded, retry_wait, failed, cancelled, dead_letter}, `run_at`, `attempts`, `max_attempts`, `lease_owner`, `lease_expires_at`, `heartbeat_at`, `idempotency_key`, `progress`, `last_error` JSON, `owner_account_id` NULL | Index partiel sur (`state`, `priority`, `run_at`) WHERE `state IN ('queued','retry_wait')` ; seul le coordinateur y écrit (ADR 0006, 0020) |
| `job_attempts` | `job_id`, `attempt`, `started_at`, `finished_at`, `outcome`, `error` JSON | Historique ; purge par rétention |
| `downloads` | `account_id`, `source_kind`, `route` ∈ {direct, debrid}, `source_ref` (URL ou magnet, chiffrée au repos ? **à décider**), `destination_library_id`, `state` (dont `caching`), `cached_ratio`, `bytes_total`, `bytes_done`, `job_id` | ADR 0017 |
| `debrid_accounts` | `provider` PK, `token_encrypted` BLOB (clé de secrets du serveur), `account_name`, `premium_until`, `route_torrents`, `route_hosters`, `last_checked_at`, `last_error` JSON | Une ligne par fournisseur ; le jeton n'est jamais renvoyé ni journalisé (ADR 0017) |
| `uploads` | `account_id`, `library_id`, `upload_key`, `declared_size`, `received_bytes`, `state`, `expires_at` | ADR 0018 |
| `settings` | `key` PK, `value` JSON, `updated_by`, `updated_at` | Configuration modifiable à chaud, hors secrets |
| `server_instance` | `id`, `schema_version`, `first_started_at`, `last_build` | Une seule ligne |

## 6. Points volontairement ouverts

- Purge de `job_attempts`, `audit_events` et `watch_history` par rétention, par lots pour ne pas monopoliser l'écrivain unique.
- Table `workers` (identité, jeton haché, capacités annoncées, dernière activité) quand les workers distants seront implémentés (ADR 0020).
- Chiffrer au repos les URL de téléchargement, qui peuvent contenir des jetons ? Proposé : oui, avec la clé du serveur.
- Musique : albums et pistes dans `media_items`, artistes à côté (ADR 0025). Listes de lecture et fournisseurs de métadonnées à venir.
- Livres (ADR 0073) : `books`, `book_authors`, `book_files` (liés à `media_files`), `book_covers`, `book_progress` et `book_bookmarks` par compte ; rien dans `media_items`.
- Traductions des livres (ADR 0076) : `book_translations` (état, estimation, consommation, termes), `book_translation_passages` (passages déjà traduits, effacés une fois le livre fini), `book_page_texts` (pages scannées, telles que le modèle les a lues ; du fichier, elles servent à toutes les langues), `book_translation_progress` et `book_translation_bookmarks` (place et marque-pages posés dans une traduction)
