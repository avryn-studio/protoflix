-- ---------- Identification ----------

-- name: FilesToIdentify :many
SELECT id, rel_path, size_bytes, quick_fingerprint, tags FROM media_files
WHERE source_id = sqlc.arg(source_id) AND identify_state = 'pending' AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals))
  AND (sqlc.arg(analysed_only) = 0 OR analysis_version > 0)
ORDER BY rel_path LIMIT sqlc.arg(lim);

-- name: CountFilesToIdentify :one
SELECT count(*) FROM media_files WHERE source_id = ? AND identify_state = 'pending' AND (presence = 'present' OR id IN (SELECT file_id FROM media_arrivals));

-- name: SetIdentifyState :exec
UPDATE media_files SET identify_state = sqlc.arg(state), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: LinkFile :exec
UPDATE media_files SET version_id = sqlc.arg(version_id), identify_state = 'linked', updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: FindTopItem :one
SELECT id FROM media_items WHERE library_id = ? AND kind = ? AND match_key = ? AND parent_id IS NULL;

-- name: FindItemByExternalID :one
SELECT i.id, i.kind FROM external_ids x JOIN media_items i ON i.id = x.item_id
WHERE x.library_id = ? AND x.provider = ? AND x.external_id = ?;

-- name: FindChildItem :one
SELECT id FROM media_items WHERE parent_id = ? AND index_number = ?;

-- name: InsertItem :exec
INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
                         match_state, added_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'unmatched', ?, ?, ?);

-- name: InsertExternalID :exec
INSERT OR IGNORE INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, ?, ?);

-- name: FindEdition :one
SELECT id FROM editions WHERE item_id = ? AND label = ?;

-- name: InsertEdition :exec
INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, ?, ?);

-- name: FindCopyVersion :one
-- An identical file (same size and quick fingerprint) already in the
-- edition: the new file is a copy of that version.
SELECT f.version_id FROM media_files f JOIN media_versions v ON v.id = f.version_id
WHERE v.edition_id = sqlc.arg(edition_id) AND f.size_bytes = sqlc.arg(size_bytes)
  AND f.quick_fingerprint = sqlc.arg(fingerprint) AND f.presence <> 'deleted' AND f.id <> sqlc.arg(file_id)
LIMIT 1;

-- name: InsertVersion :exec
INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?);

-- name: UpsertMetadataValue :exec
INSERT INTO metadata_values (item_id, field, source, value, collected_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (item_id, field, source) DO UPDATE SET value = excluded.value, collected_at = excluded.collected_at;

-- name: ItemMetadataValues :many
SELECT field, source, value, is_locked, collected_at FROM metadata_values WHERE item_id = ?;

-- name: CountExternalIDs :one
SELECT count(*) FROM external_ids WHERE item_id = ?;

-- name: UpdateItemResolved :exec
UPDATE media_items
SET title = sqlc.arg(title), sort_title = sqlc.arg(sort_title), original_title = sqlc.arg(original_title),
    year = sqlc.narg(year), synopsis = sqlc.arg(synopsis), age_min = sqlc.narg(age_min), genres = sqlc.arg(genres),
    -- Manual values decide; an ambiguous item stays in review until a
    -- provider match (or manual values) settles it.
    match_state = CASE WHEN sqlc.arg(match_state) = 'manual' THEN 'manual'
                       WHEN match_state = 'pending_review' THEN 'pending_review'
                       ELSE sqlc.arg(match_state) END,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- ---------- Browsing ----------

-- Top-level items of visible libraries that still have at least one file
-- that is not deleted. age_limit 99 means no limit; under a limit, items of
-- unknown age are hidden. libs is a JSON array of hex ids: sqlc.slice
-- cannot be mixed with numbered parameters on SQLite (it shifts them).

-- The libraries are filtered without their index (the unary +): through it, SQLite took every
-- top item of the libraries, then sorted them, for each page; by the order's index it stops at the
-- page (audit V1, 13.1: 25 ms against 0.8 ms per page on 3,000 films).
-- name: ListItemsByAdded :many
SELECT i.* FROM media_items i
WHERE i.parent_id IS NULL AND i.kind <> 'album' AND +i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(sqlc.arg(hidden)))
  AND (sqlc.narg(kind) IS NULL OR i.kind = sqlc.narg(kind))
  AND (sqlc.narg(genre) IS NULL OR EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) = lower(sqlc.narg(genre))))
  AND (sqlc.narg(person) IS NULL OR EXISTS (SELECT 1 FROM item_credits c WHERE c.item_id = i.id AND c.person_id = sqlc.narg(person)))
  AND (sqlc.narg(collection) IS NULL OR EXISTS (SELECT 1 FROM item_collections ic WHERE ic.item_id = i.id AND ic.collection_id = sqlc.narg(collection)))
  AND ((sqlc.narg(words) IS NULL AND sqlc.narg(tri) IS NULL) OR i.id IN (
       SELECT sw.item_id FROM search_words sw WHERE sqlc.narg(words) IS NOT NULL AND search_words MATCH sqlc.narg(words)
       UNION ALL SELECT st.item_id FROM search_trigrams st WHERE sqlc.narg(tri) IS NOT NULL AND search_trigrams MATCH sqlc.narg(tri)))
  AND (sqlc.narg(year_min) IS NULL OR i.year >= sqlc.narg(year_min))
  AND (sqlc.narg(year_max) IS NULL OR i.year <= sqlc.narg(year_max))
  AND (sqlc.narg(quality) IS NULL OR EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
              JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
                AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
              WHERE d.root_id = i.id AND ((sqlc.narg(quality) = '2160p' AND (s.width >= 3200 OR s.height >= 1800))
                OR (sqlc.narg(quality) = 'hdr' AND s.hdr IN ('hdr10', 'hlg', 'dolby_vision')))))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND (sqlc.narg(after_added) IS NULL OR i.added_at < sqlc.narg(after_added)
       OR (i.added_at = sqlc.narg(after_added) AND i.id < sqlc.arg(after_id)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY i.added_at DESC, i.id DESC LIMIT sqlc.arg(lim);

-- name: ListItemsByTitle :many
SELECT i.* FROM media_items i
WHERE i.parent_id IS NULL AND i.kind <> 'album' AND +i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(sqlc.arg(hidden)))
  AND (sqlc.narg(kind) IS NULL OR i.kind = sqlc.narg(kind))
  AND (sqlc.narg(genre) IS NULL OR EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) = lower(sqlc.narg(genre))))
  AND (sqlc.narg(person) IS NULL OR EXISTS (SELECT 1 FROM item_credits c WHERE c.item_id = i.id AND c.person_id = sqlc.narg(person)))
  AND (sqlc.narg(collection) IS NULL OR EXISTS (SELECT 1 FROM item_collections ic WHERE ic.item_id = i.id AND ic.collection_id = sqlc.narg(collection)))
  AND ((sqlc.narg(words) IS NULL AND sqlc.narg(tri) IS NULL) OR i.id IN (
       SELECT sw.item_id FROM search_words sw WHERE sqlc.narg(words) IS NOT NULL AND search_words MATCH sqlc.narg(words)
       UNION ALL SELECT st.item_id FROM search_trigrams st WHERE sqlc.narg(tri) IS NOT NULL AND search_trigrams MATCH sqlc.narg(tri)))
  AND (sqlc.narg(year_min) IS NULL OR i.year >= sqlc.narg(year_min))
  AND (sqlc.narg(year_max) IS NULL OR i.year <= sqlc.narg(year_max))
  AND (sqlc.narg(quality) IS NULL OR EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
              JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
                AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
              WHERE d.root_id = i.id AND ((sqlc.narg(quality) = '2160p' AND (s.width >= 3200 OR s.height >= 1800))
                OR (sqlc.narg(quality) = 'hdr' AND s.hdr IN ('hdr10', 'hlg', 'dolby_vision')))))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND (sqlc.narg(after_title) IS NULL OR i.sort_title > sqlc.narg(after_title)
       OR (i.sort_title = sqlc.narg(after_title) AND i.id > sqlc.arg(after_id)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY i.sort_title, i.id LIMIT sqlc.arg(lim);

-- name: ListItemsByYear :many
SELECT i.* FROM media_items i
WHERE i.parent_id IS NULL AND i.kind <> 'album' AND +i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(sqlc.arg(hidden)))
  AND (sqlc.narg(kind) IS NULL OR i.kind = sqlc.narg(kind))
  AND (sqlc.narg(genre) IS NULL OR EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) = lower(sqlc.narg(genre))))
  AND (sqlc.narg(person) IS NULL OR EXISTS (SELECT 1 FROM item_credits c WHERE c.item_id = i.id AND c.person_id = sqlc.narg(person)))
  AND (sqlc.narg(collection) IS NULL OR EXISTS (SELECT 1 FROM item_collections ic WHERE ic.item_id = i.id AND ic.collection_id = sqlc.narg(collection)))
  AND ((sqlc.narg(words) IS NULL AND sqlc.narg(tri) IS NULL) OR i.id IN (
       SELECT sw.item_id FROM search_words sw WHERE sqlc.narg(words) IS NOT NULL AND search_words MATCH sqlc.narg(words)
       UNION ALL SELECT st.item_id FROM search_trigrams st WHERE sqlc.narg(tri) IS NOT NULL AND search_trigrams MATCH sqlc.narg(tri)))
  AND (sqlc.narg(year_min) IS NULL OR i.year >= sqlc.narg(year_min))
  AND (sqlc.narg(year_max) IS NULL OR i.year <= sqlc.narg(year_max))
  AND (sqlc.narg(quality) IS NULL OR EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
              JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
                AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
              WHERE d.root_id = i.id AND ((sqlc.narg(quality) = '2160p' AND (s.width >= 3200 OR s.height >= 1800))
                OR (sqlc.narg(quality) = 'hdr' AND s.hdr IN ('hdr10', 'hlg', 'dolby_vision')))))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND (sqlc.narg(after_year) IS NULL OR coalesce(i.year, 0) < sqlc.narg(after_year)
       OR (coalesce(i.year, 0) = sqlc.narg(after_year) AND i.id < sqlc.arg(after_id)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
ORDER BY coalesce(i.year, 0) DESC, i.id DESC LIMIT sqlc.arg(lim);

-- name: CountItems :one
-- Same conditions as the lists, without the position of a page.
SELECT count(*) FROM media_items i
WHERE i.parent_id IS NULL AND i.kind <> 'album' AND i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(sqlc.arg(hidden)))
  AND (sqlc.narg(kind) IS NULL OR i.kind = sqlc.narg(kind))
  AND (sqlc.narg(genre) IS NULL OR EXISTS (SELECT 1 FROM json_each(i.genres) g WHERE lower(g.value) = lower(sqlc.narg(genre))))
  AND (sqlc.narg(person) IS NULL OR EXISTS (SELECT 1 FROM item_credits c WHERE c.item_id = i.id AND c.person_id = sqlc.narg(person)))
  AND (sqlc.narg(collection) IS NULL OR EXISTS (SELECT 1 FROM item_collections ic WHERE ic.item_id = i.id AND ic.collection_id = sqlc.narg(collection)))
  AND ((sqlc.narg(words) IS NULL AND sqlc.narg(tri) IS NULL) OR i.id IN (
       SELECT sw.item_id FROM search_words sw WHERE sqlc.narg(words) IS NOT NULL AND search_words MATCH sqlc.narg(words)
       UNION ALL SELECT st.item_id FROM search_trigrams st WHERE sqlc.narg(tri) IS NOT NULL AND search_trigrams MATCH sqlc.narg(tri)))
  AND (sqlc.narg(year_min) IS NULL OR i.year >= sqlc.narg(year_min))
  AND (sqlc.narg(year_max) IS NULL OR i.year <= sqlc.narg(year_max))
  AND (sqlc.narg(quality) IS NULL OR EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
              JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
                AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
              WHERE d.root_id = i.id AND ((sqlc.narg(quality) = '2160p' AND (s.width >= 3200 OR s.height >= 1800))
                OR (sqlc.narg(quality) = 'hdr' AND s.hdr IN ('hdr10', 'hlg', 'dolby_vision')))))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'));

-- name: FacetItems :many
-- What the choices of a list are counted from, one row per visible work. The
-- video stream of a file is its first one, as in the badges: a later one is
-- often a cover image.
SELECT i.year, i.genres,
       CAST(coalesce(max(s.width >= 3200 OR s.height >= 1800), 0) AS INTEGER) AS uhd,
       CAST(coalesce(max(s.hdr IN ('hdr10', 'hlg', 'dolby_vision')), 0) AS INTEGER) AS hdr
FROM media_items i
JOIN media_items d ON d.root_id = i.id
JOIN editions e ON e.item_id = d.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted')
LEFT JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
  AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
WHERE i.parent_id IS NULL AND i.kind <> 'album' AND i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND i.id NOT IN (SELECT unhex(value) FROM json_each(sqlc.arg(hidden)))
  AND (sqlc.narg(kind) IS NULL OR i.kind = sqlc.narg(kind))
  AND (sqlc.narg(person) IS NULL OR EXISTS (SELECT 1 FROM item_credits c WHERE c.item_id = i.id AND c.person_id = sqlc.narg(person)))
  AND (sqlc.narg(collection) IS NULL OR EXISTS (SELECT 1 FROM item_collections ic WHERE ic.item_id = i.id AND ic.collection_id = sqlc.narg(collection)))
  AND ((sqlc.narg(words) IS NULL AND sqlc.narg(tri) IS NULL) OR i.id IN (
       SELECT sw.item_id FROM search_words sw WHERE sqlc.narg(words) IS NOT NULL AND search_words MATCH sqlc.narg(words)
       UNION ALL SELECT st.item_id FROM search_trigrams st WHERE sqlc.narg(tri) IS NOT NULL AND search_trigrams MATCH sqlc.narg(tri)))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
GROUP BY i.id;

-- name: GetItem :one
SELECT * FROM media_items WHERE id = ?;

-- name: ChildItems :many
SELECT * FROM media_items WHERE parent_id = ? ORDER BY index_number, id;

-- name: ChildCounts :many
SELECT parent_id, count(*) AS n FROM media_items WHERE parent_id IN (sqlc.slice(ids)) GROUP BY parent_id;

-- name: FilesUnder :many
-- Live files of the items whose root is given, with their source state and
-- analysis summary (availability, badges, technical sheet).
SELECT i.root_id, i.id AS item_id, e.id AS edition_id, e.label AS edition_label, v.id AS version_id,
       f.id AS file_id, f.presence, f.size_bytes, f.mtime, f.rel_path, s.id AS source_id, s.root_path, s.state AS source_state,
       a.status AS analysis_status, a.container, a.duration_ms, a.bit_rate, a.analyzed_at
FROM media_items i
JOIN editions e ON e.item_id = i.id
JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence <> 'deleted'
JOIN library_sources s ON s.id = f.source_id
LEFT JOIN media_analyses a ON a.file_id = f.id
WHERE i.root_id IN (sqlc.slice(roots))
ORDER BY i.id, e.label, v.created_at, f.id;

-- name: StreamsOfFiles :many
SELECT * FROM media_streams WHERE file_id IN (sqlc.slice(files)) ORDER BY file_id, stream_index;

-- ---------- Manual corrections ----------

-- name: UpsertManualValue :exec
INSERT INTO metadata_values (item_id, field, source, value, is_locked, collected_at) VALUES (?, ?, 'manual', ?, 1, ?)
ON CONFLICT (item_id, field, source) DO UPDATE SET value = excluded.value, is_locked = 1, collected_at = excluded.collected_at;

-- name: DeleteManualValue :exec
DELETE FROM metadata_values WHERE item_id = ? AND field = ? AND source = 'manual';

-- ---------- Credits and sagas ----------

-- name: UpsertPerson :one
INSERT INTO people (id, source, external_id, name, photo_path) VALUES (?, ?, ?, ?, ?)
-- A listing without a photo does not take away the one already known.
ON CONFLICT (source, external_id) DO UPDATE SET name = excluded.name,
  photo_path = CASE WHEN excluded.photo_path <> '' THEN excluded.photo_path ELSE people.photo_path END
RETURNING id;

-- name: DeleteItemCredits :exec
DELETE FROM item_credits WHERE item_id = ?;

-- name: InsertCredit :exec
-- A provider can list one actor twice, for two characters: the first stays.
INSERT INTO item_credits (item_id, person_id, role, character, position) VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: UpsertCollection :one
INSERT INTO collections (id, source, external_id, name, poster_path, backdrop_path) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (source, external_id) DO UPDATE SET name = excluded.name, poster_path = excluded.poster_path, backdrop_path = excluded.backdrop_path
RETURNING id;

-- name: DeleteItemCollection :exec
DELETE FROM item_collections WHERE item_id = ?;

-- name: InsertItemCollection :exec
INSERT INTO item_collections (item_id, collection_id) VALUES (?, ?);

-- name: ItemCredits :many
SELECT p.id AS person_id, p.name, p.source, p.photo_path, c.role, c.character FROM item_credits c JOIN people p ON p.id = c.person_id
WHERE c.item_id = ? ORDER BY c.position;

-- name: ItemCollection :one
SELECT c.id, c.name FROM item_collections ic JOIN collections c ON c.id = ic.collection_id WHERE ic.item_id = ?;

-- name: ItemCreditWords :one
SELECT CAST(coalesce((SELECT group_concat(p.name, ' ') FROM item_credits c JOIN people p ON p.id = c.person_id WHERE c.item_id = sqlc.arg(id)), '')
       || ' ' || coalesce((SELECT col.name FROM item_collections ic JOIN collections col ON col.id = ic.collection_id WHERE ic.item_id = sqlc.arg(id)), '') AS TEXT);

-- name: VisiblePerson :one
SELECT p.name, p.source, p.photo_path FROM people p
WHERE p.id = sqlc.arg(id) AND EXISTS (
  SELECT 1 FROM item_credits c JOIN media_items i ON i.id = c.item_id
  WHERE c.person_id = p.id AND i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
    AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
    AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted')));

-- name: VisibleCollections :many
SELECT col.id, col.name, col.source, col.poster_path, col.backdrop_path, count(*) AS items
FROM collections col JOIN item_collections ic ON ic.collection_id = col.id JOIN media_items i ON i.id = ic.item_id
WHERE i.library_id IN (SELECT unhex(value) FROM json_each(sqlc.arg(libs)))
  AND (sqlc.arg(age_limit) >= 99 OR (i.age_min IS NOT NULL AND i.age_min <= sqlc.arg(age_limit)))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence NOT IN ('missing', 'deleted'))
GROUP BY col.id ORDER BY col.name, col.id;

-- name: PurgeUnusedPeople :exec
DELETE FROM people WHERE NOT EXISTS (SELECT 1 FROM item_credits c WHERE c.person_id = people.id);

-- name: PurgeUnusedCollections :exec
DELETE FROM collections WHERE NOT EXISTS (SELECT 1 FROM item_collections ic WHERE ic.collection_id = collections.id);

-- ---------- Seek bar images ----------

-- name: PreviewFiles :many
-- Files of a source linked to a work, analysed, long enough to seek in.
SELECT f.id, f.rel_path, f.size_bytes, f.mtime, a.duration_ms, s.stream_index, s.width, s.height, s.hdr, s.dv_profile
FROM media_files f
JOIN media_analyses a ON a.file_id = f.id AND a.status = 'ok'
JOIN media_streams s ON s.file_id = f.id AND s.kind = 'video'
  AND s.stream_index = (SELECT min(m.stream_index) FROM media_streams m WHERE m.file_id = f.id AND m.kind = 'video')
WHERE f.source_id = ? AND f.presence = 'present' AND f.version_id IS NOT NULL AND a.duration_ms >= 60000
ORDER BY f.rel_path;

-- name: PreviewKeys :many
-- Every state of a file whose previews are worth keeping: one missing for a
-- while may come back.
SELECT id, size_bytes, mtime FROM media_files WHERE presence <> 'deleted';

-- ---------- What can be skipped ----------

-- name: MarkerEpisodes :many
-- Episodes' files that can be read now, by season and number. The audio compared
-- is the file's default track, the same one across a season. The subtitles read
-- for a recap are its first full text track.
SELECT e.parent_id AS season_id, f.id AS file_id, src.root_path, f.rel_path, f.size_bytes, f.mtime, a.duration_ms,
       CAST(coalesce((SELECT st.stream_index FROM media_streams st WHERE st.file_id = f.id AND st.kind = 'audio'
                      ORDER BY st.is_default DESC, st.stream_index LIMIT 1), -1) AS INTEGER) AS audio_index,
       CAST(coalesce((SELECT st.stream_index FROM media_streams st WHERE st.file_id = f.id AND st.kind = 'subtitle' AND st.is_forced = 0
                        AND st.codec IN ('subrip', 'ass', 'ssa', 'mov_text', 'webvtt', 'text')
                      ORDER BY st.is_default DESC, st.stream_index LIMIT 1), -1) AS INTEGER) AS subtitle_index,
       CAST(EXISTS (SELECT 1 FROM media_marker_checks c WHERE c.file_id = f.id AND c.size_bytes = f.size_bytes AND c.mtime = f.mtime) AS INTEGER) AS checked
FROM media_items e
JOIN editions ed ON ed.item_id = e.id
JOIN media_versions v ON v.edition_id = ed.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
JOIN media_analyses a ON a.file_id = f.id AND a.status = 'ok'
JOIN library_sources src ON src.id = f.source_id AND src.state = 'online'
WHERE e.library_id = ? AND e.kind = 'episode'
ORDER BY e.parent_id, e.index_number, f.id;

-- name: DeleteFileMarkers :exec
DELETE FROM media_markers WHERE file_id = ?;

-- name: InsertFileMarker :exec
INSERT INTO media_markers (file_id, kind, start_ms, end_ms) VALUES (?, ?, ?, ?);

-- name: SetMarkerCheck :exec
INSERT INTO media_marker_checks (file_id, size_bytes, mtime, checked_at) VALUES (?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET size_bytes = excluded.size_bytes, mtime = excluded.mtime, checked_at = excluded.checked_at;

-- name: FileMarkers :many
SELECT kind, start_ms, end_ms FROM media_markers WHERE file_id = ? ORDER BY start_ms;

