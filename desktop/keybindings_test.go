package main

import (
	"gioui.org/io/key"
	"testing"
)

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
