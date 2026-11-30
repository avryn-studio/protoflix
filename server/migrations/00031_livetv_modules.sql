-- +goose Up
-- Live TV joins the module catalogue (ADR 0022), off by default. A server that
-- already has a source keeps its TV: it must not vanish in an update.
INSERT OR IGNORE INTO settings (key, value, updated_at)
SELECT 'module.livetv.freebox.enabled', 'true', unixepoch() * 1000
WHERE EXISTS (SELECT 1 FROM tv_sources WHERE kind = 'freebox');

INSERT OR IGNORE INTO settings (key, value, updated_at)
SELECT 'module.livetv.iptv.enabled', 'true', unixepoch() * 1000
WHERE EXISTS (SELECT 1 FROM tv_sources WHERE kind = 'm3u');

-- +goose Down
DELETE FROM settings WHERE key LIKE 'module.livetv.%';
