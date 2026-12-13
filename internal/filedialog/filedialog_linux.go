//go:build linux

package filedialog

import (
	"log"
	"os"
	"strings"
)

// portalDisabled reports whether LEVI_FILE_DIALOG=gtk asks for Wails' GTK
// dialog instead of the portal.
func portalDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("LEVI_FILE_DIALOG")), "gtk")
}

func open(opts OpenOptions) ([]string, error) {
	if !portalDisabled() {
		paths, err := portalOpen(opts)
		if err == nil {
			return paths, nil
		}
		log.Printf("[filedialog] portal file picker unavailable, using GTK: %v", err)
	}
	return wailsOpen(opts)
}

func save(opts SaveOptions) (string, error) {
	if !portalDisabled() {
		path, err := portalSave(opts)
		if err == nil {
			return path, nil
		}
		log.Printf("[filedialog] portal file picker unavailable, using GTK: %v", err)
	}
	return wailsSave(opts)
}
