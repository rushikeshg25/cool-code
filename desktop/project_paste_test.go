package main

import (
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
)

func TestProjectPaste(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "") // Deliver a synthetic native clipboard event below.
	t.Setenv("HOME", t.TempDir())
	for _, via := range []string{"shortcut", "shift", "button"} {
		t.Run(via, func(t *testing.T) {
			var router input.Router
			s, press := keyboardRouter(t, image.Pt(1200, 800), 2, &router)
			s.root = t.TempDir()
			s.editor.SetText("unfinished prompt")
			press("O", key.ModShortcut)
			s.path.SetText("/tmp/old")
			s.path.SetCaret(8, 5)
			switch via {
			case "shortcut":
				press("V", key.ModShortcut)
			case "shift":
				press("V", key.ModShortcut|key.ModShift)
			case "button":
				if s.buttons["paste-project"] == nil {
					t.Fatal("missing paste button")
				}
				s.buttons["paste-project"].Click()
				press(key.NameF10, 0)
			}
			if !router.ClipboardRequested() {
				t.Fatal("no clipboard read requested")
			}
			router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("café folder")) }})
			press(key.NameF10, 0)
			if got := s.path.Text(); got != "/tmp/café folder" || s.panel != "Open project" || s.editor.Text() != "unfinished prompt" || s.busy() {
				t.Fatalf("paste changed the wrong field, submitted or lost selection: %q, panel %q", got, s.panel)
			}
			if router.ClipboardRequested() {
				t.Fatal("duplicate clipboard read")
			}
		})
	}
}

func TestProjectPasteWaylandRetry(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Wayland clipboard helper")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("WAYLAND_DISPLAY", "test")
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	s, press := keyboard(t)
	wake := make(chan struct{}, 1)
	s.invalidate = func() { wake <- struct{}{} }
	press("O", key.ModShortcut)
	paste := func(script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
		press("V", key.ModShortcut)
		select {
		case <-wake:
			press(key.NameF10, 0)
		case <-time.After(3 * time.Second):
			t.Fatal("clipboard did not invalidate the window")
		}
	}
	paste("exit 1")
	if s.pageError == "" || s.paste != nil || s.path.Text() != "" {
		t.Fatal("non-text clipboard did not release the pending read")
	}
	paste("printf '%s' '/tmp/copied path'")
	if s.pageError != "" || s.path.Text() != "/tmp/copied path" || s.panel != "Open project" {
		t.Fatalf("retry failed: %q, %q", s.path.Text(), s.pageError)
	}
}

func TestProjectPasteDismiss(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1200, 800), 2, &router)
	s.root = t.TempDir()
	s.editor.SetText("draft")
	press("O", key.ModShortcut)
	press("V", key.ModShortcut)
	press(key.NameReturn, 0)
	if s.paste == nil || s.panel != "Open project" {
		t.Fatal("Enter selected a project before paste finished")
	}
	press(key.NameEscape, 0)
	press("O", key.ModShortcut)
	router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("/late")) }})
	press(key.NameF10, 0)
	if s.path.Text() != "" || s.editor.Text() != "draft" || s.paste != nil {
		t.Fatal("dismissed picker delivered stale clipboard data")
	}
}

func TestReadProjectText(t *testing.T) {
	path := "/tmp/real project"
	if runtime.GOOS == "windows" {
		path = "C:/real project"
	}
	uri := "file:///" + strings.ReplaceAll(strings.TrimPrefix(path, "/"), " ", "%20")
	for _, tc := range []struct{ input, want string }{
		{"a path/with spaces\r\n", "a path/with spaces"},
		{uri + "\r\n", filepath.FromSlash(path)},
		{"file://otherhost/tmp/work", ""},
		{"file:///tmp/bad%0Aname", ""},
		{"/tmp/first\n/tmp/second", ""},
		{"x\x00y", ""},
		{"\xff", ""},
		{strings.Repeat("a", 65537), ""},
	} {
		if got := readProjectText(strings.NewReader(tc.input)); got != tc.want {
			t.Errorf("paste %.50q: got %.50q, want %q", tc.input, got, tc.want)
		}
	}
}
