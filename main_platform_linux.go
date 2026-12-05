package main

import (
	_ "embed"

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

// platformWindowOptions makes the window frameless as on Windows: the
// frontend's top bar draws the window controls and is the drag area.
func platformWindowOptions(o application.WebviewWindowOptions) application.WebviewWindowOptions {
	o.Frameless = true
	o.Linux = application.LinuxWindow{
		Icon:             linuxWindowIcon,
		// WebKitGTK treats on-demand as always and warns that it is deprecated.
		WebviewGpuPolicy: application.WebviewGpuPolicyAlways,
	}
	return o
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
