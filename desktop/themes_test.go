package main

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"
)

func TestThemeColors(t *testing.T) {
	for _, spec := range presets {
		p, err := spec.palette()
		if err != nil || contrast(p.accent, p.onAccent) < 4.5 {
			t.Errorf("unreadable %s preset: %v", spec.Name, err)
		}
	}
	for _, value := range []string{"#abcdef", "ABCDEF", " #AbCdEF "} {
		if got, ok := parseColor(value); !ok || got != rgb(0xabcdef) {
			t.Errorf("color %q parsed as %v", value, got)
		}
	}
	for _, value := range []string{"", "#123", "gggggg", "#12233444", "##abcdef"} {
		if _, ok := parseColor(value); ok {
			t.Errorf("accepted %q", value)
		}
	}
	spec := presets[2]
	spec.Text = spec.Sidebar
	if _, err := spec.palette(); err == nil {
		t.Fatal("unreadable sidebar allowed")
	}
}

func TestThemePreviewAndSave(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, press := keyboard(t)
	s.editor.SetText("my draft")
	path, err := themesPath()
	if err != nil {
		t.Fatal(err)
	}
	open := func() { press("T", key.ModShortcut|key.ModShift) }
	open()
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	if s.palette != light {
		t.Fatal("arrow selection did not preview Light")
	}
	press(key.NameEscape, 0)
	if s.palette != dark || s.editor.Text() != "my draft" {
		t.Fatal("cancel changed the original colors or draft")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("preview wrote a file")
	}
	open()
	s.editTheme()
	p := s.themes
	p.fields[0].SetText("Night sky")
	p.fields[5].SetText("#12")
	press("S", key.ModShortcut)
	if p.problem == "" || s.themes == nil || s.palette != dark {
		t.Fatal("bad color did not keep last valid preview")
	}
	p.fields[5].SetText("#81A6E0")
	press("S", key.ModShortcut)
	if s.themes != nil || s.accent != rgb(0x81a6e0) || s.editor.Text() != "my draft" {
		t.Fatal("save lost colors or draft")
	}
	loaded := openThemes()
	if loaded.loadErr != nil || loaded.saved.Active != "Night sky" || loaded.preview != s.palette {
		t.Fatalf("restart lost selection: %v", loaded.loadErr)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0077 != 0 {
		t.Fatalf("theme file should be private: %v", err)
	}

	open()
	s.editTheme()
	s.themes.fields[5].SetText("#BBAADD")
	press("S", key.ModShortcut)
	loaded = openThemes()
	if len(loaded.saved.Custom) != 1 || loaded.preview.accent != rgb(0xbbaadd) {
		t.Fatal("editing a named theme should update it")
	}
	open()
	s.editTheme()
	s.themes.fields[0].SetText("Midnight")
	press("S", key.ModShortcut)
	if s.themes == nil || s.themes.problem == "" {
		t.Fatal("replaced a built-in theme")
	}
	s.themes.fields[0].SetText("Night sky copy")
	press("S", key.ModShortcut)
	if len(openThemes().saved.Custom) != 2 {
		t.Fatal("save as new replaced the original")
	}
	open()
	s.editTheme()
	s.saveTheme(true)
	if s.themes == nil || len(openThemes().saved.Custom) != 2 {
		t.Fatal("deleted without confirmation")
	}
	s.themes.confirm = true
	s.saveTheme(true)
	if saved := openThemes().saved; saved.Active != "Dark" || len(saved.Custom) != 1 || saved.Custom[0].Name != "Night sky" {
		t.Fatal("deleting an active theme should restore Dark and keep the original")
	}
}

func TestThemeFileProtection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := themeFile{Active: "Light"}
	old, err := readThemes()
	if err != nil {
		t.Fatal(err)
	}
	if err = f.save(old); err != nil {
		t.Fatal(err)
	}
	if err = old.save(old); err == nil {
		t.Fatal("a stale window overwrote a newer choice")
	}
	path, err := themesPath()
	if err != nil {
		t.Fatal(err)
	}
	bad := []byte(`{"active":"Missing"}`)
	if err = os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	p := openThemes()
	if p.loadErr == nil || p.preview != dark {
		t.Fatal("bad file must fall back to Dark")
	}
	if err = f.save(old); err == nil {
		t.Fatal("overwrote unreadable theme data")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(bad) {
		t.Fatal("corrupt file was modified")
	}
	target := filepath.Join(filepath.Dir(path), "other.json")
	if err = os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(target, path); err != nil {
		t.Skip(err)
	}
	if err = f.save(old); err == nil {
		t.Fatal("theme store followed a symlink")
	}
}

func TestThemeShortcutDuringApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, press := keyboard(t)
	s.pending = &prompt{ctx: t.Context(), reply: make(chan decision, 1)}
	press("T", key.ModShortcut|key.ModShift)
	press("S", key.ModShortcut)
	if s.themes != nil || s.pending == nil || len(s.pending.reply) > 0 {
		t.Fatal("theme shortcut interrupted approval")
	}
}
