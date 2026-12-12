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
need `|| linux` added (as `window_fit.go` has).

## Versions and updates

- The version is `info.version` in `build/config.yml`. `build-appimage.sh`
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
- Releases before `v1.2.1-linux` checked upstream for updates, so they need
  one manual download of a newer AppImage.

## Window size

The window is never smaller than 600x400 (`window_fit.go`, shared with
upstream). A saved or default size larger than the screen's work area is
shrunk to fit it at startup.
