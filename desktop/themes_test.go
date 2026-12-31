package main

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"
)

func TestThemeMixBounds(t *testing.T) {
	a, b := rgb(0x00ff00), rgb(0xff00ff)
	for percent, want := range map[int]ink{-1: a, 0: a, 50: rgb(0x808080), 100: b, 101: b} {
		if got := mix(a, b, percent); got != want {
			t.Errorf("mix at %d%% = %v, want %v", percent, got, want)
		}
	}
}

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

func TestAppearanceInSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	s.loadThemes()
	s.editor.SetText("keep this draft")
	for _, id := range []string{"theme", "appearance", "settings-toggle-theme", "settings-Themes"} {
		if s.buttons[id] != nil {
			t.Fatalf("home sidebar exposes %q", id)
		}
	}
	click := func(id string) {
		t.Helper()
		if s.buttons[id] == nil {
			t.Fatalf("missing %s in %q", id, s.panel)
		}
		s.buttons[id].Click()
		press(key.NameF10, 0)
	}
	click("settings")
	for _, want := range []string{"Light", "Dark"} {
		click("settings-toggle-theme")
		if s.panel != "Settings" || s.themeName != want || s.light != (want == "Light") || openThemes().saved.Active != want {
			t.Fatalf("expected %s in Settings, got %q on %q: %s", want, s.themeName, s.panel, s.pageError)
		}
	}
	click("settings-Themes")
	click("theme-choice-3")
	if s.themeName != "Dark" {
		t.Fatal("preview replaced the active theme")
	}
	click("apply-theme")
	if s.panel != "Settings" || s.themeName != "Forest" || openThemes().saved.Active != "Forest" {
		t.Fatal("applying a theme did not update Appearance")
	}
	press("T", key.ModShortcut|key.ModShift)
	click("theme-choice-1")
	press(key.NameEscape, 0)
	if s.panel != "Settings" || s.themeName != "Forest" || s.light {
		t.Fatal("cancelling a preview lost the chosen theme")
	}
	press(key.NameEscape, 0)
	if s.panel != "" || s.editor.Text() != "keep this draft" {
		t.Fatal("settings lost the chat draft")
	}
}

func TestAppearanceQuickSwitchProtectsUnreadableFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, press := keyboard(t)
	s.loadThemes()
	press(",", key.ModShortcut)
	path, err := themesPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s.buttons["settings-toggle-theme"].Click()
	press(key.NameF10, 0)
	raw, err := os.ReadFile(path)
	if s.panel != "Settings" || s.pageError == "" || s.themeName != "Dark" || s.light || err != nil || string(raw) != "broken" {
		t.Fatal("failed switch lost settings, hid the error or changed the file")
	}
}
