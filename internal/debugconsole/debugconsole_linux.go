// Package debugconsole saves the launcher's terminal output to a file. On
// Linux the Settings page offers it while the launcher runs with --debug.
package debugconsole

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/liteldev/LeviLauncher/internal/apppath"
	"github.com/liteldev/LeviLauncher/internal/linuxdesktop"
)

// FileName is the copy of the terminal output, next to startup.log.
const FileName = "console.log"

// logsKept is how many console logs are kept, as for startup.log.
const logsKept = 5

var (
	mu      sync.Mutex
	active  bool
	rotated bool
	// The launcher's own stdout and stderr, kept to put back on Stop. nil
	// when that descriptor was not open (started from a desktop entry).
	savedOut *os.File
	savedErr *os.File
)

// Supported reports whether this platform can save the console output.
func Supported() bool { return true }

// Path is where the console output is saved.
func Path() string { return filepath.Join(apppath.LogsDir(), FileName) }

// Active reports whether the console output is being saved.
func Active() bool {
	mu.Lock()
	defer mu.Unlock()
	return active
}

// Start copies everything written to the launcher's stdout and stderr into
// console.log while still showing it in the terminal. That includes what
// startup.log cannot see: GTK, GDK and EGL warnings, and the output of
// WebKitWebProcess and WebKitNetworkProcess. Those inherit the launcher's
// stdout and stderr when they start, so their output is only saved when
// saving was already on at that point: at launch, or after a restart.
//
// A host tee does the copying, not a goroutine, so the file keeps everything
// up to the last byte even when the launcher crashes. tee -i ignores the
// terminal's Ctrl+C, so the launcher's shutdown messages are still written.
// stdout and stderr share one pipe, so in the terminal both go to stderr.
//
// The first Start of a run rotates the previous console logs; a later one in
// the same run appends.
func Start() (string, error) {
	mu.Lock()
	defer mu.Unlock()
	path := Path()
	if active {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	flag := os.O_APPEND
	if !rotated {
		flag = rotate(path)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|flag, 0o600)
	if err != nil {
		return "", err
	}
	_ = file.Close()
	rotated = true

	teePath, err := linuxdesktop.LookPath("tee")
	if err != nil {
		return "", fmt.Errorf("tee not found: %w", err)
	}

	if savedOut == nil && savedErr == nil {
		savedOut = dupFile(1, "stdout")
		savedErr = dupFile(2, "stderr")
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		return "", err
	}
	tee := linuxdesktop.Command(teePath, "-i", "-a", path)
	tee.Stdin = reader
	// Without a terminal, tee writes only the file.
	if savedErr != nil {
		tee.Stdout = savedErr
		tee.Stderr = savedErr
	}
	startErr := tee.Start()
	_ = reader.Close()
	if startErr != nil {
		_ = writer.Close()
		return "", fmt.Errorf("start tee: %w", startErr)
	}
	// tee outlives the launcher on purpose; it exits when the last writer
	// (the launcher or a WebKit helper) closes the pipe.
	_ = tee.Process.Release()

	for _, fd := range []int{1, 2} {
		if err := syscall.Dup3(int(writer.Fd()), fd, 0); err != nil {
			_ = writer.Close()
			restoreLocked()
			return "", fmt.Errorf("redirect fd %d: %w", fd, err)
		}
	}
	_ = writer.Close()
	active = true
	return path, nil
}

// Stop puts the launcher's own stdout and stderr back. WebKit helpers that
// started while saving was on keep writing to console.log until they exit.
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if !active {
		return
	}
	restoreLocked()
	active = false
}

func restoreLocked() {
	restore := func(saved *os.File, fd int) {
		if saved != nil {
			_ = syscall.Dup3(int(saved.Fd()), fd, 0)
			return
		}
		// It was not open before; point it at /dev/null so the pipe closes.
		if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
			_ = syscall.Dup3(int(null.Fd()), fd, 0)
			_ = null.Close()
		}
	}
	restore(savedOut, 1)
	restore(savedErr, 2)
}

// dupFile keeps a close-on-exec copy of fd, or returns nil if fd is not open.
func dupFile(fd int, name string) *os.File {
	copied, err := syscall.Dup(fd)
	if err != nil {
		return nil
	}
	syscall.CloseOnExec(copied)
	return os.NewFile(uintptr(copied), name)
}

// rotate shifts console.log to console.1.log and so on, as the startup log
// does, and returns the open flag for the new file.
func rotate(path string) int {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	numbered := func(i int) string { return fmt.Sprintf("%s.%d%s", stem, i, ext) }
	if _, err := os.Stat(path); err != nil {
		return os.O_TRUNC
	}
	_ = os.Remove(numbered(logsKept - 1))
	for i := logsKept - 2; i >= 1; i-- {
		_ = os.Rename(numbered(i), numbered(i+1))
	}
	if err := os.Rename(path, numbered(1)); err != nil {
		return os.O_APPEND
	}
	return os.O_TRUNC
}
