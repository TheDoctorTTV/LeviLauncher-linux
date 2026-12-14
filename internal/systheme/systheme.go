// Package systheme reports whether the desktop prefers a light or dark theme,
// for the "Follow system" theme mode.
//
// On Linux the web view's prefers-color-scheme is not enough: WebKitGTK takes
// it from GTK3's gtk-application-prefer-dark-theme, which on Wayland GTK3
// reads once from settings.ini at startup and never updates. KDE Plasma, GNOME
// and COSMIC publish the real preference, live, through the XDG desktop
// portal's org.freedesktop.appearance color-scheme setting; this package reads
// and watches that instead.
package systheme

// Event is the frontend event sent when the desktop's preference changes. Its
// data is one of the Scheme values below.
const Event = "system-theme-changed"

// The preference, as the frontend receives it. Unknown means the desktop has
// no preference or does not publish one (no portal, or a portal backend
// without the setting): the frontend then falls back to prefers-color-scheme.
const (
	Dark    = "dark"
	Light   = "light"
	Unknown = ""
)
