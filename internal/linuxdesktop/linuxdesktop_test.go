//go:build linux

package linuxdesktop

import (
	"slices"
	"testing"
)

func TestEnvMapOutsideAppImageIsUnchanged(t *testing.T) {
	t.Setenv("APPDIR", "")
	t.Setenv("GTK_PATH", "/opt/gtk")
	if got := EnvMap()["GTK_PATH"]; got != "/opt/gtk" {
		t.Fatalf("GTK_PATH = %q", got)
	}
}

func TestEnvMapRestoresHostValues(t *testing.T) {
	t.Setenv("APPDIR", "/tmp/.mount_levi")
	t.Setenv("APPIMAGE", "/home/me/LeviLauncher.AppImage")
	t.Setenv("GTK_PATH", "/tmp/.mount_levi/usr/lib/gtk-3.0")
	t.Setenv("GTK_THEME", "Adwaita:dark")
	t.Setenv("LEVI_HOST_GTK_THEME", "Breeze")
	t.Setenv("GDK_BACKEND", "x11")
	t.Setenv("LEVI_HOST_GDK_BACKEND", "")
	t.Setenv("PATH", "/tmp/.mount_levi/usr/bin:/usr/bin")
	t.Setenv("LEVI_HOST_PATH", "/usr/local/bin:/usr/bin")
	t.Setenv("XDG_DATA_DIRS", "/tmp/.mount_levi/usr/share:/usr/share")

	env := EnvMap()
	if _, ok := env["GTK_PATH"]; ok {
		t.Fatal("bundle-only GTK_PATH was kept")
	}
	if env["GTK_THEME"] != "Breeze" {
		t.Fatalf("GTK_THEME = %q", env["GTK_THEME"])
	}
	if _, ok := env["GDK_BACKEND"]; ok {
		t.Fatal("GDK_BACKEND that was empty on the host was kept")
	}
	if env["PATH"] != "/usr/local/bin:/usr/bin" {
		t.Fatalf("PATH = %q", env["PATH"])
	}
	if env["XDG_DATA_DIRS"] != "/usr/share" {
		t.Fatalf("XDG_DATA_DIRS = %q", env["XDG_DATA_DIRS"])
	}
	for _, key := range []string{"APPDIR", "APPIMAGE", "LEVI_HOST_PATH"} {
		if _, ok := env[key]; ok {
			t.Fatalf("%s leaked to host programs", key)
		}
	}
	if !slices.IsSorted(Environ()) {
		t.Fatal("Environ is not sorted")
	}
}
