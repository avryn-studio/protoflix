-- +goose Up

-- When an account last proved itself by its password on a device (audit V1,
-- 1.5): a quick code stops working 90 days after, and the password is asked
-- again. Kept apart from device_unlocks, which its generated queries read
-- with SELECT *. Gone with the device or the account.
CREATE TABLE password_proofs (
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device_id  BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    at         INTEGER NOT NULL,
    PRIMARY KEY (account_id, device_id)
) STRICT, WITHOUT ROWID;

-- The quick codes already set start from their last change: the closest
-- known time to a password entered there.
INSERT INTO password_proofs (account_id, device_id, at)
SELECT account_id, device_id, updated_at FROM device_unlocks;

-- +goose Down
DROP TABLE password_proofs;
