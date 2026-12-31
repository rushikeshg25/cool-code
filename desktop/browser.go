package main

import (
	"image"
	"image/color"
	"strings"

	gioevent "gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type browserPanel struct {
	list                 widget.List
	address, typing      widget.Editor
	tab, problem         string
	snapshot, log        []string
	frame                paint.ImageOp
	pointer              browserPointer
	marker               image.Point
	positioned           bool
	keyboard             bool
	menu                 bool
	outside              widget.Clickable
	options              widget.List
	zoom                 int
	pan                  image.Point
	horizontal, vertical widget.Scrollbar
}

func (w *browserPanel) clearPreview() {
	w.frame = paint.ImageOp{}
	w.pointer = browserPointer{}
	w.positioned = false
	w.snapshot, w.log = nil, nil
	w.tab, w.problem = "", ""
	w.list.Position = layout.Position{}
	w.keyboard, w.menu = false, false
	w.typing = widget.Editor{SingleLine: true}
}
func (w *browserPanel) receive(e event) {
	prev := w.address.Text()
	w.clearPreview()
	if e.preview == nil || prev != e.preview.Location {
		w.pan = image.Point{}
	}
	w.problem = e.text
	if e.preview == nil {
		w.address = widget.Editor{SingleLine: true}
		return
	}
	w.frame = paint.NewImageOp(e.preview.Image)
	w.marker, w.positioned = e.preview.Pointer, e.preview.Positioned
	w.snapshot = strings.Split(e.preview.Snapshot, "\n")
	w.address = widget.Editor{SingleLine: true}
	w.address.SetText(e.preview.Location)
	w.address.SetCaret(w.address.Len(), w.address.Len())
}

func (s *screen) browserSummary() string {
	switch {
	case s.browserRule == "deny":
		return "Blocked by this thread’s permissions"
	case s.browserActive:
		return "Session open in this thread"
	}
	return "Visit a URL in isolated Chrome"
}

func (s *screen) browse(action string) {
	if s.busy() || s.pending != nil {
		return
	}
	w := &s.web
	w.menu = false
	if s.find.open {
		s.closeFind()
	}
	a := tools.BrowserAction{Action: action}
	switch action {
	case "navigate":
		a.URL = strings.TrimSpace(s.web.address.Text())
		if a.URL == "" {
			s.pageError = "Enter an HTTP or HTTPS address."
			s.focus = &s.web.address
			return
		}
	case "type":
		a.Text = s.web.typing.Text()
		if a.Text == "" {
			s.pageError = "Enter text for the focused page field."
			return
		}
		s.web.typing = widget.Editor{SingleLine: true}
	case "Enter", "PageUp", "PageDown":
		a.Action, a.Key = "press", action
	}
	w.problem = ""
	s.startForm(request{action: "browser", browser: a})
}

// Convert a completed gesture to one browser action and one approval.
// Pointer motion while reading a page never calls the helper or the model.
type browserPointer struct {
	held  bool
	id    pointer.ID
	start image.Point
	right bool
}

func (p *browserPointer) action(ev pointer.Event, display, viewport image.Point) (tools.BrowserAction, bool) {
	var a tools.BrowserAction
	pos := ev.Position.Round()
	inside := pos.In(image.Rectangle{Max: display})
	project := func(pt image.Point) image.Point {
		return image.Pt(pt.X*viewport.X/display.X, pt.Y*viewport.Y/display.Y)
	}
	switch ev.Kind {
	case pointer.Cancel:
		p.held = false
	case pointer.Press:
		if !inside || p.held || ev.Buttons.Contain(pointer.ButtonTertiary) {
			return a, false
		}
		p.held, p.id, p.start, p.right = true, ev.PointerID, pos, ev.Buttons.Contain(pointer.ButtonSecondary)
	case pointer.Release:
		if !p.held || ev.PointerID != p.id {
			return a, false
		}
		p.held = false
		if !inside || !p.start.In(image.Rectangle{Max: display}) {
			return a, false
		}
		start, end := project(p.start), project(pos)
		a = tools.BrowserAction{Action: "point", X: start.X, Y: start.Y}
		if p.right {
			a.Button = "right"
		} else if d := pos.Sub(p.start); d.X*d.X+d.Y*d.Y > 16 && start != end {
			delta := end.Sub(start)
			a.Action, a.DX, a.DY = "swipe", delta.X, delta.Y
		}
		return a, true
	case pointer.Scroll:
		if !inside || p.held {
			return a, false
		}
		delta := ev.Scroll.Round()
		pt := project(pos)
		a = tools.BrowserAction{Action: "scroll", X: pt.X, Y: pt.Y, DX: delta.X, DY: delta.Y}
		return a, delta.X != 0 || delta.Y != 0
	}
	return a, false
}

func (s *screen) browserImage(g C) D {
	w := &s.web
	d := (widget.Image{Src: w.frame, Fit: widget.Contain}).Layout(g)
	if d.Size.X < 1 || d.Size.Y < 1 {
		return d
	}
	defer clip.Rect{Max: d.Size}.Push(g.Ops).Pop()
	size := w.frame.Size()
	if w.positioned {
		pos := image.Pt(w.marker.X*d.Size.X/size.X, w.marker.Y*d.Size.Y/size.Y)
		circle := clip.Ellipse(image.Rectangle{Min: pos, Max: pos}.Inset(-g.Dp(6))).Path(g.Ops)
		paint.FillShape(g.Ops, color.NRGBA{A: 220}, clip.Stroke{Path: circle, Width: 4}.Op())
		paint.FillShape(g.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Stroke{Path: circle, Width: 2}.Op())
	}
	if s.busy() || s.pending != nil {
		w.pointer = browserPointer{}
		return d
	}
	gioevent.Op(g.Ops, &w.pointer)
	pointer.CursorPointer.Add(g.Ops)
	limit := pointer.ScrollRange{Min: -4096, Max: 4096}
	filter := pointer.Filter{Target: &w.pointer, Kinds: pointer.Press | pointer.Release | pointer.Scroll | pointer.Cancel, ScrollX: limit, ScrollY: limit}
	var action tools.BrowserAction
	for {
		e, ok := g.Event(filter)
		if !ok {
			break
		}
		a, ok := w.pointer.action(e.(pointer.Event), d.Size, size)
		if !ok {
			continue
		}
		if a.Action == "scroll" && action.Action == "scroll" {
			action.DX = max(-4096, min(4096, action.DX+a.DX))
			action.DY = max(-4096, min(4096, action.DY+a.DY))
		} else if action.Action == "" {
			action = a
		}
	}
	if action.Action != "" && (action.Action != "scroll" || action.DX != 0 || action.DY != 0) {
		s.after = func() { w.problem = ""; s.startForm(request{action: "browser", browser: action}) }
	}
	return d
}

func (s *screen) browserView(g C) D {
	w := &s.web
	w.list.Axis = layout.Vertical
	small := g.Constraints.Max.X < g.Dp(415)
	shortWindow := g.Constraints.Max.Y < g.Dp(340)
	button := func(action, label string, ic []byte) W {
		return s.button("web-"+action, label, ic, w.tab == action, s.idle(func() { s.browse(action) }))
	}
	var end W
	if s.current.action == "browser" && s.busy() {
		end = s.button("web-stop", "Stop", icons.AVStop, false, s.stop)
	} else if s.browserActive {
		end = button("close", "End session", icons.NavigationClose)
	}
	if s.browserRule == "deny" {
		items := []layout.FlexChild{rigid(s.caption(s.browserSummary()+".", s.muted))}
		items = append(items, gap(10), rigid(s.button("browser-permissions", "Permissions", icons.ActionVerifiedUser, true, s.idle(func() { s.openPanel("Permissions") }))))
		if end != nil {
			items = append(items, rigid(end))
		}
		return pad(14, 9, center(col(items...)))(g)
	}
	active := s.browserActive || w.frame.Size().X > 0
	var nav []layout.FlexChild
	if active {
		navButton := func(action, hint string, icon []byte) layout.FlexChild {
			return rigid(s.toolButton("web-"+action, hint, icon, s.idle(func() { s.browse(action) })))
		}
		nav = append(nav, navButton("back", "Back", icons.NavigationArrowBack), navButton("forward", "Forward", icons.NavigationArrowForward), navButton("reload", "Reload page", icons.NavigationRefresh))
	}
	nav = append(nav, flex(s.webEdit(&w.address, "Enter an HTTP or HTTPS URL")))
	if !active || !small {
		nav = append(nav, gap(4), rigid(s.toolButton("web-go", "Go", icons.NavigationArrowForward, s.idle(func() { s.browse("navigate") }))))
	}
	if active {
		nav = append(nav, rigid(s.toolButton("web-keyboard", "Type on page", icons.HardwareKeyboard, s.idle(func() {
			w.keyboard = !w.keyboard
			if w.keyboard {
				s.focus = &w.typing
			}
		}))), rigid(s.toolButton("web-more", "Browser options", icons.NavigationMoreVert, func() { w.menu = !w.menu; w.options.ScrollTo(0) })))
	}
	if s.busy() && s.current.action == "browser" {
		nav = append(nav, rigid(end))
	}
	parts := []layout.FlexChild{rigid(pad(6, 3, row(nav...))), gap(3)}
	if active && w.keyboard {
		parts = append(parts, rigid(pad(8, 3, row(flex(s.webEdit(&w.typing, "Text for focused field")), rigid(button("type", "Type", nil)), rigid(button("Enter", "Enter", nil))))))
	}
	if active && w.tab != "" {
		parts = append(parts, rigid(pad(7, 3, row(rigid(s.button("web-page", "Page", icons.NavigationArrowBack, false, func() {
			if s.find.open {
				s.closeFind()
			}
			w.tab = ""
		})), gap(8), flex(s.label(map[string]string{"text": "Page text", "console": "Console", "network": "Network"}[w.tab], 13, s.fg, true))))))
	}
	var body W
	switch {
	case !active:
		body = center(width(440, pad(8, 2, col(rigid(s.caption("Enter a URL to open an isolated Chrome session for this thread. The agent can use the same page. Avoid entering secrets.", s.muted))))))
	case w.tab != "":
		lines := w.log
		if w.tab == "text" {
			lines = w.snapshot
		}
		if w.tab == "console" && len(lines) > 0 {
			parts = append(parts, rigid(s.button("select-console", "Find & select output", icons.ActionSearch, false, func() {
				s.showOutput("Browser console", strings.Join(lines, "\n"), w.list.Position.First)
			})))
		}
		body = s.list(&w.list, len(lines), func(g C, i int) D {
			line := pad(9, 3, s.body(lines[i], s.fg, true))
			if s.find.selected(i) {
				line = wide(surface(s.tint, s.border, 4, line))
			}
			return line(g)
		})
	case w.frame.Size().X == 0:
		body = center(button("snapshot", "Refresh preview", icons.NavigationRefresh))
	default:
		body = s.browserCanvas
	}
	parts = append(parts, flex(func(g C) D {
		input := g
		if w.menu {
			input = g.Disabled()
		}
		dims := surface(s.rail, ink{}, 0, body)(input)
		if w.menu {
			s.browserMenu(g)
		}
		return dims
	}))
	problem := s.pageError
	if problem == "" {
		problem = w.problem
	}
	if problem != "" {
		if shortWindow {
			parts = append(parts, rigid(s.label(problem, 12, s.warn, false)))
		} else {
			parts = append(parts, gap(4), rigid(s.caption(short(problem, 350), s.warn)))
		}
	} else if s.busy() && !shortWindow && !s.split {
		parts = append(parts, gap(4), rigid(s.label(s.status, 12, s.muted, false)))
	}
	return col(parts...)(g)
}

func (s *screen) webEdit(field *widget.Editor, hint string) W {
	return func(g C) D {
		if s.busy() {
			g = g.Disabled()
		}
		if field == &s.web.address {
			bg := ink{}
			if g.Focused(field) {
				bg = s.card
			}
			return surface(bg, ink{}, 7, pad(7, 9, s.searchInput(field, hint)))(g)
		}
		return s.formEdit(field, hint)(g)
	}
}
