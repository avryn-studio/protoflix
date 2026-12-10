-- +goose Up

-- The copy that makes the card of a film held twice (V2, catalogue): chosen
-- by hand by an administrator, over the automatic choice (the best picture,
-- Dolby Vision before HDR10). One per group of copies: choosing one forgets
-- the choice of its twins.
CREATE TABLE item_card_choices (
    item_id   BLOB    PRIMARY KEY REFERENCES media_items (id) ON DELETE CASCADE,
    chosen_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE item_card_choices;
