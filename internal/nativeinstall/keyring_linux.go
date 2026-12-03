package nativeinstall

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/liteldev/LeviLauncher/internal/apppath"
	"github.com/liteldev/LeviLauncher/internal/fsx"
)

// The per-directory cache keys live in the desktop's Secret Service
// (GNOME Keyring, KWallet, KeePassXC, ...), as they live in the Keychain on
// macOS. Without one -- a bare window manager, or a locked keyring the user
// declines to open -- they fall back to a file only the user can read.

const (
	secretService     = "org.freedesktop.secrets"
	secretPath        = dbus.ObjectPath("/org/freedesktop/secrets")
	secretApplication = "org.levimc.levilauncher.native-cache"
	secretPromptWait  = 2 * time.Minute
)

type secretValue struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

var errNoProtectedKey = errors.New("protected cache key not found")

func systemProtectedKey(account string, create bool) ([]byte, error) {
	key, err := secretServiceKey(account, create)
	if err == nil || errors.Is(err, errNoProtectedKey) && !create {
		return key, err
	}
	// Prefer a key that already sits in the fallback file, then create one.
	return fileProtectedKey(account, create)
}

func secretServiceKey(account string, create bool) ([]byte, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	service := conn.Object(secretService, secretPath)
	var output dbus.Variant
	var session dbus.ObjectPath
	if err := service.Call("org.freedesktop.Secret.Service.OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &session); err != nil {
		return nil, err
	}
	defer conn.Object(secretService, session).Call("org.freedesktop.Secret.Session.Close", 0)

	attributes := map[string]string{"application": secretApplication, "account": account}
	var unlocked, locked []dbus.ObjectPath
	if err := service.Call("org.freedesktop.Secret.Service.SearchItems", 0, attributes).Store(&unlocked, &locked); err != nil {
		return nil, err
	}
	if len(unlocked) == 0 && len(locked) > 0 {
		opened, err := unlockSecrets(conn, locked[:1])
		if err != nil {
			return nil, err
		}
		unlocked = opened
	}
	if len(unlocked) > 0 {
		var secret secretValue
		if err := conn.Object(secretService, unlocked[0]).Call("org.freedesktop.Secret.Item.GetSecret", 0, session).Store(&secret); err != nil {
			return nil, err
		}
		key, err := hex.DecodeString(strings.TrimSpace(string(secret.Value)))
		clear(secret.Value)
		if err != nil || len(key) != 32 {
			return nil, errors.New("invalid protected cache key in the Secret Service")
		}
		return key, nil
	}
	if !create {
		return nil, errNoProtectedKey
	}

	var collection dbus.ObjectPath
	if err := service.Call("org.freedesktop.Secret.Service.ReadAlias", 0, "default").Store(&collection); err != nil {
		return nil, err
	}
	if collection == "/" {
		return nil, errors.New("the Secret Service has no default collection")
	}
	if _, err := unlockSecrets(conn, []dbus.ObjectPath{collection}); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := []byte(hex.EncodeToString(key))
	defer clear(encoded)
	properties := map[string]dbus.Variant{
		"org.freedesktop.Secret.Item.Label":      dbus.MakeVariant("LeviLauncher account cache"),
		"org.freedesktop.Secret.Item.Attributes": dbus.MakeVariant(attributes),
	}
	var item, prompt dbus.ObjectPath
	call := conn.Object(secretService, collection).Call("org.freedesktop.Secret.Collection.CreateItem", 0,
		properties, secretValue{Session: session, Value: encoded, ContentType: "text/plain"}, true)
	if err := call.Store(&item, &prompt); err != nil {
		clear(key)
		return nil, err
	}
	if prompt != "/" {
		if _, err := waitForPrompt(conn, prompt); err != nil {
			clear(key)
			return nil, err
		}
	}
	return key, nil
}

// unlockSecrets unlocks objects, showing the keyring's own prompt if needed.
func unlockSecrets(conn *dbus.Conn, objects []dbus.ObjectPath) ([]dbus.ObjectPath, error) {
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := conn.Object(secretService, secretPath).Call("org.freedesktop.Secret.Service.Unlock", 0, objects).Store(&unlocked, &prompt); err != nil {
		return nil, err
	}
	if prompt == "/" {
		return unlocked, nil
	}
	result, err := waitForPrompt(conn, prompt)
	if err != nil {
		return nil, err
	}
	if paths, ok := result.Value().([]dbus.ObjectPath); ok {
		return paths, nil
	}
	return objects, nil
}

func waitForPrompt(conn *dbus.Conn, prompt dbus.ObjectPath) (dbus.Variant, error) {
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(prompt), dbus.WithMatchInterface("org.freedesktop.Secret.Prompt"), dbus.WithMatchMember("Completed")); err != nil {
		return dbus.Variant{}, err
	}
	signals := make(chan *dbus.Signal, 4)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	if err := conn.Object(secretService, prompt).Call("org.freedesktop.Secret.Prompt.Prompt", 0, "").Err; err != nil {
		return dbus.Variant{}, err
	}
	timeout := time.After(secretPromptWait)
	for {
		select {
		case signal := <-signals:
			if signal.Path != prompt || signal.Name != "org.freedesktop.Secret.Prompt.Completed" || len(signal.Body) < 2 {
				continue
			}
			if dismissed, _ := signal.Body[0].(bool); dismissed {
				return dbus.Variant{}, errors.New("the keyring prompt was dismissed")
			}
			result, _ := signal.Body[1].(dbus.Variant)
			return result, nil
		case <-timeout:
			return dbus.Variant{}, errors.New("the keyring prompt timed out")
		}
	}
}

// fileProtectedKey keeps the key in <AccountsDir>/.keys/<account>, mode 0600.
func fileProtectedKey(account string, create bool) ([]byte, error) {
	if _, err := hex.DecodeString(account); err != nil || account == "" {
		return nil, errors.New("invalid protected cache account")
	}
	dir := filepath.Join(apppath.AccountsDir(), ".keys")
	path := filepath.Join(dir, account)
	if data, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(data)))
		clear(data)
		if err != nil || len(key) != 32 {
			return nil, errors.New("invalid protected cache key file")
		}
		return key, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if !create {
		return nil, errNoProtectedKey
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := fsx.WriteFileAtomic(path, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
		clear(key)
		return nil, fmt.Errorf("store protected cache key: %w", err)
	}
	return key, nil
}
