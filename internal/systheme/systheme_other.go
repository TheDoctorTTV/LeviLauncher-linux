//go:build !linux

package systheme

// Current is Unknown outside Linux: the web view's prefers-color-scheme
// already follows the system there.
func Current() string { return Unknown }

// Watch does nothing outside Linux.
func Watch(func(scheme string)) (stop func(), err error) { return func() {}, nil }
