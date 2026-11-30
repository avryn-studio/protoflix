-- +goose Up
-- A session opened by quick code may watch, not administer, until the password
-- is entered again.
ALTER TABLE account_sessions ADD COLUMN quick_unlocked INTEGER NOT NULL DEFAULT 0 CHECK (quick_unlocked IN (0, 1));
-- Live TV has no age ratings: a right per account, off for children.
ALTER TABLE account_policies ADD COLUMN live_tv_allowed INTEGER NOT NULL DEFAULT 1 CHECK (live_tv_allowed IN (0, 1));
UPDATE account_policies SET live_tv_allowed = 0 WHERE account_id IN (SELECT id FROM accounts WHERE role = 'child');

-- +goose Down
ALTER TABLE account_policies DROP COLUMN live_tv_allowed;
ALTER TABLE account_sessions DROP COLUMN quick_unlocked;
