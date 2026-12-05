package app

import (
	"log"

	"github.com/liteldev/LeviLauncher/internal/config"
	"github.com/liteldev/LeviLauncher/internal/debugconsole"
	"github.com/liteldev/LeviLauncher/internal/gameruntime"
)

// DebugConsoleAvailable reports whether Settings shows the "save console
// output" switch: on Linux, while the launcher runs with --debug.
func (a *Minecraft) DebugConsoleAvailable() bool {
	return debugconsole.Supported() && gameruntime.DebugLogging()
}

// GetSaveDebugConsole reports the saved switch value.
func (a *Minecraft) GetSaveDebugConsole() bool {
	c, _ := config.Load()
	return c.SaveDebugConsole
}

// SetSaveDebugConsole saves the switch and, with --debug, starts or stops
// copying the terminal output to console.log right away. It returns an error
// code, or "" on success.
func (a *Minecraft) SetSaveDebugConsole(enable bool) string {
	if err := config.Update(func(c *config.AppConfig) { c.SaveDebugConsole = enable }); err != nil {
		return "ERR_WRITE_FILE"
	}
	if !a.DebugConsoleAvailable() {
		return ""
	}
	if !enable {
		log.Printf("[debug] stopped saving the console output")
		debugconsole.Stop()
		return ""
	}
	path, err := debugconsole.Start()
	if err != nil {
		log.Printf("[debug] failed to save the console output: %v", err)
		_ = config.Update(func(c *config.AppConfig) { c.SaveDebugConsole = false })
		return "ERR_DEBUG_CONSOLE"
	}
	log.Printf("[debug] saving the console output to %s", path)
	return ""
}

// DebugConsolePath is where the console output is saved.
func (a *Minecraft) DebugConsolePath() string {
	return debugconsole.Path()
}
