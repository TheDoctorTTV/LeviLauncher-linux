package explorer

import (
	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
	"github.com/liteldev/LeviLauncher/internal/utils"
)

func SelectFile(path string) bool {
	if !utils.FileExists(path) {
		return false
	}
	return linuxdesktop.Reveal(path) == nil
}
