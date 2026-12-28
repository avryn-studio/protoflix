#!/bin/sh
# Builds the official modules and signs them into a repository folder
# (docs/operations/module-repository.md). Runs on the publisher's machine, where the
# release key lives. Nothing goes online here: serving the folder is a separate step.
#
#   official-modules.sh <keys folder> <repository folder> <sequence> <module>...
#
# The sequence goes up at each publication of a module, and is that module's own:
# only the modules named are published.
#
# PROTOFLIX_MODULES_WINDOWS=1 adds Windows (ADR 0075). Servers up to 1.5.0 refuse a
# release that names it: they keep the version they have, and are offered no other.
set -eu

keys=$1
repository=$2
sequence=$3
shift 3
root=$(cd "$(dirname "$0")/../../server" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cd "$root"
go build -o "$work/pfrepo" ./cmd/pfrepo

for module in "$@"; do
	version=$(sed -n 's/^ *"version": *"\(.*\)".*/\1/p' "modules/$module/manifest.json")
	# A service's key for ProtoFlix, kept beside the signing keys, never in git.
	extra=""
	if [ -f "$keys/$module.apikey" ]; then
		extra="-X main.apiKey=$(tr -d ' \r\n' < "$keys/$module.apikey")"
	elif [ "$module" = opensubtitles ]; then
		echo "$keys/$module.apikey is missing: this module would not work" >&2
		exit 1
	fi
	program=$(sed -n 's/^ *"program": *"\(.*\)".*/\1/p' "modules/$module/manifest.json")
	args=""
	platforms="linux/amd64 linux/arm64"
	if [ "${PROTOFLIX_MODULES_WINDOWS:-0}" = 1 ]; then
		platforms="$platforms windows/amd64"
	fi
	for platform in $platforms; do
		os=${platform%/*}
		arch=${platform#*/}
		dir="$work/$module-$os-$arch"
		mkdir -p "$dir/bin"
		cp "modules/$module/manifest.json" "$dir/"
		# A module with its own dependencies has its own go.mod: the server gains none.
		(cd "modules/$module" && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version $extra" \
			-o "$dir/bin/$program" .)
		args="$args -module $platform=$dir"
	done
	# shellcheck disable=SC2086 # one word per argument
	"$work/pfrepo" release -key "$keys/publication.key" -sequence "$sequence" $args -repo "$repository"
done
"$work/pfrepo" index -key "$keys/index.key" -life 168h -repo "$repository"
