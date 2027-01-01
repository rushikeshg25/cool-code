package main

import (
	"image"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

func TestChatZoomKeepsReadingPosition(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(960, 640))
	// Only the first half rewraps as available width changes.
	body := strings.Repeat("A **formatted** paragraph with enough words to wrap when zooming into the conversation.\n\n", 50)
	s.add(entry{role: "Cool-Code", body: body + strings.Repeat("Short line.\n\n", 50)})
	press(key.NameF10, 0)
	s.history.ScrollTo(0)
	// Position the top of the viewport inside paragraph 76.
	paragraph := func() replyBlock { return s.messages[0].rendered.blocks[75] }
	s.history.Position.Offset = paragraph().top + 15
	press(key.NameF10, 0)
	check := func() {
		t.Helper()
		b := paragraph()
		y := s.history.Position.Offset - b.top
		if y < 0 || y >= b.height {
			t.Fatalf("zoom %d lost paragraph 76 at %d, offset=%d", s.zoom, b.top, s.history.Position.Offset)
		}
	}
	for range 4 {
		press("=", key.ModShortcut)
		check()
	}
	press("0", key.ModShortcut)
	check()
}

func TestChatFindScrollsInsideReply(t *testing.T) {
	for name, body := range map[string]string{
		"paragraphs": strings.Repeat("Short line.\n\n", 75) + "**Needle**\n\n" + strings.Repeat("Short line.\n\n", 25),
		"code":       "```go\n" + strings.Repeat("// short\n", 75) + "// Needle\n" + strings.Repeat("// short\n", 25) + "```",
		"table":      "a|b\n---|---\n" + strings.Repeat("a|b\n", 75) + "c|Needle\n" + strings.Repeat("a|b\n", 25),
		"lines":      strings.Repeat("Line\n", 75) + "Needle\n" + strings.Repeat("Line\n", 25),
	} {
		t.Run(name, func(t *testing.T) {
			s, press := keyboardAtSize(t, image.Pt(960, 640))
			s.more = true
			s.add(entry{role: "Cool-Code", body: body})
			press(key.NameF10, 0)
			press("F", key.ModShortcut)
			s.find.input.SetText("needle")
			press(key.NameF10, 0)
			p, h := s.history.Position, s.progress.heights[1]
			if p.First != 1 || p.Offset < h*65/100 || p.Offset > h*80/100 {
				t.Fatalf("match near 75%% of height %d, got %+v", h, p)
			}
			m := s.messages[0].rendered.match
			if m.height <= 0 || m.height > 60 || m.top < p.Offset || m.top > p.Offset+30 {
				t.Fatalf("misplaced match: %+v", m)
			}
			s.history.Position.Offset -= 150
			press(key.NameF10, 0)
			if s.history.Position.Offset != p.Offset-150 {
				t.Fatal("Find snapped back after scrolling")
			}
		})
	}
}

func TestChatPageKeysDuringStream(t *testing.T) {
	s, press := keyboard(t)
	s.receive(event{kind: "delta", text: strings.Repeat("line\n", 100)})
	press(key.NameF10, 0)
	end := s.history.Position.Offset
	press(key.NamePageUp, 0)
	p := s.history.Position
	if !p.BeforeEnd || end-p.Offset < 300 {
		t.Fatalf("Page Up from %d did not move a page: %+v", end, p)
	}
	s.receive(event{kind: "delta", text: "new line\n"})
	press(key.NameF10, 0)
	if s.history.Position.Offset != p.Offset {
		t.Fatal("new tokens displaced reader")
	}
	press(key.NamePageDown, 0)
	press(key.NamePageDown, 0)
	if s.history.Position.BeforeEnd {
		t.Fatal("Page Down did not reach latest")
	}
	s.receive(event{kind: "delta", text: strings.Repeat("more lines\n", 30)})
	press(key.NameF10, 0)
	if s.history.Position.BeforeEnd || s.history.Position.Offset <= end {
		t.Fatal("follow did not resume after returning to the end")
	}
	s.editor.SetText("preserve this draft")
	press(key.NameF10, 0)
	press(key.NamePageUp, 0)
	if s.history.Position.BeforeEnd || s.editor.Text() != "preserve this draft" {
		t.Fatal("stole Page Up from draft")
	}
}

func TestChatWheelInGutter(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1500, 760), 2, &router)
	s.add(entry{role: "Cool-Code", body: strings.Repeat("line\n", 100)})
	press(key.NameF10, 0)
	for _, x := range []float32{405, 1430} {
		before := s.history.Position.Offset
		router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(x, 200), Scroll: f32.Pt(0, -160)})
		press(key.NameF10, 0)
		if s.history.Position.Offset >= before {
			t.Errorf("wheel at x=%v did not scroll chat", x)
		}
	}
}
