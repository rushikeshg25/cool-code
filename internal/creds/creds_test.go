package creds

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSetAndGetAPIKey(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "credentials-dev.json")
	old := path
	path = func() string { return tmp }
	defer func() { path = old }()

	if got := APIKey("anthropic"); got != "" {
		t.Fatalf("expected no key, got %q", got)
	}
	if err := SetAPIKey("anthropic", "sk-test-123"); err != nil {
		t.Fatal(err)
	}
	if got := APIKey("anthropic"); got != "sk-test-123" {
		t.Fatalf("key = %q", got)
	}
	// A second provider must not clobber the first.
	if err := SetAPIKey("openai", "sk-oa"); err != nil {
		t.Fatal(err)
	}
	if APIKey("anthropic") != "sk-test-123" || APIKey("openai") != "sk-oa" {
		t.Fatal("keys clobbered on second SetAPIKey")
	}
	info, err := os.Stat(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("credentials file mode = %o, want 600", perm)
	}
}

func TestSetKeyPreservesOtherCredentialTypes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "credentials.json")
	old := path
	path = func() string { return p }
	t.Cleanup(func() { path = old })
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"version":2,"providers":{"legacy":{"oauth":{"id":"opaque"}},"google":{"profile":"keep","apiKey":"old"}}}`, `{"providers":`} {
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		err := SetAPIKey("google", "fixture")
		got, readErr := os.ReadFile(p)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !json.Valid([]byte(raw)) {
			if err == nil || string(got) != raw {
				t.Error("corrupt store overwritten")
			}
			continue
		}
		var saved struct {
			Version   int
			Providers map[string]struct {
				OAuth   struct{ ID string }
				Profile string
			}
		}
		if err != nil || json.Unmarshal(got, &saved) != nil {
			t.Fatalf("saving provider key failed: %v", err)
		}
		if saved.Version != 2 || saved.Providers["legacy"].OAuth.ID != "opaque" ||
			saved.Providers["google"].Profile != "keep" || APIKey("google") != "fixture" {
			t.Error("existing credential was lost")
		}
	}
}
