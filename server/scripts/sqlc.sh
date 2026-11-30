#!/bin/sh
# Regenerates internal/sqlitedb/dbgen from migrations/ and queries/.
# sqlc is pinned; it runs in its official image so no local install is needed.
set -eu
# Git Bash on Windows would rewrite the container paths (/src...).
export MSYS_NO_PATHCONV=1
SQLC_VERSION=1.31.1
cd "$(dirname "$0")/.."
docker run --rm -v "$(pwd):/src" -w /src "sqlc/sqlc:${SQLC_VERSION}" "${1:-generate}"
