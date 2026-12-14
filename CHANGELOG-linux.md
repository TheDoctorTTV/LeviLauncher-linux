# Changelog (Linux)

The Linux fork's releases. Each `## [<version>]` section becomes the notes of
the GitHub release tagged `v<version>` (.github/workflows/linux-release.yml);
the native binary's dependencies are added below them automatically. Upstream's
own changes are in CHANGELOG.md.

## [1.3.1-linux] - 2026-12-13

### Added

- The native binary can now update itself (asks for your admin password when it's installed in a system folder like /usr/local/bin)

### Changed

- File pickers now open your desktop's own picker (Dolphin on Plasma, and so on)
- The window uses your desktop's title bar and buttons.
- The Wine settings call DLSS "NVIDIA DLSS" instead of "MetalFX Temporal upscaling"

### Fixed

- Follow system theme now follows your desktop's light/dark mode, and switches live when you change it.
- The native binary now shows its icon in the taskbar and app menu (it adds its own menu entry on first start)
- `--x11` on a Wayland session no longer shows a blank window on NVIDIA

## [1.3.1-beta.3-linux] - 2026-12-13

### Added

- The native binary can now update itself (asks for your admin password when it's installed in a system folder like /usr/local/bin)

## [1.3.1-beta.2-linux] - 2026-12-13

### Fixed

- The native binary now shows its icon in the taskbar and app menu (it adds its own menu entry on first start)

## [1.3.1-beta.1-linux] - 2026-12-12

### Changed

- File pickers now open your desktop's own picker (Dolphin on Plasma, and so on)
- The window uses your desktop's title bar and buttons.
- The Wine settings call DLSS "NVIDIA DLSS" instead of "MetalFX Temporal upscaling"

### Fixed

- `--x11` on a Wayland session no longer shows a blank window on NVIDIA

## [1.3.0-linux] - 2026-12-12

The first full (non-beta) release of LeviLauncher for Linux.

### Added

- **Native binary:** a much smaller download alongside the AppImage. It uses your system's libraries instead of bundling them (see the dependencies below).

## [1.2.1-linux] - 2026-12-12

Synced with upstream LeviLauncher **1.2.0-beta.7**.

### Linux

- Built on Debian 13
- The window can shrink to 600×400 and fits small screens

### From upstream

- Modpacks (`.mcmodpack`): share and import as new instances
- Resource Hub with Mods, Modpacks, Add-ons and Worlds
- One Import button, a Packages page and a mod config editor
- CurseForge files install as tracked packages
- Many UI fixes and six more languages
