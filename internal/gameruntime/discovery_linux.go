package gameruntime

import (
	"context"
	"os"
	"path/filepath"
	"sort"

	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/liteldev/LeviLauncher/internal/types"
)

// Scan lists the Wine runtimes found on this machine without running them:
// the managed Proton builds, Proton builds installed for Steam (custom
// compatibility tools and Valve's own), and Wine on PATH.
func Scan(ctx context.Context) ([]types.WineInstallation, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	current, err := LoadSettings()
	if err != nil {
		return nil, err
	}
	var result []types.WineInstallation
	seen := map[string]bool{}
	add := func(name string, s types.WineSettings) {
		info, err := os.Stat(s.Executable)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
			return
		}
		real, err := filepath.EvalSymlinks(s.Executable)
		if err != nil {
			return
		}
		key := real + "\x00" + s.Prefix
		if seen[key] {
			return
		}
		seen[key] = true
		if s.Graphics == "" {
			s.Graphics = "auto"
		}
		if s.Sync == "" {
			s.Sync = "auto"
		}
		if isProtonRoot(s.App) {
			s.Runtime = "proton"
			s.RuntimeVersion = protonVersion(s.App)
		}
		status := "ready"
		if !winePrefixReady(s.Prefix, false) {
			status = "needs_prefix"
		}
		result = append(result, types.WineInstallation{Name: name, Settings: s, Status: status})
	}
	addProton := func(root string) {
		if !isProtonRoot(root) {
			return
		}
		s := types.WineSettings{App: root, Executable: protonWine(root), Prefix: managedPrefix()}
		if isSameManagedApp(current.App, root) {
			s = current
		}
		add(protonVersion(root), s)
	}

	if current.Executable != "" {
		name := "Wine"
		if isProtonRoot(current.App) {
			name = protonVersion(current.App)
		}
		add(name, current)
	}
	for _, root := range discoverManagedProtonRoots() {
		addProton(root)
	}
	for _, steam := range steamRoots(home) {
		for _, parent := range []string{filepath.Join(steam, "compatibilitytools.d"), filepath.Join(steam, "steamapps/common")} {
			entries, _ := os.ReadDir(parent)
			for _, entry := range entries {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
					addProton(filepath.Join(parent, entry.Name()))
				}
			}
		}
	}
	prefix := current.Prefix
	if !winePrefixReady(prefix, false) {
		prefix = filepath.Join(home, ".wine")
	}
	for _, dir := range append(filepath.SplitList(linuxdesktop.EnvMap()["PATH"]), "/usr/bin", "/usr/local/bin", filepath.Join(home, ".local/bin")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, name := range []string{"wine", "wine64"} {
			add("Wine · "+dir, types.WineSettings{Executable: filepath.Join(dir, name), Prefix: prefix})
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Status != result[j].Status {
			return result[i].Status == "ready"
		}
		return false
	})
	return result, nil
}

// steamRoots returns the Steam installations of the usual native and Flatpak
// layouts that exist, without duplicates.
func steamRoots(home string) []string {
	var roots []string
	seen := map[string]bool{}
	for _, candidate := range []string{
		filepath.Join(home, ".steam/root"),
		filepath.Join(home, ".steam/steam"),
		filepath.Join(home, ".local/share/Steam"),
		filepath.Join(home, ".var/app/com.valvesoftware.Steam/data/Steam"),
	} {
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil || seen[real] {
			continue
		}
		if info, err := os.Stat(real); err == nil && info.IsDir() {
			seen[real] = true
			roots = append(roots, real)
		}
	}
	return roots
}
