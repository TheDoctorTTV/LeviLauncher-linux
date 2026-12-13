//go:build linux

package main

import (
	"bytes"
	"os"
	"strings"
)

// The display backend and WebKit renderer, chosen before GTK starts.
//
// The AppImage's AppRun (build/appimage/AppRun) makes the same choices; this
// covers the binary started any other way (bin/levilauncher, wails3 task run)
// and keeps both in step. Without it the binary gets Wails' defaults, set in
// the wails application package's init() before main runs:
//   - WEBKIT_DISABLE_DMABUF_RENDERER=1 on NVIDIA, which with WebKitGTK 2.46
//     and later turns GPU rendering off altogether (the page is drawn on the
//     CPU: heavy lag);
//   - and whatever GDK_BACKEND it inherited, which is often x11: programs
//     running under XWayland (Electron apps such as GitHub Desktop) pass it on
//     to everything they open, file managers and terminals included.
//
// Launch options, as AppRun takes them (removed from the arguments):
//
//	--wayland / --x11  display backend
//	--shm              WebKit frame hand-off through shared memory instead of
//	                   DMA-BUF, for drivers whose DMA-BUF hand-off fails;
//	                   implied by --x11 on a Wayland session (XWayland)
func setupPlatformDisplay(args []string) []string {
	rest, backend, shm := splitDisplayFlags(args)
	for key, value := range displayEnv(initialEnviron(), backend, shm) {
		_ = os.Setenv(key, value)
	}
	return rest
}

// splitDisplayFlags takes the display options out of args (args[0] is the
// program and is kept). The last of --wayland and --x11 wins.
func splitDisplayFlags(args []string) (rest []string, backend string, shm bool) {
	for i, arg := range args {
		if i > 0 {
			switch arg {
			case "--wayland":
				backend = "wayland"
				continue
			case "--x11":
				backend = "x11"
				continue
			case "--shm":
				shm = true
				continue
			}
		}
		rest = append(rest, arg)
	}
	return rest, backend, shm
}

// displayEnv returns the variables to set, given the environment the process
// started with (before Wails' init() changed it) and the launch options.
func displayEnv(initial map[string]string, backend string, shm bool) map[string]string {
	env := map[string]string{}
	// AppRun has already chosen (and consumed the launch options); it always
	// exports LEVI_APPRUN_FLAGS, even empty.
	if _, fromAppRun := initial["LEVI_APPRUN_FLAGS"]; fromAppRun {
		return env
	}

	// Display backend: the launch option, otherwise the session. An inherited
	// GDK_BACKEND is ignored, as AppRun does: it is rarely a choice made for
	// this program. On Wayland, GTK falls back to X11 (XWayland) when it
	// cannot open the Wayland display.
	if backend == "" {
		if waylandSession(initial) {
			backend = "wayland,x11"
		} else {
			backend = "x11"
		}
	}
	env["GDK_BACKEND"] = backend

	// X11 on a Wayland session runs under XWayland, where WebKit's DMA-BUF
	// hand-off fails on NVIDIA ("Failed to create GBM buffer": a blank or
	// frozen window), so frames go through shared memory as with --shm.
	if backend == "x11" && waylandSession(initial) {
		shm = true
	}

	// WebKit renderer. WebKit draws on the GPU and hands each frame to the
	// window either as a DMA-BUF (stays on the GPU; fastest) or through shared
	// memory (--shm; copied through system memory, still drawn on the GPU).
	//
	// WEBKIT_DISABLE_DMABUF_RENDERER=0 undoes Wails' NVIDIA default (1, which
	// turns GPU rendering off). WEBKIT_FORCE_DMABUF_RENDERER=1 is the opt-out
	// of Debian's and Ubuntu's disable-nvidia-dmabuf.patch, which otherwise
	// silently switches NVIDIA to shared memory; upstream WebKit ignores it.
	// Values the user set are kept; --shm overrides them.
	if shm {
		env["WEBKIT_DISABLE_DMABUF_RENDERER"] = "0"
		env["WEBKIT_DMABUF_RENDERER_FORCE_SHM"] = "1"
		return env
	}
	if initial["WEBKIT_DISABLE_DMABUF_RENDERER"] == "" {
		env["WEBKIT_DISABLE_DMABUF_RENDERER"] = "0"
	}
	if initial["WEBKIT_FORCE_DMABUF_RENDERER"] == "" {
		env["WEBKIT_FORCE_DMABUF_RENDERER"] = "1"
	}
	return env
}

// waylandSession reports a Wayland session the way AppRun does: a Wayland
// display, or a Wayland session type without an X display.
func waylandSession(env map[string]string) bool {
	return env["WAYLAND_DISPLAY"] != "" ||
		(env["XDG_SESSION_TYPE"] == "wayland" && env["DISPLAY"] == "")
}

// initialEnviron is the environment the process started with. The kernel
// keeps it in /proc/self/environ, which setenv does not change, so it shows
// the values from before Wails' init().
func initialEnviron() map[string]string {
	entries := os.Environ()
	if raw, err := os.ReadFile("/proc/self/environ"); err == nil {
		entries = entries[:0]
		for _, entry := range bytes.Split(raw, []byte{0}) {
			if len(entry) > 0 {
				entries = append(entries, string(entry))
			}
		}
	}
	env := make(map[string]string, len(entries))
	for _, entry := range entries {
		if key, value, ok := strings.Cut(entry, "="); ok && key != "" {
			env[key] = value
		}
	}
	return env
}
