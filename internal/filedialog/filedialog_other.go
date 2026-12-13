//go:build !linux

package filedialog

func open(opts OpenOptions) ([]string, error) { return wailsOpen(opts) }

func save(opts SaveOptions) (string, error) { return wailsSave(opts) }
