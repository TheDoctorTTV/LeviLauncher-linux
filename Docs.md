# LeviLauncher (Linux fork): Docs

The details of the Linux fork. Upstream's own docs (README, CONTRIBUTING,
AGENTS) still describe the shared code.

## Syncing with upstream

The `linux` branch merges `upstream/main` (LiteLDev/LeviLauncher). macOS files
that the fork renamed to Unix files are where upstream's macOS changes land:

| Upstream            | Fork                    |
|---------------------|-------------------------|
| `main_darwin.go`    | `main_unix.go`          |
| `main_darwin_test.go` | `main_unix_test.go`   |
| `options_backup_darwin.go` | `options_backup_unix.go` |

On a merge, rename upstream's `darwin*` names in these files to `unix*`.
Upstream files tagged `//go:build windows || darwin` that `main_unix.go` calls
need `|| linux` added (as `window_fit.go` has). The root `Taskfile.yml`
keeps the fork's `linux: ./build/appimage/Taskfile.yml` include line.

Fork-only blocks in upstream files are marked with a `Linux fork:` comment, so
they are easy to find when a merge conflicts:

- `frontend/src/pages/AboutPage.tsx`: the Linux port maintainer entry, the
  fork's GitHub button, the "modified version" notice (GPL-3.0 section 5(a)),
  and the Issue and Star / Fork buttons pointing at the fork. The text is
  English only, so upstream's language files stay untouched.
- `frontend/src/utils/DiagnosticsContext.tsx`: the troubleshooting "releases"
  link points at the fork's releases.

## Building the AppImage

Build inside a Debian 13 distrobox, with Wails' built-in Task:

```
distrobox enter Debian
  ./install-linux-build-deps.sh     once, and after the tools were wiped (apt, asks for sudo)
  wails3 task package               → linux:package
    └─ linux:build
         ├─ linux:build:native      → internal/leviloader/LeviLauncher.dll (MinGW)
         ├─ linux:build:frontend    → bindings + npm build
         └─ go build                → bin/levilauncher
    └─ build/appimage/appimage.sh   → bin/LeviLauncher-<version>-x86_64.AppImage
```

| Command | Does |
|---|---|
| `wails3 task --list` | lists the tasks |
| `wails3 task package` | the AppImage (`package` runs `linux:package` on Linux) |
| `wails3 task build` | only `bin/levilauncher` |
| `wails3 task linux:build:native` | only the DLL; skipped when its sources did not change |

- `wails3` is in `.appimage-build/tools/bin/`, which is not on PATH by
  itself. Add it inside the box only (in fish:
  `if set -q CONTAINER_ID; fish_add_path --path <repo>/.appimage-build/tools/bin; end`),
  so a build on the host cannot happen by mistake.
- The Taskfile puts `.appimage-build/tools/bin` and its Go first on PATH for
  the commands that need them (a `{{.WITH_TOOLS}}` prefix: Task ignores
  `env: PATH`).
- Nothing checks the tools before a build. If `go` or `wails3` fails with
  missing files or "not in std" errors, the tools were wiped or are broken:
  delete `.appimage-build/tools/go` and run `./install-linux-build-deps.sh`.
- To rebuild the DLL, delete `internal/leviloader/LeviLauncher.dll`: Task
  skips `linux:build:native` while its sources are unchanged (fingerprints in
  `.task/`).

The steps are tasks in `build/appimage/Taskfile.yml`, included as `linux:` by
the root `Taskfile.yml`, the same way upstream's `windows:` and `darwin:` are.
The two long shell steps are scripts next to it: `build/appimage/native.sh`
(the MinGW DLL) and `build/appimage/appimage.sh` (AppDir, linuxdeploy, WebKit
relocation, AppImage).

They live in `build/appimage/`, not `build/linux/`: upstream git-ignores
`build/linux/` because `wails3 update build-assets` regenerates Wails' own
Linux templates there (its own `Taskfile.yml` among them), which would
overwrite ours.

Why a box: the AppImage bundles the build machine's GTK and WebKitGTK, so it
only runs on distros with the same or a newer glibc. A fixed Debian 13
baseline keeps it the same whatever the host is (a rolling-release host would
make an AppImage that older distros cannot start). The box shares `$HOME`, so
the project, `bin/` and `.appimage-build/tools/` are the same paths inside and
out. To create the box: `distrobox create --name Debian --image
quay.io/toolbx-images/debian-toolbox:13`.

## Versions and updates

- The version is `info.version` in `build/config.yml`. `build/appimage/appimage.sh`
  names the AppImage from it: `LeviLauncher-<version>-x86_64.AppImage`.
- Linux versions end in `-linux` (`1.2.1-linux`). Release tags are `v` plus
  the version (`v1.2.1-linux`).
- The Linux build checks this fork's releases, not upstream's
  (`internal/update/linuxrelease.go`). It only takes releases whose tag ends
  in `-linux` and that carry an `x86_64` `.AppImage` asset.
- Versions are compared as semver without the `-linux` suffix, so
  `1.2.0-beta.7` is older than `1.2.0`. Do not take upstream's beta number
  for a Linux release: bump the patch number past the last Linux release
  instead.
- `beta: "true"` in `build/config.yml` makes the release a pre-release, which
  only builds with beta set (or beta updates turned on) are offered.
- Beta versions must be semver: `1.3.1-beta.1-linux`, not `1.3.1b1-linux`. A
  version that does not parse is skipped by the update check, and a build
  carrying one never finds an update.
- Installing an update (`internal/update`):
  - AppImage (`update_linux.go`): the new AppImage is downloaded beside the
    running one and renamed over it.
  - Native binary (`update_native_linux.go`): the release's `levilauncher`
    asset replaces the running binary (symlinks resolved). In a writable
    folder (`~/.local/bin`) it is downloaded beside it and renamed over it,
    with no password. Otherwise (`/usr/local/bin`) it is downloaded to the
    updates folder and only the last step runs as root:
    `pkexec install -m 0755 <download> <binary>`, so the desktop's polkit
    agent asks for the administrator password. Without pkexec, or when the
    prompt is cancelled, the update stops with `ERR_UPDATE_ADMIN_REQUIRED`.
  - Both are checked against the size and SHA-256 GitHub lists for the asset
    (the native binary also for an ELF header) before they replace anything.
    The running launcher keeps its loaded copy and restarts into the new one
    with the display options and environment it was started with.

## Publishing a release

Pushing a `v*-linux` tag runs `.github/workflows/linux-release.yml`, which
builds and publishes the release by itself:

```
1. build/config.yml     info.version "1.4.0-linux", beta "false"
2. CHANGELOG-linux.md   add "## [1.4.0-linux] - <date>" with the notes
3. commit, push, then tag v1.4.0-linux (git push origin v1.4.0-linux, or
   create the tag in GitHub's release form)
   └─ debian:13 container
        ├─ stops unless the tag is "v" + info.version and the changelog has that section
        ├─ ./install-linux-build-deps.sh, wails3 task package
        └─ release v1.4.0-linux: the changelog section + the native binary's
           dependencies; AppImage and levilauncher attached; pre-release if beta
```

Upstream's `release.yml` and `ci.yml` (Windows and macOS builds) are left as
upstream has them and disabled in the fork's Actions settings (Actions →
workflow → ⋯ → Disable workflow), so merges never conflict there. Left
enabled, upstream's `release.yml` also runs on every `v*` tag and, if its
builds pass, publishes a release with upstream's changelog and installers.

## Window size

The window is never smaller than 600x400 (`window_fit.go`, shared with
upstream). A saved or default size larger than the screen's work area is
shrunk to fit it at startup.

## Desktop entry and icon (native binary)

On Wayland the taskbar and menu icon come from the desktop entry whose name
matches the window's app id (`levilauncher`, the GTK program name), not from
the window: the icon Wails sets on the window only works on X11. The AppImage
carries `build/appimage/levilauncher.desktop` and its icon for AppImage
integration tools to install; the native binary installs its own at startup
(`internal/linuxdesktop/integration.go`):

- `~/.local/share/applications/levilauncher.desktop`, with `Exec=` set to the
  running binary's real path.
- `~/.local/share/icons/hicolor/{512x512,256x256,128x128}/apps/levilauncher.png`,
  halved down from the embedded `build/appicon.png` (1024×1024).

The entry is marked `X-LeviLauncher-Managed=true` and records the binary
(`X-LeviLauncher-Exec`) and icon hash (`X-LeviLauncher-Icon`). A
`levilauncher.desktop` without the mark is the user's and is left alone. An
entry written for another copy that still exists is not taken over, so
running a build from the source tree does not repoint the installed one's
menu entry. Nothing is written in an AppImage, as root, or with
`LEVI_NO_DESKTOP_ENTRY=1`.

## Window title bar

On Linux the window keeps the desktop's own title bar (`main_platform_linux.go`),
unlike Windows, where it is frameless and the frontend draws the window
buttons. The desktop provides the buttons its user has set up (KDE and
Cinnamon: minimise, maximise, close; GNOME: close by default), the rounded
corners and the shadow. The frontend hides its own window buttons and has no
drag area on Linux (`usesNativeTitleBar` and `dragAreaId` in
`frontend/src/utils/platform.ts`), so the profile button sits at the far
right.

On GNOME, COSMIC and tiling compositors the title bar is drawn by GTK itself
(they do not draw one for GTK 3 apps); on KDE, KWin draws it.

A frameless window was tried and dropped: on Wayland KWin needs to be told
the window decorates itself (KDE's server-decoration protocol), and once it
had no frame or shadow, moving it at a fractional scale such as 1.5 left
lines on screen where its edge had been, and it had no rounded corners.

## Display backend and WebKit renderer

The launcher picks these itself before GTK starts (`display_linux.go`), and
the AppImage's `AppRun` picks the same, so the AppImage, `bin/levilauncher`
and `wails3 task run` all behave alike:

| | Chosen | Why |
|---|---|---|
| `GDK_BACKEND` | `wayland,x11` on a Wayland session (GTK falls back to X11/XWayland when Wayland cannot be opened), `x11` otherwise | An inherited `GDK_BACKEND` is ignored: XWayland apps (Electron, e.g. GitHub Desktop) set `x11` and pass it to every file manager and terminal they open |
| `WEBKIT_DISABLE_DMABUF_RENDERER` | `0` unless set by the user | Wails sets `1` on NVIDIA, which in WebKitGTK 2.46+ turns GPU rendering off (CPU drawing, heavy lag) |
| `WEBKIT_FORCE_DMABUF_RENDERER` | `1` unless set by the user | Opt-out of Debian/Ubuntu's `disable-nvidia-dmabuf.patch` (the AppImage bundles Debian's WebKitGTK) |

Launch options (the AppImage's AppRun consumes them; the bare binary takes
them out of its arguments): `--wayland` or `--x11` force a backend, `--shm`
hands WebKit's frames over through shared memory instead of DMA-BUF, for
drivers whose DMA-BUF hand-off fails (blank or frozen window). `--x11` on a Wayland
session (XWayland) implies `--shm`: there the DMA-BUF hand-off fails on
NVIDIA (`Failed to create GBM buffer`).

Wails sets its defaults in its package `init()`, before `main()` runs, so the
launcher reads the environment it was started with from `/proc/self/environ`
(which `setenv` does not change) to tell the user's values from Wails'. When
`LEVI_APPRUN_FLAGS` is in it, AppRun has already chosen and nothing is changed.
With `--debug`, the `[webkit] renderer settings` and `frame hand-off` lines in
`~/.local/state/LeviLauncher/Logs/startup.log` show the result.

## File pickers

Every file and folder picker, the launcher's and the game's, goes through
`internal/filedialog`, so it is the desktop's own: KDE's on Plasma, COSMIC's
on COSMIC, GTK's on GNOME, whatever `xdg-desktop-portal` routes
`org.freedesktop.impl.portal.FileChooser` to. Wails alone always draws a
`GtkFileChooserDialog`, which never goes through the portal
(`GTK_USE_PORTAL=1` does not change that: it only affects
`GtkFileChooserNative`).

- The frontend calls `src/utils/fileDialog.ts` (`OpenFile`, `SaveFile`, with
  the same options as Wails' `Dialogs`), which calls the Go `DialogService`.
  Use it instead of `Dialogs.OpenFile`/`Dialogs.SaveFile` from
  `@wailsio/runtime`.
- `filedialog` calls the portal's `FileChooser.OpenFile`/`SaveFile` over the
  session bus and waits for the request's `Response` signal. When there is no
  portal, or it is too old for a folder picker (version < 3), it uses Wails'
  GTK dialog instead and logs a `[filedialog]` line.
- `LEVI_FILE_DIALOG=gtk` always uses the GTK dialog.
- The portal's picker is not attached to the launcher's window (no parent
  handle is passed), so it opens as a window of its own.

## System theme ("Follow system")

Settings → Personalization → Theme → Follow system follows the desktop's
light/dark preference live.

On Linux the web view's `prefers-color-scheme` cannot be trusted for this:
WebKitGTK takes it from GTK3's `gtk-application-prefer-dark-theme`, which GTK3
on Wayland reads once from `~/.config/gtk-3.0/settings.ini` at startup and never
updates. So the launcher reads the desktop portal instead.

```
desktop (Plasma, GNOME, COSMIC…)
  └─ portal: org.freedesktop.appearance color-scheme  (0 none, 1 dark, 2 light)
       ├─ Settings.ReadOne/Read ──► systheme.Current() ──► GetSystemColorScheme()
       └─ SettingChanged signal ──► systheme.Watch() ──► "system-theme-changed" event
                                                              │
                                     useThemeManager ("system" mode) ◄─┘
```

- `internal/systheme` reads the setting (`ReadOne`, falling back to `Read` on
  older portals) and watches its `SettingChanged` signal on a session-bus
  connection of its own, started in `main_unix.go`. Repeated values (KDE sends
  each change more than once) are dropped.
- The frontend (`src/utils/useThemeManager.ts`) asks for the current value when
  "Follow system" is selected and listens for `system-theme-changed`.
- When the portal is missing or reports no preference (`""`), for example on
  LXQt, or Xfce without `color-scheme` set, the frontend falls back to
  `prefers-color-scheme`.
- Check what the desktop sends:
  `gdbus monitor --session --dest org.freedesktop.portal.Desktop | grep -A2 color-scheme`
