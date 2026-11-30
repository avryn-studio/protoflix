// Package migrations embeds the SQL schema migrations (ADR 0005).
//
// Files are named NNNNN_description.sql, numbered sequentially, and hold a
// "-- +goose Up" and, when reversible, a "-- +goose Down" section. Tables are
// STRICT; IDs are 16-byte BLOBs (UUIDv7); times are INTEGER Unix milliseconds
// UTC; JSON columns are TEXT checked with json_valid (ADR 0019).
package migrations

import "embed"

// FS holds every migration file.
//
//go:embed *.sql
var FS embed.FS
