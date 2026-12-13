package gameshell

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/liteldev/LeviLauncher/internal/filedialog"
	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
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

// showNativeDialogPlatform answers the game's file pickers with the
// desktop's own picker (xdg-desktop-portal), or GTK when there is none.
func showNativeDialogPlatform(req DialogRequest) (DialogResult, error) {
	exts, allowOther := NormalizeDialogFilters(req.Filters)
	var filters []filedialog.Filter
	if len(exts) > 0 {
		patterns := make([]string, 0, len(exts))
		for _, ext := range exts {
			patterns = append(patterns, "*."+strings.TrimPrefix(ext, "."))
		}
		filters = append(filters, filedialog.Filter{DisplayName: strings.Join(exts, ", "), Pattern: strings.Join(patterns, ";")})
	}
	cancelled := DialogResult{Cancelled: true, Paths: []string{}}

	switch req.Kind {
	case "open", "folder":
		opts := filedialog.OpenOptions{
			Title:                   req.Title,
			Directory:               req.InitialDir,
			CanChooseFiles:          req.Kind == "open",
			CanChooseDirectories:    req.Kind == "folder",
			CanCreateDirectories:    req.Kind == "folder",
			AllowsMultipleSelection: req.Multi && req.Kind == "open",
		}
		if req.Kind == "open" && len(filters) > 0 {
			opts.Filters = filters
			if allowOther {
				opts.Filters = append(opts.Filters, filedialog.Filter{DisplayName: "All files", Pattern: "*"})
			}
		}
		paths, err := filedialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return cancelled, nil
		}
		return DialogResult{Paths: paths}, nil
	case "save":
		filename := strings.TrimSpace(req.DefaultName)
		if filename != "" && req.DefaultExt != "" && filepath.Ext(filename) == "" {
			filename += "." + req.DefaultExt
		}
		path, err := filedialog.Save(filedialog.SaveOptions{
			Title:                req.Title,
			Directory:            req.InitialDir,
			Filename:             filename,
			CanCreateDirectories: true,
			Filters:              filters,
		})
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
