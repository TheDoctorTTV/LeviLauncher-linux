package apppath

import (
	"os"
	"path/filepath"
	"strings"
)

// APPDATA and LOCALAPPDATA override the folders, as on Windows, for tests
// and portable setups. Without them the launcher follows the XDG Base
// Directory specification: config in $XDG_CONFIG_HOME/LeviLauncher, data
// (instances, Wine prefix, accounts) in $XDG_DATA_HOME/LeviLauncher, caches in
// $XDG_CACHE_HOME/LeviLauncher and logs in $XDG_STATE_HOME/LeviLauncher.

func homeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

// xdgDir returns the absolute path in the XDG variable env, or ~/<fallback>.
// The specification says relative values are invalid and must be ignored.
func xdgDir(env, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(env)); v != "" && filepath.IsAbs(v) {
		return v
	}
	return filepath.Join(homeDir(), fallback)
}

func roamingAppData() string {
	if v := strings.TrimSpace(os.Getenv("APPDATA")); v != "" {
		return v
	}
	return xdgDir("XDG_CONFIG_HOME", ".config")
}

// localOverride is LOCALAPPDATA when set. The launcher then keeps its logs
// and caches inside it as well, so that an override never writes elsewhere.
func localOverride() string { return strings.TrimSpace(os.Getenv("LOCALAPPDATA")) }

func localAppData() string {
	if v := localOverride(); v != "" {
		return v
	}
	return xdgDir("XDG_DATA_HOME", ".local/share")
}

func logsDir() string {
	if localOverride() != "" {
		return filepath.Join(LocalDir(), LogsDirName)
	}
	return filepath.Join(xdgDir("XDG_STATE_HOME", ".local/state"), AppDirName, LogsDirName)
}

func cacheDir() string {
	if localOverride() != "" {
		return filepath.Join(LocalDir(), CacheDirName)
	}
	return filepath.Join(xdgDir("XDG_CACHE_HOME", ".cache"), AppDirName)
}

// fixedDirs leaves out WebView2Dir: WebKitGTK keeps its data under
// $XDG_DATA_HOME/<program name> itself.
func fixedDirs() []string {
	return []string{ConfigDir(), LocalDir(), LogsDir(), AccountsDir(), BaseRoot()}
}
