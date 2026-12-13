//go:build linux

package update

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/liteldev/LeviLauncher/internal/eventsink"
	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/liteldev/LeviLauncher/internal/utils"
)

// applyAppImage downloads the release's AppImage next to the running one,
// checks it against GitHub's SHA-256 digest and the listed size, and renames
// it over the running file. The running launcher keeps its already-mounted
// copy; the new version runs from the next start. The file keeps its name
// and place, so menu entries and shortcuts that point at it keep working.
func applyAppImage(ctx context.Context, release githubRelease, res ApplyResult) (ApplyResult, error) {
	sink := eventsink.From(ctx)
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED",
			errors.New("not running from an AppImage; update this install with the tool that installed it"))
	}
	asset, ok := selectAppImageAsset(release, runtime.GOARCH)
	if !ok {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_ASSET_MISSING",
			fmt.Errorf("no %s AppImage in release %s", appImageArch(runtime.GOARCH), release.TagName))
	}
	dir := filepath.Dir(target)
	if !utils.CanWriteDir(dir) {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_WRITE_FAILED",
			fmt.Errorf("%s is not writable; download the new AppImage from the release page", dir))
	}

	// Download beside the target so the final rename stays on one filesystem
	// and replaces the file in one step.
	staged := filepath.Join(dir, "."+filepath.Base(target)+".update")
	defer os.Remove(staged)
	if err := downloadUpdateAsset(ctx, buildMirrorCandidateURLs(asset.BrowserDownloadURL), staged); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_DOWNLOAD_FAILED", err)
	}

	sink.Emit(EventAppUpdateStatus, "installing")
	if err := checkReleaseDownload(staged, asset); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_DOWNLOAD_FAILED", err)
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED", err)
	}
	if err := os.Rename(staged, target); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED", err)
	}
	log.Printf("Update: replaced %s with %s (%s)", target, asset.Name, release.TagName)
	sink.Emit(EventAppUpdateStatus, "installed")
	return res, nil
}

// checkReleaseDownload (AppImage or native binary) rejects a download whose size or SHA-256 differs from
// what the release lists. Mirrors are used when mirror mode is on, so this is
// what ties the file to the release.
func checkReleaseDownload(path string, asset githubReleaseAsset) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if asset.Size > 0 && fi.Size() != asset.Size {
		return fmt.Errorf("downloaded %d bytes, the release lists %d", fi.Size(), asset.Size)
	}
	if sum, ok := strings.CutPrefix(strings.TrimSpace(asset.Digest), "sha256:"); ok {
		return verifyFileSHA256(path, sum)
	}
	return nil
}

// restartAppImage starts the updated AppImage once this process has exited
// (the single-instance lock would otherwise hand the new launch back to this
// one) and exits. It runs with the host environment, not this AppImage's, and
// keeps the launch flags AppRun consumed (--wayland, --x11, --shm) and
// --debug. Other arguments, such as --launch or a deep link, were one-off
// requests and are not repeated.
func restartAppImage() error {
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return errors.New("not running from an AppImage")
	}
	args := strings.Fields(os.Getenv("LEVI_APPRUN_FLAGS"))
	for _, arg := range os.Args[1:] {
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "debug", "-debug", "--debug", "/debug":
			args = append(args, "--debug")
		}
	}
	const waitThenRun = `while kill -0 "$0" 2>/dev/null; do sleep 0.2; done; exec "$@"`
	cmd := linuxdesktop.Command("sh", append([]string{"-c", waitThenRun, strconv.Itoa(os.Getpid()), target}, args...)...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to restart program: %w", err)
	}
	os.Exit(0)
	return nil
}
