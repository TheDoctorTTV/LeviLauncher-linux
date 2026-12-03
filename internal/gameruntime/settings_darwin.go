//go:build darwin

package gameruntime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/liteldev/LeviLauncher/internal/types"
)

func resolveSettings(s types.WineSettings) (types.WineSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return s, err
	}
	if s.App == "" && s.Executable == "" {
		s.App = os.Getenv("LEVI_WINE_APP")
		s.Executable = os.Getenv("LEVI_WINE_EXECUTABLE")
		if s.App == "" && s.Executable == "" {
			// The managed installer selects MetalSharp after Wine and its
			// dependencies are ready. A staged bundle alone is not a selection.
			s.App = filepath.Join(home, "Applications", "Minecraft Wine", "Minecraft Wine.app")
		}
	}

	for _, field := range []*string{&s.App, &s.Executable, &s.Prefix} {
		*field = normalizeWinePath(home, *field)
	}
	metalSharp := metalSharpForSettings(s)
	s.Runtime = ""
	s.RuntimeVersion = ""
	s.D3DMetalVersions = nil
	if metalSharp.app != "" {
		s.Runtime = "metalsharp"
		s.RuntimeVersion = metalSharp.version()
		s.D3DMetalVersions = metalSharp.availableD3DMetalVersions()
	}
	if s.App == "" && metalSharp.app != "" {
		s.App = metalSharp.app
		s.Executable = appWineExecutable(s.App)
	}
	if s.Executable == "" {
		if s.App != "" {
			s.Executable = appWineExecutable(s.App)
		} else {
			s.Executable, _ = exec.LookPath("wine")
		}
	}
	if s.Prefix == "" {
		s.Prefix = os.Getenv("LEVI_WINEPREFIX")
		if s.Prefix != "" {
			s.Prefix = normalizeWinePath(home, s.Prefix)
		}
		if s.Prefix == "" && metalSharp.app != "" {
			s.Prefix = metalSharpPrefix(metalSharp.app)
		}
		if s.Prefix == "" && s.App != "" {
			s.Prefix = filepath.Join(s.App, "Contents/SharedSupport/prefix")
		}
		if s.Prefix == "" {
			s.Prefix = filepath.Join(home, ".wine")
		}
	}
	if s.Graphics == "" {
		s.Graphics = "auto"
	}
	if s.D3DMetalVersion == "" {
		s.D3DMetalVersion = "auto"
	}
	if s.Sync == "" {
		s.Sync = "auto"
	}
	if s.ThreadQoS == "" {
		s.ThreadQoS = "balanced"
	}
	if s.VSync == "" {
		s.VSync = "auto"
	}
	if s.MetalFXScale == "" {
		if s.EnableMetalFX {
			if s.RetinaMode {
				s.MetalFXScale = "performance"
			} else {
				s.MetalFXScale = "balanced"
			}
		} else {
			s.MetalFXScale = "off"
		}
	}
	s.EnableMetalFX = s.MetalFXScale != "off"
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
		App:               s.App,
		Wine:              s.Executable,
		Prefix:            s.Prefix,
		Graphics:          s.Graphics,
		D3DMetalVersion:   s.D3DMetalVersion,
		EnableMetal4:      s.EnableMetal4,
		Sync:              s.Sync,
		ThreadQoS:         s.ThreadQoS,
		DisableRosettaAVX: s.DisableRosettaAVX,
		LeftCommandIsCtrl: s.LeftCommandIsCtrl,
		RetinaMode:        s.RetinaMode,
		MetalHUD:          s.MetalHUD,
		VSync:             s.VSync,
		MaxFPS:            s.MaxFPS,
		EnableMetalFX:     s.EnableMetalFX,
		MetalFXScale:      s.MetalFXScale,
		MetalFXSharpness:  s.MetalFXSharpness,
		MetalFXPanelLimit: s.MetalFXPanelLimit,
		EnableRayTracing:  s.EnableRayTracing,
		EnableDLSS:        s.EnableDLSS,
		DLSSQuality:       s.DLSSQuality,
		CompatDebugLog:    s.CompatDebugLog,
		metalSharp:        metalSharpForSettings(s),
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
			return p, errors.New("Wine app bundle must be an absolute path")
		}
		if expected := appWineExecutable(s.App); s.Executable != expected && (p.metalSharp.app == "" || !sameRuntimePath(s.Executable, expected)) {
			return p, errors.New("Wine executable does not belong to the selected app; clear the app path to use a custom executable")
		}
	}
	info, err := os.Stat(s.Executable)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return p, ErrExecutableMissing
	}
	if !winePrefixReady(s.Prefix, p.metalSharp.app != "") {
		return p, ErrPrefixUninitialized
	}
	if p.crossOverRoot() != "" {
		if _, err := os.Stat(filepath.Join(s.Prefix, "cxbottle.conf")); err != nil {
			return p, errors.New("select a CrossOver bottle directory")
		}
	}
	if s.MaxFPS < 0 {
		return p, errors.New("Wine frame-rate limit cannot be negative")
	}
	if p.metalSharp.app != "" {
		if err := p.metalSharp.validate(p); err != nil {
			return p, err
		}
	} else {
		switch s.Graphics {
		case "auto", "wined3d":
		case "d3dmetal":
			if root := p.crossOverRoot(); root != "" {
				if _, err := os.Stat(filepath.Join(root, "lib64/apple_gptk")); err != nil {
					return p, ErrD3DMetalUnavailable
				}
				break
			}
			if s.App == "" {
				return p, ErrD3DMetalUnavailable
			}
			if _, err := os.Stat(filepath.Join(s.App, "Contents/SharedSupport/renderer/d3dmetal/wine")); err != nil {
				return p, ErrD3DMetalUnavailable
			}
		default:
			return p, errors.New("unknown Wine graphics backend")
		}
	}
	switch s.Sync {
	case "auto", "msync", "esync", "none":
	default:
		return p, errors.New("unknown Wine synchronization mode")
	}
	switch s.D3DMetalVersion {
	case "auto", "gptk4", "gptk3":
	default:
		return p, errors.New("unknown D3DMetal version")
	}
	switch s.ThreadQoS {
	case "default", "balanced", "aggressive":
	default:
		return p, errors.New("unknown Wine thread QoS mode")
	}
	switch s.VSync {
	case "auto", "on", "off":
	default:
		return p, errors.New("unknown Wine VSync mode")
	}
	switch s.MetalFXScale {
	case "off", "quality", "balanced", "performance", "ultra_performance", "extreme", "max":
	default:
		return p, errors.New("unknown MetalFX upscaling mode")
	}
	switch s.MetalFXSharpness {
	case "", "auto", "0", "10", "15", "25", "35":
	default:
		return p, errors.New("unknown MetalFX sharpening level")
	}
	switch s.DLSSQuality {
	case "", "auto", "ultra_performance", "performance", "balanced", "quality", "dlaa":
	default:
		return p, errors.New("unknown DLSS quality mode")
	}
	return p, nil
}

func winePrefixReady(prefix string, metalSharp bool) bool {
	if metalSharp {
		return initializedMetalSharpPrefix(prefix)
	}
	info, err := os.Stat(filepath.Join(prefix, "drive_c"))
	return err == nil && info.IsDir()
}
