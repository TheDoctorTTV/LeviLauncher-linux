#!/usr/bin/env bash
# Cross-compiles the Windows x64 mod loader with MinGW-w64 into
# internal/leviloader/LeviLauncher.dll. Run by `wails3 task linux:build:native`
# from the repository root.
#
#   build/appimage/native.sh <work dir>
set -euo pipefail

WORK="${1:?usage: native.sh <work dir>}"
ROOT="$(pwd)"

die() {
	printf '\033[1;31merror:\033[0m %s\n' "$*" >&2
	exit 1
}

MINGW_CXX="$(command -v x86_64-w64-mingw32-g++-posix || command -v x86_64-w64-mingw32-g++ || true)"
[ -n "$MINGW_CXX" ] || die "the MinGW-w64 C++ cross compiler is missing; run ./install-linux-build-deps.sh"

# Only nlohmann goes on the include path: the rest of /usr/include is Linux's.
NJSON_INC="$WORK/include"
NJSON_HEADER="$(find /usr/include -path '*/nlohmann/json.hpp' -print -quit)"
[ -n "$NJSON_HEADER" ] || die "nlohmann/json.hpp not found (nlohmann-json3-dev)"
mkdir -p "$NJSON_INC"
rm -rf "$NJSON_INC/nlohmann"
cp -r "$(dirname "$NJSON_HEADER")" "$NJSON_INC/nlohmann"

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
