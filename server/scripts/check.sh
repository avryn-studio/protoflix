#!/bin/sh
# Every check that gates a change to the server, in one place: run it
# locally before committing; CI runs the same script.
#
#   scripts/check.sh          fast checks (format, vet, staticcheck, tests,
#                             vulnerabilities)
#   scripts/check.sh --full   + media tests against real FFmpeg, race detector,
#                             sqlc drift, OpenAPI validation (needs Docker)
#
# Tool versions are pinned here and bumped deliberately.
set -eu
# Git Bash on Windows would rewrite the container paths (/src...).
export MSYS_NO_PATHCONV=1

STATICCHECK=honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.9.0
SQLC_IMAGE=sqlc/sqlc:1.31.1
OPENAPI_VALIDATOR=openapi-spec-validator==0.9.0
TEST_IMAGE=protoflix-test:ffmpeg-7.1.5 # deploy/docker/test.Dockerfile

cd "$(dirname "$0")/.."
full=false
[ "${1:-}" = "--full" ] && full=true

step() { printf '\n==> %s\n' "$1"; }

step "gofmt"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "not gofmt-formatted:"; echo "$unformatted"; exit 1
fi

step "go vet"
go vet ./...

step "staticcheck"
go run "$STATICCHECK" ./...

step "tests (includes architecture and contract-coverage tests)"
go test -count=1 ./...

step "govulncheck (fails only on vulnerabilities reachable from our code)"
go run "$GOVULNCHECK" ./...

if ! $full; then
	printf '\nOK (fast checks). Run with --full before a release.\n'
	exit 0
fi

step "test image (Go + the pinned FFmpeg)"
docker build -q -t "$TEST_IMAGE" -f ../deploy/docker/test.Dockerfile ../deploy/docker >/dev/null
intest() {
	docker run --rm -e PROTOFLIX_REQUIRE_MEDIA_TESTS=1 -v "$(pwd)/..:/src" -w /src/server "$TEST_IMAGE" "$@"
}

step "media tests against real ffprobe (skipped by the fast checks without it)"
intest go test -count=1 ./internal/mediaanalysis/... ./internal/transcoding/...

step "race detector"
# One package (catalog/sqlstore) takes 7 to 8 minutes on GitHub's machines, and went past
# go test's own 10 on a slow one.
if [ "$(go env CGO_ENABLED)" = "1" ] && command -v gcc >/dev/null 2>&1; then
	go test -race -count=1 -timeout 30m ./...
else
	echo "cgo unavailable here: running -race in the test image"
	intest go test -race -count=1 -timeout 30m ./...
fi

step "sqlc drift (generated code must match migrations and queries)"
docker run --rm -v "$(pwd):/src" -w /src "$SQLC_IMAGE" diff

step "OpenAPI contract is valid"
docker run --rm -v "$(pwd)/../api:/api:ro" python:3.13-slim \
	sh -c "pip install -q '$OPENAPI_VALIDATOR' >/dev/null 2>&1 && python -m openapi_spec_validator /api/openapi.yaml"

printf '\nOK (full checks).\n'
