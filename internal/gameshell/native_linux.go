package gameshell

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func DefaultHandlers() Handlers {
	return Handlers{
		OpenDir:     openDirInFileManager,
		RevealPath:  revealPathInFileManager,
		ShowDialog:  showNativeDialogPlatform,
		FocusDialog: func() {},
	}
}

func StartDefault() (*Broker, error) {
	return Start(DefaultHandlers())
}

func openDirInFileManager(dir string) error {
	return linuxdesktop.Open(dir)
}

func revealPathInFileManager(path string) error {
	return linuxdesktop.Reveal(path)
}

// showNativeDialogPlatform answers the game's file pickers with GTK dialogs.
func showNativeDialogPlatform(req DialogRequest) (DialogResult, error) {
	app := application.Get()
	if app == nil {
		return DialogResult{}, errors.New("application is not ready")
	}
	exts, allowOther := NormalizeDialogFilters(req.Filters)
	pattern := ""
	if len(exts) > 0 {
		patterns := make([]string, 0, len(exts))
		for _, ext := range exts {
			patterns = append(patterns, "*."+strings.TrimPrefix(ext, "."))
		}
		pattern = strings.Join(patterns, ";")
	}
	cancelled := DialogResult{Cancelled: true, Paths: []string{}}

	switch req.Kind {
	case "open", "folder":
		dialog := app.Dialog.OpenFile().CanCreateDirectories(req.Kind == "folder")
		if req.Kind == "folder" {
			dialog.CanChooseFiles(false).CanChooseDirectories(true)
		} else {
			dialog.CanChooseFiles(true).CanChooseDirectories(false)
			if pattern != "" {
				dialog.AddFilter(strings.Join(exts, ", "), pattern)
				if allowOther {
					dialog.AddFilter("All files", "*")
				}
			}
		}
		if req.Title != "" {
			dialog.SetTitle(req.Title)
		}
		if dir := req.InitialDir; dir != "" {
			dialog.SetDirectory(dir)
		}
		var paths []string
		var err error
		if req.Multi && req.Kind == "open" {
			paths, err = dialog.PromptForMultipleSelection()
		} else {
			var path string
			path, err = dialog.PromptForSingleSelection()
			if path != "" {
				paths = []string{path}
			}
		}
		if err != nil || len(paths) == 0 {
			return cancelled, nil
		}
		return DialogResult{Paths: paths}, nil
	case "save":
		filename := strings.TrimSpace(req.DefaultName)
		if filename != "" && req.DefaultExt != "" && filepath.Ext(filename) == "" {
			filename += "." + req.DefaultExt
		}
		dialog := app.Dialog.SaveFile().CanCreateDirectories(true)
		if filename != "" {
			dialog.SetFilename(filename)
		}
		if req.InitialDir != "" {
			dialog.SetDirectory(req.InitialDir)
		}
		if pattern != "" {
			dialog.AddFilter(strings.Join(exts, ", "), pattern)
		}
		path, err := dialog.PromptForSingleSelection()
		if err != nil || path == "" {
			return cancelled, nil
		}
		if req.DefaultExt != "" && filepath.Ext(path) == "" {
			if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
				path += "." + req.DefaultExt
			}
		}
		return DialogResult{Paths: []string{path}}, nil
	default:
		return DialogResult{}, errors.New("unsupported dialog kind")
	}
}
