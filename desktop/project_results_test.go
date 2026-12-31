package main

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestSearchIntoLargeFile(t *testing.T) {
	w, b := testWorkspace(t)
	path := "a file.txt"
	if runtime.GOOS != "windows" {
		path = "a file:22: name.txt"
	}
	text := "one: needle: 3\n" + strings.Repeat("another line of text long enough\n", 2200) + "two: Needle\nthree\nfour\n"
	if err := os.WriteFile(w.path(path), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	s, press := keyboard(t)
	s.root = w.root
	s.info = w.info()
	b.emit = s.receive
	run := func() {
		t.Helper()
		if len(s.jobs) != 1 {
			t.Fatal("expected a single inspection")
		}
		j := <-s.jobs
		if err := w.run(t.Context(), j.req, b); err != nil {
			t.Fatal(err)
		}
		s.receive(event{kind: "done", state: &s.info})
	}
	s.editor.SetText("please explain")
	s.show("Search project")
	s.pageSearch.SetText("needle")
	press(key.NameF10, 0)
	press(key.NameReturn, 0)
	run()
	if len(s.results) != 2 || s.results[1].line != 2202 || s.results[0].path != path {
		t.Fatal(s.results)
	}
	press(key.NameDownArrow, 0)
	press(key.NameReturn, 0)
	selected := s.current
	run()
	if f := s.fileOverlay; f == nil || f.offset != 2201 || f.lines[0] != "two: Needle" || s.lineRange.Text() != "2202" {
		t.Fatal("preview did not open at source line")
	}
	press(key.NameF10, 0)
	s.buttons["source-2204"].Click()
	press(key.NameF10, 0)
	s.selectLine(2202, true)
	if s.lineRange.Text() != "2202-2204" {
		t.Fatal(s.lineRange.Text())
	}
	s.selectLine(2203, true)
	if s.lineRange.Text() != "2203-2204" {
		t.Fatal("reverse extension lost anchor")
	}
	press(key.NameEscape, 0)
	if s.panel != "Search project" || s.pageIndex != 1 || s.pageSearch.Text() != "needle" || s.editor.Text() != "please explain" || s.busy() {
		t.Fatal("navigation displaced draft or results")
	}
	if err := os.WriteFile(w.path(path), []byte(strings.Replace(text, "two: Needle", "something else", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.run(t.Context(), selected, b); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("stale match", err)
	}
	w.active.proc.Permissions([]string{"deny", "read_file"})
	if err := w.run(t.Context(), selected, b); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatal("blocked file opened", err)
	}
}

func TestSearchSelectionIsExplicit(t *testing.T) {
	s, press := keyboard(t)
	s.show("File preview")
	s.inspectArg = "example.txt"
	s.lines = []string{"one", "two", "three"}
	s.editor.SetText("my draft")
	press(key.NameF10, 0)
	s.buttons["source-1"].Click()
	press(key.NameF10, 0)
	s.selectLine(3, true)
	if s.lineRange.Text() != "1-3" || s.busy() || !s.extras.empty() {
		t.Fatal("selection attached early")
	}
	s.lineRange.SetText("2")
	s.buttons["attach-lines"].Click()
	press(key.NameF10, 0)
	if s.current.action != "attach" || s.current.value != "@example.txt#2" || s.editor.Text() != "my draft" {
		t.Fatal("range override")
	}
}
