#!/bin/sh
# The base images of the server image are pinned by digest (audit V1, 8.4).
#
#   sh deploy/docker/base-images.sh check   exit 1 if a tag has a newer digest
#   sh deploy/docker/base-images.sh bump    write the latest digest of each tag
#   sh deploy/docker/base-images.sh ref golang   the image pinned under that name, for
#                                           the packages' scripts (reads the file alone)
#
# publish.sh runs check: a release is never built on bases that missed a
# security fix. After bump, commit the Dockerfile, then publish. Needs Docker
# with buildx (registry reads only).
set -eu
DF="$(cd "$(dirname "$0")" && pwd)/Dockerfile"
MODE=${1:-check}
if [ "$MODE" = ref ]; then
	ref=$(sed -n 's/^FROM \(--platform=[^ ]* \)\{0,1\}\([^ ]*@sha256:[0-9a-f]*\).*/\2/p' "$DF" | grep -m1 "^${2:?usage: base-images.sh ref <name>}[:-]") ||
		{ echo "no image pinned under $2 in $DF" >&2; exit 1; }
	echo "$ref"
	exit 0
fi
stale=0
for ref in $(sed -n 's/^FROM \(--platform=[^ ]* \)\{0,1\}\([^ ]*@sha256:[0-9a-f]*\).*/\2/p' "$DF"); do
	tag=${ref%@*}
	have=${ref#*@}
	# The index as the registry gives it, one request per tag (Docker Hub
	# limits anonymous reads): its digest is the one FROM pins.
	now=sha256:$(docker buildx imagetools inspect --raw "$tag" | sha256sum | cut -d' ' -f1)
	case $now in sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855) echo "$tag: no digest read" >&2; exit 2 ;; esac
	if [ "$now" = "$have" ]; then
		echo "$tag: up to date"
		continue
	fi
	stale=1
	if [ "$MODE" = bump ]; then
		sed -i "s|$tag@$have|$tag@$now|" "$DF"
		echo "$tag: $have -> $now"
	else
		echo "$tag: newer digest $now" >&2
	fi
done
if [ "$MODE" = check ] && [ "$stale" = 1 ]; then
	echo "base images are stale: sh deploy/docker/base-images.sh bump, commit, then publish" >&2
	exit 1
fi
