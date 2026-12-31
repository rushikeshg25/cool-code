package main

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

func TestLocalRefsAndPreviewPreservePane(t *testing.T) {
	s, press := keyboard(t)
	s.root = t.TempDir()
	body := "Try [first](src/file.go:3) and `main.go`. [x](../escape.go) [u](https://remote.org/file.go) [u](%2e%2e/escape.go)\n```\n`code.go`\n```"
	want := []fileRef{{filepath.Join("src", "file.go"), 3}, {"main.go", 0}}
	if refs := s.reply(&entry{body: body}).refs; !slices.Equal(refs, want) {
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

func TestSideChatPointerPlacement(t *testing.T) {
	for _, tc := range []struct {
		button pointer.Buttons
		mods   key.Modifiers
		full   bool
	}{
		{pointer.ButtonPrimary, 0, false},
		{pointer.ButtonPrimary, key.ModShortcut, true},
		{pointer.ButtonTertiary, 0, true},
	} {
		var ops op.Ops
		var r input.Router
		s := &screen{buttons: map[string]*widget.Clickable{}}
		count := 0
		target := s.click("surface-"+asidePanel, func() { count++; s.openAside() }, func(bg, fg ink) W { return func(g C) D { return D{Size: g.Constraints.Max} } }, false)
		frame := func() {
			ops.Reset()
			target(C{Ops: &ops, Source: r.Source(), Now: time.Now(), Constraints: layout.Exact(image.Pt(80, 40)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
			r.Frame(&ops)
			if fn := s.after; fn != nil {
				s.after = nil
				fn()
			}
		}
		frame()
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			buttons := tc.button
			if kind == pointer.Release {
				buttons = 0
			}
			r.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(20, 15), Buttons: buttons, Modifiers: tc.mods})
			frame()
		}
		if count != 1 || s.dock.full != tc.full || s.alternateOpen {
			t.Errorf("click %+v opened %d times with full=%v", tc, count, s.dock.full)
		}
	}
}

func TestInlineSymbolsAreNotFileLinks(t *testing.T) {
	s, _ := keyboard(t)
	s.root = t.TempDir()
	body := "Call `tpl.StripHTML`, `helpers.IsWhitespace`, or `os.path.join` in `main.go`. Inspect `src/layout.Custom`, `build.Custom:10`, [schema](other.Custom), and `README.MD`."
	want := []fileRef{{"main.go", 0}, {filepath.Join("src", "layout.Custom"), 0}, {"build.Custom", 10}, {"other.Custom", 0}, {"README.MD", 0}}
	if got := s.reply(&entry{body: body}).refs; !slices.Equal(got, want) {
		t.Fatalf("file actions = %+v", got)
	}
}

func TestCodeDisplayIndentation(t *testing.T) {
	if got := codeDisplay("if ok {\n\t\trun()\n}"); got != "if ok {\n        run()\n}" {
		t.Fatalf("rendered code = %q", got)
	}
}
