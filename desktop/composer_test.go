package main

import (
	"image"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func TestComposerFooterTargets(t *testing.T) {
	s := &screen{theme: material.NewTheme(), buttons: map[string]*widget.Clickable{}, glyphs: map[*byte]*widget.Icon{}, branch: "dev"}
	s.actions = true
	s.applyPalette()
	var router input.Router
	var ops op.Ops
	frame := func(width int) int {
		ops.Reset()
		g := C{Ops: &ops, Source: router.Source(), Constraints: layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, 420)}}
		d := s.composer(g)
		router.Frame(&ops)
		return d.Size.Y
	}
	hover := func(width, x, fromBottom int) string {
		height := frame(width)
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(height-fromBottom))})
		frame(width)
		for name, btn := range s.buttons {
			if btn.Hovered() {
				return name
			}
		}
		return ""
	}
	for _, tc := range []struct {
		x, y int
		want string
	}{
		{26, 15, "branch"}, {125, 15, "policy"}, {515, 15, ""}, {125, 36, ""},
	} {
		if got := hover(642, tc.x, tc.y); got != tc.want {
			t.Errorf("at x=%d, %d from bottom: hovered %q, want %q", tc.x, tc.y, got, tc.want)
		}
	}
	s.branch = strings.Repeat("feature/", 30)
	s.info.status.MessageCount = 12
	s.info.status.TotalTokens = 124600
	s.info.status.MaxTokens = 256000
	s.info.status.CostKnown = true
	s.edits = true
	if got := hover(410, 155, 15); got != "policy" {
		t.Errorf("long branch crowded out permissions: hovered %q", got)
	}
}

func TestComposerNavigationKeepsDraft(t *testing.T) {
	s, press := keyboard(t)
	s.editor.SetText("keep this draft")
	for _, tc := range []struct{ button, panel string }{
		{"policy", "Permissions"}, {"commands", "Commands"},
	} {
		s.buttons[tc.button].Click()
		press(key.NameF10, 0)
		if s.panel != tc.panel || s.busy() {
			t.Fatalf("%s opened %q, want %q", tc.button, s.panel, tc.panel)
		}
		press(key.NameEscape, 0)
		if s.panel != "" || s.editor.Text() != "keep this draft" {
			t.Fatalf("lost draft after checking %s", tc.panel)
		}
	}
}
