#!/usr/bin/env bash
# Installs what `wails3 task package` (build/appimage/Taskfile.yml) needs, on
# x86_64. Run it in the Debian 13 distrobox the AppImage is built in.
#
#   ./install-linux-build-deps.sh                 install everything
#   ./install-linux-build-deps.sh --no-packages   skip the system packages
#
# - System packages, through the distro's package manager (asks for sudo):
#   apt (Debian, Ubuntu and derivatives), dnf (Fedora and derivatives) or
#   pacman (Arch, CachyOS, Manjaro and other derivatives). On anything else,
#   install the equivalents of the apt list below yourself and pass
#   --no-packages.
# - Go, the wails3 CLI and the AppImage tools, into .appimage-build/tools/
#   (git-ignored; nothing outside the project but system packages)
#
# The AppImage bundles the build machine's GTK and WebKitGTK, so it runs on
# distros with the same or a newer glibc. Building on an older, stable distro
# (in a container, for instance) makes it run on more systems.
#
# Safe to run again: pinned downloads are checked and only refetched when
# missing or changed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOLS="$ROOT/.appimage-build/tools"

# Go must match the go directive in go.mod; distro golang packages lag behind.
GO_VERSION="1.27.3"
GO_SHA256="65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40"
LINUXDEPLOY_URL="https://github.com/linuxdeploy/linuxdeploy/releases/download/1-alpha-20251107-1/linuxdeploy-x86_64.AppImage"
LINUXDEPLOY_SHA256="c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d"
LDAI_URL="https://github.com/linuxdeploy/linuxdeploy-plugin-appimage/releases/download/1-alpha-20250213-1/linuxdeploy-plugin-appimage-x86_64.AppImage"
LDAI_SHA256="992d502a248e14ab185448ddf6f6e7d25558cb84d4623c354c3af350c25fccb3"

# The same set for each package manager: a C toolchain, pkg-config, Node.js,
# GTK 3 and WebKitGTK 4.1 headers, the GTK/GLib/gdk-pixbuf tools the GTK
# bundling plugin runs, the SVG pixbuf loader, TLS for WebKit, desktop
# schemas, the MinGW-w64 C++ cross compiler and nlohmann/json headers.
APT_PACKAGES=(
	build-essential pkg-config git curl ca-certificates file perl
	nodejs npm
	libgtk-3-dev libwebkit2gtk-4.1-dev libgtk-3-bin libglib2.0-bin libgdk-pixbuf2.0-bin
	librsvg2-common glib-networking gsettings-desktop-schemas
	g++-mingw-w64-x86-64-posix nlohmann-json3-dev
)
DNF_PACKAGES=(
	gcc gcc-c++ make pkgconf-pkg-config git curl ca-certificates file perl
	nodejs npm
	gtk3-devel webkit2gtk4.1-devel glib2 gdk-pixbuf2
	librsvg2 glib-networking gsettings-desktop-schemas
	mingw64-gcc-c++ mingw64-winpthreads-static json-devel
)
PACMAN_PACKAGES=(
	base-devel pkgconf git curl ca-certificates file perl
	nodejs npm
	gtk3 webkit2gtk-4.1 glib2 gdk-pixbuf2
	librsvg glib-networking gsettings-desktop-schemas
	mingw-w64-gcc nlohmann-json
)

install_packages=1
for arg in "$@"; do
	case "$arg" in
	--no-packages) install_packages=0 ;;
	-h | --help)
		sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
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

[ "$(uname -m)" = "x86_64" ] || die "only x86_64 is supported"

# package_family prints apt, dnf or pacman: from os-release's ID and ID_LIKE
# first (so a derivative follows its parent), then from the package manager
# that is installed.
package_family() {
	local id="" id_like="" word
	if [ -r /etc/os-release ]; then
		id="$(. /etc/os-release && echo "${ID:-}")"
		id_like="$(. /etc/os-release && echo "${ID_LIKE:-}")"
	fi
	for word in $id $id_like; do
		case "$word" in
		debian | ubuntu) echo apt && return ;;
		fedora | rhel | centos) echo dnf && return ;;
		arch | archlinux) echo pacman && return ;;
		esac
	done
	for word in apt-get dnf pacman; do
		if command -v "$word" >/dev/null; then
			[ "$word" = apt-get ] && word=apt
			echo "$word" && return
		fi
	done
}

if [ "$install_packages" = 1 ]; then
	family="$(package_family)"
	distro="$( (. /etc/os-release 2>/dev/null && echo "${PRETTY_NAME:-}") || true)"
	[ -n "$family" ] || die "no supported package manager (apt, dnf, pacman) on ${distro:-this system}: install the build packages yourself (see the apt list in $0), then run it again with --no-packages"
	step "System packages ($family, ${distro:-unknown distro})"
	# Keep a Node.js that is already installed, whatever package provides it
	# (nodejs-lts-*, NodeSource, nvm...): asking for "nodejs" would conflict
	# with it or replace it. Vite needs Node.js 20.19 or newer (Debian 13 has
	# 20.19.2).
	if command -v node >/dev/null && command -v npm >/dev/null; then
		echo "Using the installed Node.js $(node --version)"
		drop_node() {
			local -n list="$1"
			local kept=() p
			for p in "${list[@]}"; do
				case "$p" in nodejs | npm) ;; *) kept+=("$p") ;; esac
			done
			list=("${kept[@]}")
		}
		drop_node APT_PACKAGES
		drop_node DNF_PACKAGES
		drop_node PACMAN_PACKAGES
	fi
	SUDO=()
	[ "$(id -u)" = 0 ] || SUDO=(sudo)
	case "$family" in
	apt)
		"${SUDO[@]}" apt-get update
		"${SUDO[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${APT_PACKAGES[@]}"
		;;
	dnf)
		"${SUDO[@]}" dnf install -y "${DNF_PACKAGES[@]}"
		;;
	pacman)
		# --needed leaves installed packages alone. No -y: refreshing the
		# package lists without upgrading is a partial upgrade, which Arch
		# does not support; run a full upgrade first if a download 404s.
		"${SUDO[@]}" pacman -S --needed --noconfirm "${PACMAN_PACKAGES[@]}"
		;;
	esac
fi

mkdir -p "$TOOLS/bin"

step "Go $GO_VERSION"
GO_ARCHIVE="$TOOLS/go$GO_VERSION.linux-amd64.tar.gz"
fetch "https://go.dev/dl/go$GO_VERSION.linux-amd64.tar.gz" "$GO_SHA256" "$GO_ARCHIVE"
if [ "$(cat "$TOOLS/go/.levi-version" 2>/dev/null)" != "$GO_VERSION" ]; then
	rm -rf "$TOOLS/go"
	tar -C "$TOOLS" -xzf "$GO_ARCHIVE"
	echo "$GO_VERSION" >"$TOOLS/go/.levi-version"
fi
export GOROOT="$TOOLS/go" GOTOOLCHAIN=local CGO_ENABLED=1
export PATH="$TOOLS/bin:$GOROOT/bin:$PATH"

cd "$ROOT"
WAILS_VERSION="$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
step "Wails CLI $WAILS_VERSION"
if [ "$(cat "$TOOLS/bin/.wails3-version" 2>/dev/null)" != "$WAILS_VERSION" ]; then
	# The CLI links WebKitGTK too: build it against the same GTK 3 stack.
	GOBIN="$TOOLS/bin" go install -tags gtk3 "github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_VERSION"
	echo "$WAILS_VERSION" >"$TOOLS/bin/.wails3-version"
fi

step "AppImage tools"
fetch "$LINUXDEPLOY_URL" "$LINUXDEPLOY_SHA256" "$TOOLS/bin/linuxdeploy-x86_64.AppImage"
fetch "$LDAI_URL" "$LDAI_SHA256" "$TOOLS/bin/linuxdeploy-plugin-appimage-x86_64.AppImage"
chmod +x "$TOOLS/bin/"*.AppImage
# linuxdeploy-plugin-gtk, as vendored (and checksummed by go.sum) in the Wails module.
go mod download github.com/wailsapp/wails/v3
WAILS_DIR="$(go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3)"
install -m 0755 "$WAILS_DIR/internal/commands/linuxdeploy-plugin-gtk.sh" "$TOOLS/bin/linuxdeploy-plugin-gtk.sh"

step "Done"
echo "Build with: wails3 task package (wails3 is in .appimage-build/tools/bin)"
