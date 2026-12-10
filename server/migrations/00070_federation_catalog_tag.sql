-- +goose Up
-- The tag of the last catalogue read whole from a link (audit V1 13.1). It was kept
-- in memory only: every restart read and wrote again everything each link brings.
-- '' until a reading is complete.
ALTER TABLE federation_links ADD COLUMN catalog_tag TEXT NOT NULL DEFAULT '';

-- A library the link brought, removed here (an administrator, a cascade): the next
-- reading is a whole one, or it would stay gone until the other server changes.
-- +goose StatementBegin
CREATE TRIGGER federation_libraries_forget_tag AFTER DELETE ON federation_libraries
BEGIN
    UPDATE federation_links SET catalog_tag = '' WHERE id = OLD.link_id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER federation_libraries_forget_tag;
ALTER TABLE federation_links DROP COLUMN catalog_tag;
