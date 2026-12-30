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
		t.Fatal("browser bypasses exploration or approval checks")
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

func TestBrowserAgentInput(t *testing.T) {
	for _, raw := range []string{
		`{"action":"point","x":0,"y":0}`, `{"action":"type","text":"sample"}`, `{"action":"drag","ref":"e3","to":"e4"}`,
		`{"action":"move","x":1279,"y":719}`, `{"action":"swipe","x":100,"y":200,"dx":-100}`, `{"action":"scroll","dy":-100}`,
	} {
		r := Run(Context{Browser: &Browser{}}, "browser", json.RawMessage(raw))
		if !r.Failed || !strings.Contains(r.LLMResult, "navigate to a page first") || DangerReason("browser", json.RawMessage(raw)) == "" {
			t.Fatalf("wrong gate for %s: %+v", raw, r)
		}
		if !RunReadOnly(Context{Browser: &Browser{}}, "browser", json.RawMessage(raw)).Failed {
			t.Fatal("subagent input allowed")
		}
	}
	for _, raw := range []string{
		`{"action":"point","x":1}`, `{"action":"point","x":null,"y":42}`, `{"action":"move","x":1280,"y":0}`,
		`{"action":"swipe","x":0,"y":0,"dx":-1}`, `{"action":"scroll","dy":4097}`, `{"action":"scroll","x":0,"dy":42}`, `{"action":"move","x":0,"y":720}`,
		`{"action":"drag","ref":"e2","to":"--config=other"}`, `{"action":"hover","ref":"#evil"}`, `{"action":"snapshot","offset":-1}`,
		`{"action":"click","ref":"e2","button":"--config=other"}`, `{"action":"mousedown"}`, `{"action":"eval"}`,
	} {
		r := Run(Context{Browser: &Browser{}}, "browser", json.RawMessage(raw))
		if !r.Failed || strings.Contains(r.LLMResult, "navigate to a page first") {
			t.Fatalf("accepted %s: %+v", raw, r)
		}
	}
}

func TestBrowserCompactChanges(t *testing.T) {
	var lines []string
	for i := 0; i < 350; i++ {
		lines = append(lines, "  - button \"Item "+itoa(i)+"\" [ref=e"+itoa(i)+"]")
	}
	full := strings.Join(lines, "\n")
	small := browserPage(full, 0)
	if len(small) > browserPageBytes+64 || !strings.Contains(small, "Use offset") || strings.Contains(small, "Item 349") {
		t.Fatal("unbounded snapshot")
	}
	if !strings.Contains(browserPage(full, 349), "Item 349") {
		t.Fatal("cannot reach later refs")
	}
	delta := browserChanges(full, strings.Replace(full, "Item 349", "Saved", 1))
	same := browserChanges(full, full)
	if !strings.Contains(delta, "Saved") || strings.Contains(delta, "Item 1") || len(delta) > 180 || len(same) > 100 {
		t.Fatal("repeated page content", delta, same)
	}
	t.Logf("350 controls: full=%d first=%d changed=%d unchanged=%d bytes", len(full), len(small), len(delta), len(same))
	if !strings.Contains(browserChanges(full, strings.Join(lines[:349], "\n")), "removed lines: 1") {
		t.Fatal("removal was invisible")
	}
	if generatedSnapshot.MatchString("- [Snapshot](./../other.yml)") || !generatedSnapshot.MatchString("- [Snapshot](./page-2026-12-30T00-00-00-000Z.yml)") {
		t.Fatal("unsafe snapshot path")
	}
}

func TestBrowserPointerLive(t *testing.T) {
	if os.Getenv("COOLCODE_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright CLI and Chrome")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<main style="height:2000px">
   <button style="position:absolute;left:0;top:0;width:120px;height:60px" onmouseover="note('hovered')" ondblclick="note('double')" oncontextmenu="event.preventDefault();note('right')" onclick="note('clicked')" onmousedown="down=true">First</button>
   <button style="position:absolute;left:200px;top:0;width:120px;height:60px" onmouseup="if(down) note('dropped');down=false">Second</button>
   <div style="margin-top:90px"><input type=checkbox onchange="note(this.checked?'enabled':'disabled')"><input type=text></div>
   <p id=output>Ready</p><p id=wheel></p><p id=offset></p></main>
   <script>let down=false;function note(s){document.querySelector('#output').textContent=s}
   // Hit-test the wheel before compositor scrolling can move its target.
   addEventListener("wheel",e=>document.getElementById("wheel").textContent="wheel "+e.deltaY+" "+e.target.tagName,{passive:false});
   addEventListener("scroll",()=>document.getElementById("offset").textContent="offset "+scrollY);</script>`))
	}))
	defer server.Close()
	b := &Browser{}
	defer b.Close()
	run := func(a BrowserAction, want string) string {
		t.Helper()
		args, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		result := Run(Context{Browser: b, Ctx: t.Context()}, "browser", args)
		if result.Failed || !strings.Contains(result.LLMResult, want) || !strings.Contains(result.LLMResult, beginUntrusted) || strings.Contains(result.LLMResult, "[Snapshot](") || strings.Contains(result.LLMResult, "secretQuery") {
			t.Fatalf("%s: %s", a.Action, result.LLMResult)
		}
		return result.LLMResult
	}
	if page := run(BrowserAction{Action: "navigate", URL: server.URL + "/?secretQuery=1"}, "Ready"); !strings.Contains(page, "Page "+server.URL+"/") {
		t.Fatal("missing destination")
	}
	if files, _ := filepath.Glob(filepath.Join(b.directory, "page-*.yml")); len(files) > 1 {
		t.Fatalf("action snapshot was not reused: %v", files)
	}
	out := run(BrowserAction{Action: "controls", Boxes: true}, "[box=0,0,120,60]")
	if strings.Contains(out, "Ready") {
		t.Fatal("controls included noninteractive text")
	}
	ref := func(label string) string {
		t.Helper()
		found := regexp.MustCompile(label + `[^\n]*\[ref=(e\d+)\]`).FindStringSubmatch(out)
		if len(found) != 2 {
			t.Fatalf("missing %s in %s", label, out)
		}
		return found[1]
	}
	first, second, check, input := ref("First"), ref("Second"), ref("checkbox"), ref("textbox")
	run(BrowserAction{Action: "hover", Ref: first}, "hovered")
	run(BrowserAction{Action: "point", X: 12, Y: 14}, "clicked")
	run(BrowserAction{Action: "point", X: 14, Y: 15, Button: "right"}, "right")
	run(BrowserAction{Action: "dblclick", Ref: first}, "double")
	run(BrowserAction{Action: "drag", Ref: first, To: second}, "dropped")
	run(BrowserAction{Action: "move", X: 25, Y: 10}, "hovered")
	run(BrowserAction{Action: "swipe", X: 25, Y: 10, DX: 200}, "dropped")
	run(BrowserAction{Action: "check", Ref: check}, "enabled")
	run(BrowserAction{Action: "uncheck", Ref: check}, "disabled")
	run(BrowserAction{Action: "click", Ref: input}, "textbox")
	run(BrowserAction{Action: "type", Text: "typed"}, "typed")
	if got := run(BrowserAction{Action: "scroll", X: 50, Y: 57, DY: 200}, "wheel 200 BUTTON"); !strings.Contains(got, "offset 200") {
		t.Fatal("page did not scroll", got)
	}
	run(BrowserAction{Action: "scroll", DY: -200}, "wheel -200")
	run(BrowserAction{Action: "snapshot"}, "offset 0")
	run(BrowserAction{Action: "move", X: 900, Y: 550}, "No accessible text changed")
	run(BrowserAction{Action: "find", Text: "FiRsT", Boxes: true}, "[box=")
}
