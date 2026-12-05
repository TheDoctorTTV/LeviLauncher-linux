//go:build linux

// Package linuxdesktop starts host programs (Wine, file managers, terminals,
// dialog tools) from inside the AppImage with the host's own environment.
//
// The AppImage's AppRun points GTK, GIO and XDG variables at the bundled
// libraries so the launcher's WebKit window works; a host program that
// inherited them would load the wrong modules, themes or schemas. AppRun keeps
// every original value in LEVI_HOST_<NAME>, and Environ puts them back.
package linuxdesktop

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// bundleVars are the variables AppRun and its hooks set for the bundled stack.
var bundleVars = []string{
	"LD_LIBRARY_PATH", "LD_PRELOAD", "GTK_PATH", "GTK_EXE_PREFIX", "GTK_DATA_PREFIX", "GTK_IM_MODULE_FILE",
	"GTK_THEME", "GDK_BACKEND", "GDK_PIXBUF_MODULE_FILE", "GDK_PIXBUF_MODULEDIR", "GIO_MODULE_DIR",
	"GIO_EXTRA_MODULES", "GSETTINGS_SCHEMA_DIR", "GI_TYPELIB_PATH", "GST_PLUGIN_SYSTEM_PATH",
	"GST_PLUGIN_SYSTEM_PATH_1_0", "GST_PLUGIN_SCANNER", "WEBKIT_EXEC_PATH", "WEBKIT_INJECTED_BUNDLE_PATH",
	"WEBKIT_DISABLE_DMABUF_RENDERER", "WEBKIT_DMABUF_RENDERER_FORCE_SHM", "WEBKIT_FORCE_DMABUF_RENDERER",
	"PYTHONHOME", "PYTHONPATH",
}

// searchPathVars get the AppDir's entries removed when AppRun recorded no
// original value.
var searchPathVars = []string{"PATH", "XDG_DATA_DIRS", "XDG_CONFIG_DIRS"}

// appImageVars describe the AppImage itself and mean nothing to host programs.
var appImageVars = []string{"APPDIR", "APPIMAGE", "ARGV0", "OWD", "LEVI_APPRUN_FLAGS"}

// InAppImage reports whether the launcher runs from an AppImage (or its
// extracted AppDir).
func InAppImage() bool {
	return os.Getenv("APPDIR") != ""
}

// EnvMap returns the host environment as a map.
func EnvMap() map[string]string {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key != "" && !strings.HasPrefix(key, "BASH_FUNC_") {
			values[key] = value
		}
	}
	appDir := values["APPDIR"]
	if appDir == "" {
		return values
	}
	restore := func(key string) bool {
		original, recorded := values["LEVI_HOST_"+key]
		if !recorded {
			return false
		}
		if original == "" {
			delete(values, key)
		} else {
			values[key] = original
		}
		return true
	}
	for _, key := range bundleVars {
		if !restore(key) {
			delete(values, key)
		}
	}
	for _, key := range searchPathVars {
		if restore(key) {
			continue
		}
		var kept []string
		for _, part := range filepath.SplitList(values[key]) {
			if part != "" && part != appDir && !strings.HasPrefix(part, appDir+"/") {
				kept = append(kept, part)
			}
		}
		if len(kept) > 0 {
			values[key] = strings.Join(kept, string(os.PathListSeparator))
		} else {
			delete(values, key)
		}
	}
	for key := range values {
		if strings.HasPrefix(key, "LEVI_HOST_") {
			delete(values, key)
		}
	}
	for _, key := range appImageVars {
		delete(values, key)
	}
	return values
}

// Environ returns the host environment in os.Environ form.
func Environ() []string {
	values := EnvMap()
	env := make([]string, 0, len(values))
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	sort.Strings(env)
	return env
}

// LookPath finds a host program on the host's PATH, not the AppImage's.
func LookPath(name string) (string, error) {
	if strings.Contains(name, "/") || !InAppImage() {
		return exec.LookPath(name)
	}
	for _, dir := range filepath.SplitList(EnvMap()["PATH"]) {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// Command is exec.Command for a host program.
func Command(name string, args ...string) *exec.Cmd {
	path := name
	if found, err := LookPath(name); err == nil {
		path = found
	}
	cmd := exec.Command(path, args...)
	cmd.Env = Environ()
	return cmd
}

// Open opens a file, folder or URL with the desktop's default handler.
func Open(target string) error {
	cmd := Command("xdg-open", target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Reveal selects path in the file manager through the freedesktop
// FileManager1 interface (Nautilus, Dolphin, Nemo, Thunar...), or opens its
// folder when no file manager implements it.
func Reveal(path string) error {
	if _, err := LookPath("gdbus"); err == nil {
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		err := Command("gdbus", "call", "--session", "--dest", "org.freedesktop.FileManager1",
			"--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowItems",
			"['"+strings.ReplaceAll(uri, "'", "%27")+"']", "").Run()
		if err == nil {
			return nil
		}
	}
	return Open(filepath.Dir(path))
}
