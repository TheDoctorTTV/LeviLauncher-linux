#!/usr/bin/env bash
# Builds the LeviLauncher AppImage on x86_64, inside a Debian 13 distrobox.
# Run it from the host: it creates the box the first time, then runs itself
# in it and installs missing build tools there (./install-linux-build-deps.sh).
#
#   ./build-linux-appimage.sh          build
#   ./build-linux-appimage.sh --clean  wipe the previous AppDir first
#   BOX=<name> ./build-linux-appimage.sh   use another distrobox
#
# Output: bin/LeviLauncher-<version>-x86_64.AppImage. Upload it to a GitHub
# release tagged v<version> (ending in -linux); the launcher's own updater
# finds it there.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK="$ROOT/.appimage-build"
TOOLS="$WORK/tools"
APPDIR="$WORK/LeviLauncher.AppDir"
OUTDIR="$ROOT/bin"
NODE_MIN="20.19.0" # Vite 8

clean=0
for arg in "$@"; do
	case "$arg" in
	--clean) clean=1 ;;
	-h | --help)
		sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "unknown option: $arg" >&2
		exit 2
		;;
	esac
done

step() { printf '\n\033[1;34m==>\033[0m \033[1m%s\033[0m\n' "$*"; }
die() {
	printf '\033[1;31merror:\033[0m %s\n' "$*" >&2
	exit 1
}
missing() { die "$1 is missing; run ./install-linux-build-deps.sh"; }
version_ge() { [ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" = "$2" ]; }

[ "$(uname -m)" = "x86_64" ] || die "only x86_64 is supported (GDK-Proton and Minecraft are x86_64)"

# ---------------------------------------------------------------- on the host
# The AppImage bundles the build machine's libraries, so it only runs on
# distros at least as new as that machine. Building in a fixed Debian 13 box
# keeps that baseline the same whatever the host is.
BOX="${BOX:-Debian}"
BOX_IMAGE="quay.io/toolbx-images/debian-toolbox:13"

# distrobox sets CONTAINER_ID inside a box. Not set = we're on the host.
if [ -z "${CONTAINER_ID:-}" ]; then
	command -v distrobox >/dev/null || die "distrobox not found; install it from your distro's packages"
	if ! distrobox list --no-color 2>/dev/null | awk -F'|' 'NR>1 {gsub(/ /,"",$2); print $2}' | grep -qx "$BOX"; then
		step "Creating the '$BOX' distrobox ($BOX_IMAGE)"
		distrobox create --yes --name "$BOX" --image "$BOX_IMAGE"
	fi
	# distrobox shares $HOME, so the project is at the same path inside the
	# box. Entering also starts the box when it is stopped.
	step "Building inside the '$BOX' distrobox"
	exec distrobox enter "$BOX" -- "$ROOT/build-linux-appimage.sh" "$@"
fi

# ---------------------------------------------------------------- in the box
export GOROOT="$TOOLS/go" GOTOOLCHAIN=local CGO_ENABLED=1
export PATH="$TOOLS/bin:$GOROOT/bin:$PATH"

# Install the build tools in the box the first time (or when one is missing).
deps_ok() {
	# install-linux-build-deps.sh writes .levi-version after unpacking Go, and
	# go.env holds Go's defaults (GOPROXY...). Either missing = a broken Go.
	[ -f "$TOOLS/go/.levi-version" ] && [ -f "$GOROOT/go.env" ] || return 1
	for tool in go wails3 linuxdeploy-x86_64.AppImage linuxdeploy-plugin-appimage-x86_64.AppImage \
		linuxdeploy-plugin-gtk.sh pkg-config perl node npm gcc; do
		command -v "$tool" >/dev/null || return 1
	done
	pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null || return 1
	command -v x86_64-w64-mingw32-g++-posix >/dev/null || command -v x86_64-w64-mingw32-g++ >/dev/null
}
if ! deps_ok; then
	step "Build dependencies missing in the box, installing them"
	"$ROOT/install-linux-build-deps.sh"
	hash -r
fi

# Checked again, with a message for whatever is still missing.
for tool in go wails3 linuxdeploy-x86_64.AppImage linuxdeploy-plugin-appimage-x86_64.AppImage \
	linuxdeploy-plugin-gtk.sh pkg-config perl node npm gcc; do
	command -v "$tool" >/dev/null || missing "$tool"
done
node_version="$(node --version | sed 's/^v//')"
version_ge "$node_version" "$NODE_MIN" || die "Node.js $NODE_MIN or newer is required, found $node_version"
pkg-config --exists gtk+-3.0 webkit2gtk-4.1 || missing "GTK 3 / WebKitGTK 4.1 development files"
MINGW_CXX="$(command -v x86_64-w64-mingw32-g++-posix || command -v x86_64-w64-mingw32-g++ || true)"
[ -n "$MINGW_CXX" ] || missing "the MinGW-w64 C++ cross compiler"

if [ "$clean" = 1 ]; then
	step "Cleaning the previous AppDir"
	rm -rf "$APPDIR" "$WORK/include" "$WORK/levilauncher.png"
fi
mkdir -p "$OUTDIR"
cd "$ROOT"
go version

# ---------------------------------------------------------------------------
step "Mod loader (LeviLauncher.dll)"
# MSVC builds it on Windows CI; MinGW-w64 cross-compiles the same sources.
NJSON_INC="$WORK/include"
mkdir -p "$NJSON_INC"
NJSON_HEADER="$(find /usr/include -path '*/nlohmann/json.hpp' -print -quit)"
[ -n "$NJSON_HEADER" ] || die "nlohmann/json.hpp not found (nlohmann-json3-dev)"
# Only nlohmann goes on the include path: the rest of /usr/include is Linux's.
rm -rf "$NJSON_INC/nlohmann"
cp -r "$(dirname "$NJSON_HEADER")" "$NJSON_INC/nlohmann"
(
	cd native/levilauncher
	"$MINGW_CXX" -std=c++20 -O2 -s -shared -static -static-libgcc -static-libstdc++ \
		-DWIN32_LEAN_AND_MEAN -DNOMINMAX -DUNICODE -D_UNICODE -Wall -Wextra \
		-I src -isystem "$NJSON_INC" \
		src/core/dllmain.cpp src/core/exports.cpp \
		src/config/version_config.cpp src/config/mod_loader.cpp src/core/logger.cpp \
		src/hook/iat_hook.cpp src/hook/folder_redirect.cpp src/hook/winrt_activation.cpp \
		src/utils/windows_paths.cpp \
		-o "$ROOT/internal/leviloader/LeviLauncher.dll" \
		-lshell32 -lole32 -luuid -lruntimeobject
)

# ---------------------------------------------------------------------------
# gtk3: the WebKitGTK 4.1 stack. Its web process is not sandboxed with
# bubblewrap, which cannot see into an AppImage's mount.
BUILD_TAGS="gtk3,production"

step "Frontend bindings"
wails3 generate bindings -f "-tags $BUILD_TAGS" -clean=true

step "Frontend"
(
	cd frontend
	npm ci --no-audit --no-fund
	PRODUCTION=true npm run build
)

step "Launcher binary"
rm -rf "$APPDIR"
mkdir -p "$APPDIR/usr/bin"
go build -tags "$BUILD_TAGS" -trimpath -buildvcs=false -ldflags "-s -w" -o "$APPDIR/usr/bin/levilauncher" .

# ---------------------------------------------------------------------------
step "AppDir"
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
