-- +goose Up

-- Indexes the audit V1 found missing (zone 13.1).
--
-- Foreign keys without an index of their own: deleting an item, a file, a
-- library or a device scanned these tables whole for each row (an item with
-- 80,000 history rows: 38 ms, against 1.5 ms with them), and a library of
-- 50,000 titles took half an hour to delete while holding the writer.
CREATE INDEX IF NOT EXISTS watch_history_item ON watch_history (item_id);
CREATE INDEX IF NOT EXISTS playback_progress_item ON playback_progress (item_id);
CREATE INDEX IF NOT EXISTS playback_sessions_item ON playback_sessions (item_id);
CREATE INDEX IF NOT EXISTS playback_sessions_file ON playback_sessions (file_id);
CREATE INDEX IF NOT EXISTS account_lists_item ON account_lists (item_id);
CREATE INDEX IF NOT EXISTS offline_copies_item ON offline_copies (item_id);
CREATE INDEX IF NOT EXISTS offline_copies_file ON offline_copies (file_id);
CREATE INDEX IF NOT EXISTS downloads_library ON downloads (library_id);
CREATE INDEX IF NOT EXISTS federation_copies_library ON federation_copies (library_id);
CREATE INDEX IF NOT EXISTS media_items_library ON media_items (library_id);
CREATE INDEX IF NOT EXISTS policy_libraries_library ON policy_libraries (library_id);
CREATE INDEX IF NOT EXISTS device_unlocks_device ON device_unlocks (device_id);
CREATE INDEX IF NOT EXISTS music_queues_device ON music_queues (device_id);
CREATE INDEX IF NOT EXISTS password_proofs_device ON password_proofs (device_id);

-- « Continue watching » keeps finished works too (the next episode): the
-- partial index of the works under way could not serve it, and every progress
-- row of the account, tracks included, was sorted at each home.
CREATE INDEX IF NOT EXISTS playback_progress_latest ON playback_progress (account_id, updated_at DESC, item_id DESC);

-- The grid sorted by year: the order of the page, without sorting every work.
CREATE INDEX IF NOT EXISTS media_items_year ON media_items (coalesce(year, 0) DESC, id DESC) WHERE parent_id IS NULL;

-- +goose Down
DROP INDEX IF EXISTS media_items_year;
DROP INDEX IF EXISTS playback_progress_latest;
DROP INDEX IF EXISTS password_proofs_device;
DROP INDEX IF EXISTS music_queues_device;
DROP INDEX IF EXISTS device_unlocks_device;
DROP INDEX IF EXISTS policy_libraries_library;
DROP INDEX IF EXISTS media_items_library;
DROP INDEX IF EXISTS federation_copies_library;
DROP INDEX IF EXISTS downloads_library;
DROP INDEX IF EXISTS offline_copies_file;
DROP INDEX IF EXISTS offline_copies_item;
DROP INDEX IF EXISTS account_lists_item;
DROP INDEX IF EXISTS playback_sessions_file;
DROP INDEX IF EXISTS playback_sessions_item;
DROP INDEX IF EXISTS playback_progress_item;
DROP INDEX IF EXISTS watch_history_item;
