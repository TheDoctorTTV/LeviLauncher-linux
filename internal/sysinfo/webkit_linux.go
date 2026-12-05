package sysinfo

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// LogWebKitRenderer writes to the launcher's log how the launcher window and
// WebKit's helper processes render: which EGL/GL/Vulkan driver libraries each
// has loaded. A WebKitWebProcess with no driver library draws on the CPU.
// Call it once the page has loaded, when the helpers have set up rendering.
func LogWebKitRenderer() {
	log.Printf("[webkit] renderer settings: WEBKIT_DISABLE_DMABUF_RENDERER=%q WEBKIT_DMABUF_RENDERER_FORCE_SHM=%q WEBKIT_FORCE_DMABUF_RENDERER=%q WEBKIT_DISABLE_COMPOSITING_MODE=%q GDK_BACKEND=%q",
		os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER"), os.Getenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM"), os.Getenv("WEBKIT_FORCE_DMABUF_RENDERER"),
		os.Getenv("WEBKIT_DISABLE_COMPOSITING_MODE"), os.Getenv("GDK_BACKEND"))
	log.Printf("[webkit] launcher window (pid %d): %s", os.Getpid(), describeRenderer(os.Getpid()))
	helpers := webkitHelpers()
	if len(helpers) == 0 {
		log.Printf("[webkit] no WebKit helper processes found")
	}
	log.Printf("[webkit] frame hand-off: %s", describeHandoff(os.Getpid()))
	for _, helper := range helpers {
		if strings.Contains(helper.name, "Network") {
			continue // never renders
		}
		log.Printf("[webkit] %s (pid %d): %s", helper.name, helper.pid, describeRenderer(helper.pid))
	}
}

type process struct {
	pid  int
	name string
}

// webkitHelpers finds the WebKit processes the launcher started.
func webkitHelpers() []process {
	self := os.Getpid()
	entries, _ := os.ReadDir("/proc")
	var found []process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			continue
		}
		// pid (comm) state ppid ...; comm may contain spaces and parentheses.
		open, close := strings.IndexByte(string(stat), '('), strings.LastIndexByte(string(stat), ')')
		if open < 0 || close < open {
			continue
		}
		name := string(stat[open+1 : close])
		fields := strings.Fields(string(stat[close+1:]))
		if len(fields) < 2 {
			continue
		}
		ppid, _ := strconv.Atoi(fields[1])
		if ppid == self && strings.HasPrefix(name, "WebKit") {
			found = append(found, process{pid: pid, name: name})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].pid < found[j].pid })
	return found
}

// rendererLibraries are the driver libraries that show how a process renders.
var rendererLibraries = []string{
	"libEGL_nvidia", "libGLX_nvidia", "libnvidia-eglcore", "libnvidia-glcore",
	"libnvidia-egl-wayland", "libnvidia-egl-gbm", "libnvidia-egl-xcb", "libnvidia-egl-xlib",
	"libEGL_mesa", "libGLX_mesa", "libgallium", "_dri.so", "libvulkan_",
	"libgbm", "libEGL.so", "libGLX.so", "libGL.so", "libGLESv2", "libvulkan.so",
}

// describeRenderer summarises the driver libraries a process has mapped.
func describeRenderer(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return "could not read its memory map: " + err.Error()
	}
	seen := map[string]bool{}
	var libs []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		base := filepath.Base(fields[5])
		for _, want := range rendererLibraries {
			if strings.Contains(base, want) && !seen[base] {
				seen[base] = true
				libs = append(libs, base)
				break
			}
		}
	}
	sort.Strings(libs)
	has := func(part string) bool {
		for _, lib := range libs {
			if strings.Contains(lib, part) {
				return true
			}
		}
		return false
	}
	var verdict string
	switch {
	case has("libEGL_nvidia") || has("libGLX_nvidia") || has("libnvidia-eglcore") || has("libnvidia-glcore"):
		verdict = "GPU, NVIDIA driver"
	case has("libgallium") || has("_dri.so"):
		verdict = "GPU, Mesa driver (llvmpipe is Mesa's CPU fallback; webkit://gpu tells them apart)"
	case has("libEGL.so") || has("libGLX.so") || has("libGL.so"):
		verdict = "CPU: GL dispatch library loaded but no GPU driver behind it"
	default:
		verdict = "CPU: no GL or EGL library loaded"
	}
	if len(libs) == 0 {
		return verdict
	}
	return verdict + " [" + strings.Join(libs, " ") + "]"
}

// describeHandoff tells how the web process passes finished frames to the
// window. WebKit's shared-memory path maps "WebKitSharedMemory" buffers in the
// window process: each frame is read back from the GPU and copied by the CPU.
// That happens with --shm, and on NVIDIA with Debian/Ubuntu WebKitGTK builds
// unless WEBKIT_FORCE_DMABUF_RENDERER is set (see AppRun).
func describeHandoff(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return "unknown: " + err.Error()
	}
	// WebKit also uses small shared-memory blocks for IPC; frame buffers are
	// window-sized, so only count mappings of 4 MiB or more.
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, "memfd:WebKitSharedMemory") {
			continue
		}
		var start, end uint64
		if _, err := fmt.Sscanf(strings.Fields(line)[0], "%x-%x", &start, &end); err == nil && end-start >= 4<<20 {
			return fmt.Sprintf("shared memory (frames copied through the CPU, %d MiB buffer)", (end-start)>>20)
		}
	}
	return "DMA-BUF (frames stay on the GPU)"
}
