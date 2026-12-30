package main

import (
	"gioui.org/io/key"
	"path/filepath"
	"slices"
	"testing"
)

func TestLocalRefsAndPreviewPreservePane(t *testing.T) {
	s, press := keyboard(t)
	s.root = t.TempDir()
	body := "Try [first](src/file.go:3) and `main.go`. [x](../escape.go) [u](https://remote.org/file.go) [u](%2e%2e/escape.go)\n```\n`code.go`\n```"
	want := []fileRef{{filepath.Join("src", "file.go"), 3}, {"main.go", 0}}
	if refs := projectRefs(s.root, body); !slices.Equal(refs, want) {
		t.Fatal(refs)
	}
	s.editor.SetText("unsent")
	s.messages = []entry{{role: "Cool-Code", body: body}}
	s.show("Browser")
	press(key.NameF10, 0)
	s.buttons["ref-0-0"].Click()
	press(key.NameF10, 0)
	if s.current.action != "read_file" || !s.current.dialog || s.current.value != want[0].path {
		t.Fatal("wrong path or target")
	}
	s.receive(event{kind: "inspect", name: "read_file", text: "first\nsecond\nthird"})
	s.receive(event{kind: "done", state: &info{}})
	if s.fileOverlay == nil || s.fileOverlay.list.Position.First != 2 {
		t.Fatal("file not opened at line")
	}
	press(key.NameF10, 0)
	press(key.NameEscape, 0)
	if s.fileOverlay != nil || s.panel != "Browser" || s.editor.Text() != "unsent" {
		t.Fatal("preview displaced browser or draft")
	}
}
func TestSideQuestionsAndAgentPlacement(t *testing.T) {
	s, press := keyboard(t)
	s.connected = true
	s.editor.SetText("draft")
	s.show(launcher)
	press(key.NameF10, 0)
	press("S", 0)
	if s.panel != asidePanel || !s.split {
		t.Fatal("side chat not visible")
	}
	s.aside.draft.SetText("how?")
	press(key.NameReturn, 0)
	if s.current.action != "btw" || s.current.value != "how?" {
		t.Fatal("wrong worker", s.current.action)
	}
	s.receive(event{kind: "aside-answer", text: "side answer"})
	s.receive(event{kind: "done", state: &info{connected: true}})
	if len(s.aside.rows) != 2 || len(s.messages) > 0 || s.editor.Text() != "draft" {
		t.Fatal("side chat leaked")
	}
	s.chatOptions.FullView = true
	s.inspectAgent(&agentRun{name: "Rae"})
	press(key.NameF10, 0)
	if s.split || !s.dock.full {
		t.Fatal("agent did not honor main view")
	}
	s.chatOptions.FullView = false
	s.alternateOpen = true
	s.openAside()
	if !s.dock.full {
		t.Fatal("alternate open did not override placement")
	}
}
