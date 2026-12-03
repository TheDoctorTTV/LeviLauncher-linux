package gameruntime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/liteldev/LeviLauncher/internal/apppath"
	"github.com/liteldev/LeviLauncher/internal/fsx"
	"github.com/liteldev/LeviLauncher/internal/types"
)

// The managed runtime is GDK-Proton (github.com/Weather-OS/GDK-Proton), a
// Proton build with the Xbox GDK runtime pieces Minecraft for Windows needs.
// Its release tags are "release10-32"; assets "GDK-Proton10-32.tar.gz".
const (
	protonRepo       = "Weather-OS/GDK-Proton"
	protonAssetStem  = "GDK-Proton"
	defaultProtonTag = "release10-32"
)

var (
	protonReleasesURL = "https://api.github.com/repos/" + protonRepo + "/releases?per_page=20"
	protonHTTPClient  = &http.Client{Timeout: 15 * time.Second}
	defaultProton     = types.WineRuntimeRelease{
		Tag:         defaultProtonTag,
		Version:     "10-32",
		Name:        "GDK-Proton 10-32",
		AssetName:   "GDK-Proton10-32.tar.gz",
		DownloadURL: "https://github.com/" + protonRepo + "/releases/download/" + defaultProtonTag + "/GDK-Proton10-32.tar.gz",
		SHA256:      "1e80f4e714f877f42101d5775bd38ca0a15a38d304e24af1f15c6deec4ebac2d",
		SizeBytes:   524743374,
		IsLatest:    true,
	}
)

// managedWineRoot holds the managed Proton builds, one directory each.
func managedWineRoot() string { return filepath.Join(apppath.LocalDir(), "Runtimes", "Proton") }

// managedPrefix is the Wine prefix shared by every managed Proton build, so
// that switching versions keeps the game's data and sign-in.
func managedPrefix() string { return filepath.Join(apppath.LocalDir(), "Wine", "prefix") }

func isManagedProtonRoot(root string) bool {
	parent := filepath.Dir(filepath.Clean(root))
	return parent == filepath.Clean(managedWineRoot()) && isProtonRoot(root)
}

// normalizeProtonVersion maps "release10-32", "GDK-Proton10-32" and "10-32"
// to "10-32".
func normalizeProtonVersion(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimSuffix(v, ".tar.gz")
	for _, prefix := range []string{"release", protonAssetStem, "GE-Proton", "Proton-", "v"} {
		if len(v) >= len(prefix) && strings.EqualFold(v[:len(prefix)], prefix) {
			v = v[len(prefix):]
		}
	}
	v = strings.TrimLeft(v, "-_ ")
	if v == "" || v[0] < '0' || v[0] > '9' {
		return ""
	}
	return v
}

func compareProtonVersions(a, b string) int {
	split := func(v string) []int {
		var out []int
		for _, part := range strings.FieldsFunc(normalizeProtonVersion(v), func(r rune) bool { return r == '-' || r == '.' }) {
			n, _ := strconv.Atoi(part)
			out = append(out, n)
		}
		return out
	}
	pa, pb := split(a), split(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			if va < vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseProtonReleases(body []byte) ([]types.WineRuntimeRelease, error) {
	var raw []githubReleaseDTO
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	var releases []types.WineRuntimeRelease
	for _, item := range raw {
		if item.Draft || item.Prerelease {
			continue
		}
		for _, asset := range item.Assets {
			if !strings.HasPrefix(asset.Name, protonAssetStem) || !strings.HasSuffix(asset.Name, ".tar.gz") {
				continue
			}
			version := normalizeProtonVersion(asset.Name)
			if version == "" {
				continue
			}
			releases = append(releases, types.WineRuntimeRelease{
				Tag:         item.TagName,
				Version:     version,
				Name:        "GDK-Proton " + version,
				PublishedAt: item.PublishedAt,
				AssetName:   asset.Name,
				DownloadURL: asset.BrowserDownloadURL,
				SHA256:      parseGitHubAssetDigest(asset.Digest),
				SizeBytes:   asset.Size,
			})
			break
		}
	}
	sort.SliceStable(releases, func(i, j int) bool {
		return compareProtonVersions(releases[i].Version, releases[j].Version) > 0
	})
	if len(releases) > 0 {
		releases[0].IsLatest = true
	}
	return releases, nil
}

// ListMetalSharpReleases lists the managed runtime's releases. The name is
// shared with macOS, where the managed runtime is MetalSharp Wine; on Linux
// these are GDK-Proton releases. Offline, the pinned release is returned.
func ListMetalSharpReleases(ctx context.Context) ([]types.WineRuntimeRelease, error) {
	fallback := []types.WineRuntimeRelease{defaultProton}
	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, protonReleasesURL, nil)
	if err != nil {
		return fallback, nil
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "LeviLauncher")
	resp, err := protonHTTPClient.Do(req)
	if err != nil {
		return fallback, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallback, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fallback, nil
	}
	releases, err := parseProtonReleases(body)
	if err != nil || len(releases) == 0 {
		return fallback, nil
	}
	return releases, nil
}

func resolveProtonRelease(ctx context.Context, targetTag string) (types.WineRuntimeRelease, error) {
	want := normalizeProtonVersion(targetTag)
	if want == "" || want == defaultProton.Version {
		return defaultProton, nil
	}
	releases, err := ListMetalSharpReleases(ctx)
	if err != nil {
		return types.WineRuntimeRelease{}, err
	}
	for _, rel := range releases {
		if strings.EqualFold(rel.Tag, strings.TrimSpace(targetTag)) || rel.Version == want {
			if !isValidSHA256Hex(rel.SHA256) {
				// GitHub publishes a digest for every asset uploaded since
				// mid-2025; refuse anything that cannot be verified.
				return types.WineRuntimeRelease{}, errors.New("ERR_WINE_ASSET_CHECKSUM")
			}
			return rel, nil
		}
	}
	return types.WineRuntimeRelease{}, errors.New("ERR_WINE_RELEASE_NOT_FOUND")
}

func discoverManagedProtonRoots() []string {
	entries, err := os.ReadDir(managedWineRoot())
	if err != nil {
		return nil
	}
	var roots []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		root := filepath.Join(managedWineRoot(), entry.Name())
		if isProtonRoot(root) {
			roots = append(roots, root)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool {
		return compareProtonVersions(protonVersion(roots[i]), protonVersion(roots[j])) > 0
	})
	return roots
}

// ListInstalledMetalSharpVersions lists the managed Proton builds (see
// ListMetalSharpReleases for the name).
func ListInstalledMetalSharpVersions() ([]types.ManagedWineVersion, error) {
	current, err := LoadSettings()
	if err != nil {
		current = types.WineSettings{}
	}
	var versions []types.ManagedWineVersion
	for _, root := range discoverManagedProtonRoots() {
		version := normalizeProtonVersion(protonVersion(root))
		if version == "" {
			version = normalizeProtonVersion(filepath.Base(root))
		}
		versions = append(versions, types.ManagedWineVersion{
			Tag:       "release" + version,
			Version:   version,
			Path:      root,
			SizeBytes: directorySizeBytes(root),
			Active:    isSameManagedApp(current.App, root),
		})
	}
	return versions, nil
}

func managedProtonSettings(root string, previous types.WineSettings) types.WineSettings {
	s := types.WineSettings{Graphics: "auto", Sync: "auto"}
	if previous.App != "" && isManagedProtonRoot(previous.App) || previous.App == "" && previous.Executable == "" {
		// Keep the user's tuning when moving between managed builds.
		s = previous
	}
	s.App = root
	s.Executable = protonWine(root)
	s.Prefix = managedPrefix()
	s.Runtime = "proton"
	return s
}

func stopWineServerBestEffort(ctx context.Context, settings types.WineSettings) {
	if settings.Executable == "" || settings.Prefix == "" {
		return
	}
	p := Profile{App: settings.App, Wine: settings.Executable, Prefix: settings.Prefix, Graphics: "auto"}
	server := p.wineserver()
	if info, err := os.Stat(server); err != nil || !info.Mode().IsRegular() {
		return
	}
	killCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	kill := exec.CommandContext(killCtx, server, "-k")
	kill.Env = p.Environment()
	_ = kill.Run()
	waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
	defer waitCancel()
	wait := exec.CommandContext(waitCtx, server, "-w")
	wait.Env = p.Environment()
	_ = wait.Run()
}

func KillWineProcesses(ctx context.Context) error {
	p, err := Default()
	if err != nil {
		return err
	}
	server := p.wineserver()
	if info, err := os.Stat(server); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return ErrExecutableMissing
	}
	killCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(killCtx, server, "-k")
	cmd.Env = p.Environment()
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		msg := strings.ToLower(strings.TrimSpace(string(out)))
		if msg != "" && !strings.Contains(msg, "no wineserver") && !strings.Contains(msg, "no such file") {
			return fmt.Errorf("stop wineserver: %w: %s", runErr, strings.TrimSpace(string(out)))
		}
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
	defer waitCancel()
	wait := exec.CommandContext(waitCtx, server, "-w")
	wait.Env = p.Environment()
	_ = wait.Run()
	return nil
}

func InstallManagedWine(ctx context.Context, consent bool, progress func(types.WineInstallProgress), prepare func(context.Context, Profile) error) (types.WineSettings, error) {
	return InstallManagedWineVersion(ctx, consent, "", progress, prepare)
}

// InstallManagedWineVersion downloads (when needed) and selects a managed
// GDK-Proton build, then prepares the shared prefix with it.
func InstallManagedWineVersion(ctx context.Context, _ bool, targetTag string, progress func(types.WineInstallProgress), prepare func(context.Context, Profile) error) (types.WineSettings, error) {
	if progress == nil {
		progress = func(types.WineInstallProgress) {}
	}
	emit := func(stage, status string) { progress(types.WineInstallProgress{Stage: stage, Status: status}) }
	emit("rosetta", "skipped")
	if err := CheckManagedWineRequirements(ctx); err != nil {
		return types.WineSettings{}, err
	}
	lock, err := acquireManagedWineLock()
	if err != nil {
		return types.WineSettings{}, err
	}
	defer lock.Close()

	previous, err := LoadSettings()
	if err != nil {
		previous = types.WineSettings{}
	}
	installed := discoverManagedProtonRoots()
	target := ""
	if want := normalizeProtonVersion(targetTag); want != "" {
		for _, root := range installed {
			if normalizeProtonVersion(protonVersion(root)) == want || normalizeProtonVersion(filepath.Base(root)) == want {
				target = root
				break
			}
		}
	} else if len(installed) > 0 {
		target = installed[0]
		for _, root := range installed {
			if isSameManagedApp(previous.App, root) {
				target = root
				break
			}
		}
	}

	created := ""
	defer func() {
		if created != "" {
			_ = os.RemoveAll(created)
		}
	}()
	if target == "" {
		release, err := resolveProtonRelease(ctx, targetTag)
		if err != nil {
			return types.WineSettings{}, err
		}
		downloadSettings, err := LoadDownloadSettings()
		if err != nil {
			return types.WineSettings{}, err
		}
		archive := filepath.Join(apppath.CacheDir(), "Wine", release.AssetName)
		asset := runtimeAsset{stage: "runtime", name: release.AssetName, url: release.DownloadURL, sha: strings.ToLower(release.SHA256)}
		if err := downloadWineAsset(ctx, archive, asset, downloadSettings, progress); err != nil {
			return types.WineSettings{}, err
		}
		emit("extract", "working")
		root, err := extractProton(ctx, archive, managedWineRoot())
		if err != nil {
			return types.WineSettings{}, err
		}
		created = root
		target = root
		if err := patchProtonForMinecraft(target); err != nil {
			// The patches avoid known aborts; a newer build may not need them.
			log.Printf("gameruntime: GDK-Proton patch: %v", err)
		}
		_ = os.Remove(archive)
	} else {
		emit("runtime", "skipped")
		emit("extract", "skipped")
	}

	settings := managedProtonSettings(target, previous)
	switching := !isSameManagedApp(previous.App, target)
	if switching {
		stopWineServerBestEffort(ctx, previous)
	}
	emit("initialize", "working")
	if err := initializePrefix(ctx, settings, switching); err != nil {
		return types.WineSettings{}, err
	}
	p, err := profileFromSettings(settings)
	if err != nil {
		return types.WineSettings{}, err
	}
	if _, err := p.CheckVersion(ctx); err != nil {
		return types.WineSettings{}, err
	}
	if prepare != nil {
		emit("initialize", "dependencies")
		if err := prepare(ctx, p); err != nil {
			return types.WineSettings{}, err
		}
	}
	emit("select", "working")
	if err := SaveSettings(settings); err != nil {
		return types.WineSettings{}, err
	}
	created = ""
	if resolved, err := resolveSettings(settings); err == nil {
		settings = resolved
	}
	emit("select", "done")
	return settings, nil
}

// SwitchManagedWineVersion selects an installed managed build.
func SwitchManagedWineVersion(ctx context.Context, root string, prepare func(context.Context, Profile) error) (types.WineSettings, error) {
	if err := CheckManagedWineRequirements(ctx); err != nil {
		return types.WineSettings{}, err
	}
	root = filepath.Clean(root)
	if !isManagedProtonRoot(root) {
		return types.WineSettings{}, errors.New("ERR_WINE_VERSION_INVALID")
	}
	lock, err := acquireManagedWineLock()
	if err != nil {
		return types.WineSettings{}, err
	}
	defer lock.Close()
	previous, err := LoadSettings()
	if err != nil {
		previous = types.WineSettings{}
	}
	settings := managedProtonSettings(root, previous)
	switching := !isSameManagedApp(previous.App, root)
	if switching {
		stopWineServerBestEffort(ctx, previous)
	}
	if err := initializePrefix(ctx, settings, switching); err != nil {
		return types.WineSettings{}, err
	}
	p, err := profileFromSettings(settings)
	if err != nil {
		return types.WineSettings{}, err
	}
	if _, err := p.CheckVersion(ctx); err != nil {
		return types.WineSettings{}, err
	}
	if prepare != nil {
		if err := prepare(ctx, p); err != nil {
			return types.WineSettings{}, err
		}
	}
	if err := SaveSettings(settings); err != nil {
		return types.WineSettings{}, err
	}
	if resolved, err := resolveSettings(settings); err == nil {
		settings = resolved
	}
	return settings, nil
}

// RemoveManagedWineVersion deletes an inactive managed build; the shared
// prefix is kept.
func RemoveManagedWineVersion(root string) error {
	root = filepath.Clean(root)
	if !isManagedProtonRoot(root) {
		return errors.New("ERR_WINE_VERSION_INVALID")
	}
	lock, err := acquireManagedWineLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	current, err := readSettings(settingsPath())
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("ERR_WINE_LEGACY_SETTINGS: %w", err)
	}
	if resolved, err := resolveSettings(current); err == nil {
		current = resolved
	}
	if isSameManagedApp(current.App, root) {
		return errors.New("ERR_WINE_VERSION_IN_USE")
	}
	return os.RemoveAll(root)
}

// extractProton unpacks a Proton tarball into a new directory below base,
// named after the archive's top-level directory, and returns that directory.
// Every entry is created through an os.Root, so the archive cannot write
// outside it; symlinks must stay inside the build.
func extractProton(ctx context.Context, archive, base string) (string, error) {
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(base, ".extract-")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(staging)
		}
	}()
	root, err := os.OpenRoot(staging)
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return "", fmt.Errorf("extract Proton: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	top := ""
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("extract Proton: %w", err)
		}
		name := path.Clean(strings.TrimPrefix(header.Name, "./"))
		if name == "." || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return "", fmt.Errorf("extract Proton: unsafe path %q", header.Name)
		}
		first, _, _ := strings.Cut(name, "/")
		if top == "" {
			top = first
		} else if first != top {
			return "", errors.New("extract Proton: archive has more than one top-level directory")
		}
		mode := os.FileMode(header.Mode).Perm()
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return "", err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return "", err
			}
			out, err := root.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o200)
			if err != nil {
				return "", err
			}
			_, copyErr := io.Copy(out, reader)
			closeErr := out.Close()
			if copyErr != nil {
				return "", copyErr
			}
			if closeErr != nil {
				return "", closeErr
			}
		case tar.TypeSymlink:
			target := header.Linkname
			resolved := path.Clean(path.Join(path.Dir(name), target))
			if path.IsAbs(target) || resolved == ".." || strings.HasPrefix(resolved, "../") {
				return "", fmt.Errorf("extract Proton: symlink %q escapes the archive", header.Name)
			}
			if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return "", err
			}
			if err := root.Symlink(target, name); err != nil {
				return "", err
			}
		case tar.TypeLink:
			target := path.Clean(strings.TrimPrefix(header.Linkname, "./"))
			if path.IsAbs(target) || target == ".." || strings.HasPrefix(target, "../") {
				return "", fmt.Errorf("extract Proton: hard link %q escapes the archive", header.Name)
			}
			if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return "", err
			}
			if err := root.Link(target, name); err != nil {
				return "", err
			}
		default:
			// Device nodes and the like have no place in a Proton build.
		}
	}
	if top == "" {
		return "", errors.New("extract Proton: empty archive")
	}
	extracted := filepath.Join(staging, top)
	if !isProtonRoot(extracted) {
		return "", errors.New("extract Proton: the archive is not a Proton build")
	}
	destination := filepath.Join(base, top)
	if _, err := os.Stat(destination); err == nil {
		if err := os.RemoveAll(destination); err != nil {
			return "", err
		}
	}
	if err := os.Rename(extracted, destination); err != nil {
		return "", err
	}
	_ = os.RemoveAll(staging)
	ok = true
	return destination, nil
}

// initializePrefix creates or updates the prefix with wineboot.
func initializePrefix(ctx context.Context, settings types.WineSettings, forceRefresh bool) error {
	const ready = ".levilauncher-wineboot"
	if err := os.MkdirAll(settings.Prefix, 0o700); err != nil {
		return err
	}
	marker := filepath.Join(settings.Prefix, ready)
	if !forceRefresh {
		if _, err := os.Stat(marker); err == nil && winePrefixReady(settings.Prefix, true) {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	p := Profile{App: settings.App, Wine: settings.Executable, Prefix: settings.Prefix, Graphics: "auto"}
	boot := p.Command(ctx, "wineboot", "-u")
	boot.WaitDelay = 2 * time.Second
	if out, err := boot.CombinedOutput(); err != nil &&
		(ctx.Err() != nil || !errors.Is(err, exec.ErrWaitDelay) || boot.ProcessState == nil || !boot.ProcessState.Success()) {
		return fmt.Errorf("ERR_WINE_CONTAINER_INIT: %w: %s", err, bytes.TrimSpace(out))
	}
	server := exec.CommandContext(ctx, p.wineserver(), "-w")
	server.Env = p.Environment()
	if out, err := server.CombinedOutput(); err != nil {
		return fmt.Errorf("ERR_WINE_CONTAINER_INIT: %w: %s", err, bytes.TrimSpace(out))
	}
	if !winePrefixReady(p.Prefix, true) {
		return errors.New("ERR_WINE_CONTAINER_INIT: missing prefix files")
	}
	return fsx.WriteFileAtomic(marker, []byte("1\n"), 0o600)
}

// Legacy runtimes exist only on macOS.

func GetLegacyWineInfo() (types.LegacyWineInfo, error) { return types.LegacyWineInfo{}, nil }
func RemoveLegacyWineRuntime() error                   { return nil }
func IsLegacyManagedWine(types.WineSettings) bool      { return false }
