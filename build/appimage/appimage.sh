#!/usr/bin/env bash
# Packages a built launcher binary as the AppImage
# <out dir>/LeviLauncher-<version>-x86_64.AppImage. Run by
# `wails3 task linux:package` from the repository root.
#
#   build/appimage/appimage.sh <binary> <work dir> <out dir>
set -euo pipefail

BINARY="${1:?usage: appimage.sh <binary> <work dir> <out dir>}"
WORK="${2:?usage: appimage.sh <binary> <work dir> <out dir>}"
OUTDIR="${3:?usage: appimage.sh <binary> <work dir> <out dir>}"
APPDIR="$WORK/LeviLauncher.AppDir"

step() { printf '\n\033[1;34m==>\033[0m \033[1m%s\033[0m\n' "$*"; }
die() {
	printf '\033[1;31merror:\033[0m %s\n' "$*" >&2
	exit 1
}

[ -x "$BINARY" ] || die "$BINARY not found; build it first (wails3 task linux:build)"
mkdir -p "$OUTDIR"

# ---------------------------------------------------------------------------
step "AppDir"
rm -rf "$APPDIR"
mkdir -p "$APPDIR/usr/bin"
cp "$BINARY" "$APPDIR/usr/bin/levilauncher"

# WebKitGTK's helper processes live in its libexec directory: under the
# library directory on Debian (multiarch) and Arch, under /usr/libexec on
# Fedora.
WEBKIT_LIBDIR="$(pkg-config --variable=libdir webkit2gtk-4.1)"
WEBKIT_PREFIX="$(pkg-config --variable=prefix webkit2gtk-4.1)"
WEBKIT_EXEC_DIR=""
for dir in "$WEBKIT_LIBDIR/webkit2gtk-4.1" "$WEBKIT_PREFIX/libexec/webkit2gtk-4.1"; do
	if [ -x "$dir/WebKitWebProcess" ]; then
		WEBKIT_EXEC_DIR="$dir"
		break
	fi
done
[ -n "$WEBKIT_EXEC_DIR" ] || die "WebKitWebProcess not found in $WEBKIT_LIBDIR/webkit2gtk-4.1 or $WEBKIT_PREFIX/libexec/webkit2gtk-4.1"
case "$WEBKIT_EXEC_DIR" in /usr/*) ;; *) die "unexpected WebKit location $WEBKIT_EXEC_DIR" ;; esac
BUNDLED_WEBKIT_DIR="$APPDIR$WEBKIT_EXEC_DIR"
mkdir -p "$(dirname "$BUNDLED_WEBKIT_DIR")"
cp -a "$WEBKIT_EXEC_DIR" "$BUNDLED_WEBKIT_DIR"
rm -f "$BUNDLED_WEBKIT_DIR/MiniBrowser"

GIO_MODULES="$(pkg-config --variable=giomoduledir gio-2.0)"
[ -f "$GIO_MODULES/libgiognutls.so" ] || die "libgiognutls.so not found in $GIO_MODULES (glib-networking)"
mkdir -p "$APPDIR/usr/lib/gio/modules"
cp "$GIO_MODULES/libgiognutls.so" "$APPDIR/usr/lib/gio/modules/"

ICON="$WORK/levilauncher.png"
go run build/appimage/icon.go build/appicon.png "$ICON" 256

# No FUSE needed: the tools unpack themselves (distrobox, containers, CI).
export APPIMAGE_EXTRACT_AND_RUN=1

step "Bundling libraries"
# Current distros' binaries carry .relr.dyn sections that linuxdeploy's strip breaks.
export NO_STRIP=1 DEPLOY_GTK_VERSION=3
deploy_deps=()
while IFS= read -r -d '' dir; do
	deploy_deps+=(--deploy-deps-only "$dir")
done < <(find "$BUNDLED_WEBKIT_DIR" "$APPDIR/usr/lib/gio/modules" -type d -print0)
linuxdeploy-x86_64.AppImage \
	--appdir "$APPDIR" \
	--executable "$APPDIR/usr/bin/levilauncher" \
	--desktop-file build/appimage/levilauncher.desktop \
	--icon-file "$ICON" \
	--custom-apprun build/appimage/AppRun \
	"${deploy_deps[@]}" \
	--plugin gtk

step "Relocating WebKit helper processes"
# WebKitGTK runs WebKitWebProcess and WebKitNetworkProcess from its compiled-in
# libexec directory. Rewrite "/usr" to "././" (same length), which makes it
# relative to the working directory that AppRun sets: $APPDIR/usr.
WEBKIT_LIB="$(find "$APPDIR/usr/lib" -maxdepth 1 -name 'libwebkit2gtk-4.1.so*' -type f -print -quit)"
[ -n "$WEBKIT_LIB" ] || die "linuxdeploy did not bundle libwebkit2gtk-4.1"
RELATIVE_WEBKIT_DIR="././${WEBKIT_EXEC_DIR#/usr}"
grep -qaF "$WEBKIT_EXEC_DIR" "$WEBKIT_LIB" || die "$WEBKIT_EXEC_DIR not found in $WEBKIT_LIB"
OLD="$WEBKIT_EXEC_DIR" NEW="$RELATIVE_WEBKIT_DIR" perl -pi -e 's/\Q$ENV{OLD}\E/$ENV{NEW}/g' "$WEBKIT_LIB"
if grep -qaF "$WEBKIT_EXEC_DIR" "$WEBKIT_LIB" || ! grep -qaF "$RELATIVE_WEBKIT_DIR" "$WEBKIT_LIB"; then
	die "could not patch $WEBKIT_LIB"
fi

# ---------------------------------------------------------------------------
step "AppImage"
# The app version is info.version; the top-level "version" is the file format.
APP_VERSION="$(sed -n '/^info:/,/^[^ ]/s/^  version: *"\([^"]*\)".*/\1/p' build/config.yml | head -n1)"
[ -n "$APP_VERSION" ] || APP_VERSION="dev"
OUTPUT="$OUTDIR/LeviLauncher-$APP_VERSION-x86_64.AppImage"
# No update information or .zsync: the launcher updates itself from the
# GitHub releases (internal/update).
rm -f "$OUTPUT" "$OUTPUT.zsync"
(
	cd "$WORK"
	ARCH=x86_64 LDAI_NO_APPSTREAM=1 LDAI_OUTPUT="$OUTPUT" \
		linuxdeploy-plugin-appimage-x86_64.AppImage --appdir "$APPDIR"
)
[ -f "$OUTPUT" ] || die "no AppImage was produced"
chmod +x "$OUTPUT"

step "Done"
ls -lh "$OUTPUT"
