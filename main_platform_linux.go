package main

import (
	_ "embed"
	"log"

	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// linuxProgramName is the GTK program name; the AppImage's desktop entry and
// icon use it too (StartupWMClass), so the window groups under its icon.
const linuxProgramName = "levilauncher"

//go:embed build/appicon.png
var linuxWindowIcon []byte

var webviewReadyEvent = events.Linux.WindowLoadFinished

// platformWindowOptions keeps the desktop's own title bar on Linux (unlike
// Windows, where the window is frameless): the desktop draws the window
// buttons, rounded corners and shadow, and the frontend hides its own
// (usesNativeTitleBar in frontend/src/utils/platform.ts). A frameless window
// lost KWin's shadow, which at fractional scales left lines on screen where
// its edge had been when it was moved.
func platformWindowOptions(o application.WebviewWindowOptions) application.WebviewWindowOptions {
	o.Linux = application.LinuxWindow{
		Icon:             linuxWindowIcon,
		// WebKitGTK treats on-demand as always and warns that it is deprecated.
		WebviewGpuPolicy: application.WebviewGpuPolicyAlways,
	}
	return o
}

// platformStartup gives the native binary a desktop entry and icon in
// ~/.local/share (internal/linuxdesktop/integration.go): on Wayland the
// taskbar takes the icon from the entry matching the app id, not from the
// window. The AppImage gets them from AppImage integration instead.
func platformStartup() {
	go func() {
		if err := linuxdesktop.InstallDesktopEntry(linuxProgramName, "LeviLauncher", "Minecraft Bedrock Edition launcher", linuxWindowIcon); err != nil {
			log.Printf("[desktop] could not install the desktop entry: %v", err)
		}
	}()
}

// showUnixStartupFailureDialog uses whichever dialog tool the desktop has.
func showUnixStartupFailureDialog(title, message string) {
	for _, tool := range [][]string{
		{"zenity", "--error", "--title", title, "--text", message},
		{"kdialog", "--title", title, "--error", message},
		{"notify-send", "--urgency=critical", title, message},
	} {
		if _, err := linuxdesktop.LookPath(tool[0]); err == nil {
			_ = linuxdesktop.Command(tool[0], tool[1:]...).Run()
			return
		}
	}
}
