package main

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestGeneralSettingsOverview(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(1320, 810))
	press(",", key.ModShortcut)
	if s.panelList.Position.BeforeEnd {
		t.Fatal("General shortcuts and controls should fit a desktop window")
	}
	for _, page := range preferencePages[1:] {
		if s.buttons["settings-"+page.panel] == nil {
			t.Errorf("missing General link to %s", page.title)
		}
	}
	s.buttons["settings-Chat"].Click()
	press(key.NameF10, 0)
	if s.panel != "Chat" || s.buttons["preview-size"] == nil || s.panelList.Position.BeforeEnd {
		t.Fatal("Chat should show composer and navigation settings together")
	}
}

func TestNarrowSettingsKeepDetails(t *testing.T) {
	s, _ := keyboard(t)
	height := func(desc string) int {
		g := C{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(346, 600)}, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
		return s.setting("Model", desc, layout.Spacer{Width: 90, Height: 30}.Layout)(g).Size.Y
	}
	if height("Parakeet Unified English 0.6B · 697 MB") <= height("") {
		t.Fatal("narrow settings dropped the model details")
	}
}

func TestSettingsNavigation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, press := keyboard(t)
	s.editor.SetText("still writing")
	press(",", key.ModShortcut)
	if s.panel != "Settings" {
		t.Fatalf("Settings opened %q", s.panel)
	}
	for _, name := range []string{"Connection", "Chat", "Permissions", "Themes", "Keyboard shortcuts"} {
		btn := s.buttons["settings-"+name]
		if btn == nil {
			t.Fatalf("missing %q in Settings", name)
		}
		btn.Click()
		press(key.NameF10, 0)
		if s.panel != name {
			t.Fatalf("opened %q instead of %q", s.panel, name)
		}
		press(key.NameEscape, 0)
		if s.panel != "Settings" {
			t.Fatalf("%s returned to %q", name, s.panel)
		}
	}
	press(key.NameEscape, 0)
	if s.panel != "" || s.editor.Text() != "still writing" {
		t.Fatal("lost draft on return to chat")
	}
}

func TestConnectionErrorsStayInForm(t *testing.T) {
	s, press := keyboard(t)
	s.info.provider = fixtureProvider
	press("M", key.ModShortcut)
	if s.buttons["models"] != nil {
		t.Fatal("model control in provider settings")
	}
	s.secret.SetText("temporary")
	s.buttons["apply"].Click()
	press(key.NameF10, 0)
	if s.secret.Len() != 0 || s.current.key != "" || s.current.action != "connect" {
		t.Fatal("connection leaked the key or skipped validation")
	}
	if !s.busy() || s.panel != "Connection" {
		t.Fatal("form closed before apply completed")
	}
	s.receive(event{kind: "Error", text: "missing credential", failed: true})
	s.receive(event{kind: "done", state: &s.info, failed: true})
	if s.panel != "Connection" || s.pageError != "missing credential" || s.selectedProvider != fixtureProvider || len(s.messages) != 0 {
		t.Fatal("configuration error lost the form or appeared in chat")
	}
}

func TestCommandSelectionKeepsDraft(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("preserve my draft")
	s.editor.SetCaret(3, 1)
	press("P", key.ModShortcut|key.ModShift)
	s.buttons["pick/new"].Click()
	press(key.NameF10, 0)
	if a, b := s.editor.Selection(); s.editor.Text() != "preserve my draft" || a != 3 || b != 1 || s.busy() {
		t.Fatal("selecting a command overwrote or submitted the draft")
	}
	press(key.NameReturn, 0)
	if !s.busy() || s.current.action != "open" || !s.current.resumeDraft || s.editor.Text() != "preserve my draft" {
		t.Fatal("confirmed command consumed the message draft")
	}
}

func TestPermissionChangesStayInPage(t *testing.T) {
	w, b := testWorkspace(t)
	s, press := keyboard(t)
	s.info = w.info()
	b.emit = s.receive
	s.editor.SetText("unsent")
	press("A", key.ModShortcut|key.ModShift)
	s.buttons["rule-deny"].Click()
	press(key.NameF10, 0)
	if s.busy() || s.pageError == "" {
		t.Fatal("blank rule was not rejected in place")
	}
	s.pageSearch.SetText("edit_file")
	for _, tc := range []struct{ button, want string }{{"rule-deny", "deny"}, {"rules", "deny"}, {"rule-ask", "ask"}, {"rule-reset", ""}} {
		s.buttons[tc.button].Click()
		press(key.NameF10, 0)
		if !s.busy() {
			t.Fatalf("%s did not dispatch a request", tc.button)
		}
		j := <-s.jobs
		if err := w.run(j.ctx, j.req, b); err != nil {
			t.Fatal(err)
		}
		state := w.info()
		s.receive(event{kind: "done", state: &state})
		if got := w.active.proc.Rule("edit_file"); got != tc.want {
			t.Fatalf("%s applied %q", tc.button, got)
		}
		if s.panel != "Permissions" || len(s.messages) != 0 || s.editor.Text() != "unsent" || s.pageError != "" || s.rulesText == "" {
			t.Fatalf("lost page state after %s", tc.button)
		}
		if tc.want != "" && !strings.Contains(s.rulesText, "edit_file · "+tc.want) {
			t.Fatalf("stale rules after %s: %q", tc.button, s.rulesText)
		}
	}
}

func TestRemovedModeControls(t *testing.T) {
	s, press := keyboard(t)
	press("D", key.ModShortcut|key.ModShift)
	if s.panel != "" {
		t.Fatal("obsolete shortcut opened a panel")
	}
	press("A", key.ModShortcut|key.ModShift)
	if s.panel != "Permissions" || s.buttons["read-only"] != nil || s.buttons["mode"] != nil {
		t.Fatal("retired access controls remain")
	}
}

func TestFindModelsForSelectedProvider(t *testing.T) {
	w, b := testWorkspace(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected model request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(out, `{"data":[{"id":"gpt-5-mini"},{"id":"gpt-5"}]}`)
	}))
	defer server.Close()
	t.Setenv("COOLCODE_API_BASE_URL", server.URL+"/v1")
	if err := w.run(t.Context(), request{action: "catalog", provider: "unknown"}, b); err == nil {
		t.Fatal("accepted unknown provider")
	}
	s, press := keyboard(t)
	s.info = w.info()
	b.emit = s.receive
	s.editor.SetText("keep this")
	press("M", key.ModShortcut)
	if !s.busy() {
		t.Fatal("Find models did not start")
	}
	j := <-s.jobs
	if j.req.provider != fixtureProvider {
		t.Fatalf("wrong provider %q", j.req.provider)
	}
	if err := w.run(j.ctx, j.req, b); err != nil {
		t.Fatal(err)
	}
	state := w.info()
	s.receive(event{kind: "done", state: &state})
	if calls.Load() != 1 || s.modelMenu == nil || len(s.modelMenu.models) != 2 || s.modelMenu.models[0].ID != "gpt-5" {
		t.Fatalf("unexpected catalog %v, requests %d", s.models, calls.Load())
	}
	press(key.NameF10, 0)
	s.modelMenu.search.SetText("MINI")
	press(key.NameReturn, 0)
	if !s.busy() || s.current.value != "gpt-5-mini" || s.current.action != "model" || s.model != "gpt-5" || s.modelMenu == nil {
		t.Fatal("selection must wait for worker confirmation")
	}
	j = <-s.jobs
	if err := w.run(j.ctx, j.req, b); err != nil {
		t.Fatal(err)
	}
	state = w.info()
	s.receive(event{kind: "done", state: &state})
	if s.modelMenu != nil || s.model != "gpt-5-mini" || s.editor.Text() != "keep this" || s.busy() {
		t.Fatal("chat or model was lost")
	}
	press("M", key.ModShortcut)
	if s.busy() || s.modelMenu == nil || len(s.modelMenu.models) != 2 {
		t.Fatal("did not reuse the catalog")
	}
	s.refreshModels()
	j = <-s.jobs
	s.show("Activity")
	if j.ctx.Err() == nil {
		t.Fatal("leaving discovery failed to cancel the request")
	}
	s.receive(event{kind: "Error", failed: true, text: "cancelled"})
	s.receive(event{kind: "done", failed: true, state: &s.info})
	if s.panel != "Activity" || len(s.messages) > 0 {
		t.Fatal("late discovery error changed the new page")
	}
}

func TestBackFromFilteredFile(t *testing.T) {
	s, press := keyboard(t)
	s.current = request{action: "glob", value: "**/*.go"}
	s.receive(event{kind: "inspect", name: "glob", text: "/project/main.go"})
	s.current = request{action: "read_file", value: "/project/main.go"}
	s.receive(event{kind: "inspect", name: "read_file", text: "package main"})
	press(key.NameEscape, 0)
	if !s.busy() || s.current.action != "glob" || s.current.value != "**/*.go" {
		t.Fatal("Escape should return to the filtered file list")
	}
}

func TestBackThroughSettingsPreservesCommandSearch(t *testing.T) {
	s, press := keyboard(t)
	press("P", key.ModShortcut|key.ModShift)
	s.pageSearch.SetText("/settings")
	press(key.NameReturn, 0)
	if s.panel != "Settings" {
		t.Fatal("filtered command did not open Settings")
	}
	press("M", key.ModShortcut)
	press(key.NameEscape, 0)
	press(key.NameEscape, 0)
	if s.panel != "Commands" || s.pageSearch.Text() != "/settings" {
		t.Fatal("back did not restore the filtered commands")
	}
}

func TestProviderSwitchDropsTypedKey(t *testing.T) {
	s, press := keyboard(t)
	s.info.provider, s.info.model = fixtureProvider, "existing-model"
	press("M", key.ModShortcut)
	s.secret.SetText("temporary")
	press(key.NameF10, 0)
	if s.busy() || s.buttons["models"] != nil || len(s.jobs) != 0 {
		t.Fatal("discovery must not use an unsaved key")
	}
	s.selectProvider("anthropic")
	if s.secret.Len() != 0 || s.selectedProvider != "anthropic" || s.pageError != "" {
		t.Fatal("stale credentials or model followed the provider switch")
	}
	s.selectProvider(fixtureProvider)
	if s.model != "existing-model" {
		t.Fatal("returning to the active provider lost the current model")
	}
}

func TestBadProjectPathStaysEditable(t *testing.T) {
	s, press := keyboard(t)
	s.root = t.TempDir()
	press("O", key.ModShortcut)
	path := strings.Repeat("missing/", 30) + "end"
	s.path.SetText(path)
	press(key.NameReturn, 0)
	if s.panel != "Open project" || s.path.Text() != path || s.pageError == "" || strings.Contains(s.pageError, path) || len(s.messages) > 0 {
		t.Fatal("invalid paths should stay in the input with a short inline error")
	}
}

func TestCompactSettingsAtMaxZoom(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
	s.info.provider = fixtureProvider
	press("M", key.ModShortcut)
	s.buttons["provider-anthropic"].Click()
	press(key.NameF10, 0)
	s.buttons["apply"].Click()
	press(key.NameF10, 0)
	if !s.busy() || s.current.provider != "anthropic" {
		t.Fatal("connection action unreachable at maximum zoom")
	}
	s.receive(event{kind: "Error", failed: true, text: "missing credential"})
	s.receive(event{kind: "done", failed: true, state: &s.info})
	press(key.NameF10, 0)
	pos := s.panelList.Position
	if s.pageError == "" || pos.First > s.credentialRow+1 || pos.First+pos.Count <= s.credentialRow+1 {
		t.Fatalf("credential field hidden on validation failure, position %+v", pos)
	}
}

func TestCompactReviewUsesDisplayedDiff(t *testing.T) {
	for _, target := range []string{"working", "staged"} {
		t.Run(target, func(t *testing.T) {
			s, press := keyboardAtSize(t, image.Pt(600, 520))
			s.zoom = 100
			s.current = request{action: "git_diff", value: target}
			s.receive(event{kind: "inspect", name: "git_diff", text: "+sample"})
			press(key.NameF10, 0)
			s.buttons["review"].Click()
			press(key.NameF10, 0)
			if !s.busy() || s.current.action != "review" || s.current.value != target {
				t.Fatalf("wrong review scope %q", s.current.value)
			}
		})
	}
}
