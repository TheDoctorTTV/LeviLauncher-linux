#!/usr/bin/env bash
# Builds the LeviLauncher AppImage on Debian 13 (trixie), x86_64.
#
#   ./build-appimage.sh            install build dependencies with apt, then build
#   ./build-appimage.sh --no-deps  build with what is already installed
#   ./build-appimage.sh --clean    also wipe the cached tools and AppDir first
#
# Output: bin/LeviLauncher-<version>-x86_64.AppImage
# Work files and downloaded tools: .appimage-build/ (git-ignored)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK="$ROOT/.appimage-build"
TOOLS="$WORK/tools"
APPDIR="$WORK/LeviLauncher.AppDir"
OUTDIR="$ROOT/bin"

# Pinned toolchain. Go must match the go directive in go.mod.
GO_VERSION="1.27.3"
GO_SHA256="65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40"
LINUXDEPLOY_URL="https://github.com/linuxdeploy/linuxdeploy/releases/download/1-alpha-20251107-1/linuxdeploy-x86_64.AppImage"
LINUXDEPLOY_SHA256="c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d"
LDAI_URL="https://github.com/linuxdeploy/linuxdeploy-plugin-appimage/releases/download/1-alpha-20250213-1/linuxdeploy-plugin-appimage-x86_64.AppImage"
LDAI_SHA256="992d502a248e14ab185448ddf6f6e7d25558cb84d4623c354c3af350c25fccb3"
NODE_MIN="20.19.0" # Vite 8

APT_PACKAGES=(
	build-essential pkg-config git curl ca-certificates file perl
	nodejs npm
	libgtk-3-dev libwebkit2gtk-4.1-dev libgtk-3-bin libglib2.0-bin libgdk-pixbuf2.0-bin
	librsvg2-common glib-networking gsettings-desktop-schemas
	g++-mingw-w64-x86-64-posix nlohmann-json3-dev
)

install_deps=1
clean=0
for arg in "$@"; do
	case "$arg" in
	--no-deps) install_deps=0 ;;
	--clean) clean=1 ;;
	-h | --help)
		sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'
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

# fetch <url> <sha256> <dest>: download once, verify every time.
fetch() {
	local url="$1" sum="$2" dest="$3"
	if [ ! -f "$dest" ] || ! echo "$sum  $dest" | sha256sum --check --status; then
		rm -f "$dest" "$dest.part"
		curl --fail --location --retry 3 --progress-bar -o "$dest.part" "$url"
		echo "$sum  $dest.part" | sha256sum --check --status || die "checksum mismatch for $url"
		mv "$dest.part" "$dest"
	fi
}

version_ge() { [ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" = "$2" ]; }

[ "$(uname -m)" = "x86_64" ] || die "only x86_64 is supported (GDK-Proton and Minecraft are x86_64)"

if [ "$install_deps" = 1 ]; then
	step "Installing build dependencies"
	. /etc/os-release
	[ "${ID:-}" = debian ] || echo "warning: this script targets Debian 13; found ${PRETTY_NAME:-unknown}" >&2
	SUDO=()
	[ "$(id -u)" = 0 ] || SUDO=(sudo)
	"${SUDO[@]}" apt-get update
	"${SUDO[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${APT_PACKAGES[@]}"
fi

if [ "$clean" = 1 ]; then
	step "Cleaning $WORK"
	rm -rf "$WORK"
fi
mkdir -p "$TOOLS/bin" "$OUTDIR"

for tool in pkg-config curl perl node npm gcc; do
	command -v "$tool" >/dev/null || die "$tool is missing (run without --no-deps)"
done
node_version="$(node --version | sed 's/^v//')"
version_ge "$node_version" "$NODE_MIN" || die "Node.js $NODE_MIN or newer is required, found $node_version"
pkg-config --exists gtk+-3.0 webkit2gtk-4.1 || die "GTK 3 / WebKitGTK 4.1 development files are missing"
MINGW_CXX="$(command -v x86_64-w64-mingw32-g++-posix || command -v x86_64-w64-mingw32-g++ || true)"
[ -n "$MINGW_CXX" ] || die "the MinGW-w64 C++ cross compiler is missing"

# ---------------------------------------------------------------------------
step "Go $GO_VERSION"
GO_ARCHIVE="$TOOLS/go$GO_VERSION.linux-amd64.tar.gz"
fetch "https://go.dev/dl/go$GO_VERSION.linux-amd64.tar.gz" "$GO_SHA256" "$GO_ARCHIVE"
if [ "$(cat "$TOOLS/go/.levi-version" 2>/dev/null)" != "$GO_VERSION" ]; then
	rm -rf "$TOOLS/go"
	tar -C "$TOOLS" -xzf "$GO_ARCHIVE"
	echo "$GO_VERSION" >"$TOOLS/go/.levi-version"
fi
export GOROOT="$TOOLS/go"
export PATH="$TOOLS/bin:$GOROOT/bin:$PATH"
export GOTOOLCHAIN=local CGO_ENABLED=1
go version

cd "$ROOT"
WAILS_VERSION="$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
step "Wails CLI $WAILS_VERSION"
if [ "$(cat "$TOOLS/bin/.wails3-version" 2>/dev/null)" != "$WAILS_VERSION" ]; then
	GOBIN="$TOOLS/bin" go install "github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_VERSION"
	echo "$WAILS_VERSION" >"$TOOLS/bin/.wails3-version"
fi
go mod download github.com/wailsapp/wails/v3
WAILS_DIR="$(go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3)"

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
MULTIARCH_LIBDIR="$(pkg-config --variable=libdir webkit2gtk-4.1)"
WEBKIT_EXEC_DIR="$MULTIARCH_LIBDIR/webkit2gtk-4.1"
[ -x "$WEBKIT_EXEC_DIR/WebKitWebProcess" ] || die "WebKitWebProcess not found in $WEBKIT_EXEC_DIR"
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

step "AppImage tooling"
fetch "$LINUXDEPLOY_URL" "$LINUXDEPLOY_SHA256" "$TOOLS/bin/linuxdeploy-x86_64.AppImage"
fetch "$LDAI_URL" "$LDAI_SHA256" "$TOOLS/bin/linuxdeploy-plugin-appimage-x86_64.AppImage"
# linuxdeploy-plugin-gtk, as vendored (and checksummed by go.sum) in the Wails module.
install -m 0755 "$WAILS_DIR/internal/commands/linuxdeploy-plugin-gtk.sh" "$TOOLS/bin/linuxdeploy-plugin-gtk.sh"
chmod +x "$TOOLS/bin/"*.AppImage
# No FUSE needed: the tools unpack themselves (distrobox, containers, CI).
export APPIMAGE_EXTRACT_AND_RUN=1

step "Bundling libraries"
# Debian's binaries carry .relr.dyn sections that linuxdeploy's strip breaks.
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
APP_VERSION="$(sed -n 's/^ *version: *"\(.*\)".*/\1/p' build/config.yml | head -n1)"
[ -n "$APP_VERSION" ] || APP_VERSION="dev"
OUTPUT="$OUTDIR/LeviLauncher-$APP_VERSION-x86_64.AppImage"
rm -f "$OUTPUT"
(
	cd "$WORK"
	ARCH=x86_64 LDAI_NO_APPSTREAM=1 LDAI_OUTPUT="$OUTPUT" \
		linuxdeploy-plugin-appimage-x86_64.AppImage --appdir "$APPDIR"
)
[ -f "$OUTPUT" ] || die "no AppImage was produced"
chmod +x "$OUTPUT"

step "Done"
ls -lh "$OUTPUT"
