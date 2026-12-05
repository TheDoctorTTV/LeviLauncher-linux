//go:build !linux

// Package debugconsole saves the launcher's terminal output to a file. Only
// the Linux build implements it; elsewhere it does nothing.
package debugconsole

const FileName = "console.log"

func Supported() bool { return false }

func Path() string { return "" }

func Active() bool { return false }

func Start() (string, error) { return "", nil }

func Stop() {}
