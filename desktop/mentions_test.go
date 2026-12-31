package main

import (
	"os"
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestComposeWithMention(t *testing.T) {
	w, b := testWorkspace(t)
	for _, name := range []string{"my sample.go", "another sample.go", "hidden.go"} {
		if err := os.WriteFile(w.path(name), []byte("one\ntwo\nthree\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(w.path(".gitignore"), []byte("hidden.go\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, press := keyboard(t)
	s.root = w.root
	s.info = w.info()
	b.emit = s.receive
	run := func(action string) {
		t.Helper()
		if len(s.jobs) != 1 {
			t.Fatalf("missing %s request", action)
		}
		req := (<-s.jobs).req
		if req.action != action {
			t.Fatal("wrong action", req.action)
		}
		err := w.run(t.Context(), req, b)
		if err != nil {
			s.receive(event{kind: "Error", failed: true, text: err.Error()})
		}
		state := w.info()
		s.receive(event{kind: "done", state: &state, failed: err != nil})
		press(key.NameF10, 0)
	}
	draft := "Résumé @sam please"
	s.lineRange.SetText("4-9")
	s.lineAnchor = 9
	s.editor.SetText(draft)
	s.editor.SetCaret(11, 11)
	press(key.NameF10, 0)
	if s.busy() || s.chooser != nil {
		t.Fatal("scanned without activation")
	}
	press(key.NameTab, 0)
	run("glob")
	c := s.chooser
	if c == nil || len(c.matches) != 2 || len(c.paths) != 2 || c.input.Text() != "sam" {
		t.Fatal("picker", c)
	}
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	run("read_file")
	if s.fileOverlay == nil || s.fileOverlay.path != "my sample.go" || !s.extras.empty() {
		t.Fatal("preview", s.fileOverlay)
	}
	press(key.NameEscape, 0)
	if s.chooser != c || s.fileOverlay != nil {
		t.Fatal("lost suggestions")
	}
	press(key.NameEscape, 0)
	if s.editor.Text() != draft || s.overlayOpen() || !s.extras.empty() {
		t.Fatal("cancel lost draft")
	}
	if s.lineRange.Text() != "4-9" || s.lineAnchor != 9 {
		t.Fatal("cancel lost earlier line selection")
	}
	press(key.NameTab, 0)
	run("glob")
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	run("read_file")
	s.selectLine(2, false)
	s.buttons["attach-lines"].Click()
	press(key.NameF10, 0)
	run("attach")
	if s.lineRange.Text() != "4-9" || s.lineAnchor != 9 {
		t.Fatal("picker changed earlier line selection")
	}
	if s.overlayOpen() || s.editor.Text() != "Résumé my sample.go please" || len(s.extras.lines) != 1 || s.extras.lines[0].Text != "two" {
		t.Fatalf("draft %q, selection %+v", s.editor.Text(), s.extras.lines)
	}
}

func TestFilePickerStaysExplicit(t *testing.T) {
	s, press := keyboard(t)
	for _, text := range []string{"mail@example", "path/to/@foo", "file.go", "@foo#1-2", "@@hello"} {
		s.editor.SetText(text)
		s.editor.SetCaret(s.editor.Len(), s.editor.Len())
		if _, _, _, ok := s.atFile(); ok {
			t.Fatalf("matched %q", text)
		}
	}
	s.editor.SetText("@")
	s.editor.SetCaret(1, 1)
	s.chooseFile()
	press(key.NameEscape, 0)
	s.receive(event{kind: "inspect", name: "glob", paths: []string{"secret"}})
	s.receive(event{kind: "done", state: &s.info})
	if s.overlayOpen() || s.panel != "" || s.editor.Text() != "@" {
		t.Fatal("late results reopened picker")
	}

	w, b := testWorkspace(t)
	w.active.proc.Permissions([]string{"deny", "glob"})
	if err := w.run(t.Context(), request{action: "glob", chooser: &fileChooser{}}, b); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatal("bypassed file list rule", err)
	}
}
