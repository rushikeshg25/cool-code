package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestChatProgressNavigation(t *testing.T) {
	s, _ := keyboard(t)
	s.editor.SetText("unsent")
	s.add(entry{role: "You", body: "Summarize this project"})
	var router input.Router
	var ops op.Ops
	frame := func(events ...pointer.Event) {
		for _, ev := range events {
			router.Queue(ev)
		}
		for range 2 {
			ops.Reset()
			g := C{Ops: &ops, Source: router.Source(), Now: time.Now(), Constraints: layout.Exact(image.Pt(720, 640)),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
			s.conversation(g)
			router.Frame(&ops)
		}
	}
	frame()
	r := &s.progress
	if len(r.ticks) != 0 {
		t.Fatal("chat that fits should have no ticks")
	}
	s.add(entry{role: "Cool-Code", body: strings.Repeat("A line of text.\n", 100)})
	frame()
	if len(r.ticks) < 6 || r.active != len(r.ticks)-1 {
		t.Fatalf("expected navigable reply at the end, got %d ticks, active %d", len(r.ticks), r.active)
	}
	middle := len(r.ticks) / 2
	point := f32.Pt(11, float32(r.top+middle*r.pitch))
	frame(pointer.Event{Kind: pointer.Move, Position: point, Source: pointer.Mouse})
	if !r.hover || !strings.Contains(s.progressHint(r.at(r.y)), "Summarize this project") || s.history.Position.BeforeEnd {
		t.Fatal("hover should preview the prompt without moving")
	}
	press := pointer.Event{Kind: pointer.Press, Position: point, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary}
	frame(press)
	if !r.dragging || !s.history.Position.BeforeEnd || s.history.Position.First != 1 || s.history.Position.Offset <= 0 || r.active != middle {
		t.Fatalf("expected to land inside the long reply, got %+v, tick %d", s.history.Position, r.active)
	}
	// Keep dragging beyond the hit area, then release over the conversation.
	outside := f32.Pt(100, 570)
	frame(pointer.Event{Kind: pointer.Move, Position: outside, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary})
	frame(pointer.Event{Kind: pointer.Release, Position: outside, Source: pointer.Mouse})
	if r.dragging || r.hover || s.history.Position.BeforeEnd || s.editor.Text() != "unsent" {
		t.Fatalf("drag to Latest failed, position %+v, dragging %v, hover %v", s.history.Position, r.dragging, r.hover)
	}
	press.Position = f32.Pt(11, float32(r.top))
	frame(press, pointer.Event{Kind: pointer.Release, Position: press.Position, Source: pointer.Mouse})
	if s.history.Position.First != 0 || s.history.Position.Offset != 0 || r.active != 0 {
		t.Fatal("first tick should jump to the start")
	}
	frame(pointer.Event{Kind: pointer.Scroll, Position: press.Position, Scroll: f32.Pt(0, 160), Source: pointer.Mouse})
	if s.history.Position.First == 0 && s.history.Position.Offset == 0 {
		t.Fatal("wheel over the ticks should scroll chat")
	}
}

func TestChatProgressPromptTargets(t *testing.T) {
	s := &screen{more: true, messages: []entry{
		{role: "You", body: "first"},
		{role: "Cool-Code", body: "reply"},
		{role: "You", body: "second\nquestion"},
		{role: "Cool-Code", body: "another reply"},
	}}
	s.history.Position = layout.Position{First: 3, BeforeEnd: true}
	r := &s.progress
	r.heights = []int{44, 62, 320, 60, 600}
	s.progressTicks(C{Metric: unit.Metric{PxPerDp: 1}}, 350)
	if len(r.ticks) < 3 || s.progressHint(0) != "Earlier messages" || s.progressHint(len(r.ticks)-1) != "Latest" {
		t.Fatal("wrong endpoints for paginated history")
	}
	if r.ticks[r.active] != (chatTick{row: 3, prompt: true}) || !strings.HasSuffix(s.progressHint(r.active), "second question") {
		t.Fatalf("expected to snap to the second prompt, got %+v", r.ticks[r.active])
	}
}
