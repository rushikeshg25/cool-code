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

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestWorkspacePages(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("unsent draft")
	press("U", key.ModShortcut|key.ModShift)
	if s.buttons["activity-Subagents"] != nil || s.buttons["subagents"] != nil || s.buttons["agent"] != nil {
		t.Fatal("empty threads should have no agent launcher")
	}
	s.buttons["activity-Browser"].Click()
	press(key.NameF10, 0)
	if s.panel != "Browser" {
		t.Fatal("failed to open Browser")
	}
	press(key.NameEscape, 0)
	if s.panel != "Activity" || s.editor.Text() != "unsent draft" {
		t.Error("lost parent or draft")
	}
}

func TestChildStopAndDraft(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("ask two agents to find handlers")
	press(key.NameReturn, 0)
	if s.current.action != "query" {
		t.Fatal("prompt did not go through chat")
	}
	s.editor.SetText("draft")
	first, stopFirst := context.WithCancel(t.Context())
	second, stopSecond := context.WithCancel(t.Context())
	defer stopFirst()
	defer stopSecond()
	b := &bridge{emit: s.receive}
	send := func(i int, state, report string, stop context.CancelFunc) {
		b.SubagentProgress(agent.SubagentProgress{Index: i, ID: fmt.Sprint(i), Task: "same task", State: state, Report: report, Stop: stop})
	}
	send(3, "starting", "", stopFirst)
	send(5, "starting", "", stopSecond)
	send(3, "checking glob", "", nil)
	press(key.NameF10, 0)
	if s.panel != "" || len(s.crew.runs) != 2 {
		t.Fatal("the agent took focus or lost a sibling")
	}
	a, z := s.crew.runs[0], s.crew.runs[1]
	if a.name == z.name || len(a.tools) != 1 || len(z.tools) != 0 {
		t.Fatal("agent identities were mixed")
	}
	s.buttons["agent-previous"].Click()
	press(key.NameF10, 0)
	if !s.split || s.crew.current() != a || s.panel != agentPanel {
		t.Fatal("agent did not dock beside the draft")
	}
	s.buttons["stop-agent"].Click()
	press(key.NameF10, 0)
	if first.Err() == nil || second.Err() != nil || s.stopping {
		t.Fatal("individual stop affected the parent or sibling")
	}
	send(5, "completed", "second answer", nil)
	if z.report != "second answer" || z.stop != nil || s.crew.current() != a {
		t.Fatal("early result lost or changed selection")
	}
	s.buttons["pick-agent"].Click()
	press(key.NameF10, 0)
	s.buttons["agent-choice-"+z.name].Click()
	press(key.NameF10, 0)
	if s.crew.current() != z {
		t.Fatal("agent menu did not switch reports")
	}
	send(3, "cancelled", "stopped", nil)
	b.SubagentResult(3, "same task", "stopped", true)
	b.SubagentResult(5, "same task", "second answer", false)
	if len(s.crew.batch) != 0 || s.messages[0].child != a || s.messages[1].child != z {
		t.Fatal("ordered transcript lost identities or retained stop handles")
	}
	send(3, "starting", "", stopSecond)
	send(3, "failed", "error", nil)
	b.SubagentResult(3, "same task", "error", true)
	if s.messages[2].child == a || a.status() != "Stopped" || s.messages[2].child.status() != "Failed" {
		t.Fatal("later batch reused a child")
	}
	s.receive(event{kind: "done", state: &s.info})
	if s.panel != agentPanel || s.editor.Text() != "draft" || s.crew.current() != z {
		t.Fatal("lost the selected report or draft")
	}
	press("B", key.ModShortcut|key.ModShift)
	if s.panel != "Browser" || !s.split {
		t.Fatal("browser not reachable from agent pane")
	}
	press("J", key.ModShortcut|key.ModShift)
	if s.panel != agentPanel || !s.split {
		t.Fatal("agent shortcut failed")
	}
}

func TestDirectAgentCommand(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("/explore find handlers")
	press(key.NameReturn, 0)
	if s.panel != "" || s.current.action != "explore" || s.current.value != "find handlers" {
		t.Fatal("expected a direct investigation from the composer")
	}
	s.receive(event{kind: "child", child: agent.SubagentProgress{Index: -1, Task: "find handlers", State: "starting"}})
	press("J", key.ModShortcut|key.ModShift)
	if !s.split || s.panel != agentPanel || !s.crew.current().manual {
		t.Fatal("missing direct investigation")
	}
	s.buttons["stop-agent"].Click()
	press(key.NameF10, 0)
	if !s.stopping {
		t.Fatal("could not cancel the direct investigation")
	}
}

func TestAgentHistoryNames(t *testing.T) {
	s, press := keyboard(t)
	page := func(kind string) event {
		return event{kind: kind, name: "thread", messages: []entry{{role: "Tool · spawn_agent"}}, children: []agent.SubagentProgress{{ID: "c1", Task: "test", State: "completed", Report: "answer"}}}
	}
	s.receive(page("history"))
	first := s.crew.current()
	if first == nil || first.report != "answer" || s.messages[0].child != first {
		t.Fatal("missing saved report")
	}
	s.receive(page("older"))
	if s.crew.current() != first || s.messages[1].child != first || s.messages[0].child.name == first.name {
		t.Fatal("pagination mixed reports")
	}
	s.receive(page("history"))
	if first.name != s.crew.current().name || len(s.crew.runs) != 1 {
		t.Fatal("name changed when the thread reopened")
	}
	press(key.NameF10, 0)
	s.buttons["inspect-child0"].Click()
	press(key.NameF10, 0)
	if s.crew.selected != s.messages[0].child || s.panel != agentPanel {
		t.Fatal("saved chat row did not open the correct report")
	}
	switchTo(s, thread{id: "other"})
	if s.crew.current() != nil || s.panel != "" {
		t.Fatal("agent leaked into another thread")
	}
}

func TestBrowserIsolation(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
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
	s.crew.update(s.active.id, agent.SubagentProgress{Task: "first thread", State: "completed"})
	switchTo(s, thread{id: "second"})
	if s.web.frame.Size().X != 0 || s.web.address.Len() != 0 || len(s.web.snapshot) != 0 || s.crew.current() != nil {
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
		fmt.Fprint(out, `<button style="position:absolute;top:0;left:0;width:100px;height:50px" onclick="this.textContent='Clicked by agent'">Try</button><h1>Inspecting fixture</h1><script>document.querySelector('h1').textContent='Shared page'</script>`)
	}))
	defer page.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
			Stream   bool
			Tools    []struct {
				Function struct {
					Name       string
					Parameters json.RawMessage
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		var schema string
		for _, tool := range body.Tools {
			if tool.Function.Name == "browser" {
				schema = string(tool.Function.Parameters)
			}
		}
		if !strings.Contains(schema, `"swipe"`) {
			t.Error("live controls missing")
		}
		last := body.Messages[len(body.Messages)-1]
		call := func(id, args string) {
			msg := map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]any{"name": "browser", "arguments": args}}}}
			key := "message"
			if body.Stream {
				key = "delta"
				out.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(out, "data: ")
			}
			if err := json.NewEncoder(out).Encode(map[string]any{"choices": []any{map[string]any{key: msg}}}); err != nil {
				t.Error(err)
			}
			if body.Stream {
				fmt.Fprint(out, "\ndata: [DONE]\n\n")
			}
		}
		if last.Role == "user" {
			call("b1", `{"action":"snapshot","boxes":true}`)
			return
		}
		if last.Role == "tool" && strings.Contains(last.Content, "Shared page") && !strings.Contains(last.Content, "Clicked by agent") {
			if !strings.Contains(last.Content, "UNTRUSTED") || !strings.Contains(last.Content, "[box=0,0,100,50]") {
				t.Errorf("missing target: %v", last)
			}
			call("b2", `{"action":"point","x":25,"y":16}`)
			return
		}
		if last.Role != "tool" || !strings.Contains(last.Content, "Clicked by agent") || !strings.Contains(last.Content, "UNTRUSTED") {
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
			if frames == 3 && (!e.preview.Positioned || e.preview.Pointer != image.Pt(25, 16) || !strings.Contains(e.preview.Snapshot, "Clicked by agent")) {
				t.Error("desktop failed to show the agent click")
			}
			if e.preview.Image == nil || !strings.Contains(e.preview.Snapshot, "Shared page") || e.preview.Location != page.URL+"/" {
				t.Errorf("unexpected preview %q", e.preview.Location)
			}
		}
	}
	for _, r := range []request{{action: "model", provider: fixtureProvider, value: "gpt-5"}, {action: "permissions", value: "ask browser"}, {action: "browser", browser: tools.BrowserAction{Action: "navigate", URL: page.URL + "/?temporary=1#frag"}}, {action: "query", value: "Click Try on the page."}} {
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatalf("%s: %v", r.action, err)
		}
	}
	if prompts != 3 || frames != 3 {
		t.Fatalf("got %d prompts and %d previews", prompts, frames)
	}
	if err := w.run(t.Context(), request{action: "open"}, b); err != nil || w.info().browserActive {
		t.Fatal("new thread inherited the live session")
	}
}

func TestPreviewPointerGestures(t *testing.T) {
	var p browserPointer
	send := func(k pointer.Kind, x, y int, buttons pointer.Buttons) (tools.BrowserAction, bool) {
		return p.action(pointer.Event{Kind: k, Position: f32.Pt(float32(x), float32(y)), Buttons: buttons, Scroll: f32.Pt(0, -120)}, image.Pt(640, 360), image.Pt(1280, 720))
	}
	if _, ok := send(pointer.Press, 12, 13, pointer.ButtonPrimary); ok {
		t.Fatal("press dispatched before release")
	}
	if a, ok := send(pointer.Release, 12, 13, 0); !ok || a.Action != "point" || a.X != 24 || a.Y != 26 {
		t.Fatal(a)
	}
	send(pointer.Press, 25, 50, pointer.ButtonPrimary)
	if a, ok := send(pointer.Release, 75, 10, 0); !ok || a.Action != "swipe" || a.DX != 100 || a.DY != -80 {
		t.Fatal(a)
	}
	send(pointer.Press, 24, 28, pointer.ButtonSecondary)
	if a, ok := send(pointer.Release, 24, 28, 0); !ok || a.Button != "right" {
		t.Fatal(a)
	}
	if a, ok := send(pointer.Scroll, 24, 28, 0); !ok || a.Action != "scroll" || a.DY != -120 || a.X != 48 || a.Y != 56 {
		t.Fatal(a)
	}
	send(pointer.Press, 50, 80, pointer.ButtonPrimary)
	if _, ok := send(pointer.Release, 650, 400, 0); ok {
		t.Fatal("out of bounds drag issued")
	}
	send(pointer.Press, 50, 80, pointer.ButtonPrimary)
	send(pointer.Cancel, 0, 0, 0)
	if _, ok := send(pointer.Release, 60, 40, 0); ok {
		t.Fatal("cancelled drag issued")
	}
}

// Exercise the real processor, worker bridge and history reader. The local
// fixture supplies a tool request and a child answer without a live account.
func TestAgentPromptAndResume(t *testing.T) {
	w, b := testWorkspace(t)
	provider := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("provider request: %v", err)
			out.WriteHeader(400)
			return
		}
		m := req.Messages[len(req.Messages)-1]
		result := `{"role":"assistant","content":"Combined."}`
		if m.Role == "user" {
			if m.Content == "check the project" {
				result = `{"role":"assistant","content":"Child report."}`
			} else {
				result = `{"role":"assistant","tool_calls":[{"index":0,"id":"run-1","type":"function","function":{"name":"spawn_agent","arguments":"{\"task\":\"check the project\"}"}}]}`
			}
		}
		if req.Stream {
			out.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(out, "data: {\"choices\":[{\"delta\":%s}]}\n\ndata: [DONE]\n\n", result)
		} else {
			fmt.Fprintf(out, `{"choices":[{"message":%s}]}`, result)
		}
	}))
	defer provider.Close()
	t.Setenv("COOLCODE_API_BASE_URL", provider.URL+"/v1")
	s := &screen{info: w.info()}
	events := make(chan event, 128)
	b.emit = func(e event) { events <- e }
	run := func(req request) {
		t.Helper()
		if err := w.run(t.Context(), req, b); err != nil {
			t.Fatal(err)
		}
		for len(events) > 0 {
			s.receive(<-events)
		}
		s.info = w.info()
	}
	run(request{action: "model", provider: fixtureProvider, value: "gpt-5"})
	run(request{action: "query", value: "Use an agent to check the project."})
	a := s.crew.current()
	if a == nil || a.task != "check the project" || a.report != "Child report." || a.stop != nil || a.running() {
		t.Fatalf("did not receive a completed child: %+v", a)
	}
	id := s.active.id
	run(request{action: "open"})
	if s.crew.current() != nil {
		t.Fatal("agent from another thread was visible")
	}
	run(request{action: "open", value: id})
	if current := s.crew.current(); current == nil || current.name != a.name || current.report != a.report {
		t.Fatalf("lost report after resume: %+v", current)
	}
	run(request{action: "explore", value: "check the project"})
	if c := s.crew.current(); !c.manual || c.name == a.name || c.report != a.report {
		t.Fatal("direct agent was not independent")
	}
	run(request{action: "open"})
	run(request{action: "permissions", value: "deny spawn_agent"})
	if err := w.run(t.Context(), request{action: "explore", value: "check the project"}, b); err == nil {
		t.Fatal("direct investigation bypassed deny")
	}
	run(request{action: "query", value: "Use an agent to check the project."})
	if s.crew.current() != nil {
		t.Fatal("blocked call created an agent tab")
	}
	run(request{action: "open", value: s.active.id})
	if s.crew.current() != nil {
		t.Fatal("blocked call restored as a real agent")
	}
}
