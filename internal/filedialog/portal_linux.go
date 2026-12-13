//go:build linux

package filedialog

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

// The FileChooser portal: https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.FileChooser.html
//
// A call returns at once with the path of a Request object; the picker's
// answer arrives later as that object's Response signal.
const (
	portalBus     = "org.freedesktop.portal.Desktop"
	portalPath    = "/org/freedesktop/portal/desktop"
	chooserIface  = "org.freedesktop.portal.FileChooser"
	requestIface  = "org.freedesktop.portal.Request"
	responseOK    = 0
	minDirVersion = 3 // the "directory" option of OpenFile
	minDirInOpen  = 4 // the "current_folder" option of OpenFile
)

// portalFilter is the portal's (sa(us)) filter: a name and its patterns,
// each a kind (0 for a glob, 1 for a MIME type) and a pattern.
type portalFilter struct {
	Name     string
	Patterns []portalPattern
}

type portalPattern struct {
	Kind    uint32
	Pattern string
}

func portalOpen(opts OpenOptions) ([]string, error) {
	return portalRequest("OpenFile", opts.Title, func(version uint32) (map[string]dbus.Variant, error) {
		options := map[string]dbus.Variant{
			"multiple": dbus.MakeVariant(opts.AllowsMultipleSelection),
		}
		if opts.CanChooseDirectories {
			if version < minDirVersion {
				return nil, fmt.Errorf("FileChooser portal version %d cannot pick folders", version)
			}
			options["directory"] = dbus.MakeVariant(true)
		} else {
			addFilters(options, opts.Filters)
		}
		if opts.Directory != "" && version >= minDirInOpen {
			options["current_folder"] = dbus.MakeVariant(nulTerminated(opts.Directory))
		}
		return options, nil
	})
}

func portalSave(opts SaveOptions) (string, error) {
	paths, err := portalRequest("SaveFile", opts.Title, func(uint32) (map[string]dbus.Variant, error) {
		options := map[string]dbus.Variant{}
		if name := filepath.Base(opts.Filename); opts.Filename != "" && name != "." && name != "/" {
			options["current_name"] = dbus.MakeVariant(name)
		}
		if opts.Directory != "" {
			options["current_folder"] = dbus.MakeVariant(nulTerminated(opts.Directory))
		}
		addFilters(options, opts.Filters)
		return options, nil
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// portalRequest calls a FileChooser method and waits for the user's answer.
// It returns an error only when the portal cannot be used, so the caller can
// fall back to another dialog; a cancelled picker is no paths and no error.
func portalRequest(method, title string, build func(version uint32) (map[string]dbus.Variant, error)) ([]string, error) {
	// A private connection: closing it drops the signal match with it.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	defer conn.Close()

	desktop := conn.Object(portalBus, portalPath)
	prop, err := desktop.GetProperty(chooserIface + ".version")
	if err != nil {
		return nil, fmt.Errorf("no FileChooser portal: %w", err)
	}
	var version uint32
	if err := prop.Store(&version); err != nil {
		return nil, fmt.Errorf("FileChooser portal version: %w", err)
	}
	options, err := build(version)
	if err != nil {
		return nil, err
	}

	token, err := handleToken()
	if err != nil {
		return nil, err
	}
	options["handle_token"] = dbus.MakeVariant(token)

	// Subscribe before calling: the portal may answer before Call returns.
	// The Request path is predictable from our bus name and the token.
	names := conn.Names()
	if len(names) == 0 {
		return nil, errors.New("session bus gave no unique name")
	}
	sender := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	handle := dbus.ObjectPath(portalPath + "/request/" + sender + "/" + token)
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	if err := watchResponse(conn, handle); err != nil {
		return nil, err
	}

	var got dbus.ObjectPath
	if err := desktop.Call(chooserIface+"."+method, 0, "", title, options).Store(&got); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	if got != handle {
		// Portals before 0.9 choose their own path.
		if err := watchResponse(conn, got); err != nil {
			return nil, err
		}
		handle = got
	}

	for sig := range signals {
		if sig.Path != handle || sig.Name != requestIface+".Response" || len(sig.Body) < 2 {
			continue
		}
		if code, _ := sig.Body[0].(uint32); code != responseOK {
			return nil, nil // 1: cancelled, 2: closed some other way
		}
		results, _ := sig.Body[1].(map[string]dbus.Variant)
		uris, _ := results["uris"].Value().([]string)
		return uriPaths(uris), nil
	}
	return nil, errors.New("session bus closed before the portal answered")
}

func watchResponse(conn *dbus.Conn, path dbus.ObjectPath) error {
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(requestIface),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return fmt.Errorf("watch portal response: %w", err)
	}
	return nil
}

// handleToken makes a token that is valid as an object path element.
func handleToken() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "levilauncher_" + hex.EncodeToString(b), nil
}

func addFilters(options map[string]dbus.Variant, filters []Filter) {
	var list []portalFilter
	for _, f := range filters {
		globs := patterns(f.Pattern)
		if len(globs) == 0 {
			continue
		}
		pf := portalFilter{Name: f.DisplayName}
		if pf.Name == "" {
			pf.Name = strings.Join(globs, ", ")
		}
		for _, g := range globs {
			pf.Patterns = append(pf.Patterns, portalPattern{Kind: 0, Pattern: g})
		}
		list = append(list, pf)
	}
	if len(list) == 0 {
		return
	}
	options["filters"] = dbus.MakeVariant(list)
	options["current_filter"] = dbus.MakeVariant(list[0])
}

// nulTerminated encodes a path as the portal's "ay": bytes ending in NUL.
func nulTerminated(path string) []byte {
	return append([]byte(path), 0)
}

// uriPaths turns the portal's file:// URIs into local paths.
func uriPaths(uris []string) []string {
	paths := make([]string, 0, len(uris))
	for _, raw := range uris {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || u.Path == "" {
			continue
		}
		paths = append(paths, u.Path)
	}
	return paths
}
