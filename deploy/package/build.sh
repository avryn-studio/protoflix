#!/bin/sh
# Builds what is distributed, from the last commit and not from the working tree:
#   dist/protoflix_<version>_<arch>.deb
#   dist/protoflix-<version>-linux-<arch>.tar.gz   (install.sh inside)
#   dist/protoflix-<version>-ffmpeg-sources.tar    (the GPL sources of the FFmpeg inside)
#   dist/protoflix-<version>-web-sourcemaps.tar.gz (kept by the project, never published: web/scripts/unmap.mjs)
#
#   sh deploy/package/build.sh 0.1.0            # amd64 and arm64
#   sh deploy/package/build.sh 0.1.0 amd64
#
# The Android TV app is built and signed apart, on the machine that holds its key, then carried in the package:
#   PROTOFLIX_TV_APK_DIR=apps/tv/build/outputs/apk/release sh deploy/package/build.sh 0.1.0
# The phone app likewise (ADR 0033, step 9), signed with its own key:
#   PROTOFLIX_MOBILE_APK_DIR=apps/mobile-android/build/outputs/apk/release sh deploy/package/build.sh 0.1.0
#
# Needs git and Docker, nothing else: Go and Node run in containers.
set -eu
export MSYS_NO_PATHCONV=1

VERSION=${1:?usage: build.sh <version> [arch...]}
shift
ARCHES=${*:-amd64 arm64}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
GO_IMAGE=golang:1.27
NODE_IMAGE=node:24-bookworm-slim
DEB_IMAGE=debian:13-slim

host() { # a path Docker on Windows understands
	if pwd -W >/dev/null 2>&1; then (cd "$1" && pwd -W); else (cd "$1" && pwd); fi
}

WORK=$ROOT/dist/.work
rm -rf "$WORK"
mkdir -p "$WORK/src" "$ROOT/dist"
git -C "$(host "$ROOT")" archive HEAD | tar -x -C "$WORK/src"
COMMIT=$(git -C "$(host "$ROOT")" rev-parse --short HEAD)

echo "==> interface web"
docker run --rm -v "$(host "$WORK/src"):/src" -v protoflix-npm:/root/.npm -w /src/web "$NODE_IMAGE" \
	sh -c 'npm ci --no-audit --no-fund >/dev/null && npm run -s build >/dev/null && ls dist/index.html'
# Demo artwork is for development only and never ships (PRODUCT.md).
rm -rf "$WORK/src/web/dist/media"
# The web's source maps stay with the project, to read an error's stack (ADR 0053): never in a package.
tar -C "$WORK/src/web/dist-maps" -czf "$ROOT/dist/protoflix-$VERSION-web-sourcemaps.tar.gz" .

CLIENTS=$WORK/clients
mkdir -p "$CLIENTS"
# The apps carry FFmpeg's audio decoders (ADR 0042): an APK built without them (apps/ffmpeg-audio/build.sh not run)
# is refused rather than shipped.
carries_decoders() {
	unzip -l "$1" 2>/dev/null | grep -q "lib/arm64-v8a/libffmpegJNI.so" || { echo "$1 has no FFmpeg audio decoders: run apps/ffmpeg-audio/build.sh, then build it again" >&2; exit 1; }
	unzip -l "$1" 2>/dev/null | grep -q "lib/arm64-v8a/libpfaway.so" || { echo "$1 cannot reach its server away from home: run apps/away/build.sh, then build it again" >&2; exit 1; }
}
# Only the project's certificate (audit V1, 8.3): an APK from another build, or signed by another
# key, is refused before it reaches the package.
signed_by_project() { # <platform> <apk>
	_apk="$(host "$(dirname "$2")")/$(basename "$2")" # absolute, before leaving this folder
	(cd "$ROOT/server" && go run ./cmd/protoflix-release apk-check -platform "$1" -apk "$_apk") || exit 1
}
if [ -n "${PROTOFLIX_TV_APK_DIR:-}" ]; then
	echo "==> application Android TV"
	carries_decoders "$PROTOFLIX_TV_APK_DIR/tv-release.apk"
	signed_by_project android-tv "$PROTOFLIX_TV_APK_DIR/tv-release.apk"
	cp "$PROTOFLIX_TV_APK_DIR/tv-release.apk" "$CLIENTS/android-tv.apk"
	cp "$PROTOFLIX_TV_APK_DIR/output-metadata.json" "$CLIENTS/android-tv.json"
fi
if [ -n "${PROTOFLIX_MOBILE_APK_DIR:-}" ]; then
	echo "==> application Android du téléphone"
	carries_decoders "$PROTOFLIX_MOBILE_APK_DIR/mobile-android-release.apk"
	signed_by_project android-mobile "$PROTOFLIX_MOBILE_APK_DIR/mobile-android-release.apk"
	cp "$PROTOFLIX_MOBILE_APK_DIR/mobile-android-release.apk" "$CLIENTS/android-mobile.apk"
	cp "$PROTOFLIX_MOBILE_APK_DIR/output-metadata.json" "$CLIENTS/android-mobile.json"
fi

SOURCES=$WORK/ffmpeg-sources
mkdir -p "$SOURCES"
cp -r "$WORK/src/engine/ffmpeg" "$SOURCES/engine-ffmpeg"
for ARCH in $ARCHES; do
	# ProtoFlix's own FFmpeg, carried by both packages (ADR 0041); cached.
	sh "$ROOT/deploy/package/ffmpeg.sh" "$WORK/src" "$ARCH" "$WORK/ffmpeg-$ARCH"
	cp -r "$WORK/ffmpeg-$ARCH/sources/." "$SOURCES/"
	cp "$WORK/ffmpeg-$ARCH/ffmpeg/BUNDLED.txt" "$SOURCES/BUNDLED-$ARCH.txt"

	echo "==> serveur $ARCH"
	# protoflix-engine, the small launcher of the engines, with the same
	# settings: the server uses it only when it reports the same build.
	for P in protoflix protoflix-engine; do
	docker run --rm -v "$(host "$WORK/src"):/src" -v protoflix-gomod:/go/pkg/mod -w /src/server \
		-e CGO_ENABLED=0 -e GOOS=linux -e GOARCH="$ARCH" "$GO_IMAGE" \
		go build -trimpath -ldflags "-s -w -X protoflix/server/internal/platform/buildinfo.Version=$VERSION -X protoflix/server/internal/platform/buildinfo.UpdateKeys=${PROTOFLIX_UPDATE_KEYS:-} -X protoflix/server/internal/platform/buildinfo.UpdateURL=${PROTOFLIX_UPDATE_URL:-} -X protoflix/server/internal/platform/buildinfo.UpdateAllowLocal=${PROTOFLIX_UPDATE_ALLOW_LOCAL:-} -X protoflix/server/internal/platform/buildinfo.Commit=$COMMIT" \
		-o "/src/out/$ARCH/$P" "./cmd/$P"
	done

	echo "==> paquets $ARCH"
	PKG=$WORK/deb-$ARCH
	mkdir -p "$PKG/DEBIAN" "$PKG/usr/bin" "$PKG/usr/share/protoflix" "$PKG/usr/lib/protoflix" "$PKG/lib/systemd/system" "$PKG/etc/protoflix"
	cp -r "$WORK/ffmpeg-$ARCH/ffmpeg" "$PKG/usr/lib/protoflix/ffmpeg"
	cp "$WORK/src/out/$ARCH/protoflix" "$WORK/src/out/$ARCH/protoflix-engine" "$PKG/usr/bin/"
	cp -r "$WORK/src/web/dist" "$PKG/usr/share/protoflix/web"
	cp -r "$CLIENTS" "$PKG/usr/share/protoflix/clients"
	sed 's#^ExecStart=.*#ExecStart=/usr/bin/protoflix serve#' "$ROOT/deploy/systemd/protoflix.service" >"$PKG/lib/systemd/system/protoflix.service"
	sed 's#/usr/local/bin/protoflix#/usr/bin/protoflix#' "$ROOT/deploy/systemd/protoflix-update.service" >"$PKG/lib/systemd/system/protoflix-update.service"
	sed 's#/usr/local/bin/protoflix#/usr/bin/protoflix#' "$ROOT/deploy/systemd/protoflix-update-recover.service" >"$PKG/lib/systemd/system/protoflix-update-recover.service"
	cp "$ROOT/deploy/systemd/protoflix-update.path" "$PKG/lib/systemd/system/"
	# The remote worker (ADR 0020): installed, enabled by its administrator only.
	sed 's#/usr/local/bin/protoflix#/usr/bin/protoflix#' "$ROOT/deploy/systemd/protoflix-worker.service" >"$PKG/lib/systemd/system/protoflix-worker.service"
	cp "$ROOT/deploy/package/protoflix.env" "$PKG/etc/protoflix/protoflix.env"
	cp "$ROOT/deploy/package/worker.env" "$PKG/etc/protoflix/worker.env"
	cp "$ROOT/deploy/package/postinst" "$ROOT/deploy/package/prerm" "$ROOT/deploy/package/postrm" "$PKG/DEBIAN/"
	printf '%s
' /etc/protoflix/protoflix.env /etc/protoflix/worker.env >"$PKG/DEBIAN/conffiles"
	SIZE=$(du -sk "$PKG" | cut -f1)
	cat >"$PKG/DEBIAN/control" <<EOF
Package: protoflix
Version: $VERSION
Architecture: $ARCH
Maintainer: ProtoFlix <contact@protoflix.invalid>
Installed-Size: $SIZE
Depends: libc6 (>= 2.36), libstdc++6, libgcc-s1, libatomic1, libva2, libva-drm2, libdrm2, zlib1g, libexpat1, libssl3 | libssl3t64, fontconfig-config, adduser
Recommends: va-driver-all
Conflicts: protoflix-ffmpeg
Replaces: protoflix-ffmpeg
Section: video
Priority: optional
Description: Serveur multimédia auto-hébergé
 Catalogue une bibliothèque personnelle de films et de séries et la diffuse
 vers le navigateur, en lecture directe ou convertie à la volée.
EOF
	docker run --rm -v "$(host "$WORK"):/work" "$DEB_IMAGE" sh -c "
		cd /work/deb-$ARCH && find . -type d -exec chmod 755 {} + && find . -type f -exec chmod 644 {} +
		chmod 755 usr/bin/protoflix usr/bin/protoflix-engine usr/lib/protoflix/ffmpeg/bin/ffmpeg usr/lib/protoflix/ffmpeg/bin/ffprobe DEBIAN/postinst DEBIAN/prerm DEBIAN/postrm
		chown -R root:root /work/deb-$ARCH
		dpkg-deb --root-owner-group --build /work/deb-$ARCH /work/protoflix_${VERSION}_$ARCH.deb >/dev/null"
	mv "$WORK/protoflix_${VERSION}_$ARCH.deb" "$ROOT/dist/"

	TAR=$WORK/protoflix-$VERSION-linux-$ARCH
	mkdir -p "$TAR"
	cp "$WORK/src/out/$ARCH/protoflix" "$WORK/src/out/$ARCH/protoflix-engine" "$TAR/"
	cp -r "$WORK/src/web/dist" "$TAR/web"
	cp -r "$CLIENTS" "$TAR/clients"
	cp -r "$WORK/ffmpeg-$ARCH/ffmpeg" "$TAR/ffmpeg"
	cp "$ROOT/deploy/systemd/protoflix.service" "$ROOT/deploy/systemd/protoflix-update.service" "$ROOT/deploy/systemd/protoflix-update-recover.service" "$ROOT/deploy/systemd/protoflix-update.path" "$ROOT/deploy/systemd/protoflix-worker.service" "$ROOT/deploy/package/protoflix.env" "$ROOT/deploy/package/worker.env" "$ROOT/deploy/package/install.sh" "$TAR/"
	docker run --rm -v "$(host "$WORK"):/work" "$DEB_IMAGE" sh -c "cd /work && chmod 755 protoflix-$VERSION-linux-$ARCH/protoflix protoflix-$VERSION-linux-$ARCH/protoflix-engine protoflix-$VERSION-linux-$ARCH/install.sh protoflix-$VERSION-linux-$ARCH/ffmpeg/bin/* && tar --owner=0 --group=0 -czf protoflix-$VERSION-linux-$ARCH.tar.gz protoflix-$VERSION-linux-$ARCH"
	mv "$WORK/protoflix-$VERSION-linux-$ARCH.tar.gz" "$ROOT/dist/"
done
# GPL: the exact sources of the FFmpeg inside, published beside the packages.
tar -C "$SOURCES" -cf "$ROOT/dist/protoflix-$VERSION-ffmpeg-sources.tar" .
docker run --rm -v "$(host "$ROOT/dist"):/dist" "$DEB_IMAGE" rm -rf /dist/.work
ls -la "$ROOT/dist"
