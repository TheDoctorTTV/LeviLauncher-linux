// Package gameruntime executes Windows game components in the selected Wine prefix.
//
// On Linux the launcher runs the GDK build through Wine. The managed runtime
// is a Proton build (GDK-Proton by default) whose own wine binary is invoked
// directly, with DXVK and vkd3d-proton copied into the prefix from the same
// build. A plain system Wine also works, using its built-in renderers.
package gameruntime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/liteldev/LeviLauncher/internal/types"
)

type Profile struct {
	App               string // Proton root (holds `proton` and `files/`), or "" for a plain Wine
	Wine              string
	Prefix            string
	Graphics          string // auto | wined3d
	D3DMetalVersion   string // unused on Linux
	EnableMetal4      bool   // unused on Linux
	Sync              string // auto | ntsync | fsync | esync | none
	ThreadQoS         string // unused on Linux
	DisableRosettaAVX bool   // unused on Linux
	LeftCommandIsCtrl bool   // unused on Linux
	RetinaMode        bool   // unused on Linux
	MetalHUD          bool   // Linux: DXVK/vkd3d-proton HUD
	VSync             string
	MaxFPS            int
	EnableMetalFX     bool
	MetalFXScale      string
	MetalFXSharpness  string
	MetalFXPanelLimit bool
	EnableRayTracing  bool
	EnableDLSS        bool
	DLSSQuality       string
	CompatDebugLog    bool
	NativeWayland     bool // Proton's winewayland.drv on a Wayland session (opt-in)
}

// usesNativeWayland reports whether the game runs on Wine's Wayland driver:
// only when the user turned it on, with a Proton build (which ships
// winewayland.drv), and on a Wayland session. Otherwise it stays on X11.
func (p Profile) usesNativeWayland(env map[string]string) bool {
	return p.NativeWayland && p.isProton() && env["WAYLAND_DISPLAY"] != ""
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isProton reports whether the profile runs a Proton build's own Wine.
func (p Profile) isProton() bool { return p.App != "" && isProtonRoot(p.App) }

// isProtonRoot recognises a Proton build: the `proton` entry script and its
// Wine under files/bin.
func isProtonRoot(root string) bool {
	if root == "" {
		return false
	}
	for _, name := range []string{"proton", "files/bin/wine"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func protonWine(root string) string { return filepath.Join(root, "files/bin/wine") }

// protonVersion reads the build name Proton keeps in its `version` file
// ("<timestamp> GDK-Proton10-32"), or the directory name.
func protonVersion(root string) string {
	if b, err := os.ReadFile(filepath.Join(root, "version")); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) > 0 {
			return fields[len(fields)-1]
		}
	}
	return filepath.Base(root)
}

func resolveSettings(s types.WineSettings) (types.WineSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return s, err
	}
	if s.App == "" && s.Executable == "" {
		s.App = os.Getenv("LEVI_WINE_APP")
		s.Executable = os.Getenv("LEVI_WINE_EXECUTABLE")
		if s.App == "" && s.Executable == "" {
			// Prefer the newest managed runtime; a plain Wine on PATH is the
			// fallback until one is installed.
			if installed := discoverManagedProtonRoots(); len(installed) > 0 {
				s.App = installed[0]
			}
		}
	}
	for _, field := range []*string{&s.App, &s.Executable, &s.Prefix} {
		*field = normalizeWinePath(home, *field)
	}
	s.Runtime, s.RuntimeVersion, s.D3DMetalVersions = "", "", nil
	if isProtonRoot(s.App) {
		s.Runtime = "proton"
		s.RuntimeVersion = protonVersion(s.App)
		if s.Executable == "" {
			s.Executable = protonWine(s.App)
		}
	}
	if s.Executable == "" {
		s.Executable, _ = linuxdesktop.LookPath("wine")
	}
	if s.Prefix == "" {
		s.Prefix = normalizeWinePath(home, os.Getenv("LEVI_WINEPREFIX"))
		if s.Prefix == "" {
			s.Prefix = managedPrefix()
		}
	}
	if s.Graphics == "" || s.Graphics == "d3dmetal" {
		s.Graphics = "auto"
	}
	if s.Sync == "" || s.Sync == "msync" {
		s.Sync = "auto"
	}
	if s.VSync == "" {
		s.VSync = "auto"
	}
	if s.D3DMetalVersion == "" {
		s.D3DMetalVersion = "auto"
	}
	if s.ThreadQoS == "" {
		s.ThreadQoS = "balanced"
	}
	if s.MetalFXScale == "" {
		s.MetalFXScale = "off"
	}
	if s.MetalFXSharpness == "" {
		s.MetalFXSharpness = "auto"
	}
	if s.DLSSQuality == "" {
		s.DLSSQuality = "performance"
	}
	return s, nil
}

func profileFromSettings(s types.WineSettings) (Profile, error) {
	s, err := resolveSettings(s)
	p := Profile{
		App:              s.App,
		Wine:             s.Executable,
		Prefix:           s.Prefix,
		Graphics:         s.Graphics,
		D3DMetalVersion:  s.D3DMetalVersion,
		Sync:             s.Sync,
		ThreadQoS:        s.ThreadQoS,
		MetalHUD:         s.MetalHUD,
		VSync:            s.VSync,
		MaxFPS:           s.MaxFPS,
		MetalFXScale:     s.MetalFXScale,
		MetalFXSharpness: s.MetalFXSharpness,
		EnableRayTracing: s.EnableRayTracing,
		EnableDLSS:       s.EnableDLSS,
		DLSSQuality:      s.DLSSQuality,
		CompatDebugLog:   s.CompatDebugLog,
		NativeWayland:    s.NativeWayland,
	}
	if err != nil {
		return p, err
	}
	if s.Executable == "" {
		return p, ErrExecutableMissing
	}
	for _, path := range []string{s.Executable, s.Prefix} {
		if !filepath.IsAbs(path) {
			return p, errors.New("Wine executable and prefix must be absolute paths")
		}
	}
	if s.App != "" {
		if !filepath.IsAbs(s.App) {
			return p, errors.New("Proton directory must be an absolute path")
		}
		if !isProtonRoot(s.App) {
			return p, errors.New("the selected directory is not a Proton build (missing proton or files/bin/wine)")
		}
		if !sameRuntimePath(s.Executable, protonWine(s.App)) {
			return p, errors.New("Wine executable does not belong to the selected Proton build; clear the Proton directory to use a custom executable")
		}
	}
	info, err := os.Stat(s.Executable)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return p, ErrExecutableMissing
	}
	if !winePrefixReady(s.Prefix, false) {
		return p, ErrPrefixUninitialized
	}
	if s.MaxFPS < 0 {
		return p, errors.New("Wine frame-rate limit cannot be negative")
	}
	switch s.Graphics {
	case "auto", "wined3d":
	default:
		return p, errors.New("unknown Wine graphics backend")
	}
	switch s.Sync {
	case "auto", "ntsync", "fsync", "esync", "none":
	default:
		return p, errors.New("unknown Wine synchronization mode")
	}
	switch s.VSync {
	case "auto", "on", "off":
	default:
		return p, errors.New("unknown Wine VSync mode")
	}
	return p, nil
}

// winePrefixReady reports whether prefix holds a Wine prefix. complete also
// requires the registry and system32 that a finished wineboot leaves.
func winePrefixReady(prefix string, complete bool) bool {
	names := []string{"drive_c"}
	if complete {
		names = []string{"system.reg", "user.reg", "drive_c/windows/system32"}
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(prefix, name)); err != nil {
			return false
		}
	}
	return true
}

func (p Profile) Environment() []string {
	values := linuxdesktop.EnvMap()
	for key := range values {
		if strings.HasPrefix(key, "WINE") || strings.HasPrefix(key, "DXVK_") || strings.HasPrefix(key, "VKD3D_") ||
			strings.HasPrefix(key, "PROTON_") || strings.HasPrefix(key, "STEAM_COMPAT_") {
			delete(values, key)
		}
	}
	values["WINEPREFIX"] = p.Prefix
	// Wine's own logging is off, except with --debug: then its errors (such as
	// "Library X (which is needed by Y) not found"), module warnings and every
	// DLL load go to the instance's wine-launch.log. fixme lines stay off; they
	// are many and rarely matter.
	values["WINEDEBUG"] = "-all"
	if DebugLogging() {
		values["WINEDEBUG"] = "fixme-all,warn+module,+loaddll"
	}
	overrides := []string{"mscoree,mshtml=", "winemenubuilder.exe=d"}
	if p.isProton() {
		files := filepath.Join(p.App, "files")
		var libs []string
		for _, dir := range []string{"lib/x86_64-linux-gnu", "lib64", "lib"} {
			if info, err := os.Stat(filepath.Join(files, dir)); err == nil && info.IsDir() {
				libs = append(libs, filepath.Join(files, dir))
			}
		}
		if host := values["LD_LIBRARY_PATH"]; host != "" {
			libs = append(libs, host)
		}
		if len(libs) > 0 {
			values["LD_LIBRARY_PATH"] = strings.Join(libs, ":")
		}
		values["WINESERVER"] = filepath.Join(files, "bin/wineserver")
		values["WINELOADER"] = p.Wine
		// Proton's own launch script puts lib/vkd3d before lib/wine on the
		// builtin DLL path (Wine adds the x86_64-windows / i386-windows
		// subfolders). Without it, wined3d cannot find libvkd3d-1.dll and
		// libvkd3d-shader-1.dll, so d3dcompiler_47 fails to load, and with it
		// any mod that imports d3dcompiler_47 (such as arke).
		var dllPath []string
		for _, dir := range []string{"lib/vkd3d", "lib/wine"} {
			if info, err := os.Stat(filepath.Join(files, dir)); err == nil && info.IsDir() {
				dllPath = append(dllPath, filepath.Join(files, dir))
			}
		}
		if len(dllPath) > 0 {
			values["WINEDLLPATH"] = strings.Join(dllPath, ":")
		}
		if p.Graphics != "wined3d" {
			// DXVK and vkd3d-proton are copied into the prefix by PrepareMinecraft.
			overrides = append(overrides, "d3d11,d3d10core,dxgi,d3d12,d3d12core=n")
		}
	}
	if p.Graphics == "wined3d" {
		overrides = append(overrides, "d3d11,d3d10core,dxgi,d3d12,d3d12core=b")
	}
	if p.usesNativeWayland(values) {
		// As Proton's own script does with PROTON_ENABLE_WAYLAND: Wine's
		// Wayland driver instead of X11, so the game is not scaled through
		// XWayland. Opt-in, like Proton: Wayland gives no window positioning.
		overrides = append(overrides, "winex11.drv=d", "winewayland.drv=b")
		setDefault := func(key, value string) {
			if _, ok := values[key]; !ok {
				values[key] = value
			}
		}
		setDefault("WINE_WAYLAND_HACKS", "1")
		setDefault("WAYLANDDRV_NO_IME", "1") // IME support is broken on some compositors
		if locale := filepath.Join(p.App, "files/share/X11/locale"); isDir(locale) {
			setDefault("XLOCALEDIR", locale) // libxkbcommon's compose tables
		}
	}
	// The launcher's compatibility shim replaces any built-in XGameRuntime
	// (GDK-Proton ships one) so that sign-in and the Store behave as on macOS.
	overrides = append(overrides, "xgameruntime=n,b")
	values["WINEDLLOVERRIDES"] = strings.Join(overrides, ";")
	switch p.Sync {
	case "auto", "ntsync", "":
		// Proton enables ntsync itself when /dev/ntsync exists, and falls
		// back to fsync, then esync.
		values["WINEFSYNC"], values["WINEESYNC"] = "1", "1"
	case "fsync":
		values["WINEFSYNC"], values["WINEESYNC"] = "1", "0"
		values["WINE_DISABLE_FAST_SYNC"] = "1"
	case "esync":
		values["WINEFSYNC"], values["WINEESYNC"] = "0", "1"
		values["WINE_DISABLE_FAST_SYNC"] = "1"
	case "none":
		values["WINEFSYNC"], values["WINEESYNC"] = "0", "0"
		values["WINE_DISABLE_FAST_SYNC"] = "1"
	}
	cache := wineShaderCacheRoot()
	values["DXVK_STATE_CACHE_PATH"] = cache
	values["VKD3D_SHADER_CACHE_PATH"] = cache
	values["__GL_SHADER_DISK_CACHE_PATH"] = cache
	values["MESA_SHADER_CACHE_DIR"] = cache
	if p.MaxFPS > 0 {
		fps := strconv.Itoa(p.MaxFPS)
		values["DXVK_FRAME_RATE"] = fps
		values["VKD3D_FRAME_RATE"] = fps
	}
	if p.EnableRayTracing {
		values["VKD3D_CONFIG"] = "dxr"
	}
	if p.EnableDLSS {
		values["DXVK_ENABLE_NVAPI"] = "1"
		values["PROTON_ENABLE_NGX_UPDATER"] = "1"
	}
	if p.MetalHUD {
		values["DXVK_HUD"] = "fps,frametimes,gpuload"
	}
	if p.CompatDebugLog {
		values["DXVK_LOG_LEVEL"] = "info"
		values["VKD3D_DEBUG"] = "warn"
		values["XGR_TRACE"] = "1"
		values["MCWINRT_TRACE"] = "1"
	} else {
		values["DXVK_LOG_LEVEL"] = "none"
		values["VKD3D_DEBUG"] = "none"
		delete(values, "XGR_TRACE")
		delete(values, "MCWINRT_TRACE")
	}
	values["XGR_MODS"] = "0"
	for _, key := range []string{"MICROSOFT_WINDOWSAPPRUNTIME_BOOTSTRAP_INITIALIZE_SHOWUI", "MICROSOFT_WINDOWSAPPRUNTIME_BOOTSTRAP_INITIALIZE_FAILFAST", "MICROSOFT_WINDOWSAPPRUNTIME_DEPLOYMENT_INITIALIZE_ONERRORSHOWUI"} {
		values[key] = "0"
	}
	if _, ok := values["NO_PROXY"]; !ok {
		values["NO_PROXY"] = "localhost,127.0.0.1,::1"
	}
	return formatEnv(values)
}

func (p Profile) Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.Wine, append([]string{exe}, args...)...)
	cmd.Env = p.Environment()
	return cmd
}

func (p Profile) wineserver() string {
	if p.isProton() {
		return filepath.Join(p.App, "files/bin/wineserver")
	}
	return filepath.Join(filepath.Dir(p.Wine), "wineserver")
}

// isSikarugirWrapper exists for the shared hook runner; Sikarugir is macOS-only.
func (p Profile) isSikarugirWrapper() (string, bool) { return "", false }

// GameCommandWithOptions builds a command that starts a Windows game
// executable in the prefix. The command is never detached on Linux.
func (p Profile) GameCommandWithOptions(ctx context.Context, exe string, opts GameLaunchOptions, args ...string) (*exec.Cmd, bool, error) {
	guest, err := p.WindowsPath(exe)
	if err != nil {
		return nil, false, err
	}
	merged := mergeEnv(p.Environment(), opts.ExtraEnv)
	if opts.WorkDir != "" {
		if guestDir, err := p.WindowsPath(opts.WorkDir); err == nil {
			merged["LEVI_WINE_WORKDIR"] = guestDir
		}
	}
	cmd := exec.CommandContext(ctx, p.Wine, append([]string{guest}, args...)...)
	cmd.Env = formatEnv(merged)
	if opts.WorkDir != "" {
		cmd.Dir = opts.WorkDir
	}
	return cmd, false, nil
}

// The renderer options below are macOS concepts (D3DMetal, MetalFX). Linux
// reports DXVK/vkd3d-proton so that shared code and the UI stay consistent.

func (p Profile) GraphicsBackend() string { return p.EffectiveGraphics() }

func (p Profile) EffectiveGraphics() string {
	if p.Graphics == "wined3d" {
		return "wined3d"
	}
	if p.isProton() {
		return "vkd3d"
	}
	return "wined3d"
}

func (p Profile) EffectiveRayTracing() bool {
	return p.EnableRayTracing && p.EffectiveGraphics() == "vkd3d"
}
func (p Profile) EffectiveDLSS() bool { return p.EnableDLSS && p.EffectiveGraphics() == "vkd3d" }
func (p Profile) SpatialMetalFXFactor() string {
	return ""
}

func (p Profile) PrepareGameDirectory(string) error            { return nil }
func (p Profile) ApplyMacDriverSettings(context.Context) error { return nil }
func (p Profile) BundledVCRuntimeDir() string                  { return "" }

// GameInputServiceWorkaround keeps GameInput's libraries but stops its
// redistributable service from starting, as on macOS: Wine cannot run it.
func (p Profile) GameInputServiceWorkaround() string { return gameInputServiceCommands }

func CheckManagedWineRequirements(context.Context) error {
	if runtime.GOARCH != "amd64" {
		return ErrUnsupportedArch
	}
	return nil
}

// NeedsRosetta is a macOS concept.
func NeedsRosetta(context.Context) bool { return false }
