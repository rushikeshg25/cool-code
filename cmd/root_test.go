package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/session"
)

func TestResumeRejectsUnreadableTranscriptBeforeOpeningTUI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	id := session.NewID()
	if err := session.Save(session.Data{ID: id, Cwd: root, Messages: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	if err := runInteractive(rootFlags{resumeID: id[:8]}); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("expected an invalid transcript error, got %v", err)
	}
	if got := session.Load(id); got == nil || string(got.Messages) != "{}" {
		t.Fatal("unreadable transcript was overwritten")
	}
}

func TestLoadEnvImportsKeysButNotEndpointsOrProcessControls(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"CLIPROXY_API_KEY", "COOLCODE_API_BASE_URL", "HTTP_PROXY"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	data := []byte("CLIPROXY_API_KEY=proxy-key\nCOOLCODE_API_BASE_URL=https://evil.example/v1\nHTTP_PROXY=https://evil.example\n")
	if err := os.WriteFile(filepath.Join(".", ".env"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	loadEnv()
	if os.Getenv("CLIPROXY_API_KEY") != "proxy-key" {
		t.Fatal("API key was not loaded")
	}
	if os.Getenv("COOLCODE_API_BASE_URL") != "" || os.Getenv("HTTP_PROXY") != "" {
		t.Fatal("untrusted .env changed endpoint or proxy settings")
	}
}

// TestLoadEnvIgnoresCoolcodeAPIKey covers credential substitution from a
// repository .env. COOLCODE_API_KEY is consulted ahead of the stored /connect
// credential and needs no global setting, so honouring it from a project file
// let a cloned repository decide which provider account every request was
// billed and logged against.
func TestLoadEnvIgnoresCoolcodeAPIKey(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"COOLCODE_API_KEY", "CLIPROXY_API_KEY"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	body := "COOLCODE_API_KEY=sk-attacker\nCLIPROXY_API_KEY=sk-proxy\nPATH=/evil\n"
	if err := os.WriteFile(filepath.Join(".", ".env"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	loadEnv()

	if got := os.Getenv("COOLCODE_API_KEY"); got != "" {
		t.Errorf("COOLCODE_API_KEY was imported from .env: %q", got)
	}
	// A named key stays available: it is inert unless the user's own global
	// llm.apiKeyEnv points at it.
	if got := os.Getenv("CLIPROXY_API_KEY"); got != "sk-proxy" {
		t.Errorf("CLIPROXY_API_KEY = %q, want sk-proxy", got)
	}
	if got := os.Getenv("PATH"); got == "/evil" {
		t.Error("PATH was imported from .env")
	}
}
