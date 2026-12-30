package main

import (
	"image"
	"strconv"

	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
	"net/url"
)

// Share one split across tools. Keep the user's ratio when the window is
// resized, even if one side temporarily hits its minimum width.
type toolDock struct {
	fraction      float32
	full          bool
	focusLauncher bool
	choices       widget.List
	splitGrip
}
type splitGrip struct {
	hover, dragging bool
	id              pointer.ID
	grab            int
}

const launcher = "Project tools"

func dockPage(name string) bool {
	switch name {
	case "Search project", "Browser", "Terminal", agentPanel, asidePanel, launcher, "Files", "File preview", "Changes", "Git status", "Activity":
		return true
	}
	return false
}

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
		// On wide monitors leave the chat column room for project actions.
		if width >= 4*minimum {
			f = .64
		}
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
		edge.width = 274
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
		body := s.panelView
		switch s.panel {
		case "Browser":
			body = s.browserView
		case "Terminal":
			body = s.terminalView
		case asidePanel:
			body = s.asideView
		case agentPanel:
			body = s.agentView
		case launcher:
			body = s.launcherView
		}
		parts := []layout.FlexChild{rigid(s.toolTabs(canSplit))}
		if s.find.open && !s.find.chat {
			parts = append(parts, rigid(s.findBar))
		}
		parts = append(parts, flex(body))
		return col(parts...)(g)
	}
	if !s.split {
		if s.find.open && s.find.chat {
			s.closeFind()
			s.focus = nil
		}
		// Never leave the microphone recording behind a full-width tool.
		s.speech.stopDictation()
		d.dragging, d.hover = false, false
		return right(g)
	}
	d.update(g, available, minimum)
	left := d.left(available, minimum)
	dims := row(rigid(func(g C) D {
		g.Constraints.Min.X, g.Constraints.Max.X = left, left
		parts := []layout.FlexChild{rigid(s.header)}
		if s.find.open && s.find.chat {
			parts = append(parts, rigid(s.findBar))
		}
		return col(append(parts, flex(s.conversation))...)(g)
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
		var tabs []layout.FlexChild
		if !s.split && (s.compact || s.collapsed) {
			tabs = append(tabs, rigid(s.toolButton("show-sidebar", "Show sidebar", nil, s.toggleSidebar)))
		}
		wide := g.Constraints.Max.X >= g.Dp(510)
		if s.panel != launcher {
			browser, terminal := "Browser", "Terminal"
			if page, err := url.Parse(s.web.address.Text()); err == nil && page.Hostname() != "" && s.browserActive {
				browser = short(page.Hostname(), 18)
			}
			if !wide || len(s.crew.runs) > 0 {
				if s.panel != "Browser" || len(s.crew.runs) > 0 {
					browser = ""
				}
				if s.panel != "Terminal" || len(s.crew.runs) > 0 {
					terminal = ""
				}
			}
			tabs = append(tabs, rigid(s.button("dock-browser", browser, icons.ActionLanguage, s.panel == "Browser", open("Browser"))), gap(3),
				rigid(s.terminalButton("dock-terminal", terminal, s.panel == "Terminal", open("Terminal"))))
			tabs = append(tabs, s.agentTabs("dock-agent", wide)...)
			if s.panel != "Browser" && s.panel != "Terminal" && s.panel != agentPanel && wide && len(s.crew.runs) == 0 {
				tabs = append(tabs, rigid(s.label(s.panel, 13, s.fg, true)))
			}
		}
		if s.panel != launcher {
			tabs = append(tabs, rigid(s.toolButton("dock-add", "Choose a tool", icons.ContentAdd, open(launcher))))
		}
		if s.panel == launcher {
			tabs = append(tabs, rigid(s.icon(icons.NavigationApps, s.muted, 17)), gap(8), rigid(s.label(launcher, 13, s.muted, false)))
		}
		tabs = append(tabs, space())
		if canSplit {
			icon := icons.NavigationFullscreen
			if s.dock.full {
				icon = icons.NavigationFullscreenExit
			}
			tabs = append(tabs, rigid(s.toolButton("dock-expand", "Toggle full width", icon, func() { s.dock.full = !s.dock.full })))
		}
		tabs = append(tabs, rigid(s.toolButton("dock-hide", "Hide right pane", icons.NavigationClose, func() { s.show("") })))
		return pad(8, 6, row(tabs...))(g)
	}
}

// Single-letter shortcuts only belong to the focused launcher. Typing into
// the composer beside it must never start a shell or dispatch a tool.
func (s *screen) launcherView(g C) D {
	choices := []struct {
		name   string
		letter key.Name
		icon   []byte
		open   func()
	}{
		{"Browser", "B", icons.ActionLanguage, func() { s.toggleTool("Browser") }},
		{"Terminal", "T", nil, func() { s.toggleTool("Terminal") }},
		{"Files", "F", icons.ActionDescription, s.action("glob", "")},
		{"Diff", "D", icons.CommunicationCallSplit, s.action("git_diff", "")},
		{"Activity", "A", icons.AVPlaylistAddCheck, func() { s.show("Activity") }},
		{asidePanel, "S", icons.CommunicationChatBubbleOutline, s.openAside},
	}
	d := &s.dock
	d.choices.Axis = layout.Vertical
	rows := []W{pad(10, 10, row(rigid(s.badge(s.root)), gap(9), flex(s.label(s.projectName(), 14, s.fg, true)))), pad(10, 6, s.lineRule)}
	for _, item := range choices {
		id := "surface-" + item.name
		rows = append(rows, wide(s.click(id, item.open, func(bg, fg ink) W {
			icon := s.icon(item.icon, fg, 17)
			if item.icon == nil {
				icon = terminalIcon(fg)
			}
			return surface(bg, ink{}, 7, pad(10, 7, row(rigid(icon), gap(11), flex(s.label(item.name, 14, fg, false)), rigid(s.keycap(string(item.letter))))))
		}, false)))
	}
	if actions := s.library.actions(s.root); len(actions) > 0 {
		rows = append(rows, pad(10, 7, s.lineRule))
		for i, a := range actions {
			label := a.Name
			if a.Shortcut != 0 {
				label += "   " + a.hint()
			}
			rows = append(rows, wide(s.button("run-action-"+strconv.Itoa(i), label, icons.AVPlayArrow, false, s.idle(func() { s.runAction(a) }))))
		}
	}
	list := s.list(&d.choices, len(rows), func(g C, i int) D { return rows[i](g) })
	dims := center(width(338, pad(8, 8, list)))(g)
	if d.focusLauncher {
		if first := s.buttons["surface-Browser"]; first != nil {
			g.Execute(key.FocusCmd{Tag: first})
			d.focusLauncher = false
		}
	}
	focused := false
	for _, item := range choices {
		if btn := s.buttons["surface-"+item.name]; btn != nil && g.Focused(btn) {
			focused = true
		}
	}
	if focused {
		for _, item := range choices {
			if e, ok := g.Event(key.Filter{Name: item.letter}); ok {
				if k, ok := e.(key.Event); ok && k.State == key.Press && item.open != nil {
					s.after = item.open
				}
			}
		}
	}
	return dims
}
