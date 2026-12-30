package voice

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func privateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestVerifiedDownloads(t *testing.T) {
	privateHome(t)
	content := "GGUFabcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, content) }))
	defer server.Close()
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	for _, test := range []struct {
		size   int64
		digest string
		ok     bool
	}{
		{10, hash, true}, {10, "bad", false}, {9, hash, false}, {11, hash, false},
	} {
		path, err := download(t.Context(), server.URL, test.size, test.digest, nil)
		if test.ok != (err == nil) {
			t.Fatalf("unexpected download outcome for %d bytes: %v", test.size, err)
		}
		if test.ok {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != content {
				t.Fatal("damaged download")
			}
			os.Remove(path)
		}
	}
	base, _ := root()
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatal("partial downloads were retained")
	}
}

func TestExternalModelIsNeverCopiedOrRemoved(t *testing.T) {
	home := privateHome(t)
	m := Model{File: "fixture.gguf", Size: 5}
	dir := filepath.Join(home, ".t3", "userdata", "speech", "models")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, m.File)
	if err := os.WriteFile(path, []byte("GGUF!"), 0600); err != nil {
		t.Fatal(err)
	}
	if m.Locate() != path || Validate(path) != nil {
		t.Fatal("existing model not detected")
	}
	if _, err := os.Stat(filepath.Join(home, ".coolcode")); !os.IsNotExist(err) {
		t.Fatal("model search wrote to disk")
	}
	if err := os.WriteFile(path, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if Validate(path) == nil || Validate(m.File) == nil {
		t.Fatal("accepted invalid GGUF or relative file")
	}
}

func TestAbortedOrShortDictationStartsNoWorker(t *testing.T) {
	var engine Engine
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := engine.Transcribe(ctx, Options{}, make([]byte, 10000)); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := engine.Transcribe(t.Context(), Options{}, []byte{1, 2}); err == nil || engine.process != nil {
		t.Fatal("started a worker for a short clip")
	}
}

func TestInstallLive(t *testing.T) {
	if os.Getenv("COOLCODE_VOICE_TEST") != "1" {
		t.Skip("requires downloading the native engine and Moonshine Tiny")
	}
	privateHome(t)
	if err := Install(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if !Ready() {
		t.Fatal("runtime not extracted")
	}
	m := Catalog[len(Catalog)-1]
	path, err := m.Download(t.Context(), nil)
	if err != nil || m.Locate() != path || Validate(path) != nil {
		t.Fatalf("downloaded model unavailable: %v", err)
	}
}
