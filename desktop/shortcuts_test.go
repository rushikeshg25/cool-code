package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Route key presses and releases through Gio, including editor focus and filters.
func keyboard(t *testing.T) (*screen, func(key.Name, key.Modifiers)) {
	t.Helper()
	return keyboardAtSize(t, image.Pt(1140, 760))
}

func keyboardAtSize(t *testing.T, size image.Point) (*screen, func(key.Name, key.Modifiers)) {
	t.Helper()
	return keyboardFrames(t, size, 2)
}

func keyboardFrames(t *testing.T, size image.Point, frames int) (*screen, func(key.Name, key.Modifiers)) {
	return keyboardRouter(t, size, frames, new(input.Router))
}

func keyboardRouter(t *testing.T, size image.Point, frames int, router *input.Router) (*screen, func(key.Name, key.Modifiers)) {
	t.Helper()
	s := &screen{lifetime: t.Context(), jobs: make(chan job, 4), theme: material.NewTheme(),
		buttons: map[string]*widget.Clickable{}, glyphs: map[*byte]*widget.Icon{}, expanded: map[int]bool{}}
	s.editor.Submit = true
	s.search.SingleLine, s.find.input.SingleLine = true, true
	s.focus = &s.editor
	s.threads.Axis, s.history.Axis, s.panelList.Axis = layout.Vertical, layout.Vertical, layout.Vertical
	t.Cleanup(s.stop)
	var ops op.Ops
	frame := func() {
		ops.Reset()
		g := C{Ops: &ops, Source: router.Source(), Now: time.Now(), Constraints: layout.Exact(size),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
		g = s.update(g)
		s.layout(g)
		if s.after != nil {
			fn := s.after
			s.after = nil
			fn()
		}
		router.Frame(&ops)
	}
	frame()
	return s, func(name key.Name, mods key.Modifiers) {
		router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press}, key.Event{Name: name, Modifiers: mods, State: key.Release})
		for range frames {
			frame()
		}
	}
}

func TestPanelShortcuts(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("unsent draft")
	for _, tc := range []struct {
		key   key.Name
		mod   key.Modifiers
		panel string
	}{
		{key.NameF1, 0, "Keyboard shortcuts"},
		{"/", key.ModShortcut, "Keyboard shortcuts"},
		{"P", key.ModShortcut | key.ModShift, "Commands"},
		{"M", key.ModShortcut, "Connection"},
		{"M", key.ModShortcut | key.ModShift, "Connection"},
		{"E", key.ModShortcut | key.ModShift, "Connection"},
		{"A", key.ModShortcut | key.ModShift, "Permissions"},
		{"U", key.ModShortcut | key.ModShift, "Activity"},
		{"O", key.ModShortcut, "Open project"},
	} {
		press(tc.key, tc.mod)
		if s.panel != tc.panel {
			t.Errorf("%v %s opened %q, want %q", tc.mod, tc.key, s.panel, tc.panel)
		}
		press(key.NameEscape, 0)
		if s.panel != "" || s.editor.Text() != "unsent draft" {
			t.Fatal("lost draft or failed to close panel")
		}
	}
}

func TestZoomShortcuts(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("keep me")
	s.editor.SetCaret(4, 1)
	mod := key.ModShortcut
	for _, tc := range []struct {
		name key.Name
		mods key.Modifiers
		want int
	}{
		{"+", 0, 0}, {"=", mod | key.ModAlt, 0}, {"-", key.ModShift, 0},
		{"+", mod | key.ModShift, 10}, {"=", mod, 20}, {"=", mod | key.ModShift, 30},
		{"-", mod, 20}, {"_", mod | key.ModShift, 10}, {"0", mod, 0},
	} {
		press(tc.name, tc.mods)
		if s.zoom != tc.want {
			t.Fatalf("%v %s: got %d, want %d", tc.mods, tc.name, s.zoom, tc.want)
		}
	}
	for range 12 {
		press("+", mod)
	}
	g := C{Metric: unit.Metric{PxPerDp: 1.25, PxPerSp: 1.5}}
	if got := s.shortcuts(g); got.Dp(100) != 250 || got.Sp(100) != 300 {
		t.Fatalf("zoom ignored monitor scale or maximum: %v", got.Metric)
	}
	for range 16 {
		press("-", mod)
	}
	if got := s.shortcuts(C{}); got.Dp(100) != 70 || got.Sp(100) != 70 {
		t.Fatalf("minimum zoom: %v", got.Metric)
	}
	press("0", mod)
	if a, b := s.editor.Selection(); s.zoom != 0 || s.editor.Text() != "keep me" || a != 4 || b != 1 {
		t.Errorf("zoom or draft changed: %d %q %d:%d", s.zoom, s.editor.Text(), a, b)
	}
}

func TestZoomThroughOverlays(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(890, 650))
	s.editor.SetText("draft")
	s.showFileOverlay("hello.go", "package hello", 1)
	press("+", key.ModShortcut|key.ModShift)
	press("N", key.ModShortcut)
	if s.fileOverlay == nil || s.zoom != 10 || !s.compact || s.busy() {
		t.Error("file preview should allow zoom, keep its contents and block new chat")
	}
	press(key.NameEscape, 0)
	s.openThreadMenu(thread{id: "a", title: "Alpha"}, 0)
	press("-", key.ModShortcut)
	if s.menu == nil || s.zoom != 0 || s.compact || s.drawer || s.editor.Text() != "draft" {
		t.Fatal("thread menu did not survive zoom back to desktop width")
	}
}

func TestApprovalShortcuts(t *testing.T) {
	s, press := keyboard(t)
	s.start(request{action: "query"})
	<-s.jobs
	reply := make(chan decision, 1)
	s.receive(event{kind: "prompt", prompt: &prompt{ctx: t.Context(), test: true, reply: reply}})
	s.editor.SetText("draft")
	for _, name := range []key.Name{"N", "K", "M", "F", "L", "B", "P", key.NameReturn, key.NameEnter} {
		press(name, key.ModShortcut)
	}
	press("A", key.ModShortcut|key.ModShift)
	press(key.NameReturn, 0)
	press("+", key.ModShortcut|key.ModShift)
	if s.zoom != 10 || s.pending == nil || len(reply) != 0 || s.panel != "" || s.searching || s.find.open || s.collapsed || len(s.queue) != 0 || len(s.jobs) != 0 {
		t.Fatal("shortcut bypassed a modal prompt or blocked zoom")
	}
	press(key.NameEscape, 0)
	if s.pending != nil || len(reply) != 1 || (<-reply).allow || s.stopping || s.editor.Text() != "draft" {
		t.Fatal("Escape must only deny this request")
	}
	press(".", key.ModShortcut)
	if !s.stopping {
		t.Fatal("stop shortcut did not cancel the turn")
	}
}

func TestShortcutsDuringTurn(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("one")
	s.editor.SetCaret(3, 3)
	press(key.NameReturn, key.ModShift)
	if s.editor.Text() != "one\n" || s.busy() {
		t.Fatalf("newline: %q", s.editor.Text())
	}
	press(key.NameReturn, key.ModShortcut)
	if s.current.action != "query" || s.current.value != "one" {
		t.Fatal("did not send from composer")
	}
	s.editor.SetText("two")
	s.chatOptions.Steer = true // Ctrl+Enter temporarily queues instead.
	press("N", key.ModShortcut)
	press("E", key.ModShortcut|key.ModShift)
	press(key.NameEnter, key.ModShortcut)
	if s.panel != "" || len(s.jobs) != 1 || len(s.queue) != 1 || s.queue[0] != "two" {
		t.Fatal("busy shortcut changed thread or failed to queue")
	}
}

func TestKeyboardPickers(t *testing.T) {
	for _, tc := range []struct {
		key           key.Name
		count         int
		action, value string
	}{
		{"E", 4, "effort", "high"},
	} {
		s, press := keyboard(t)
		s.info = info{connected: true, provider: fixtureProvider, model: "gpt-5"}
		press(tc.key, key.ModShift|key.ModShortcut)
		if s.modelMenu == nil || !s.modelMenu.reasoning || s.panel != "" {
			t.Fatal("reasoning should open in chat")
		}
		for range tc.count {
			press(key.NameDownArrow, 0)
		}
		if s.busy() {
			t.Fatal("moving focus should not apply a choice")
		}
		press(key.NameReturn, 0)
		if s.current.action != tc.action || s.current.value != tc.value {
			t.Errorf("wanted %s %s, got %s %s", tc.action, tc.value, s.current.action, s.current.value)
		}
	}
}

func TestThreadShortcuts(t *testing.T) {
	for _, tc := range []struct {
		name key.Name
		mods key.Modifiers
		want string
	}{
		{"2", key.ModShortcut, "b"}, {key.NameTab, key.ModCtrl, "b"}, {key.NameTab, key.ModCtrl | key.ModShift, "c"}, {key.NameReturn, 0, "c"},
	} {
		s, press := keyboard(t)
		s.chats = []thread{{id: "a", title: "Alpha"}, {id: "b", title: "Beta"}, {id: "c", title: "Alphabet"}}
		s.active = s.chats[0]
		if tc.name == key.NameReturn {
			press("K", key.ModShortcut)
			s.search.SetText("ALPHA")
			press(key.NameDownArrow, 0)
		}
		press(tc.name, tc.mods)
		if s.current.action != "open" || s.current.value != tc.want || s.searching || s.search.Len() != 0 {
			t.Fatalf("thread navigation with %s opened %q", tc.name, s.current.value)
		}
	}
}

func TestFindShortcuts(t *testing.T) {
	s, press := keyboard(t)
	s.more = true
	s.messages = []entry{{body: "First match"}, {body: "skip"}, {role: "Tool · read", body: "MATCH again"}}
	s.editor.SetText("draft")
	press("F", key.ModShortcut)
	s.find.input.SetText("match")
	press(key.NameReturn, 0)
	if !s.find.selected(2) || !s.expanded[2] || len(s.find.matches) != 2 {
		t.Fatal("find did not select and reveal tool result")
	}
	press(key.NameReturn, key.ModShift)
	if !s.find.selected(0) {
		t.Fatal("previous match missed")
	}
	s.receive(event{kind: "delta", text: "match"})
	press(key.NameUpArrow, 0)
	if !s.find.selected(3) {
		t.Fatal("streaming match missed")
	}
	s.receive(event{kind: "discard"})
	press(key.NameDownArrow, 0)
	if len(s.find.matches) != 2 {
		t.Fatal("stale streamed result")
	}
	press(key.NameEscape, 0)
	if s.find.open || s.editor.Text() != "draft" || s.busy() {
		t.Fatal("find stole composer input")
	}
	s.receive(event{kind: "inspect", name: "git_diff", text: "line one\n+match\nline three"})
	press("F", key.ModShortcut)
	s.find.input.SetText("MATCH")
	press(key.NameReturn, 0)
	if !s.find.selected(1) {
		t.Fatal("failed to find diff line")
	}
	press(key.NameEscape, 0)
	if s.panel != "Changes" || s.find.open {
		t.Fatal("Escape should close find before the inspector")
	}
}

func TestFindInSplitChat(t *testing.T) {
	for _, panel := range []string{launcher, asidePanel, "Activity", "Browser"} {
		t.Run(panel, func(t *testing.T) {
			var router input.Router
			s, press := keyboardRouter(t, image.Pt(1140, 760), 2, &router)
			s.editor.SetText("unsent draft")
			s.messages = []entry{{body: "first"}, {body: "message match"}}
			s.lines = []string{"stale match"}
			s.show(panel)
			press(key.NameF10, 0)
			press("L", key.ModShortcut)
			press("F", key.ModShortcut)
			if !s.split || !s.find.open || s.buttons["find-close"] == nil {
				t.Fatal("no search field beside the open tool")
			}
			router.Queue(key.EditEvent{Text: "match"})
			press(key.NameF10, 0)
			if !s.find.selected(1) || len(s.find.matches) != 1 || s.editor.Text() != "unsent draft" {
				t.Fatalf("wrong search target: matches=%v draft=%q", s.find.matches, s.editor.Text())
			}
			press(key.NameEscape, 0)
			if s.find.open || s.panel != panel || !s.split || s.busy() {
				t.Fatal("Escape should close only search")
			}
			press("F", key.ModShortcut)
			s.buttons["dock-expand"].Click()
			press(key.NameF10, 0)
			if s.find.open || s.split {
				t.Fatal("chat search stayed active behind a full-width tool")
			}
		})
	}
}

func TestCompactFindLeavesRoomForMatchesAndRestoresDraft(t *testing.T) {
	for _, tc := range []struct {
		name, panel string
		size        image.Point
	}{
		{"chat", "", image.Pt(600, 520)},
		{"split", launcher, image.Pt(1500, 520)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var router input.Router
			s, press := keyboardRouter(t, tc.size, 2, &router)
			s.zoom = 100
			s.show(tc.panel)
			s.editor.SetText("a draft\nwith a second line")
			s.editor.SetCaret(4, 1)
			for range 8 {
				s.add(entry{role: "Cool-Code", body: "Press Ctrl+B to toggle the sidebar."})
			}
			press(key.NameF10, 0)
			press("F", key.ModShortcut)
			router.Queue(key.EditEvent{Text: "sidebar"})
			press(key.NameF10, 0)
			if !s.find.selected(0) || s.historyViewport.Y < 120 {
				t.Errorf("first match visible=%t with only %d dp to read", s.find.selected(0), s.historyViewport.Y)
			}
			press(key.NameReturn, 0)
			if !s.find.selected(1) {
				t.Error("could not move to next reply")
			}
			press("L", key.ModShortcut)
			if a, b := s.editor.Selection(); s.find.open || s.panel != tc.panel || s.editor.Text() != "a draft\nwith a second line" || a != 4 || b != 1 {
				t.Error("returning to the draft lost the selection or changed the pane")
			}
			router.Queue(key.EditEvent{Range: key.Range{Start: 1, End: 4}, Text: "!"})
			press(key.NameF10, 0)
			if s.editor.Text() != "a!aft\nwith a second line" {
				t.Errorf("focus did not return to composer: %q", s.editor.Text())
			}
		})
	}
}

func TestCompactFindKeepsStopAvailable(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
	s.add(entry{role: "You", body: "Test the project"})
	s.start(request{action: "query"})
	run := <-s.jobs
	press("F", key.ModShortcut)
	s.buttons["submit"].Click()
	press(key.NameF10, 0)
	if !s.find.open || !s.stopping || run.ctx.Err() == nil {
		t.Fatal("compact search hid the running turn's stop button")
	}
}

func TestFindIgnoresHiddenAssistantLabel(t *testing.T) {
	s, press := keyboard(t)
	s.messages = []entry{
		{role: "Cool-Code", body: "Hi! What can I help you with?"},
		{role: "Cool-Code", body: "Run cool-code in your project."},
		{role: "Tool · read_file", body: "Done"},
	}
	press("F", key.ModShortcut)
	s.find.input.SetText("cool-code")
	press(key.NameReturn, 0)
	if len(s.find.matches) != 1 || !s.find.selected(1) {
		t.Fatalf("expected only the visible mention, got %v", s.find.matches)
	}
	s.find.input.SetText("read_file")
	press(key.NameReturn, 0)
	if !s.find.selected(2) {
		t.Fatal("visible tool label should remain searchable")
	}
}
