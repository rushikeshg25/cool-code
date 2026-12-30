package main

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func TestComposerContextUsage(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1310, 810), 2, &router)
	s.messages = []entry{{role: "Cool-Code", body: "Working example"}}
	s.info.status.MessageCount = 1
	s.info.status.TotalTokens = 5342
	s.info.status.MaxTokens = 1_048_576
	s.info.status.Estimated = true
	s.editor.SetText("keep this draft")
	press(key.NameF10, 0)
	var summary, details bool
	for _, node := range router.AppendSemantics(nil) {
		switch node.Desc.Label {
		case "≈5342 / 1048576 tokens":
			t.Fatalf("raw token counter in composer: %q", node.Desc.Label)
		case "0.5% context used":
			summary = true
		case "Estimated 5,342 of 1,048,576 tokens":
			details = true
		}
	}
	if !summary || !details || s.buttons["context-usage"] == nil {
		t.Fatalf("expected compact usage with accessible details: summary=%v details=%v", summary, details)
	}
	s.buttons["context-usage"].Click()
	press(key.NameF10, 0)
	if s.panel != "Activity" || s.editor.Text() != "keep this draft" || s.busy() {
		t.Fatal("opening context details should preserve the draft and stay local")
	}
	press(key.NameEscape, 0)
	s.chrome.hideUsage = true
	press(key.NameF10, 0)
	for _, node := range router.AppendSemantics(nil) {
		if node.Desc.Label == "0.5% context used" || node.Desc.Label == s.usage() {
			t.Fatal("hidden counter still visible")
		}
	}
}

func TestContextUsageLabels(t *testing.T) {
	var s screen
	v := &s.info.status
	for _, tc := range []struct {
		used, limit int
		want        string
	}{
		{0, 128_000, "0% context used"},
		{41, 1_048_576, "<0.1% context used"},
		{64_000, 128_000, "50% context used"},
		{131_200, 128_000, "102.5% context used"},
		{5342, 0, "5,342 tokens"},
	} {
		v.TotalTokens, v.MaxTokens = tc.used, tc.limit
		if got := s.contextLabel(); got != tc.want {
			t.Errorf("%d of %d: got %q, want %q", tc.used, tc.limit, got, tc.want)
		}
	}
	v.TotalTokens, v.MaxTokens, v.Estimated = 5342, 0, true
	if s.contextLabel() != "Est. 5,342 tokens" || s.usage() != "Estimated 5,342 tokens" {
		t.Fatal("unknown context limit should show only the estimated count")
	}
	v.MaxTokens, v.Estimated, v.CostKnown, v.SessionCost = 128_000, false, true, 0.0123
	if got := s.usage(); got != "5,342 of 128,000 tokens · $0.0123" {
		t.Errorf("provider-reported context and cost: %q", got)
	}
}

func TestMaxZoomLeavesReplyVisible(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
	s.add(entry{role: "Cool-Code", body: strings.Repeat("End of a long reply.\n", 40)})
	press(key.NameF10, 0)
	if s.historyViewport.Y < 80 {
		t.Fatalf("composer left only %d dp for reading", s.historyViewport.Y)
	}
}

func TestCompactChatKeepsProjectAndReasoning(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(660, 520), 2, &router)
	s.root = t.TempDir()
	s.zoom = 50
	s.info = info{connected: true, provider: fixtureProvider, model: strings.Repeat("long-name-", 12), effort: "xhigh"}
	s.editor.SetText("unsent draft")
	press(key.NameF10, 0)
	// The effort needs its own space. Appending it to the model ID
	// lets a long ID push it past the truncation point.
	var effort image.Rectangle
	for _, node := range router.AppendSemantics(nil) {
		if node.Desc.Label == "Extra High" {
			effort = node.Desc.Bounds
		}
	}
	// Gio reports the label's clipping bounds, which can extend outside
	// the window. Check the space available inside the visible frame.
	if effort.Intersect(image.Rect(0, 0, 660, 520)).Dx() < 100 {
		t.Errorf("missing reasoning label at 150%% zoom: %v", effort)
	}
	project := s.buttons["current-project"]
	if project == nil {
		t.Fatal("project switcher missing on the short start screen")
	}
	project.Click()
	press(key.NameF10, 0)
	if s.panel != "Open project" || s.editor.Text() != "unsent draft" {
		t.Fatal("could not switch project while keeping draft")
	}
}

func TestRecentProjectKeyboardSelection(t *testing.T) {
	s, press := keyboard(t)
	first, second := t.TempDir(), t.TempDir()
	s.projects = []string{first, second}
	s.editor.SetText("do not submit")
	press("O", key.ModShortcut)
	press(key.NameDownArrow, 0)
	if s.pageIndex != 1 || !s.dialogOpen() {
		t.Fatal("project selection did not move")
	}
	press(key.NameReturn, 0)
	if s.root != second || s.panel != "" || s.busy() {
		t.Fatalf("startup did not select the second folder: %q", s.root)
	}
	s.projects = []string{second, filepath.Join(second, "unavailable")}
	press("O", key.ModShortcut)
	s.path.SetText("UNAVAILABLE")
	press(key.NameReturn, 0)
	if s.pageError == "" || s.panel != "Open project" || s.path.Text() != s.projects[1] {
		t.Fatal("lost invalid recent project or selected the wrong project")
	}
	press(key.NameEscape, 0)
	press("O", key.ModShortcut)
	press("1", key.ModShortcut)
	if s.panel != "" || s.busy() || s.editor.Text() != "do not submit" {
		t.Fatal("selecting the current project lost the draft")
	}
}

func TestSettingsSearchKeyboardNavigation(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1310, 810), 2, &router)
	s.editor.SetText("preserve my draft")
	press(",", key.ModShortcut)
	router.Queue(key.EditEvent{Text: "a"})
	press(key.NameF10, 0)
	if s.preferences.search.Text() != "a" {
		t.Fatal("opening Settings did not focus search")
	}
	press(key.NameDownArrow, 0)
	press(key.NameDownArrow, 0)
	press(key.NameUpArrow, 0)
	press(key.NameReturn, 0)
	if s.panel != "Themes" || s.themes == nil {
		t.Fatalf("arrow navigation opened %q instead of Appearance", s.panel)
	}
	clear := s.buttons["clear-settings-search"]
	if clear == nil {
		t.Fatal("missing clear button on filtered settings")
	}
	clear.Click()
	press(key.NameF10, 0)
	if s.preferences.search.Len() != 0 || s.panel != "Themes" {
		t.Fatal("clear should restore the full list and leave the page open")
	}
	router.Queue(key.EditEvent{Text: "permiss"})
	press(key.NameF10, 0)
	press(key.NameReturn, 0)
	if s.panel != "Permissions" || s.editor.Text() != "preserve my draft" {
		t.Fatalf("filter did not reset selection or preserve draft: %q %q", s.panel, s.editor.Text())
	}
}

func TestSettingsRailSkipsGroupHeadingAndScrolls(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(1310, 355))
	press(",", key.ModShortcut)
	s.focus = &s.preferences.search
	press(key.NameF10, 0)
	for range 6 {
		press(key.NameDownArrow, 0)
	}
	if s.preferences.list.Position.First == 0 {
		t.Error("selected provider is still below the visible navigation list")
	}
	press(key.NameReturn, 0)
	if s.panel != "Connection" {
		t.Fatalf("navigating across the group heading opened %q", s.panel)
	}
}

func TestNarrowSettingsSeparatePolicyFromLabel(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(600, 520), 2, &router)
	s.zoom, s.actions, s.edits = 100, true, true
	press(",", key.ModShortcut)
	var title, policy image.Rectangle
	for _, node := range router.AppendSemantics(nil) {
		switch node.Desc.Label {
		case "Permissions":
			title = node.Desc.Bounds
		case s.policy():
			policy = node.Desc.Bounds
		}
	}
	// Gio reports the list row's unbounded clip height for each label.
	if title.Empty() || policy.Empty() || policy.Min.Y-title.Min.Y < 28 || policy.Min.Y > 480 {
		t.Fatalf("expected the command policy under Permissions, got %v and %v", title, policy)
	}
}

func TestHomeHistoryAndSettingsRail(t *testing.T) {
	s, press := keyboard(t)
	a, b := thread{id: "a", updated: "1"}, thread{id: "b", updated: "2"}
	s.chats = []thread{a, b}
	s.recordThread(a)
	s.recordThread(b)
	s.active = b
	s.historyAction(-1)()
	if s.current.action != "navigate" || s.current.value != "a" {
		t.Fatal("back missed the previous saved thread")
	}
	s.recordThread(a)
	s.cancel()
	s.cancel = nil
	s.active = a
	if s.chrome.index != 0 || s.historyAction(1) == nil || s.historyAction(-1) != nil {
		t.Fatal("navigation appended a duplicate history entry")
	}
	s.editor.SetText("unsent")
	press(",", key.ModShortcut)
	s.preferences.search.SetText("permiss")
	s.focus = &s.preferences.search
	press(key.NameF10, 0)
	press(key.NameReturn, 0)
	if s.panel != "Permissions" {
		t.Fatalf("search opened %q", s.panel)
	}
	s.preferences.search.SetText("")
	press(key.NameF10, 0)
	if s.buttons["prefs-Effort"] != nil || s.buttons["settings-Effort"] != nil {
		t.Fatal("thread effort leaked into Settings")
	}
	s.buttons["prefs-Chat"].Click()
	press(key.NameF10, 0)
	if s.panel != "Chat" || s.buttons["default-effort"] == nil || len(s.parents) != 1 {
		t.Fatal("settings accumulated sibling pages")
	}
	press(key.NameEscape, 0)
	if s.panel != "Settings" {
		t.Fatal("missing General after Back")
	}
	s.buttons["settings-usage"].Click()
	press(key.NameF10, 0)
	press(key.NameEscape, 0)
	if !s.chrome.hideUsage || s.editor.Text() != "unsent" || s.panel != "" {
		t.Fatal("lost preference or draft on close")
	}
}

func TestChatHeaderKeepsSecondaryToolsInRightPane(t *testing.T) {
	for _, tc := range []struct{ name, panel, action string }{
		{"Files", "", "glob"}, {"Diff", "", "git_diff"}, {"Activity", "Activity", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, press := keyboard(t)
			s.messages = []entry{{role: "Cool-Code", body: "A reply"}}
			s.editor.SetText("keep this draft")
			press(key.NameF10, 0)
			for _, id := range []string{"browser", "terminal", "open-dock"} {
				if s.buttons[id] == nil {
					t.Fatalf("missing %s shortcut", id)
				}
			}
			for _, id := range []string{"files", "git", "activity", "fork"} {
				if s.buttons[id] != nil {
					t.Errorf("redundant %s shortcut in header", id)
				}
			}
			s.buttons["open-dock"].Click()
			press(key.NameF10, 0)
			btn := s.buttons["surface-"+tc.name]
			if btn == nil {
				t.Fatalf("%s missing from project tools", tc.name)
			}
			btn.Click()
			press(key.NameF10, 0)
			if s.panel != tc.panel || s.current.action != tc.action || s.editor.Text() != "keep this draft" {
				t.Fatalf("panel %q, action %q, draft %q", s.panel, s.current.action, s.editor.Text())
			}
		})
	}
}

func TestSurfacePickerShortcutsRespectChatFocus(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("still drafting")
	s.buttons["open-dock"].Click()
	press(key.NameF10, 0)
	press(key.NameF10, 0)
	if !s.split || s.panel != launcher {
		t.Fatal("picker did not dock")
	}
	press("B", 0)
	if s.panel != "Browser" {
		t.Fatalf("B opened %q", s.panel)
	}
	s.buttons["dock-add"].Click()
	press(key.NameF10, 0)
	press("L", key.ModShortcut)
	press("F", 0)
	if s.panel != launcher || s.busy() {
		t.Fatal("launcher stole a letter from chat")
	}
	press(key.NameEscape, 0)
	s.receive(event{kind: "inspect", name: "glob", text: "main.go"})
	press(key.NameF10, 0)
	press("L", key.ModShortcut)
	if !s.split || s.panel != "Files" || s.editor.Text() != "still drafting" {
		t.Fatal("files displaced chat")
	}
}

func TestBrowserMenuAndFindStayLocal(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("do not send")
	press("B", key.ModShortcut|key.ModShift)
	s.browserActive = true
	preview := &tools.BrowserPreview{Image: image.NewRGBA(image.Rect(0, 0, 1280, 720)), Snapshot: "- textbox hello\n- button Submit\n- heading HELLO", Location: "http://localhost"}
	s.receive(event{kind: "browser", preview: preview})
	press(key.NameF10, 0)
	s.buttons["web-more"].Click()
	press(key.NameF10, 0)
	s.buttons["web-larger"].Click()
	press(key.NameF10, 0)
	if !s.web.menu || s.web.zoom != 25 || s.zoom != 0 {
		t.Fatal("preview zoom changed the app or closed the menu")
	}
	press(key.NameEscape, 0)
	if s.panel != "Browser" || s.web.menu {
		t.Fatal("Escape should dismiss browser options first")
	}
	press("F", key.ModShortcut)
	s.find.input.SetText("hello")
	press(key.NameReturn, 0)
	if len(s.find.matches) != 2 || !s.find.selected(2) || s.web.tab != "text" {
		t.Fatal("page search missed an accessible label")
	}
	s.receive(event{kind: "browser", preview: preview})
	if s.find.open || s.web.tab != "" || s.editor.Text() != "do not send" || s.busy() || len(s.jobs) != 0 || len(s.messages) != 0 {
		t.Fatal("stale search, lost draft or dispatched a tool")
	}
}

func TestProjectShortcutsKeepUnsentText(t *testing.T) {
	for _, tc := range []struct{ id, panel, action string }{
		{"current-project", "Open project", ""},
		{"switch-project", "Open project", ""},
		{"browse-project", "", "glob"},
		{"project-changes", "", "git_diff"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			s, press := keyboard(t)
			s.editor.SetText("still working")
			s.root = filepath.Join(t.TempDir(), "a-long-project-name-that-would-overlap-the-actions-if-unconstrained")
			press(key.NameF10, 0)
			if s.buttons[tc.id] == nil {
				t.Fatal("missing project shortcut")
			}
			s.buttons[tc.id].Click()
			press(key.NameF10, 0)
			if s.panel != tc.panel || s.current.action != tc.action || s.editor.Text() != "still working" {
				t.Fatalf("unexpected navigation %q %q or draft %q", s.panel, s.current.action, s.editor.Text())
			}
		})
	}
}
