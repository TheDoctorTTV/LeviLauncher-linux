package gameruntime

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Process struct {
	PID        int
	Executable string
}

// Processes lists running Minecraft.Windows.exe processes with their host
// paths. Wine keeps the Windows command line in /proc/<pid>/cmdline and the
// prefix in the environment, which together give the host path.
func Processes() []Process {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var result []Process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join("/proc", entry.Name())
		cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(cmdline) == 0 {
			continue
		}
		argv0 := string(bytes.SplitN(cmdline, []byte{0}, 2)[0])
		if !strings.EqualFold(windowsBase(argv0), "Minecraft.Windows.exe") {
			continue
		}
		host := argv0
		if !filepath.IsAbs(host) || strings.Contains(host, `\`) {
			host = hostPathOfWinePath(argv0, processPrefix(dir))
		}
		if host == "" {
			continue
		}
		if info, err := os.Stat(host); err == nil && info.Mode().IsRegular() {
			result = append(result, Process{pid, host})
		}
	}
	return result
}

func windowsBase(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func processPrefix(dir string) string {
	environ, err := os.ReadFile(filepath.Join(dir, "environ"))
	if err == nil {
		for _, entry := range bytes.Split(environ, []byte{0}) {
			if value, ok := bytes.CutPrefix(entry, []byte("WINEPREFIX=")); ok {
				return string(value)
			}
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".wine")
}

// hostPathOfWinePath maps a DOS path through the prefix's dosdevices links.
func hostPathOfWinePath(winPath, prefix string) string {
	if len(winPath) < 3 || winPath[1] != ':' || prefix == "" {
		return ""
	}
	drive := filepath.Join(prefix, "dosdevices", strings.ToLower(winPath[:2]))
	target, err := filepath.EvalSymlinks(drive)
	if err != nil {
		return ""
	}
	rest := strings.ReplaceAll(strings.TrimLeft(winPath[2:], `\`), `\`, "/")
	return filepath.Join(target, rest)
}

// WindowVisible reports whether the game process is still running. Linux has
// no portable way to query another client's windows across X11 and Wayland,
// so the launcher's "game window is up" check relies on the process living
// past its startup grace period.
func WindowVisible(pid int) bool {
	_, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid)))
	return err == nil
}
