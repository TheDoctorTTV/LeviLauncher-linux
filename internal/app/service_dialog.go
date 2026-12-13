package app

import "github.com/liteldev/LeviLauncher/internal/filedialog"

// DialogService gives the frontend file pickers that, on Linux, are the
// desktop's own (through xdg-desktop-portal) rather than Wails' GTK dialog.
// The frontend reaches it through src/utils/fileDialog.ts.
type DialogService struct{}

func NewDialogService() *DialogService { return &DialogService{} }

// OpenFile returns the chosen paths: an empty list when cancelled.
func (s *DialogService) OpenFile(opts filedialog.OpenOptions) ([]string, error) {
	paths, err := filedialog.Open(opts)
	if paths == nil {
		paths = []string{}
	}
	return paths, err
}

// SaveFile returns the chosen path: "" when cancelled.
func (s *DialogService) SaveFile(opts filedialog.SaveOptions) (string, error) {
	return filedialog.Save(opts)
}
