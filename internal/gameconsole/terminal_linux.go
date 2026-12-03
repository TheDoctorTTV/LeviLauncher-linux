package gameconsole

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
)

// terminals lists common terminal emulators with the arguments that make
// each run a command. xdg-terminal-exec, the proposed freedesktop standard,
// comes first; $TERMINAL (set by many tiling setups) is tried before it.
var terminals = []struct {
	name string
	args []string
}{
	{"xdg-terminal-exec", nil},
	{"ptyxis", []string{"--"}},
	{"kgx", []string{"--"}},
	{"gnome-terminal", []string{"--"}},
	{"konsole", []string{"-e"}},
	{"xfce4-terminal", []string{"-x"}},
	{"kitty", nil},
	{"alacritty", []string{"-e"}},
	{"foot", nil},
	{"wezterm", []string{"start", "--"}},
	{"tilix", []string{"-e"}},
	{"xterm", []string{"-e"}},
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// OpenDefaultTerminal opens a terminal window attached to the game console.
func OpenDefaultTerminal(instance, addr, token string) error {
	exe := os.Getenv("APPIMAGE") // the AppImage file, not its mount point
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
			exe = resolved
		}
	}
	tempDir, err := os.MkdirTemp("", "levi-console-")
	if err != nil {
		return err
	}
	if err := os.Chmod(tempDir, 0o700); err != nil {
		_ = os.RemoveAll(tempDir)
		return err
	}
	tokenFile := filepath.Join(tempDir, "token.txt")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(tempDir)
		return err
	}
	script := filepath.Join(tempDir, "console.sh")
	body := fmt.Sprintf("#!/bin/sh\nrm -f \"$0\"\nexec %s --attach-console --addr %s --token-file %s --title %s\n",
		shellQuote(exe), shellQuote(addr), shellQuote(tokenFile), shellQuote(instance))
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		_ = os.RemoveAll(tempDir)
		return err
	}
	candidates := terminals
	if custom := strings.TrimSpace(os.Getenv("TERMINAL")); custom != "" {
		candidates = append([]struct {
			name string
			args []string
		}{{custom, []string{"-e"}}}, candidates...)
	}
	for _, t := range candidates {
		path, err := linuxdesktop.LookPath(t.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, append(append([]string{}, t.args...), script)...)
		cmd.Env = linuxdesktop.Environ()
		if err := cmd.Start(); err != nil {
			continue
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	_ = os.RemoveAll(tempDir)
	return errors.New("no terminal emulator found; set $TERMINAL")
}
