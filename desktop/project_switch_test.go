package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gioui.org/io/key"
)

func switchFolder(t *testing.T, path string) string {
	t.Helper()
	root, err := projectRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestProjectSwitchWorker(t *testing.T) {
	w, b := testWorkspace(t)
	first := w.root
	second := switchFolder(t, t.TempDir())
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, "marker.txt"), []byte(filepath.Base(root)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w.active.proc.Permissions([]string{"deny", "shell_command"})
	before := w.active
	if err := w.run(t.Context(), request{action: "project", value: second}, b); err != nil {
		t.Fatal(err)
	}
	if w.root != second || w.active == before || w.previous != nil || w.active.proc.Rule("shell_command") != "" {
		t.Fatal("the worker reused the previous folder or its permissions")
	}
	if text, err := w.inspect(t.Context(), "read_file", "marker.txt"); err != nil || text != filepath.Base(second) {
		t.Fatalf("inspected the wrong folder: %q %v", text, err)
	}
	before = w.active
	if err := w.run(t.Context(), request{action: "project", value: filepath.Join(first, "missing")}, b); err == nil || w.root != second || w.active != before {
		t.Fatal("failed switch displaced the current project")
	}
}

func TestProjectSwitchPicker(t *testing.T) {
	w, b := testWorkspace(t)
	w.root = switchFolder(t, w.root)
	s, press := keyboard(t)
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	saved := w.active.id
	s.root, s.info = w.root, w.info()
	b.emit = s.receive
	first := s.root
	second := filepath.Join(first, "next folder")
	if err := os.Mkdir(second, 0700); err != nil {
		t.Fatal(err)
	}
	s.editor.SetText("draft one")
	s.editor.SetCaret(6, 2)
	s.queue, s.paused = []string{"later"}, true
	s.zoom, s.branch = 20, "old"
	complete := func(root string) {
		t.Helper()
		select {
		case j := <-s.jobs:
			if j.req.action != "project" || j.req.value != root {
				t.Fatalf("unexpected job %q for %q", j.req.action, j.req.value)
			}
			if err := w.run(j.ctx, j.req, b); err != nil {
				t.Fatal(err)
			}
			state := w.info()
			s.receive(event{kind: "done", state: &state})
		default:
			t.Fatal("picker did not ask the current window's worker to switch")
		}
		if s.root != root || s.root != w.root || s.panel != "" || s.zoom != 20 || s.busy() {
			t.Fatalf("project switch failed: root %q worker %q panel %q", s.root, w.root, s.panel)
		}
	}
	press("O", key.ModShortcut)
	s.path.SetText("./next folder")
	press(key.NameReturn, 0)
	complete(second)
	s.receive(event{kind: "branch", name: first, text: "late"})
	if len(s.chats) != 0 || s.active.id == saved || len(s.chrome.trail) != 0 {
		t.Fatal("the previous project's thread appeared in the new project")
	}
	if s.editor.Len() != 0 || len(s.queue) != 0 || s.branch != "" {
		t.Fatal("the new project inherited data from the previous one")
	}
	s.editor.SetText("draft two")
	press("O", key.ModShortcut)
	press("2", key.ModShortcut)
	complete(first)
	if s.active.id != saved || len(s.chats) != 1 || s.chats[0].id != saved {
		t.Fatal("returning did not restore the saved thread")
	}
	if a, b := s.editor.Selection(); s.editor.Text() != "draft one" || a != 6 || b != 2 || !s.paused || len(s.queue) != 1 || s.queue[0] != "later" {
		t.Fatal("the first project's draft, selection or paused follow-up was lost")
	}
	press("O", key.ModShortcut)
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	complete(second)
	if s.editor.Text() != "draft two" || len(s.queue) != 0 {
		t.Fatal("the second project's draft was lost")
	}
}

func TestProjectSwitchTerminals(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/bin/sh")
	}
	s, press := keyboard(t)
	s.root = t.TempDir()
	first, second := s.root, t.TempDir()
	t.Cleanup(s.closeTerminals)
	press("`", key.ModShortcut)
	a := s.terminal.session
	s.show("")
	s.activateProject(second, "")
	press("`", key.ModShortcut)
	b := s.terminal.session
	if a == nil || b == nil || a == b || !a.running() || !b.running() {
		t.Fatal("switching folders must keep the shells separate and running")
	}
	s.show("")
	s.activateProject(first, "")
	if s.terminal.session != a {
		t.Fatal("the first project's shell was lost")
	}
	s.closeTerminals()
	if a.running() || b.running() {
		t.Fatal("closing the window left a shell running")
	}
}

func TestProjectSwitchProtectsAgentJobs(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("background process tool requires Unix")
	}
	w, b := testWorkspace(t)
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Messages []struct{ Role string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Error("missing fixture messages")
			out.WriteHeader(400)
			return
		}
		msg := `{"role":"assistant","content":"Started."}`
		if req.Messages[len(req.Messages)-1].Role == "user" {
			msg = `{"tool_calls":[{"index":0,"id":"job","type":"function","function":{"name":"background_process","arguments":"{\"action\":\"start\",\"command\":\"sleep 30\"}"}}]}`
		}
		if req.Stream {
			out.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(out, "data: {\"choices\":[{\"delta\":%s}]}\n\ndata: [DONE]\n\n", msg)
		} else {
			fmt.Fprintf(out, `{"choices":[{"message":%s}]}`, msg)
		}
	}))
	defer server.Close()
	t.Setenv("COOLCODE_API_BASE_URL", server.URL+"/v1")
	allow, prompts := true, 0
	b.emit = func(e event) {
		if e.prompt != nil {
			prompts++
			e.prompt.reply <- decision{allow: allow}
		}
	}
	if err := w.run(t.Context(), request{action: "open"}, b); err != nil {
		t.Fatal(err)
	}
	if err := w.run(t.Context(), request{action: "query", value: "Start a short background job."}, b); err != nil {
		t.Fatal(err)
	}
	if !w.active.proc.HasRunningJobs() {
		t.Fatal("fixture did not start a managed job")
	}
	first := w.root
	target := request{action: "project", value: switchFolder(t, t.TempDir())}
	allow, prompts = false, 0
	if err := w.run(t.Context(), target, b); err == nil || prompts != 1 || w.root != first {
		t.Fatal("silently stopped the project's background job")
	}
	allow = true
	if err := w.run(t.Context(), target, b); err != nil || prompts != 2 || w.root != target.value {
		t.Fatalf("could not approve switch after declining: %v", err)
	}
}
