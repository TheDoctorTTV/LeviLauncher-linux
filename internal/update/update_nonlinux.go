//go:build !linux

package update

import (
	"context"
	"errors"
)

// The AppImage and native binary updaters are Linux-only (see
// update_linux.go and update_native_linux.go).

func applyLinux(context.Context, githubRelease, ApplyResult) (ApplyResult, error) {
	return ApplyResult{}, errors.New("Linux updates are Linux-only")
}

func restartLinux() error { return errors.New("Linux updates are Linux-only") }
