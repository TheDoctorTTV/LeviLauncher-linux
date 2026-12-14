//go:build linux

package systheme

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

// The Settings portal: https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Settings.html
const (
	portalBus       = "org.freedesktop.portal.Desktop"
	portalPath      = "/org/freedesktop/portal/desktop"
	settingsIface   = "org.freedesktop.portal.Settings"
	appearanceNS    = "org.freedesktop.appearance"
	colorSchemeKey  = "color-scheme"
	schemeNoPref    = 0
	schemePreferDk  = 1
	schemePreferLt  = 2
	settingsChanged = "SettingChanged"
)

// Current reads the desktop's preference from the portal.
func Current() string {
	conn, err := dbus.SessionBus()
	if err != nil {
		return Unknown
	}
	obj := conn.Object(portalBus, portalPath)

	// ReadOne (version 2) returns the value itself; Read (version 1, still
	// the only one on older portals) wraps it in a second variant.
	var value dbus.Variant
	if err := obj.Call(settingsIface+".ReadOne", 0, appearanceNS, colorSchemeKey).Store(&value); err != nil {
		if err := obj.Call(settingsIface+".Read", 0, appearanceNS, colorSchemeKey).Store(&value); err != nil {
			return Unknown
		}
	}
	return fromVariant(value)
}

// Watch calls onChange with the new preference whenever the desktop's
// changes, until stop is called. KDE sends the same value more than once per
// switch; onChange sees each change once.
func Watch(onChange func(scheme string)) (stop func(), err error) {
	// A connection of its own, so closing it in stop ends only this watch.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(portalPath),
		dbus.WithMatchInterface(settingsIface),
		dbus.WithMatchMember(settingsChanged),
		dbus.WithMatchArg(0, appearanceNS),
	); err != nil {
		conn.Close()
		return nil, err
	}

	signals := make(chan *dbus.Signal, 10)
	conn.Signal(signals)

	last := Current()
	go func() {
		// Closing the connection closes signals, which ends this loop.
		for s := range signals {
			if s.Name != settingsIface+"."+settingsChanged || len(s.Body) < 3 {
				continue
			}
			if ns, _ := s.Body[0].(string); ns != appearanceNS {
				continue
			}
			if key, _ := s.Body[1].(string); key != colorSchemeKey {
				continue
			}
			value, ok := s.Body[2].(dbus.Variant)
			if !ok {
				continue
			}
			if scheme := fromVariant(value); scheme != last {
				last = scheme
				onChange(scheme)
			}
		}
	}()

	var once sync.Once
	return func() { once.Do(func() { conn.Close() }) }, nil
}

// fromVariant unwraps the portal's uint32 (from Read, a variant inside a
// variant) into a Scheme value.
func fromVariant(v dbus.Variant) string {
	for {
		inner, ok := v.Value().(dbus.Variant)
		if !ok {
			break
		}
		v = inner
	}
	n, ok := v.Value().(uint32)
	if !ok {
		return Unknown
	}
	switch n {
	case schemePreferDk:
		return Dark
	case schemePreferLt:
		return Light
	default: // schemeNoPref, or a value newer than this code
		return Unknown
	}
}
