package main

import (
	"os/exec"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// linuxProgramName is unused on macOS.
const linuxProgramName = ""

var webviewReadyEvent = events.Mac.WebViewDidFinishNavigation

// setupPlatformDisplay has nothing to choose on macOS (see display_linux.go).
func setupPlatformDisplay(args []string) []string {
	return args
}

// platformStartup has nothing to set up on macOS (see main_platform_linux.go).
func platformStartup() {}

func platformWindowOptions(o application.WebviewWindowOptions) application.WebviewWindowOptions {
	return o
}

func showUnixStartupFailureDialog(title, message string) {
	script := `on run argv
display alert (item 1 of argv) message (item 2 of argv) as critical
end run`
	_ = exec.Command("/usr/bin/osascript", "-e", script, "--", title, message).Run()
}
