//go:build linux

package linuxdesktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

// The native binary's desktop integration: the desktop entry and icon that an
// AppImage integration tool installs for the AppImage.
//
// On Wayland the window's own icon (gtk_window_set_icon) is ignored: the
// compositor matches the window's app id (the GTK program name) to a desktop
// entry of the same name and shows that entry's Icon. A bare binary has
// neither, so the taskbar shows a generic icon and the menu has no entry.
const (
	managedKey = "X-LeviLauncher-Managed"
	execKey    = "X-LeviLauncher-Exec"
	iconKey    = "X-LeviLauncher-Icon" // the embedded icon's hash

	// LEVI_NO_DESKTOP_ENTRY=1 turns the integration off.
	optOutEnv = "LEVI_NO_DESKTOP_ENTRY"
)

// iconSizes are the hicolor sizes written, each from the embedded icon by
// halving (the icon is 1024×1024).
var iconSizes = []int{512, 256, 128}

// InstallDesktopEntry writes ~/.local/share/applications/<appID>.desktop and
// the icon <appID> into the hicolor theme, for the binary that is running.
//
// It does nothing in an AppImage, as root, or with LEVI_NO_DESKTOP_ENTRY set.
// An entry of that name it did not write is the user's and is left alone. An
// entry it wrote for another copy of the launcher that still exists is left
// too, so a test build run from a source tree does not take over the menu
// entry of the installed one; it is rewritten when that copy is gone.
func InstallDesktopEntry(appID, name, comment string, iconPNG []byte) error {
	if InAppImage() || os.Geteuid() == 0 || os.Getenv(optOutEnv) != "" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	data, err := dataHome()
	if err != nil {
		return err
	}

	sum := sha256.Sum256(iconPNG)
	iconHash := hex.EncodeToString(sum[:8])

	entryPath := filepath.Join(data, "applications", appID+".desktop")
	fields := map[string]string{}
	if existing, err := os.ReadFile(entryPath); err == nil {
		fields = desktopFields(existing)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// Decoding and scaling the icon takes a moment, so it is skipped when
	// our entry records this icon and its largest size is in place.
	iconCurrent := fields[iconKey] == iconHash && fileExists(iconPath(data, iconSizes[0], appID))
	if len(iconPNG) > 0 && !iconCurrent {
		if err := installIcons(data, appID, iconPNG); err != nil {
			return fmt.Errorf("icon: %w", err)
		}
	}

	if len(fields) > 0 {
		if fields[managedKey] != "true" {
			return nil // the user's own entry
		}
		if owner := fields[execKey]; owner != "" && owner != exe && isExecutable(owner) {
			return nil // another installed copy owns it
		}
	}
	return writeIfChanged(entryPath, desktopEntry(appID, name, comment, exe, iconHash))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dataHome() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

func desktopEntry(appID, name, comment, exe, iconHash string) []byte {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Name=" + name + "\n")
	if comment != "" {
		b.WriteString("Comment=" + comment + "\n")
	}
	b.WriteString("Exec=" + execValue(exe) + "\n")
	b.WriteString("Icon=" + appID + "\n")
	b.WriteString("Terminal=false\n")
	b.WriteString("Categories=Game;\n")
	b.WriteString("Keywords=Minecraft;Bedrock;Launcher;\n")
	b.WriteString("StartupWMClass=" + appID + "\n")
	b.WriteString(managedKey + "=true\n")
	b.WriteString(execKey + "=" + exe + "\n")
	b.WriteString(iconKey + "=" + iconHash + "\n")
	return []byte(b.String())
}

// execValue quotes a program path for Exec= as the Desktop Entry
// specification asks: double quotes around reserved characters, `"`, "`",
// "$" and "\" escaped inside them, then "\" escaped again as the file's
// string escaping.
func execValue(path string) string {
	if !strings.ContainsAny(path, " \t\n\"'\\><~|&;$*?#()`") {
		return path
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(path)
	return strings.ReplaceAll(`"`+quoted+`"`, `\`, `\\`)
}

// desktopFields reads the key=value lines of a desktop entry's main group.
func desktopFields(content []byte) map[string]string {
	fields := map[string]string{}
	group := ""
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			group = line
			continue
		}
		if group != "[Desktop Entry]" {
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return fields
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// installIcons writes the icon at each hicolor size it can be halved down to.
// An icon that is not square, or too small to halve, goes in as it is at the
// largest size.
func installIcons(data, appID string, iconPNG []byte) error {
	img, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		return err
	}
	written := false
	for img.Bounds().Dx() == img.Bounds().Dy() && img.Bounds().Dx() >= iconSizes[len(iconSizes)-1] {
		size := img.Bounds().Dx()
		for _, want := range iconSizes {
			if size != want {
				continue
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return err
			}
			if err := writeIfChanged(iconPath(data, size, appID), buf.Bytes()); err != nil {
				return err
			}
			written = true
		}
		if size%2 != 0 {
			break
		}
		img = halve(img)
	}
	if !written {
		return writeIfChanged(iconPath(data, iconSizes[0], appID), iconPNG)
	}
	return nil
}

func iconPath(data string, size int, appID string) string {
	dir := fmt.Sprintf("%dx%d", size, size)
	return filepath.Join(data, "icons", "hicolor", dir, "apps", appID+".png")
}

// halve scales an image to half its size, averaging each 2×2 block in
// premultiplied colour so transparent edges do not darken.
func halve(src image.Image) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
	for y := 0; y < b.Dy()/2; y++ {
		for x := 0; x < b.Dx()/2; x++ {
			var r, g, bl, a uint32
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					pr, pg, pb, pa := src.At(b.Min.X+2*x+dx, b.Min.Y+2*y+dy).RGBA()
					r, g, bl, a = r+pr, g+pg, bl+pb, a+pa
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8((r / 4) >> 8)
			dst.Pix[i+1] = uint8((g / 4) >> 8)
			dst.Pix[i+2] = uint8((bl / 4) >> 8)
			dst.Pix[i+3] = uint8((a / 4) >> 8)
		}
	}
	return dst
}

// writeIfChanged writes content to path through a temporary file, unless the
// file already holds it.
func writeIfChanged(path string, content []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
