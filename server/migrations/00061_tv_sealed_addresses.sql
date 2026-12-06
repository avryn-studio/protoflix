-- +goose Up

-- IPTV addresses sealed (audit V1, 7.1): an Xtream playlist, guide or channel address carries
-- the subscriber's name and password in its path. The full address goes, sealed, into these
-- columns (associated data "tv_sources/url/<id>" and "tv_sources/xmltv_url/<id>"); url and
-- xmltv_url keep only the scheme and host, for display. Channel variants are sealed in place,
-- as a JSON string. The server seals what is still clear at its next start (livetv/sqlstore).
ALTER TABLE tv_sources ADD COLUMN url_sealed BLOB;
ALTER TABLE tv_sources ADD COLUMN xmltv_url_sealed BLOB;

-- +goose Down
ALTER TABLE tv_sources DROP COLUMN xmltv_url_sealed;
ALTER TABLE tv_sources DROP COLUMN url_sealed;
