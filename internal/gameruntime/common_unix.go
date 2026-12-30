//go:build darwin || linux

package gameruntime

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	lipconfig "github.com/LiteLDev/lip/sdk/go/config"
	"github.com/liteldev/LeviLauncher/internal/apppath"
	"github.com/liteldev/LeviLauncher/internal/downloader"
	"github.com/liteldev/LeviLauncher/internal/fsx"
	"github.com/liteldev/LeviLauncher/internal/types"
	"github.com/liteldev/LeviLauncher/internal/utils"
)

// Shared by the macOS and Linux Wine backends.

var (
	ErrExecutableMissing   = errors.New("Wine executable is missing or is not executable")
	ErrPrefixUninitialized = errors.New("Wine prefix is not initialized (drive_c is missing)")
	ErrD3DMetalUnavailable = errors.New("D3DMetal is missing from the selected Wine runtime")
)

func settingsPath() string { return filepath.Join(apppath.ConfigDir(), "wine.json") }

func LoadSettings() (types.WineSettings, error) { return loadSettings(settingsPath()) }

func loadSettings(path string) (types.WineSettings, error) {
	s, err := readSettings(path)
	if err != nil && !os.IsNotExist(err) {
		return s, err
	}
	return resolveSettings(s)
}

func readSettings(path string) (types.WineSettings, error) {
	var s types.WineSettings
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("invalid Wine settings: %w", err)
	}
	return s, nil
}

func normalizeWinePath(home, path string) string {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(home, path[2:])
	}
	if path != "" {
		return filepath.Clean(path)
	}
	return ""
}

func SaveSettings(s types.WineSettings) error { return saveSettings(settingsPath(), s) }

func saveSettings(path string, s types.WineSettings) error {
	s, err := resolveSettings(s)
	if err != nil {
		return err
	}
	if _, err := profileFromSettings(s); err != nil {
		return err
	}
	s.Runtime = ""
	s.RuntimeVersion = ""
	s.D3DMetalVersions = nil
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(path, b, 0600)
}

// CheckSettings checks the selected paths and engine version without creating
// or modifying a prefix. It does not claim a game can render successfully.
func CheckSettings(ctx context.Context, s types.WineSettings) (string, error) {
	p, err := profileFromSettings(s)
	if err != nil {
		return "", err
	}
	return p.CheckVersion(ctx)
}

// CheckVersion probes the engine of a validated profile.
func (p Profile) CheckVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	output, err := p.Command(ctx, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("Wine version check failed: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

func Default() (Profile, error) {
	s, err := LoadSettings()
	if err != nil {
		return Profile{}, err
	}
	return profileFromSettings(s)
}

func (p Profile) WindowsPath(host string) (string, error) {
	absolute, err := filepath.Abs(host)
	if err != nil {
		return "", err
	}
	root := filepath.Join(p.Prefix, "drive_c")
	if relative, err := filepath.Rel(root, absolute); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return `C:\` + strings.ReplaceAll(relative, "/", `\`), nil
	}
	// Use only a verified drive mapping; do not assume every prefix exports Z:.
	mapped, err := filepath.EvalSymlinks(filepath.Join(p.Prefix, "dosdevices", "z:"))
	if err != nil || mapped != "/" {
		return "", errors.New("selected Wine prefix does not map the host root as Z:")
	}
	return `Z:` + strings.ReplaceAll(absolute, "/", `\`), nil
}

func Command(ctx context.Context, exe string, args ...string) (*exec.Cmd, error) {
	p, err := Default()
	if err != nil {
		return nil, err
	}
	return p.Command(ctx, exe, args...), nil
}

func HasSystemDLL(name string) bool {
	p, err := Default()
	if err != nil {
		return false
	}
	return p.HasSystemDLL(name)
}

func (p Profile) HasSystemDLL(name string) bool {
	info, err := os.Stat(filepath.Join(p.Prefix, "drive_c/windows/system32", name))
	return err == nil && info.Mode().IsRegular()
}

// GameLaunchOptions configures how a Windows game executable is started.
type GameLaunchOptions struct {
	WorkDir                  string
	LogPath                  string
	ExtraEnv                 map[string]string
	HasWineBridge            bool
	HasWineBridgeGPTK4RTXFix bool
}

// GameCommand builds a command for starting a Windows game executable.
// Wrapper- and LaunchServices-backed runtimes return detached=true because
// their launcher exits after handing off to the game process.
func (p Profile) GameCommand(ctx context.Context, exe string, args ...string) (cmd *exec.Cmd, detached bool, err error) {
	return p.GameCommandWithOptions(ctx, exe, GameLaunchOptions{}, args...)
}

func mergeEnv(base []string, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(extra))
	for _, entry := range base {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key != "" && !strings.HasPrefix(key, "BASH_FUNC_") {
			merged[key] = value
		}
	}
	for key, value := range extra {
		if key != "" {
			merged[key] = value
		}
	}
	return merged
}

func formatEnv(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

func sameRuntimePath(a, b string) bool {
	a, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	b, err = filepath.EvalSymlinks(b)
	return err == nil && a == b
}

var (
	ErrUnsupportedArch            = errors.New("ERR_WINE_UNSUPPORTED_ARCH")
	ErrUnsupportedOS              = errors.New("ERR_WINE_UNSUPPORTED_OS")
	ErrGraphicsBackendUnavailable = errors.New("ERR_WINE_GRAPHICS_BACKEND_UNAVAILABLE")
)

func wineShaderCacheRoot() string {
	return filepath.Join(apppath.CacheDir(), "Wine", "Shaders")
}

func GetWineShaderCacheInfo() (types.WineShaderCacheInfo, error) {
	root := wineShaderCacheRoot()
	info := types.WineShaderCacheInfo{Path: root}
	stat, err := os.Stat(root)
	if errors.Is(err, os.ErrNotExist) {
		return info, nil
	}
	if err != nil {
		return info, err
	}
	if !stat.IsDir() {
		return info, nil
	}
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if fi, err := entry.Info(); err == nil {
			info.SizeBytes += fi.Size()
			info.FileCount++
		}
		return nil
	})
	return info, nil
}

func ClearWineShaderCache() error {
	root := wineShaderCacheRoot()
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.RemoveAll(root)
}

type runtimeAsset struct {
	stage, name, url, sha string
}

type githubReleaseDTO struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		Digest             string `json:"digest"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func isValidSHA256Hex(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

func parseGitHubAssetDigest(digest string) string {
	digest = strings.TrimSpace(digest)
	if !strings.HasPrefix(strings.ToLower(digest), "sha256:") {
		return ""
	}
	sum := strings.ToLower(strings.TrimSpace(digest[len("sha256:"):]))
	if !isValidSHA256Hex(sum) {
		return ""
	}
	return sum
}

func parseSHA256Sums(content, filename string) string {
	target := strings.TrimSpace(filename)
	if target == "" {
		return ""
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if !isValidSHA256Hex(sum) {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == target {
			return sum
		}
	}
	return ""
}

func downloadSettingsPath() string { return filepath.Join(apppath.ConfigDir(), "wine-download.json") }

func LoadDownloadSettings() (types.WineDownloadSettings, error) {
	defaults := types.WineDownloadSettings{GithubProxy: defaultWineProxy}
	data, err := os.ReadFile(downloadSettingsPath())
	if os.IsNotExist(err) {
		defaults.Mirror = utils.IsMirrorEnabled()
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal(data, &defaults); err != nil {
		return defaults, err
	}
	return defaults, nil
}

func mainlandLocale(locale string) bool {
	return utils.IsMainlandChinaLocale(locale)
}

func SaveDownloadSettings(settings types.WineDownloadSettings) error {
	raw := strings.TrimRight(strings.TrimSpace(settings.GithubProxy), "/")
	if raw == "" {
		raw = defaultWineProxy
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("ERR_WINE_INVALID_GITHUB_PROXY")
	}
	if u.Path == "" {
		host := strings.ToLower(u.Hostname())
		for _, fullURLHost := range []string{"gh-proxy.org", "ghproxy.vip", "gh.bibk.top"} {
			if host == fullURLHost || strings.HasSuffix(host, "."+fullURLHost) {
				raw += "/https://github.com"
				break
			}
		}
	}
	settings.GithubProxy = raw
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(downloadSettingsPath(), data, 0600)
}

func directorySizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func isSameManagedApp(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	return sameRuntimePath(a, b)
}

func acquireManagedWineLock() (*os.File, error) {
	base := managedWineRoot()
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(base, ".install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("ERR_WINE_INSTALL_BUSY")
		}
		return nil, err
	}
	return lock, nil
}

func downloadWineAsset(ctx context.Context, dest string, asset runtimeAsset, settings types.WineDownloadSettings, progress func(types.WineInstallProgress)) error {
	update := func(status string, count, total int64) {
		progress(types.WineInstallProgress{Stage: asset.stage, Status: status, Downloaded: count, Total: total})
	}
	verify := func(path string) error {
		update("verifying", 0, 0)
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		digest := sha256.New()
		if _, err := io.Copy(digest, file); err != nil {
			return err
		}
		if fmt.Sprintf("%x", digest.Sum(nil)) != asset.sha {
			return errors.New("ERR_WINE_ASSET_CHECKSUM")
		}
		return nil
	}
	if _, err := os.Stat(dest); err == nil && verify(dest) == nil {
		return nil
	}
	download := func(source string) error {
		transfer, cancel := context.WithCancel(ctx)
		defer cancel()
		const idleTimeout = 60 * time.Second
		watchdog := time.AfterFunc(idleTimeout, cancel)
		defer watchdog.Stop()
		err := downloader.Download(transfer, source, dest, downloader.SyncOptions{
			Verify: verify,
			Progress: func(p downloader.DownloadProgress) {
				watchdog.Reset(idleTimeout)
				update("downloading", p.Downloaded, p.Total)
			},
		})
		if err != nil && transfer.Err() != nil && ctx.Err() == nil {
			return errors.New("ERR_WINE_DOWNLOAD_STALLED")
		}
		return err
	}
	update("downloading", 0, 0)
	if settings.Mirror {
		if parsed, err := url.Parse(asset.url); err == nil {
			if rewritten := lipconfig.Rewrite(settings.GithubProxy, parsed); rewritten != nil {
				if err := download(rewritten.String()); err == nil {
					return nil
				} else if ctx.Err() != nil || errors.Is(err, downloader.ErrBusy) {
					return err
				}
				update("fallback", 0, 0)
			}
		}
	}
	return download(asset.url)
}

const defaultWineProxy = "https://gh-proxy.org/https://github.com"

//go:embed compat/xgameruntime.dll
var xgameruntimeDLL []byte

//go:embed compat/mcwinrt.dll
var mcwinrtDLL []byte

//go:embed compat/winrt.reg
var winrtRegistry []byte

var minecraftSetupMu sync.Mutex

const gameInputServiceCommands = `reg.exe query "HKLM\System\CurrentControlSet\Services\GameInputRedistService" /v Start >nul 2>&1` +
	"\nif errorlevel 1 exit /b 0\n" +
	`reg.exe add "HKLM\System\CurrentControlSet\Services\GameInputRedistService" /v Start /t REG_DWORD /d 4 /f` +
	"\nif errorlevel 1 exit /b %errorlevel%\n" +
	"sc.exe stop GameInputRedistService >nul 2>&1\nexit /b 0"
