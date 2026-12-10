#!/bin/sh
# Runs every Go fuzz target of the server (func Fuzz… in *_test.go) for a while each, as the
# audit of a major version asks (docs/security/audit-majeur.md). The C readers of our FFmpeg have
# their own bench: engine/ffmpeg/fuzz/decoders.sh.
#
#   sh scripts/fuzz.sh [seconds per target]          (default 60)
#
# A failing input is kept by Go under testdata/fuzz/<Target>/ in its package: commit it with the
# fix, it then runs with the ordinary tests. Heavy: run it on the bench laptop, not the tower.
set -eu
cd "$(dirname "$0")/.."
SECS=${1:-60}
FAILED=""
# A module with its own go.mod (modules/archives…) is run from its own folder.
for f in $(grep -rl --include='*_test.go' '^func Fuzz' internal cmd modules); do
	dir=$(dirname "$f")
	root=.
	case "$dir" in modules/*)
		m=$(echo "$dir" | cut -d/ -f1-2)
		if [ -f "$m/go.mod" ]; then
			root=$m
			dir=$(echo "${dir#"$m"}" | sed 's|^/||')
			[ -n "$dir" ] || dir=.
		fi
	esac
	pkg=./$dir
	for t in $(sed -n 's/^func \(Fuzz[A-Za-z0-9_]*\)(.*/\1/p' "$f"); do
		echo "==> $root $pkg $t (${SECS}s)"
		if (cd "$root" && go test "$pkg" -run '^$' -fuzz "^$t\$" -fuzztime "${SECS}s") >/tmp/fuzz-$t.log 2>&1; then
			tail -n 2 /tmp/fuzz-$t.log
		else
			tail -n 15 /tmp/fuzz-$t.log
			FAILED="$FAILED $t"
		fi
	done
done
if [ -n "$FAILED" ]; then echo "FAILED:$FAILED"; exit 1; fi
echo "all fuzz targets held"
