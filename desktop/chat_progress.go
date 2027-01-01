package main

import (
	"image"
	"strconv"
	"strings"

	gioevent "gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// Each tick targets a row and an offset within it, so even a single long
// answer can be scrubbed without laying out offscreen messages.
type chatTick struct {
	row, offset int
	prompt      bool
}

type chatProgress struct {
	width, scale          int
	heights               []int
	ticks                 []chatTick
	top, pitch, active, y int
	hover, dragging       bool
	id                    pointer.ID
}

func (r *chatProgress) at(y int) int {
	return min(len(r.ticks)-1, max(0, (y-r.top+r.pitch/2)/r.pitch))
}

func (s *screen) progressEnabled(g C) bool {
	return g.Enabled() && s.modelMenu == nil && s.fileOverlay == nil && !s.bar.open && s.menu == nil
}

func (s *screen) updateProgress(g C, count int) {
	r := &s.progress
	width, scale := min(g.Constraints.Max.X, g.Dp(chatWidth)), g.Dp(100)
	if r.width != width || r.scale != scale || len(r.heights) > count {
		*r = chatProgress{width: width, scale: scale}
	}
	for len(r.heights) < count {
		h := g.Dp(64)
		if i := s.messageIndex(len(r.heights)); i > 0 && !s.messages[i].toolsOpen && s.messages[i].groupedTool() && s.messages[i-1].groupedTool() {
			h = 0
		}
		r.heights = append(r.heights, h)
	}
	if !s.progressEnabled(g) || len(r.ticks) == 0 {
		r.hover, r.dragging = false, false
		return
	}
	filter := pointer.Filter{
		Target: r,
		Kinds: pointer.Enter | pointer.Leave | pointer.Move | pointer.Press |
			pointer.Release | pointer.Drag | pointer.Cancel | pointer.Scroll,
		ScrollY: pointer.ScrollRange{Min: -8192, Max: 8192},
	}
	for {
		ev, ok := g.Event(filter)
		if !ok {
			return
		}
		e := ev.(pointer.Event)
		switch e.Kind {
		case pointer.Cancel:
			r.dragging, r.hover = false, false
		case pointer.Leave:
			r.hover = false
		case pointer.Move, pointer.Enter:
			r.hover, r.y = true, e.Position.Round().Y
		case pointer.Scroll:
			s.follow = false
			s.history.Position.BeforeEnd = true
			s.history.Position.Offset += e.Scroll.Round().Y
		case pointer.Release:
			if r.id == e.PointerID {
				r.dragging = false
			}
		case pointer.Press, pointer.Drag:
			if e.Kind == pointer.Press && !r.dragging && (e.Source == pointer.Touch || e.Buttons.Contain(pointer.ButtonPrimary)) {
				r.dragging, r.id = true, e.PointerID
				g.Execute(pointer.GrabCmd{Tag: r, ID: r.id})
			}
			if !r.dragging || r.id != e.PointerID {
				continue
			}
			r.y = e.Position.Round().Y
			tick := r.ticks[r.at(r.y)]
			s.follow = false
			s.history.ScrollTo(tick.row)
			s.history.Position.Offset = tick.offset
		}
	}
}

// Estimate only unseen rows. Reuse the visible rows' measured heights to
// position the current tick and snap nearby destinations to user prompts.
func (s *screen) progressTicks(g C, height int) {
	r, p := &s.progress, s.history.Position
	r.ticks = r.ticks[:0]
	if height < g.Dp(100) || (!p.BeforeEnd && p.First == 0 && p.Offset <= 0) {
		return
	}
	distance, position := -height, p.Offset
	for i, h := range r.heights {
		distance += h
		if i < p.First {
			position += h
		}
	}
	if distance <= 0 {
		return
	}
	r.pitch = max(1, g.Dp(10))
	steps := min(height*2/3/r.pitch, max(5, distance/max(1, g.Dp(48))))
	r.top = (height - steps*r.pitch) / 2
	r.active = min(steps, max(0, (position*steps+distance/2)/distance))
	if !p.BeforeEnd {
		r.active = steps
	}
	row, start := 0, 0
	for i := range steps {
		target := i * distance / steps
		for start+r.heights[row] <= target {
			start += r.heights[row]
			row++
		}
		r.ticks = append(r.ticks, chatTick{row: row, offset: target - start})
	}
	r.ticks = append(r.ticks, chatTick{row: len(r.heights)})
	start = 0
	for i, h := range r.heights {
		if start >= distance {
			break
		}
		slot := (start*steps + distance/2) / distance
		if m := s.messageIndex(i); m >= 0 && s.messages[m].role == "You" && slot < steps && (slot > 0 || start == 0) {
			r.ticks[slot] = chatTick{row: i, prompt: true}
		}
		start += h
	}
}

func (s *screen) messageIndex(row int) int {
	if s.more {
		return row - 1
	}
	return row
}

func (s *screen) progressHint(i int) string {
	r := &s.progress
	if i == len(r.ticks)-1 {
		return "Latest"
	}
	m := s.messageIndex(r.ticks[i].row)
	if m < 0 {
		return "Earlier messages"
	}
	prefix := strconv.Itoa(i*100/(len(r.ticks)-1)) + "%"
	for ; m >= 0; m-- {
		if s.messages[m].role == "You" {
			return prefix + "   " + strings.Join(strings.Fields(short(s.messages[m].body, 56)), " ")
		}
	}
	return prefix
}

func (s *screen) drawProgress(g C, height int) {
	s.progressTicks(g, height)
	r := &s.progress
	if len(r.ticks) == 0 {
		return
	}
	// Stay near the pane edge on wide screens and inside the existing
	// message padding on narrow ones. Do not shift the reading column.
	x := min(g.Dp(24), g.Dp(8)+(g.Constraints.Max.X-r.width)/2)
	bounds := image.Rect(x-g.Dp(4), r.top-r.pitch/2, x+g.Dp(16), height-r.top+r.pitch/2)
	if s.progressEnabled(g) {
		area := clip.Rect(bounds).Push(g.Ops)
		gioevent.Op(g.Ops, r)
		semantic.LabelOp("Scroll conversation").Add(g.Ops)
		pointer.CursorPointer.Add(g.Ops)
		area.Pop()
	}
	hot := -1
	if r.hover || r.dragging {
		hot = r.at(r.y)
	}
	for i, t := range r.ticks {
		c, w := s.muted, g.Dp(8)
		c.A = 42
		if t.prompt {
			c.A, w = 100, g.Dp(11)
		}
		if i == r.active {
			c, w = s.accentText, g.Dp(14)
		} else if i == hot {
			c, w = s.fg, g.Dp(15)
		}
		y := r.top + i*r.pitch
		bar := image.Rect(x, y, x+w, y+max(1, g.Dp(2)))
		paint.FillShape(g.Ops, c, clip.UniformRRect(bar, g.Dp(1)).Op(g.Ops))
	}
	if hot >= 0 {
		g.Constraints = layout.Constraints{Max: image.Pt(min(g.Dp(340), g.Constraints.Max.X-g.Dp(40)), g.Dp(36))}
		rec := op.Record(g.Ops)
		tip := surface(s.card, s.border, 7, pad(10, 6, s.label(s.progressHint(hot), 12, s.fg, false)))(g)
		draw := rec.Stop()
		off := op.Offset(image.Pt(x+g.Dp(20), r.top+hot*r.pitch-tip.Size.Y/2)).Push(g.Ops)
		draw.Add(g.Ops)
		off.Pop()
	}
}
