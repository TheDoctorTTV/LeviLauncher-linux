// Package sysinfo writes an anonymous description of the system to the
// launcher's log when it runs with --debug, so that a startup.log attached to
// a bug report says what it ran on: distribution, kernel, firmware, CPU,
// memory, GPUs and their drivers, the graphics libraries installed, the
// session, and the environment variables that change how WebKit, Wine and the
// GPU drivers behave.
//
// Nothing that identifies the user or the machine is collected: no user or
// host name, machine ID, serial number, GPU UUID or MAC address. The home
// folder is written as ~ wherever it appears.
package sysinfo

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/liteldev/LeviLauncher/internal/apppath"
)

// Log writes the report to the launcher's log, one "[sysinfo]" line each.
func Log(appVersion string) {
	for _, line := range Report(appVersion) {
		log.Printf("[sysinfo] %s", line)
	}
}

// Report returns the system description as "key: value" lines.
func Report(appVersion string) []string {
	r := &report{}
	r.launcher(appVersion)
	r.distribution()
	r.kernel()
	r.firmware()
	r.cpu()
	r.memory()
	r.gpus()
	r.graphicsLibraries()
	r.session()
	r.storage()
	r.environment()
	return r.lines
}

type report struct{ lines []string }

func (r *report) add(key, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	r.lines = append(r.lines, key+": "+redact(value))
}

// redact writes the home folder as ~.
func redact(s string) string {
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	return s
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func gib(bytes uint64) string {
	return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
}

// --- launcher ---------------------------------------------------------------

func (r *report) launcher(appVersion string) {
	r.add("launcher.version", appVersion)
	r.add("launcher.go", runtime.Version())
	r.add("launcher.appimage", yesNo(os.Getenv("APPIMAGE") != ""))
	r.add("launcher.arguments", strings.Join(os.Args[1:], " "))
	switch {
	case exists("/.flatpak-info"):
		r.add("launcher.container", "flatpak")
	case exists("/run/.containerenv"):
		r.add("launcher.container", "podman/toolbox/distrobox")
	case exists("/.dockerenv"):
		r.add("launcher.container", "docker")
	case os.Getenv("container") != "":
		r.add("launcher.container", os.Getenv("container"))
	}
}

// --- distribution and kernel ------------------------------------------------

func (r *report) distribution() {
	fields := map[string]string{}
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if ok {
				fields[key] = strings.Trim(value, `"'`)
			}
		}
		break
	}
	r.add("os.name", fields["PRETTY_NAME"])
	r.add("os.id", strings.TrimSpace(fields["ID"]+" "+fields["ID_LIKE"]))
	r.add("os.version", strings.TrimSpace(fields["VERSION_ID"]+" "+fields["BUILD_ID"]+" "+fields["VARIANT_ID"]))
	r.add("os.locale", os.Getenv("LANG"))
}

func utsString[T int8 | uint8](field [65]T) string {
	var b strings.Builder
	for _, c := range field {
		if c == 0 {
			break
		}
		b.WriteByte(byte(c))
	}
	return b.String()
}

// cmdlinePrefixes are the kernel parameters that matter for graphics, games
// and Wine. Others (root=, resume=, UUIDs) are left out.
var cmdlinePrefixes = []string{
	"nvidia", "nouveau", "amdgpu", "radeon", "i915", "xe.", "drm.", "video=",
	"iommu", "intel_iommu", "amd_iommu", "amd_pstate", "intel_pstate",
	"mitigations", "preempt", "split_lock", "transparent_hugepage", "nowatchdog",
	"pcie_aspm", "threadirqs", "processor.max_cstate", "idle=",
}

func (r *report) kernel() {
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err == nil {
		r.add("kernel.release", utsString(uts.Release))
		r.add("kernel.build", utsString(uts.Version))
		r.add("kernel.arch", utsString(uts.Machine))
	}
	var params []string
	for _, field := range strings.Fields(readTrim("/proc/cmdline")) {
		for _, prefix := range cmdlinePrefixes {
			if strings.HasPrefix(field, prefix) {
				params = append(params, field)
				break
			}
		}
	}
	r.add("kernel.parameters", strings.Join(params, " "))
	r.add("kernel.ntsync", yesNo(exists("/dev/ntsync")))
	r.add("kernel.sched_ext", readTrim("/sys/kernel/sched_ext/root/ops"))
	r.add("kernel.vm.max_map_count", readTrim("/proc/sys/vm/max_map_count"))
	r.add("kernel.split_lock_mitigate", readTrim("/proc/sys/kernel/split_lock_mitigate"))
	r.add("kernel.transparent_hugepage", readTrim("/sys/kernel/mm/transparent_hugepage/enabled"))
	var nofile syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &nofile); err == nil {
		r.add("kernel.open_files_limit", fmt.Sprintf("%d (hard %d)", nofile.Cur, nofile.Max))
	}
}

// --- firmware ----------------------------------------------------------------

func (r *report) firmware() {
	dmi := func(name string) string { return readTrim("/sys/class/dmi/id/" + name) }
	r.add("firmware.system", strings.TrimSpace(dmi("sys_vendor")+" "+dmi("product_name")))
	r.add("firmware.board", strings.TrimSpace(dmi("board_vendor")+" "+dmi("board_name")))
	r.add("firmware.bios", strings.TrimSpace(dmi("bios_vendor")+" "+dmi("bios_version")+" "+dmi("bios_date")))
	if exists("/sys/firmware/efi") {
		r.add("firmware.boot", "UEFI")
	} else {
		r.add("firmware.boot", "legacy BIOS")
	}
}

// --- CPU -------------------------------------------------------------------

// cpuFlags are the instruction-set extensions games and Wine care about.
var cpuFlags = []string{"sse4_2", "avx", "avx2", "fma", "f16c", "bmi2", "avx512f", "sha_ni"}

func (r *report) cpu() {
	file, err := os.Open("/proc/cpuinfo")
	if err == nil {
		var model, vendor string
		flags := map[string]bool{}
		cores := map[string]bool{}
		var physical, core string
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			key, value, ok := strings.Cut(scanner.Text(), ":")
			if !ok {
				continue
			}
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)
			switch key {
			case "model name":
				if model == "" {
					model = value
				}
			case "vendor_id":
				if vendor == "" {
					vendor = value
				}
			case "physical id":
				physical = value
			case "core id":
				core = value
				cores[physical+"/"+core] = true
			case "flags":
				if len(flags) == 0 {
					for _, f := range strings.Fields(value) {
						flags[f] = true
					}
				}
			}
		}
		_ = file.Close()
		r.add("cpu.model", model)
		r.add("cpu.vendor", vendor)
		threads := runtime.NumCPU()
		if len(cores) > 0 {
			r.add("cpu.cores", fmt.Sprintf("%d cores, %d threads", len(cores), threads))
		} else {
			r.add("cpu.cores", fmt.Sprintf("%d threads", threads))
		}
		var present []string
		for _, f := range cpuFlags {
			if flags[f] {
				present = append(present, f)
			}
		}
		r.add("cpu.flags", strings.Join(present, " "))
	}
	cpufreq := "/sys/devices/system/cpu/cpu0/cpufreq/"
	r.add("cpu.frequency_driver", readTrim(cpufreq+"scaling_driver"))
	r.add("cpu.governor", readTrim(cpufreq+"scaling_governor"))
	r.add("cpu.energy_preference", readTrim(cpufreq+"energy_performance_preference"))
	if khz, err := strconv.ParseUint(readTrim(cpufreq+"cpuinfo_max_freq"), 10, 64); err == nil {
		r.add("cpu.max_frequency", fmt.Sprintf("%.2f GHz", float64(khz)/1e6))
	}
	if exists("/sys/devices/system/cpu/amd_pstate/status") {
		r.add("cpu.amd_pstate", readTrim("/sys/devices/system/cpu/amd_pstate/status"))
	}
}

// --- memory ----------------------------------------------------------------

func (r *report) memory() {
	info := map[string]uint64{}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			fields := strings.Fields(value)
			if len(fields) == 0 {
				continue
			}
			if n, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				info[key] = n * 1024 // kB
			}
		}
	}
	if info["MemTotal"] > 0 {
		r.add("memory.total", gib(info["MemTotal"]))
		r.add("memory.available", gib(info["MemAvailable"]))
	}
	if info["SwapTotal"] > 0 {
		r.add("memory.swap", fmt.Sprintf("%s (%s free)", gib(info["SwapTotal"]), gib(info["SwapFree"])))
	} else {
		r.add("memory.swap", "none")
	}
	var zram []string
	devices, _ := filepath.Glob("/sys/block/zram*")
	for _, dev := range devices {
		if size, err := strconv.ParseUint(readTrim(dev+"/disksize"), 10, 64); err == nil && size > 0 {
			// comp_algorithm lists every algorithm with the active one in brackets.
			algorithm := readTrim(dev + "/comp_algorithm")
			if start, end := strings.IndexByte(algorithm, '['), strings.IndexByte(algorithm, ']'); start >= 0 && end > start {
				algorithm = algorithm[start+1 : end]
			}
			zram = append(zram, fmt.Sprintf("%s %s %s", filepath.Base(dev), gib(size), algorithm))
		}
	}
	r.add("memory.zram", strings.Join(zram, "; "))

	// The launcher's own use: resident memory and the Go heap.
	for _, line := range strings.Split(readTrim("/proc/self/status"), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			r.add("memory.launcher_resident", strings.TrimSpace(strings.TrimPrefix(line, "VmRSS:")))
		}
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	r.add("memory.launcher_go_heap", fmt.Sprintf("%.1f MiB in use, %.1f MiB from the OS", float64(stats.HeapAlloc)/(1<<20), float64(stats.Sys)/(1<<20)))
}

// --- GPUs ------------------------------------------------------------------

var gpuVendors = map[string]string{"0x10de": "NVIDIA", "0x1002": "AMD", "0x8086": "Intel"}

func (r *report) gpus() {
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]*")
	sort.Strings(cards)
	index := 0
	for _, card := range cards {
		if strings.Contains(filepath.Base(card), "-") {
			continue // a connector such as card1-DP-1
		}
		dev := filepath.Join(card, "device")
		vendor := readTrim(filepath.Join(dev, "vendor"))
		device := readTrim(filepath.Join(dev, "device"))
		if vendor == "" {
			continue
		}
		key := fmt.Sprintf("gpu%d", index)
		index++
		pciPath, _ := filepath.EvalSymlinks(dev)
		pci := filepath.Base(pciPath)
		driverPath, _ := filepath.EvalSymlinks(filepath.Join(dev, "driver"))
		driver := filepath.Base(driverPath)

		name := pciName(vendor, device)
		if vendor == "0x10de" {
			if model := nvidiaInfo(pci, "Model"); model != "" {
				name = model
			}
		}
		vendorName := gpuVendors[vendor]
		if vendorName == "" {
			vendorName = vendor
		}
		if !strings.HasPrefix(name, vendorName) {
			name = strings.TrimSpace(vendorName + " " + name)
		}
		r.add(key+".model", name)
		r.add(key+".id", fmt.Sprintf("%s:%s (subsystem %s:%s)",
			strings.TrimPrefix(vendor, "0x"), strings.TrimPrefix(device, "0x"),
			strings.TrimPrefix(readTrim(filepath.Join(dev, "subsystem_vendor")), "0x"),
			strings.TrimPrefix(readTrim(filepath.Join(dev, "subsystem_device")), "0x")))
		r.add(key+".driver", driver)
		r.add(key+".pci", pci)
		r.add(key+".boot_vga", readTrim(filepath.Join(dev, "boot_vga")))
		if speed := readTrim(filepath.Join(dev, "current_link_speed")); speed != "" {
			r.add(key+".pcie_link", speed+" x"+readTrim(filepath.Join(dev, "current_link_width"))+
				" (max "+readTrim(filepath.Join(dev, "max_link_speed"))+" x"+readTrim(filepath.Join(dev, "max_link_width"))+")")
		}
		if nodes, _ := filepath.Glob(filepath.Join(dev, "drm", "renderD*")); len(nodes) > 0 {
			r.add(key+".render_node", "/dev/dri/"+filepath.Base(nodes[0]))
		}
		r.add(key+".vbios", readTrim(filepath.Join(dev, "vbios_version"))) // amdgpu
		if vendor == "0x10de" {
			r.add(key+".vbios", nvidiaInfo(pci, "Video BIOS"))
			r.add(key+".gsp_firmware", nvidiaInfo(pci, "GPU Firmware"))
		}
		r.add(key+".firmware", amdgpuFirmware(dev))
	}
	if index == 0 {
		r.add("gpu", "none found in /sys/class/drm")
	}

	// NVIDIA kernel module: version, open or proprietary, and the settings
	// that matter for Wayland, suspend and GSP firmware.
	if version := readTrim("/proc/driver/nvidia/version"); version != "" {
		first, _, _ := strings.Cut(version, "\n")
		r.add("nvidia.kernel_module", strings.Join(strings.Fields(first), " "))
		r.add("nvidia.drm_modeset", readTrim("/sys/module/nvidia_drm/parameters/modeset"))
		r.add("nvidia.drm_fbdev", readTrim("/sys/module/nvidia_drm/parameters/fbdev"))
		var params []string
		for _, line := range strings.Split(readTrim("/proc/driver/nvidia/params"), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			switch key {
			case "EnableGpuFirmware", "PreserveVideoMemoryAllocations", "DynamicPowerManagement",
				"EnableS0ixPowerManagement", "EnableResizableBar", "OpenRmEnableUnsupportedGpus":
				params = append(params, key+"="+strings.TrimSpace(value))
			}
		}
		r.add("nvidia.parameters", strings.Join(params, " "))
	}
}

// nvidiaInfo reads one field of /proc/driver/nvidia/gpus/<pci>/information.
func nvidiaInfo(pci, field string) string {
	for _, line := range strings.Split(readTrim("/proc/driver/nvidia/gpus/"+pci+"/information"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(key) == field {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// amdgpuFirmware lists the firmware versions amdgpu reports, non-zero only.
func amdgpuFirmware(dev string) string {
	files, _ := filepath.Glob(filepath.Join(dev, "fw_version", "*_fw_version"))
	var parts []string
	for _, file := range files {
		value := readTrim(file)
		if value == "" || value == "0x00000000" {
			continue
		}
		parts = append(parts, strings.TrimSuffix(filepath.Base(file), "_fw_version")+"="+value)
	}
	return strings.Join(parts, " ")
}

// pciName looks the device up in the system's pci.ids, if there is one.
func pciName(vendor, device string) string {
	vendor = strings.TrimPrefix(vendor, "0x")
	device = strings.TrimPrefix(device, "0x")
	for _, path := range []string{"/usr/share/hwdata/pci.ids", "/usr/share/misc/pci.ids", "/usr/share/pci.ids"} {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		inVendor := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" || line[0] == '#' {
				continue
			}
			if line[0] != '\t' {
				if inVendor {
					return ""
				}
				inVendor = strings.HasPrefix(line, vendor+"  ")
				continue
			}
			if inVendor && strings.HasPrefix(line, "\t"+device+"  ") {
				return strings.TrimSpace(line[len(device)+3:])
			}
		}
		return ""
	}
	return ""
}

// --- graphics libraries -------------------------------------------------------

var libDirs = []string{"/usr/lib", "/usr/lib64", "/usr/lib/x86_64-linux-gnu", "/lib/x86_64-linux-gnu"}

func (r *report) graphicsLibraries() {
	// Mesa names its driver library after its version (libgallium-25.3.1.so).
	// NVIDIA versions its user-space libraries; a version that differs from
	// the kernel module's means an update that needs a reboot.
	r.add("graphics.mesa", versionFromLibrary("libgallium-*.so", "libgallium-", ".so"))
	r.add("graphics.nvidia_userspace", versionFromLibrary("libEGL_nvidia.so.*.*", "libEGL_nvidia.so.", ""))
	r.add("graphics.nvidia_userspace_32bit", versionFromDirs([]string{"/usr/lib32", "/usr/lib/i386-linux-gnu"}, "libEGL_nvidia.so.*.*", "libEGL_nvidia.so.", ""))

	listDir := func(dirs []string, suffix string) string {
		var names []string
		seen := map[string]bool{}
		for _, dir := range dirs {
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasSuffix(name, suffix) && !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
		}
		sort.Strings(names)
		return strings.Join(names, " ")
	}
	home, _ := os.UserHomeDir()
	r.add("graphics.vulkan_drivers", listDir([]string{"/usr/share/vulkan/icd.d", "/etc/vulkan/icd.d", filepath.Join(home, ".local/share/vulkan/icd.d")}, ".json"))
	r.add("graphics.vulkan_layers", listDir([]string{"/usr/share/vulkan/implicit_layer.d", "/etc/vulkan/implicit_layer.d", filepath.Join(home, ".local/share/vulkan/implicit_layer.d")}, ".json"))
	r.add("graphics.egl_vendors", listDir([]string{"/usr/share/glvnd/egl_vendor.d", "/etc/glvnd/egl_vendor.d"}, ".json"))
	r.add("graphics.gbm_backends", listDir([]string{"/usr/lib/gbm", "/usr/lib64/gbm", "/usr/lib/x86_64-linux-gnu/gbm"}, ".so"))
}

func versionFromLibrary(pattern, prefix, suffix string) string {
	return versionFromDirs(libDirs, pattern, prefix, suffix)
}

func versionFromDirs(dirs []string, pattern, prefix, suffix string) string {
	var versions []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		matches, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, match := range matches {
			version := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(match), prefix), suffix)
			if version != "" && !seen[version] {
				seen[version] = true
				versions = append(versions, version)
			}
		}
	}
	sort.Strings(versions)
	return strings.Join(versions, ", ")
}

// --- session -----------------------------------------------------------------

func (r *report) session() {
	r.add("session.type", os.Getenv("XDG_SESSION_TYPE"))
	r.add("session.desktop", strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")+" "+os.Getenv("DESKTOP_SESSION")))
	r.add("session.wayland_display", yesNo(os.Getenv("WAYLAND_DISPLAY") != ""))
	r.add("session.x11_display", yesNo(os.Getenv("DISPLAY") != ""))
	r.add("session.gamescope", yesNo(os.Getenv("GAMESCOPE_WAYLAND_DISPLAY") != ""))
	r.add("session.gdk_backend", os.Getenv("GDK_BACKEND"))
	r.add("session.host_gdk_backend", os.Getenv("LEVI_HOST_GDK_BACKEND"))
}

// --- storage -----------------------------------------------------------------

// filesystems names the statfs magic numbers of the usual Linux filesystems.
var filesystems = map[int64]string{
	0xEF53: "ext4", 0x9123683E: "btrfs", 0x58465342: "xfs", 0x2FC12FC1: "zfs",
	0xF2F52010: "f2fs", 0xCA451A4E: "bcachefs", 0x01021994: "tmpfs", 0x794C7630: "overlayfs",
	0x65735546: "fuse", 0x7366746E: "ntfs3", 0x2011BAB0: "exfat", 0x4D44: "vfat",
	0x6969: "nfs", 0xFF534D42: "cifs",
}

func (r *report) storage() {
	describe := func(path string) string {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(path, &fs); err != nil {
			return ""
		}
		kind := filesystems[int64(fs.Type)]
		if kind == "" {
			kind = fmt.Sprintf("0x%X", fs.Type)
		}
		free := uint64(fs.Bavail) * uint64(fs.Bsize)
		total := uint64(fs.Blocks) * uint64(fs.Bsize)
		return fmt.Sprintf("%s, %s free of %s", kind, gib(free), gib(total))
	}
	r.add("storage.data", describe(apppath.BaseRoot()))
	r.add("storage.cache", describe(apppath.CacheDir()))
	r.add("storage.tmp", describe(os.TempDir()))
}

// --- environment ---------------------------------------------------------------

// envPrefixes are the variables that change how WebKit, GTK, the GPU drivers,
// Vulkan, Wine and Proton behave.
var envPrefixes = []string{
	"WEBKIT_", "GDK_", "GSK_", "__GL_", "__GLX_", "__EGL_", "__NV_", "__VK_", "MESA_",
	"LIBGL_", "GALLIUM_", "RADV_", "AMD_", "ANV_", "INTEL_", "VK_", "DXVK_", "VKD3D_",
	"PROTON_", "WINE", "GBM_", "EGL_", "SDL_", "DRI_PRIME", "MANGOHUD", "ENABLE_VKBASALT",
	"OBS_VKCAPTURE", "LD_PRELOAD", "NODEVICE_SELECT", "STEAM_COMPAT_",
}

func (r *report) environment() {
	var names []string
	values := map[string]string{}
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		// What the user's session had before the AppImage changed it.
		host := strings.HasPrefix(name, "LEVI_HOST_")
		base := strings.TrimPrefix(name, "LEVI_HOST_")
		for _, prefix := range envPrefixes {
			if strings.HasPrefix(base, prefix) {
				if host && !(base == "LD_PRELOAD" || base == "GDK_BACKEND" || strings.HasPrefix(base, "WEBKIT_")) {
					break
				}
				if !host && (base == "GDK_PIXBUF_MODULE_FILE" || base == "GDK_PIXBUF_MODULEDIR") {
					break // AppImage-internal paths
				}
				names = append(names, name)
				values[name] = value
				break
			}
		}
	}
	sort.Strings(names)
	for _, name := range names {
		r.add("env."+name, values[name])
	}
	if len(names) == 0 {
		r.add("env", "no graphics or Wine variables set")
	}
}
