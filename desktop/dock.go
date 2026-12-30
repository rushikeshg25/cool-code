package main

import (
	"image"

	gioevent "gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Share one split across tools. Keep the user's ratio when the window is
// resized, even if one side temporarily hits its minimum width.
type toolDock struct {
	fraction float32
	full     bool
	splitGrip
}
type splitGrip struct {
	hover, dragging bool
	id              pointer.ID
	grab            int
}

func dockPage(name string) bool { return name == "Browser" || name == "Terminal" || name == agentPanel }

func (s *screen) toggleTool(name string) {
	if s.pending != nil {
		return
	}
	if s.panel == name {
		s.show("")
	} else if dockPage(s.panel) {
		parents := s.parents
		s.show(name)
		s.parents = parents
	} else {
		s.openPanel(name)
	}
}

func (d *toolDock) left(width, minimum int) int {
	f := d.fraction
	if f == 0 {
		f = .52
	}
	return min(width-minimum, max(minimum, int(float32(width)*f+.5)))
}

func (d *toolDock) update(g C, width, minimum int) {
	if left, changed := d.move(g, d, d.left(width, minimum), minimum, width-minimum); changed {
		d.fraction = float32(left) / float32(width)
	}
}

// Measure the drag in the containing pane. The tool dock uses a ratio,
// whereas the sidebar keeps its chosen logical width when the window grows.
func (d *splitGrip) move(g C, tag gioevent.Tag, left, minimum, maximum int) (int, bool) {
	changed := false
	filter := pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Leave | pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel}
	for {
		ev, ok := g.Event(filter)
		if !ok {
			return left, changed
		}
		e := ev.(pointer.Event)
		switch e.Kind {
		case pointer.Enter:
			d.hover = true
		case pointer.Leave:
			d.hover = false
		case pointer.Cancel:
			d.dragging, d.hover = false, false
		case pointer.Press:
			if !d.dragging && (e.Source == pointer.Touch || e.Buttons.Contain(pointer.ButtonPrimary)) {
				d.dragging, d.id = true, e.PointerID
				d.grab = e.Position.Round().X - left
				g.Execute(pointer.GrabCmd{Tag: tag, ID: d.id})
			}
		case pointer.Drag, pointer.Release:
			if d.dragging && e.PointerID == d.id {
				left = min(maximum, max(minimum, e.Position.Round().X-d.grab))
				changed = true
				d.dragging = e.Kind != pointer.Release
			}
		}
	}
}

type sidebarSplit struct {
	splitGrip
	width unit.Dp
}

func (s *screen) sidebarWidth(g C) int {
	edge := &s.side
	if edge.width == 0 {
		edge.width = 228
	}
	keep := g.Dp(560)
	if dockPage(s.panel) && !s.dock.full {
		keep = g.Dp(696)
	}
	lo := g.Dp(212)
	hi := max(lo, min(g.Dp(440), g.Constraints.Max.X-keep))
	left := min(hi, max(lo, g.Dp(edge.width)))
	if x, moved := edge.move(g, edge, left, lo, hi); moved {
		edge.width = unit.Dp(x) / unit.Dp(g.Metric.PxPerDp)
		return x
	}
	return left
}

func (s *screen) sidebarHandle(g C, x int) {
	edge := &s.side
	half := g.Dp(4)
	defer clip.Rect(image.Rect(x-half, 0, x+half, g.Constraints.Max.Y)).Push(g.Ops).Pop()
	gioevent.Op(g.Ops, edge)
	pointer.CursorColResize.Add(g.Ops)
	if edge.hover || edge.dragging {
		paint.FillShape(g.Ops, s.muted, clip.Rect(image.Rect(x-g.Dp(1), 0, x+g.Dp(1), g.Constraints.Max.Y)).Op())
	}
}

func (s *screen) workspaceView(g C) D {
	d := &s.dock
	gutter, minimum := g.Dp(12), g.Dp(340)
	available := g.Constraints.Max.X - gutter
	canSplit := available >= 2*minimum
	s.split = canSplit && !d.full
	right := func(g C) D {
		body := s.browserView
		if s.panel == "Terminal" {
			body = s.terminalView
		} else if s.panel == agentPanel {
			body = s.agentView
		}
		return surface(s.rail, ink{}, 0, col(rigid(s.toolTabs(canSplit)), flex(body)))(g)
	}
	if !s.split {
		d.dragging, d.hover = false, false
		return right(g)
	}
	d.update(g, available, minimum)
	left := d.left(available, minimum)
	dims := row(rigid(func(g C) D {
		g.Constraints.Min.X, g.Constraints.Max.X = left, left
		return s.conversation(g)
	}), rigid(layout.Spacer{Width: 12}.Layout), flex(right))(g)
	// Track the drag in parent coordinates so the handle cannot move out
	// from under the pointer as the left column changes width.
	defer clip.Rect(image.Rect(left, 0, left+gutter, dims.Size.Y)).Push(g.Ops).Pop()
	gioevent.Op(g.Ops, d)
	pointer.CursorColResize.Add(g.Ops)
	x, y := left+gutter/2, dims.Size.Y/2
	line, handle := s.border, s.muted
	if d.hover || d.dragging {
		line, handle = s.muted, s.accentText
	}
	paint.FillShape(g.Ops, line, clip.Rect(image.Rect(x, 0, x+g.Dp(1), dims.Size.Y)).Op())
	paint.FillShape(g.Ops, handle, clip.UniformRRect(image.Rect(x-g.Dp(1), y-g.Dp(17), x+g.Dp(2), y+g.Dp(17)), g.Dp(2)).Op(g.Ops))
	return dims
}

func (s *screen) toolTabs(canSplit bool) W {
	return func(g C) D {
		open := func(name string) func() {
			return func() {
				if s.panel != name {
					s.toggleTool(name)
				}
			}
		}
		browser, terminal := "Browser", "Terminal"
		n := len(s.crew.runs)
		if n > 0 && (g.Constraints.Max.X < g.Dp(420) || (n > 1 && g.Constraints.Max.X < g.Dp(536))) {
			browser, terminal = "", ""
		}
		tabs := []layout.FlexChild{
			rigid(s.button("dock-browser", browser, icons.ActionLanguage, s.panel == "Browser", open("Browser"))), gap(4),
			rigid(s.terminalButton("dock-terminal", terminal, s.panel == "Terminal", open("Terminal"))),
		}
		tabs = append(tabs, s.agentTabs("dock-agent", g.Constraints.Max.X >= g.Dp(380))...)
		tabs = append(tabs, space())
		if canSplit {
			icon := icons.NavigationFullscreen
			if s.dock.full {
				icon = icons.NavigationFullscreenExit
			}
			tabs = append(tabs, rigid(s.button("dock-expand", "", icon, false, func() { s.dock.full = !s.dock.full })))
		}
		tabs = append(tabs, rigid(s.button("dock-hide", "", icons.NavigationClose, false, func() { s.show("") })))
		return pad(10, 8, row(tabs...))(g)
	}
}
