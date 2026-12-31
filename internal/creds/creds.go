// Package creds stores provider API keys in ~/.coolcode/credentials-dev.json so
// users can connect providers via /connect instead of exporting env vars.
package creds

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// entry holds the stored secret for one provider.
type entry struct {
	APIKey string `json:"apiKey"`
}

type file struct {
	root      map[string]json.RawMessage
	providers map[string]json.RawMessage
}

// path returns the credentials file location; overridable for tests.
var path = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".coolcode", "credentials-dev.json")
}

func load() (file, error) {
	var f file
	p := path()
	if p == "" {
		return f, os.ErrNotExist
	}
	parent, err := os.Lstat(filepath.Dir(p))
	if err != nil {
		return f, err
	}
	if !parent.IsDir() {
		return f, os.ErrPermission
	}
	info, err := os.Lstat(p)
	if err != nil {
		return f, err
	}
	if !info.Mode().IsRegular() {
		return f, os.ErrPermission
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return f, err
	}
	if err = json.Unmarshal(raw, &f.root); err != nil {
		return f, err
	}
	if err := json.Unmarshal(f.root["providers"], &f.providers); err != nil || f.providers == nil {
		return f, os.ErrInvalid
	}
	return f, nil
}

// APIKey returns the stored key for a provider, or "".
func APIKey(provider string) string {
	f, err := load()
	if err != nil {
		return ""
	}
	var e entry
	if json.Unmarshal(f.providers[provider], &e) != nil {
		return ""
	}
	return e.APIKey
}

// SetAPIKey stores a provider key, creating the file with 0600 permissions.
func SetAPIKey(provider, key string) error {
	p := path()
	if p == "" {
		return os.ErrNotExist
	}
	f, err := load()
	if os.IsNotExist(err) {
		f.root = make(map[string]json.RawMessage)
		f.providers = make(map[string]json.RawMessage)
	} else if err != nil {
		return err
	}
	// Keep credentials from other login methods intact, including opaque fields.
	fields := make(map[string]json.RawMessage)
	if raw, ok := f.providers[provider]; ok {
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return os.ErrInvalid
		}
	}
	fields["apiKey"], err = json.Marshal(key)
	if err != nil {
		return err
	}
	f.providers[provider], err = json.Marshal(fields)
	if err != nil {
		return err
	}
	f.root["providers"], err = json.Marshal(f.providers)
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return os.ErrPermission
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f.root, "", "  ")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return os.ErrPermission
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(append(data, '\n'))
	err = tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// Path exposes the credentials file location for user-facing messages.
func Path() string { return path() }
