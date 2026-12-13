// Package filedialog shows open and save file pickers.
//
// On Linux it asks xdg-desktop-portal first, so the picker is the desktop's
// own: KDE's on Plasma, COSMIC's on COSMIC, GNOME's GTK picker on GNOME, and
// so on. Wails draws a plain GtkFileChooserDialog, which never goes through
// the portal, so it is only the fallback for sessions without one. Elsewhere
// the Wails dialog is the native one already.
package filedialog

import (
	"errors"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Filter is one entry of a picker's file-type list. Pattern is a
// semicolon-separated list of globs, such as "*.png;*.jpg".
type Filter struct {
	DisplayName string `json:"DisplayName"`
	Pattern     string `json:"Pattern"`
}

// OpenOptions mirrors the fields of Wails' OpenFileDialogOptions that the
// launcher uses, under the same names, so frontend calls carry over as is.
// As in Wails, CanChooseDirectories makes it a folder picker.
type OpenOptions struct {
	Title                   string   `json:"Title,omitempty"`
	Directory               string   `json:"Directory,omitempty"`
	CanChooseFiles          bool     `json:"CanChooseFiles,omitempty"`
	CanChooseDirectories    bool     `json:"CanChooseDirectories,omitempty"`
	CanCreateDirectories    bool     `json:"CanCreateDirectories,omitempty"`
	AllowsMultipleSelection bool     `json:"AllowsMultipleSelection,omitempty"`
	ShowHiddenFiles         bool     `json:"ShowHiddenFiles,omitempty"`
	Filters                 []Filter `json:"Filters,omitempty"`
}

// SaveOptions mirrors the fields of Wails' SaveFileDialogOptions that the
// launcher uses.
type SaveOptions struct {
	Title                string   `json:"Title,omitempty"`
	Directory            string   `json:"Directory,omitempty"`
	Filename             string   `json:"Filename,omitempty"`
	CanCreateDirectories bool     `json:"CanCreateDirectories,omitempty"`
	ShowHiddenFiles      bool     `json:"ShowHiddenFiles,omitempty"`
	Filters              []Filter `json:"Filters,omitempty"`
}

// Open shows an open picker and returns the chosen paths: none when the
// user cancelled.
func Open(opts OpenOptions) ([]string, error) {
	return open(opts)
}

// Save shows a save picker and returns the chosen path: "" when the user
// cancelled.
func Save(opts SaveOptions) (string, error) {
	return save(opts)
}

// patterns splits a filter's pattern into its globs.
func patterns(pattern string) []string {
	var out []string
	for _, p := range strings.Split(pattern, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func wailsFilters(filters []Filter) []application.FileFilter {
	out := make([]application.FileFilter, 0, len(filters))
	for _, f := range filters {
		out = append(out, application.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern})
	}
	return out
}

// wailsOpen shows Wails' own dialog, attached to the launcher's window.
func wailsOpen(opts OpenOptions) ([]string, error) {
	app := application.Get()
	if app == nil {
		return nil, errors.New("application is not ready")
	}
	dialog := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   opts.Title,
		Directory:               opts.Directory,
		CanChooseFiles:          opts.CanChooseFiles,
		CanChooseDirectories:    opts.CanChooseDirectories,
		CanCreateDirectories:    opts.CanCreateDirectories,
		AllowsMultipleSelection: opts.AllowsMultipleSelection,
		ShowHiddenFiles:         opts.ShowHiddenFiles,
		Filters:                 wailsFilters(opts.Filters),
		Window:                  app.Window.Current(),
	})
	if opts.AllowsMultipleSelection {
		return dialog.PromptForMultipleSelection()
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	return []string{path}, nil
}

func wailsSave(opts SaveOptions) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("application is not ready")
	}
	dialog := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                opts.Title,
		Directory:            opts.Directory,
		Filename:             opts.Filename,
		CanCreateDirectories: opts.CanCreateDirectories,
		ShowHiddenFiles:      opts.ShowHiddenFiles,
		Filters:              wailsFilters(opts.Filters),
		Window:               app.Window.Current(),
	})
	return dialog.PromptForSingleSelection()
}
