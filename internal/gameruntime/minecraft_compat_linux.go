package gameruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/liteldev/LeviLauncher/internal/fsx"
)

// compatSetupVersion changes whenever PrepareMinecraft registers something new.
const compatSetupVersion = "linux-1"

// protonGraphicsDLLs are copied from a Proton build into system32 so that
// Direct3D 11/12 run on Vulkan, as the `proton` script itself does.
var protonGraphicsDLLs = []struct{ dir, name string }{
	{"dxvk", "d3d11.dll"}, {"dxvk", "d3d10core.dll"}, {"dxvk", "dxgi.dll"},
	{"vkd3d-proton", "d3d12.dll"}, {"vkd3d-proton", "d3d12core.dll"},
}

var protonNvapiDLLs = []string{"nvapi64.dll", "nvofapi64.dll"}

// protonVkd3dLibs are the upstream vkd3d libraries that Wine's own wined3d
// (and through it d3dcompiler_47) imports. Proton's template prefix
// (share/default_pfx) has them in system32, but the launcher builds its prefix
// with wineboot, which does not copy them; without them any DLL that imports
// d3dcompiler_47, such as the arke shader mod, fails with "module not found".
var protonVkd3dLibs = []string{"libvkd3d-1.dll", "libvkd3d-shader-1.dll"}

// PrepareMinecraft installs and updates the launcher's compatibility shims
// and, with a Proton build, its Vulkan renderers. Third-party replacements of
// the shims already present in the prefix are preserved.
func (p Profile) PrepareMinecraft(ctx context.Context) error {
	minecraftSetupMu.Lock()
	defer minecraftSetupMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	system := filepath.Join(p.Prefix, "drive_c/windows/system32")
	added := false
	for _, component := range []struct {
		name string
		data []byte
	}{
		{"xgameruntime.dll", xgameruntimeDLL},
		{"mcwinrt.dll", mcwinrtDLL},
	} {
		changed, err := writeIfOwned(filepath.Join(system, component.name), component.data)
		if err != nil {
			return err
		}
		added = added || changed
	}
	if p.isProton() {
		if err := p.installProtonDLLs(system); err != nil {
			return err
		}
	}

	marker := filepath.Join(p.Prefix, ".levilauncher-minecraft-compat")
	setupVersion := compatSetupVersion + "\n" + p.App
	if current, err := os.ReadFile(marker); err == nil && !added && string(current) == setupVersion {
		return nil
	}
	temp, err := os.MkdirTemp("", "levi-winrt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	registry := filepath.Join(temp, "winrt.reg")
	if err := os.WriteFile(registry, winrtRegistry, 0o600); err != nil {
		return err
	}
	win, err := p.WindowsPath(registry)
	if err != nil {
		return err
	}
	if strings.ContainsAny(win, "\"\r\n") {
		return fmt.Errorf("invalid WinRT registry file path")
	}
	command := `reg.exe import "` + strings.ReplaceAll(win, "%", "%%") + `"` +
		"\nif errorlevel 1 exit /b %errorlevel%\n" + gameInputServiceCommands
	var output bytes.Buffer
	if err := p.RunHook(ctx, temp, command, &output); err != nil {
		return fmt.Errorf("register Wine compatibility components: %w: %s", err, strings.TrimSpace(output.String()))
	}
	return fsx.WriteFileAtomic(marker, []byte(setupVersion), 0o600)
}

// ownedMarker records the SHA-256 of a file the launcher wrote, so that a
// later update can tell its own copy from a third-party replacement.
func ownedMarker(target string) string {
	return filepath.Join(filepath.Dir(target), ".levilauncher-"+strings.ToLower(filepath.Base(target))+".sha256")
}

// writeIfOwned writes data to target unless the file there was put by
// someone else. Wine's own placeholder DLLs count as replaceable.
func writeIfOwned(target string, data []byte) (bool, error) {
	current, err := os.ReadFile(target)
	switch {
	case err == nil:
		if bytes.Equal(current, data) {
			return false, nil
		}
		owned, _ := os.ReadFile(ownedMarker(target))
		sum := fmt.Sprintf("%x", sha256.Sum256(current))
		if strings.TrimSpace(string(owned)) != sum && !isWinePlaceholderDLL(current) {
			return false, nil
		}
	case !os.IsNotExist(err):
		return false, err
	}
	if err := fsx.WriteFileAtomic(target, data, 0o644); err != nil {
		return false, err
	}
	return true, fsx.WriteFileAtomic(ownedMarker(target), []byte(fmt.Sprintf("%x\n", sha256.Sum256(data))), 0o644)
}

// isWinePlaceholderDLL recognises the stub DLLs wineboot puts in system32.
func isWinePlaceholderDLL(data []byte) bool {
	return len(data) >= 80 && string(data[64:80]) == "Wine placeholder" || len(data) >= 80 && string(data[64:80]) == "Wine builtin DLL"
}

func (p Profile) installProtonDLLs(system string) error {
	windows := filepath.Join(p.App, "files/lib/wine")
	copyDLL := func(source, name string) error {
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		_, err = writeIfOwned(filepath.Join(system, name), data)
		return err
	}
	for _, dll := range protonGraphicsDLLs {
		source := filepath.Join(windows, dll.dir, "x86_64-windows", dll.name)
		if _, err := os.Stat(source); err != nil {
			// Older layouts kept them in lib64.
			source = filepath.Join(p.App, "files/lib64/wine", dll.dir, dll.name)
		}
		if err := copyDLL(source, dll.name); err != nil {
			return fmt.Errorf("install %s from Proton: %w", dll.name, err)
		}
	}
	for _, name := range protonVkd3dLibs {
		source := filepath.Join(p.App, "files/lib/vkd3d/x86_64-windows", name)
		if _, err := os.Stat(source); err != nil {
			continue // Builds without a separate vkd3d folder link it into wined3d.
		}
		if err := copyDLL(source, name); err != nil {
			return fmt.Errorf("install %s from Proton: %w", name, err)
		}
	}
	if p.EnableDLSS {
		for _, name := range protonNvapiDLLs {
			source := filepath.Join(windows, "nvapi/x86_64-windows", name)
			if _, err := os.Stat(source); err != nil {
				continue // AMD and Intel builds of the driver stack do without.
			}
			if err := copyDLL(source, name); err != nil {
				return err
			}
		}
	}
	return nil
}
