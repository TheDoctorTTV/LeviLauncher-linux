//go:build linux

package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/liteldev/LeviLauncher/internal/apppath"
	"github.com/liteldev/LeviLauncher/internal/eventsink"
	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/liteldev/LeviLauncher/internal/utils"
)

// The native binary's updater. The release carries the binary as the asset
// "levilauncher" (x86_64); GitHub lists its size and SHA-256.
//
// Where the binary's folder is writable (~/.local/bin, say) the new binary is
// downloaded beside it and renamed over it, as the AppImage is. Where it is
// not (/usr/local/bin) the download goes to the updates folder and only the
// final copy runs as root, through polkit's pkexec: the desktop's polkit agent
// asks for the administrator password, and the launcher never sees it. The
// running launcher keeps its already-loaded binary; the new one runs from the
// next start.

// applyLinux updates whichever kind of Linux install is running.
func applyLinux(ctx context.Context, release githubRelease, res ApplyResult) (ApplyResult, error) {
	if os.Getenv("APPIMAGE") != "" {
		return applyAppImage(ctx, release, res)
	}
	return applyNativeBinary(ctx, release, res)
}

// restartLinux starts the updated launcher and exits.
func restartLinux() error {
	if os.Getenv("APPIMAGE") != "" {
		return restartAppImage()
	}
	return restartNativeBinary()
}

// selectNativeAsset finds the release's native binary for goarch:
// "levilauncher" for x86_64, or "levilauncher-<arch>".
func selectNativeAsset(release githubRelease, goarch string) (githubReleaseAsset, bool) {
	arch := strings.ToLower(appImageArch(goarch))
	for _, a := range release.Assets {
		name := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.TrimSpace(a.BrowserDownloadURL) == "" {
			continue
		}
		if name == "levilauncher-"+arch || (name == "levilauncher" && arch == "x86_64") {
			return a, true
		}
	}
	return githubReleaseAsset{}, false
}

// runningBinary is the real path of this program's file.
func runningBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func applyNativeBinary(ctx context.Context, release githubRelease, res ApplyResult) (ApplyResult, error) {
	sink := eventsink.From(ctx)
	target, err := runningBinary()
	if err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED", err)
	}
	asset, ok := selectNativeAsset(release, runtime.GOARCH)
	if !ok {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_ASSET_MISSING",
			fmt.Errorf("no %s native binary in release %s", appImageArch(runtime.GOARCH), release.TagName))
	}

	// Beside the target when we can write there, so the final rename is on
	// one filesystem and replaces the file in one step.
	dir := filepath.Dir(target)
	writable := utils.CanWriteDir(dir)
	stageDir := dir
	if !writable {
		stageDir = apppath.UpdatesDir()
		if err := os.MkdirAll(stageDir, 0o755); err != nil {
			return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_WRITE_FAILED", err)
		}
	}
	staged := filepath.Join(stageDir, "."+filepath.Base(target)+".update")
	defer os.Remove(staged)
	if err := downloadUpdateAsset(ctx, buildMirrorCandidateURLs(asset.BrowserDownloadURL), staged); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_DOWNLOAD_FAILED", err)
	}

	sink.Emit(EventAppUpdateStatus, "installing")
	if err := checkReleaseDownload(staged, asset); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_VERIFY_FAILED", err)
	}
	if err := checkELF(staged); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_VERIFY_FAILED", err)
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED", err)
	}

	if writable {
		if err := os.Rename(staged, target); err != nil {
			return res, emitUpdateErrorTo(ctx, "ERR_UPDATE_INSTALL_FAILED", err)
		}
	} else {
		sink.Emit(EventAppUpdateStatus, "elevating")
		if code, err := installAsRoot(staged, target); err != nil {
			return res, emitUpdateErrorTo(ctx, code, err)
		}
	}
	log.Printf("Update: replaced %s with %s (%s)", target, asset.Name, release.TagName)
	sink.Emit(EventAppUpdateStatus, "installed")
	return res, nil
}

// installAsRoot copies the verified binary over target as root, through
// pkexec. It runs install(1) alone, so the polkit prompt names exactly what
// runs; install removes the old file before writing, which a running program
// needs (writing into it fails with "text file busy").
func installAsRoot(staged, target string) (string, error) {
	manual := fmt.Sprintf("update it by hand: sudo install -m 0755 <downloaded levilauncher> %s", target)
	pkexec, err := linuxdesktop.LookPath("pkexec")
	if err != nil {
		return "ERR_UPDATE_ADMIN_REQUIRED", fmt.Errorf("%s is not writable and pkexec (polkit) is not installed; %s", filepath.Dir(target), manual)
	}
	install, err := linuxdesktop.LookPath("install")
	if err != nil {
		install = "/usr/bin/install"
	}
	cmd := linuxdesktop.Command(pkexec, install, "-m", "0755", staged, target)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return "", nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		switch exitErr.ExitCode() {
		case 126: // the password prompt was dismissed or refused
			return "ERR_UPDATE_ADMIN_REQUIRED", errors.New("administrator authentication was cancelled")
		case 127: // no polkit agent to ask, or not authorised
			return "ERR_UPDATE_ADMIN_REQUIRED", fmt.Errorf("could not ask for administrator authentication (is a polkit agent running?); %s", manual)
		}
	}
	return "ERR_UPDATE_INSTALL_FAILED", fmt.Errorf("pkexec install: %v: %s", err, strings.TrimSpace(string(out)))
}

// checkELF rejects a download that is not an executable (an HTML error page
// from a mirror, say).
func checkELF(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil || !bytes.Equal(magic, []byte("\x7fELF")) {
		return errors.New("the download is not a Linux executable")
	}
	return nil
}

// restartNativeBinary starts the updated binary once this process has exited
// (the single-instance lock would otherwise hand the new launch back to this
// one) and exits. The new one gets the environment and display options this
// one started with: --wayland, --x11 and --shm were taken out of os.Args, and
// the environment was changed by Wails and display_linux.go, but
// /proc/self/cmdline and /proc/self/environ still hold the originals.
func restartNativeBinary() error {
	target, err := runningBinary()
	if err != nil {
		return fmt.Errorf("failed to restart program: %w", err)
	}
	var args []string
	for _, arg := range procStrings("/proc/self/cmdline", os.Args)[1:] {
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "--wayland", "--x11", "--shm":
			args = append(args, arg)
		case "debug", "-debug", "--debug", "/debug":
			args = append(args, "--debug")
		}
	}
	const waitThenRun = `while kill -0 "$0" 2>/dev/null; do sleep 0.2; done; exec "$@"`
	cmd := exec.Command("sh", append([]string{"-c", waitThenRun, strconv.Itoa(os.Getpid()), target}, args...)...)
	cmd.Env = procStrings("/proc/self/environ", os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to restart program: %w", err)
	}
	os.Exit(0)
	return nil
}

// procStrings reads a NUL-separated /proc file, or returns fallback.
func procStrings(path string, fallback []string) []string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return fallback
	}
	var out []string
	for _, part := range bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0}) {
		out = append(out, string(part))
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
