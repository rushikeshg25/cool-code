package main

import (
	"image"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
)

func TestCompactKeybindingSearch(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(600, 520), 2, &router)
	s.zoom = 100
	press(key.NameF1, 0)
	var add, search bool
	for _, node := range router.AppendSemantics(nil) {
		switch node.Desc.Label {
		case "Add":
			add = true
		case "Search":
			search = node.Desc.Bounds.Intersect(image.Rect(0, 0, 600, 520)).Dx() >= 100
		}
	}
	if !add || !search {
		t.Errorf("no room for compact search and add controls: add=%v search=%v", add, search)
	}
	router.Queue(key.EditEvent{Text: "reasoning"})
	press(key.NameF10, 0)
	if s.pageSearch.Text() != "reasoning" || s.buttons["bind-model"] == nil {
		t.Fatal("search did not filter the visible bindings")
	}
}

func TestRecordProjectKeybindingAndConflicts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	s.root = t.TempDir()
	s.editor.SetText("unfinished")
	press(key.NameF1, 0)
	s.buttons["key-scope"].Click()
	press(key.NameF10, 0)
	s.buttons["bind-commands"].Click()
	press(key.NameF10, 0)
	press("K", key.ModShortcut)
	if s.pageError == "" || s.searching || s.panel != "Keyboard shortcuts" {
		t.Fatalf("conflict was not caught %s", s.pageError)
	}
	s.buttons["bind-commands"].Click()
	press(key.NameF10, 0)
	// Desktop backends deliver individual modifiers before the actual key.
	press(key.NameCtrl, 0)
	press(key.NameShift, key.ModShortcut)
	if s.keys.record != "commands" || s.pageError != "" {
		t.Fatalf("modifier completed capture: %q %s", s.keys.record, s.pageError)
	}
	press("R", key.ModShortcut|key.ModShift)
	if s.pageError != "" || s.keys.record != "" {
		t.Fatalf("record: %s %s", s.pageError, s.keys.record)
	}
	press(key.NameEscape, 0)
	press("P", key.ModShortcut|key.ModShift)
	if s.panel != "" {
		t.Fatal("old binding still active")
	}
	press("R", key.ModShortcut|key.ModShift)
	if s.panel != "Commands" || s.editor.Text() != "unfinished" {
		t.Fatal("new binding failed", s.panel)
	}
	next, run := keyboard(t)
	next.root = s.root
	next.loadKeys()
	run(key.NameF10, 0)
	run("R", key.ModShortcut|key.ModShift)
	if next.panel != "Commands" {
		t.Fatal("not restored")
	}
	next.root = t.TempDir()
	next.loadKeys()
	run(key.NameEscape, 0)
	run("R", key.ModShortcut|key.ModShift)
	if next.panel != "" {
		t.Fatal("override crossed folders")
	}
}
func TestKeysRejectUnusableCombinations(t *testing.T) {
	for _, text := range []string{"", "V", "Shift+Z", "Shift+M", "Escape", "Alt+Enter", "Ctrl+K", "1"} {
		if _, err := parseChord(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	if _, err := (bindingPrefs{}).resolve(""); err != nil {
		t.Fatal(err)
	}
}
func TestPaneBindingsRespectFocusAndApprovals(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("unsent")
	press("T", key.ModShortcut)
	if s.panel != "" {
		t.Fatal("opened without pane")
	}
	press("B", key.ModShortcut|key.ModAlt)
	if s.panel != launcher {
		t.Fatal("did not open launcher")
	}
	press("W", key.ModShortcut)
	if s.panel != "" {
		t.Fatal("did not close launcher")
	}
	press("F", key.ModShortcut|key.ModShift)
	if s.panel != "Search project" {
		t.Fatal("did not open search")
	}
	s.pageSearch.SetText("file.name")
	press(key.NameReturn, 0)
	if s.current.action != "grep" || s.current.value != "file.name" || s.editor.Text() != "unsent" {
		t.Fatal("wrong search", s.current)
	}
}

func TestAdditionalBindingAndReset(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	press(key.NameF1, 0)
	click := func(id string) {
		t.Helper()
		if s.buttons[id] == nil {
			t.Fatal("missing button", id)
		}
		s.buttons[id].Click()
		press(key.NameF10, 0)
	}
	click("key-add")
	click("bind-commands")
	press(key.NameAlt, key.ModShortcut)
	press("D", key.ModShortcut|key.ModAlt)
	if _, err := s.keys.prefs.resolve(s.root); err != nil {
		t.Fatal(err)
	}
	press(key.NameEscape, 0)
	press("D", key.ModShortcut|key.ModAlt)
	if s.panel != "Commands" {
		t.Fatal("extra shortcut did not open palette", s.pageError)
	}
	press(key.NameEscape, 0)
	press(key.NameF1, 0)
	click("reset-commands")
	press(key.NameEscape, 0)
	press("D", key.ModShortcut|key.ModAlt)
	if s.panel != "" {
		t.Fatal("extra shortcut survived reset")
	}
	press("P", key.ModShortcut|key.ModShift)
	if s.panel != "Commands" {
		t.Fatal("default shortcut missing after reset")
	}
}
