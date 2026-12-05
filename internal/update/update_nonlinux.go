//go:build !linux

package update

import (
	"context"
	"errors"
)

// The AppImage updater is Linux-only (see update_linux.go).

func applyAppImage(context.Context, githubRelease, ApplyResult) (ApplyResult, error) {
	return ApplyResult{}, errors.New("AppImage updates are Linux-only")
}

func restartAppImage() error { return errors.New("AppImage updates are Linux-only") }
