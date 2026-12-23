-- +goose Up

-- When the account was told that the wish arrived, once per wish
-- (notification wish.arrived). Those already answered are known: nobody is
-- told of them now.
ALTER TABLE account_wishes ADD COLUMN told_at INTEGER;
UPDATE account_wishes SET told_at = added_at
WHERE EXISTS (SELECT 1 FROM external_ids x WHERE x.provider = account_wishes.provider AND x.external_id = account_wishes.external_id);
CREATE INDEX account_wishes_untold ON account_wishes (account_id) WHERE told_at IS NULL;

-- +goose Down
DROP INDEX account_wishes_untold;
ALTER TABLE account_wishes DROP COLUMN told_at;
