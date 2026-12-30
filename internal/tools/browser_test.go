package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestBrowserCommandValidation(t *testing.T) {
	for _, a := range []BrowserAction{{Action: "navigate", URL: "file:///etc/passwd"}, {Action: "navigate", URL: "javascript:alert(1)"}, {Action: "navigate", URL: "https://user:pass@example.com"}, {Action: "click", Ref: "getByRole('button')"}, {Action: "run-code"}, {Action: "press", Key: "Control+L"}} {
		if _, err := browserCommand(a); err == nil {
			t.Fatalf("accepted %#v", a)
		}
	}
	args, err := browserCommand(BrowserAction{Action: "fill", Ref: "e12", Text: "--config=/tmp/evil"})
	if err != nil || strings.Join(args, "|") != "fill|--|e12|--config=/tmp/evil" {
		t.Fatalf("unsafe argv: %v %v", args, err)
	}
	r := RunReadOnly(Context{}, "browser", json.RawMessage(`{"action":"navigate","url":"http://localhost:3000"}`))
	if !r.Failed || DangerReason("browser", json.RawMessage(`{"action":"click","ref":"e1"}`)) == "" {
		t.Fatal("browser bypasses mode/approval checks")
	}
}
func TestBrowserIsLazyAndMissingDependencyIsActionable(t *testing.T) {
	b := &Browser{}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	_, err := b.Run(context.Background(), BrowserAction{Action: "navigate", URL: "https://example.com"})
	if err == nil || !strings.Contains(err.Error(), "npm install") || b.started || b.directory != "" {
		t.Fatalf("%v %#v", err, b)
	}
}
func TestBrowserOutputBound(t *testing.T) {
	var out browserOutput
	s := strings.Repeat("a", 2*1024*1024)
	n, err := out.Write([]byte(s))
	if err != nil || n != len(s) || out.Len() != 1024*1024 {
		t.Fatal("unbounded output")
	}
}

// Opt-in: requires a user-installed playwright-cli and Chrome, never installs them.
func TestBrowserLive(t *testing.T) {
	if os.Getenv("COOLCODE_BROWSER_TEST") != "1" {
		t.Skip("set COOLCODE_BROWSER_TEST=1 with Playwright CLI and Chrome installed")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<main><h1>Browser fixture</h1><label>Name<input id="name"></label><button onclick="document.querySelector('#result').textContent=document.querySelector('#name').value; console.log('fixture clicked')">Apply</button><p id="result"></p><script>document.querySelector('h1').textContent='Rendered by JavaScript'</script></main>`))
	}))
	defer server.Close()
	b := &Browser{}
	defer func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	}()
	run := func(a BrowserAction) string {
		t.Helper()
		out, err := b.Run(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := run(BrowserAction{Action: "navigate", URL: server.URL})
	if !strings.Contains(out, "Rendered by JavaScript") {
		t.Fatal(out)
	}
	ref := func(kind string) string {
		t.Helper()
		match := regexp.MustCompile(kind + `[^\n]*\[ref=(e\d+)\]`).FindStringSubmatch(out)
		if len(match) != 2 {
			t.Fatalf("no %s ref: %s", kind, out)
		}
		return match[1]
	}
	input, button := ref("textbox"), ref("button")
	run(BrowserAction{Action: "fill", Ref: input, Text: "--config=literal text"})
	out = run(BrowserAction{Action: "click", Ref: button})
	if !strings.Contains(out, "--config=literal text") {
		t.Fatal(out)
	}
	if !strings.Contains(run(BrowserAction{Action: "find", Text: "literal text"}), "literal text") {
		t.Fatal("find lost text")
	}
	if !strings.Contains(run(BrowserAction{Action: "console"}), "fixture clicked") {
		t.Fatal("missing console output")
	}
	run(BrowserAction{Action: "network"})
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	_, cancelErr := b.Run(ctx, BrowserAction{Action: "navigate", URL: server.URL + "/slow"})
	cancel()
	if !errors.Is(cancelErr, context.DeadlineExceeded) || b.started {
		t.Fatalf("cancelled navigation kept browser alive: %v", cancelErr)
	}
	run(BrowserAction{Action: "navigate", URL: server.URL})
	directory := b.directory
	raw, err := os.ReadFile(filepath.Join(directory, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"isolated":true`) || !strings.Contains(string(raw), `"headless":true`) {
		t.Fatal(string(raw))
	}
	run(BrowserAction{Action: "close"})
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("temporary directory remains: %v", err)
	}
}

func TestBrowserErrorsAreUntrusted(t *testing.T) {
	result := Run(Context{Browser: &Browser{}}, "browser", json.RawMessage(`{"action":"snapshot"}`))
	if !result.Failed || !strings.Contains(result.LLMResult, beginUntrusted) {
		t.Fatal(result)
	}
}

func TestBrowserApprovalText(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{`{"action":"navigate","url":"http://localhost:3000"}`, "http://localhost:3000"},
		{`{"action":"point","x":23,"y":51}`, "23, 51"},
		{`{"action":"press","key":"Enter"}`, "Enter"},
		{`{"action":"fill","ref":"e4","text":"example text"}`, "example text"},
	} {
		reason := DangerReason("browser", json.RawMessage(tc.args))
		if strings.Contains(reason, "{") || !strings.Contains(reason, tc.want) {
			t.Errorf("unclear approval: %q", reason)
		}
	}
}

func TestBrowserDesktopOnlyInput(t *testing.T) {
	for _, raw := range []string{`{"action":"point","x":20,"y":40}`, `{"action":"type","text":"sample"}`} {
		result := Run(Context{Browser: &Browser{}}, "browser", json.RawMessage(raw))
		if !result.Failed || !strings.Contains(result.LLMResult, "references") {
			t.Fatalf("agent reached manual control %q", raw)
		}
	}
	if _, err := browserCommand(BrowserAction{Action: "point", X: -1}); err == nil {
		t.Error("accepted invalid coordinate")
	}
}

func TestBrowserHistoryLive(t *testing.T) {
	if os.Getenv("COOLCODE_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright CLI and Chrome")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<h1>" + r.URL.Path + "</h1>"))
	}))
	defer page.Close()
	b := &Browser{}
	defer b.Close()
	for _, test := range []struct{ action, path string }{
		{"navigate", "/one"}, {"navigate", "/two"}, {"back", "/one"}, {"forward", "/two"}, {"reload", "/two"},
	} {
		a := BrowserAction{Action: test.action}
		if test.action == "navigate" {
			a.URL = page.URL + test.path
		}
		if _, err := b.Run(t.Context(), a); err != nil {
			t.Fatalf("%s: %v", a.Action, err)
		}
		if b.location != page.URL+test.path || !strings.Contains(b.latest, test.path) {
			t.Fatalf("%s resulted in %q, snapshot %q", a.Action, b.location, b.latest)
		}
	}
	frame, err := b.Preview(t.Context())
	if err != nil || frame.Image == nil {
		t.Fatalf("preview failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.directory, "viewport.png")); !os.IsNotExist(err) {
		t.Fatal("preview remained on disk")
	}
}
