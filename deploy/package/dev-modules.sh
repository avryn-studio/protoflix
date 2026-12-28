#!/bin/sh
# Lays modules out in a development folder, the one PROTOFLIX_MODULES_DEV_DIR names
# (docs/api/module-protocol.md). Unsigned: for trials only, never for a repository.
#
#   dev-modules.sh <folder> <arch: amd64|arm64> <module>...
#
# A module is a folder of server/modules (built for the architecture), or the
# folder of a described module, made without code (ADR 0038): a manifest.json and
# a graph.json, as in api/blueprints/examples/*. A described module runs on the
# engine: add "blueprint" to the list, or install the engine from the repository.
#
#   dev-modules.sh /srv/dev arm64 blueprint api/blueprints/examples/rss-accueil
#
# PROTOFLIX_MODULES_OS=windows builds for a Windows server (amd64 only).
#
# Each module goes in <folder>/<id>/ with its manifest, bin/ or graph.json, and assets/.
set -eu

out=$1
arch=$2
shift 2
repo=$(cd "$(dirname "$0")/../.." && pwd)
root="$repo/server"
for module in "$@"; do
	# A described module: the path of its folder, from here or from the repository.
	src=""
	for candidate in "$module" "$repo/$module"; do
		if [ -f "$candidate/graph.json" ]; then
			src=$(cd "$candidate" && pwd)
			break
		fi
	done
	if [ -n "$src" ]; then
		id=$(sed -n 's/^ *"id": *"\([^"]*\)".*/\1/p' "$src/manifest.json" | head -n 1)
		dir="$out/$id"
		rm -rf "$dir"
		mkdir -p "$dir"
		cp "$src/manifest.json" "$src/graph.json" "$dir/"
		if [ -d "$src/assets" ]; then
			cp -R "$src/assets" "$dir/"
		fi
		echo "$id: $dir (described)"
		continue
	fi
	cd "$root"
	id=$(sed -n 's/^ *"id": *"\(.*\)".*/\1/p' "modules/$module/manifest.json")
	program=$(sed -n 's/^ *"program": *"\(.*\)".*/\1/p' "modules/$module/manifest.json")
	dir="$out/$id"
	rm -rf "$dir"
	mkdir -p "$dir/bin"
	cp "modules/$module/manifest.json" "$dir/"
	if [ -d "modules/$module/assets" ]; then
		cp -R "modules/$module/assets" "$dir/"
	fi
	(cd "modules/$module" && CGO_ENABLED=0 GOOS="${PROTOFLIX_MODULES_OS:-linux}" GOARCH="$arch" go build -trimpath -o "$dir/bin/$program" .)
	echo "$id: $dir"
done
