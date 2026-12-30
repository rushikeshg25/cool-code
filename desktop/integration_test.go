package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestWorkspacePages(t *testing.T) {
	for _, name := range []string{"Browser", "Subagents"} {
		s, press := keyboard(t)
		s.editor.SetText("unsent draft")
		press("U", key.ModShortcut|key.ModShift)
		btn := s.buttons["activity-"+name]
		if btn == nil {
			t.Errorf("Activity has no %s page", name)
			continue
		}
		btn.Click()
		press(key.NameF10, 0)
		if s.panel != name {
			t.Errorf("failed to open %s", name)
		}
		press(key.NameEscape, 0)
		if s.panel != "Activity" || s.editor.Text() != "unsent draft" {
			t.Error("lost parent or draft")
		}
	}
}

func TestChildStopAndDraft(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("draft")
	press("J", key.ModShortcut|key.ModShift)
	s.exploreTask.SetText("find handlers")
	press(key.NameReturn, 0)
	if s.current.action != "explore" || s.current.value != "find handlers" || s.editor.Text() != "draft" {
		t.Fatal("explore did not get an independent task")
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	s.receive(event{kind: "agents", text: "agent 1 - starting"})
	s.receive(event{kind: "childControl", stop: stop})
	press(key.NameF10, 0)
	s.buttons["stop-subagent-0"].Click()
	press(key.NameF10, 0)
	if ctx.Err() == nil || s.stopping {
		t.Fatal("individual stop affected the parent turn")
	}
	s.receive(event{kind: "agents"})
	if len(s.childStops) != 0 {
		t.Fatal("child handles leaked to another batch")
	}
	s.receive(event{kind: "done", state: &s.info})
	if s.panel != "Subagents" || s.exploreTask.Len() != 0 || s.editor.Text() != "draft" {
		t.Fatal("exploration completion lost the page or draft")
	}
}
func TestBrowserIsolation(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
	s.info.status.Mode = types.ModeAgent
	s.editor.SetText("draft")
	s.active = thread{id: "first"}
	press("B", key.ModShortcut|key.ModShift)
	if s.panel != "Browser" {
		t.Fatal("shortcut did not open Browser")
	}
	s.web.address.SetText("http://localhost:3000")
	press(key.NameReturn, 0)
	if s.current.action != "browser" || s.current.browser.URL != "" {
		t.Fatal("navigation retained raw URL or missed Enter")
	}
	j := <-s.jobs
	if j.req.browser.URL != "http://localhost:3000" {
		t.Fatal("worker missing URL")
	}
	s.receive(event{kind: "browser", preview: &tools.BrowserPreview{Image: image.NewRGBA(image.Rect(0, 0, 200, 100)), Location: j.req.browser.URL, Snapshot: "local page"}})
	s.browserActive = true
	s.receive(event{kind: "done", state: &s.info})
	press(key.NameF10, 0)
	if s.web.frame.Size().X == 0 || s.panel != "Browser" || s.editor.Text() != "draft" || len(s.messages) > 0 {
		t.Fatal("lost frame or contaminated chat")
	}
	s.exploreTask.SetText("first thread")
	switchTo(s, thread{id: "second"})
	if s.web.frame.Size().X != 0 || s.web.address.Len() != 0 || len(s.web.snapshot) != 0 || s.exploreTask.Len() != 0 {
		t.Fatal("browser or task data crossed threads")
	}
}
func TestBrowserGates(t *testing.T) {
	w, b := testWorkspace(t)
	var prompts int
	b.emit = func(e event) {
		if e.prompt != nil {
			prompts++
			e.prompt.reply <- decision{}
		}
	}
	nav := request{action: "browser", browser: tools.BrowserAction{Action: "navigate", URL: "http://127.0.0.1:1"}}
	p := w.active.proc
	for _, mode := range []types.AgentMode{types.ModeAsk, types.ModePlan} {
		p.SetMode(mode)
		if w.run(t.Context(), nav, b) == nil || prompts != 0 || p.BrowserActive() {
			t.Errorf("browser reached in %s mode", mode)
		}
	}
	p.SetMode(types.ModeAgent)
	if w.run(t.Context(), nav, b) == nil || prompts != 0 || p.BrowserActive() {
		t.Fatal("switching back to Agent bypassed Read only")
	}
	p.SetReadOnly(false)
	p.Permissions([]string{"deny", "browser"})
	if w.run(t.Context(), nav, b) == nil || prompts != 0 || p.BrowserActive() {
		t.Fatal("deny ignored")
	}
	p.Permissions([]string{"ask", "browser"})
	if w.run(t.Context(), nav, b) == nil || prompts != 1 || p.BrowserActive() {
		t.Fatal("decline ignored")
	}
	if err := w.run(t.Context(), request{action: "browser", browser: tools.BrowserAction{Action: "close"}}, b); err != nil || prompts != 1 {
		t.Fatal("close must always be possible")
	}
}

func TestBrowserSharedLive(t *testing.T) {
	if os.Getenv("COOLCODE_BROWSER_TEST") != "1" {
		t.Skip("requires Playwright CLI and Chrome")
	}
	w, b := testWorkspace(t)
	page := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		out.Header().Set("Content-Type", "text/html")
		fmt.Fprint(out, `<h1>Inspecting fixture</h1><script>document.querySelector('h1').textContent='Shared page'</script>`)
	}))
	defer page.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		last := body.Messages[len(body.Messages)-1]
		if last.Role == "user" {
			out.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(out, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"b1","type":"function","function":{"name":"browser","arguments":"{\"action\":\"snapshot\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		if last.Role != "tool" || !strings.Contains(last.Content, "Shared page") || !strings.Contains(last.Content, "UNTRUSTED") {
			t.Errorf("missing shared page: %v", last)
		}
		if body.Stream {
			out.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(out, "data: {\"choices\":[{\"delta\":{\"content\":\"Checked\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(out, `{"choices":[{"message":{"role":"assistant","content":"Checked"}}]}`)
	}))
	defer provider.Close()
	t.Setenv("COOLCODE_API_BASE_URL", provider.URL+"/v1")
	prompts, frames := 0, 0
	b.emit = func(e event) {
		if e.prompt != nil {
			prompts++
			e.prompt.reply <- decision{allow: true}
		}
		if e.preview != nil {
			frames++
			if e.preview.Image == nil || !strings.Contains(e.preview.Snapshot, "Shared page") || e.preview.Location != page.URL+"/" {
				t.Errorf("unexpected preview %q", e.preview.Location)
			}
		}
	}
	for _, r := range []request{{action: "model", provider: fixtureProvider, value: "gpt-5"}, {action: "mode", value: "agent"}, {action: "permissions", value: "ask browser"}, {action: "browser", browser: tools.BrowserAction{Action: "navigate", URL: page.URL + "/?temporary=1#frag"}}, {action: "query", value: "Read the page."}} {
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatalf("%s: %v", r.action, err)
		}
	}
	if prompts != 2 || frames != 2 {
		t.Fatalf("got %d prompts and %d previews", prompts, frames)
	}
	if err := w.run(t.Context(), request{action: "open"}, b); err != nil || w.info().browserActive {
		t.Fatal("new thread inherited the live session")
	}
}
