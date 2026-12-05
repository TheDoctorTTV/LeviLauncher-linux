//go:build !linux

// Package sysinfo writes an anonymous description of the system to the
// launcher's log with --debug. Only the Linux build implements it.
package sysinfo

func Log(string) {}

func Report(string) []string { return nil }

func LogWebKitRenderer() {}
