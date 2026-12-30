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
	list            widget.List
	address, typing widget.Editor
	tab, problem    string
	snapshot, log   []string
	frame           paint.ImageOp
	pointer         browserPointer
	marker          image.Point
	positioned      bool
	keyboard        bool
}

func (w *browserPanel) clearPreview() {
	w.frame = paint.ImageOp{}
	w.pointer = browserPointer{}
	w.positioned = false
	w.snapshot, w.log = nil, nil
	w.tab, w.problem = "", ""
	w.list.Position = layout.Position{}
	w.keyboard = false
	w.typing = widget.Editor{SingleLine: true}
}
func (w *browserPanel) receive(e event) {
	w.clearPreview()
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
	small := g.Constraints.Max.X < g.Dp(530)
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
		nav = append(nav, rigid(button("back", "", icons.NavigationArrowBack)), rigid(button("forward", "", icons.NavigationArrowForward)), rigid(button("reload", "", icons.NavigationRefresh)))
	}
	nav = append(nav, flex(s.webEdit(&w.address, "http://localhost:3000")), gap(5), rigid(s.primary("web-go", "Go", nil, s.idle(func() { s.browse("navigate") }))))
	parts := []layout.FlexChild{rigid(row(nav...)), gap(8)}
	var body W
	switch {
	case !active:
		body = center(width(440, pad(8, 2, col(rigid(s.caption("Enter a URL to open an isolated Chrome session for this thread. The agent can use the same page. Avoid entering secrets.", s.muted))))))
	case w.tab != "":
		lines := w.log
		if w.tab == "text" {
			lines = w.snapshot
		}
		body = s.list(&w.list, len(lines), func(g C, i int) D { return pad(6, 1, s.body(lines[i], s.fg, true))(g) })
	case w.frame.Size().X == 0:
		body = center(button("snapshot", "Refresh preview", icons.NavigationRefresh))
	default:
		body = center(s.browserImage)
	}
	parts = append(parts, flex(surface(s.card, s.border, 7, body)))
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
	if active {
		var bar []layout.FlexChild
		toggle := s.button("web-keyboard", "", icons.HardwareKeyboard, w.keyboard, func() {
			w.keyboard = !w.keyboard
			if w.keyboard {
				s.focus = &w.typing
			}
		})
		if w.keyboard {
			bar = []layout.FlexChild{rigid(toggle), flex(s.webEdit(&w.typing, "Text for focused field")), rigid(button("type", "Type", nil)), rigid(button("Enter", "Enter", nil))}
		} else {
			for _, tab := range []struct{ action, label string }{{"", "Page"}, {"text", "Text"}} {
				bar = append(bar, rigid(s.button("web-tab-"+tab.action, tab.label, nil, w.tab == tab.action, func() { w.tab = tab.action; w.list.ScrollTo(0) })))
			}
			bar = append(bar, rigid(button("console", "Console", nil)), rigid(button("network", "Network", nil)), space())
			extra := []layout.FlexChild{rigid(button("snapshot", "", icons.NavigationRefresh)), rigid(button("PageUp", "", icons.NavigationArrowUpward)), rigid(button("PageDown", "", icons.NavigationArrowDownward)), rigid(toggle)}
			if small {
				if !shortWindow {
					parts = append(parts, rigid(row(bar...)))
					bar = nil
				} else if w.tab != "" {
					bar = []layout.FlexChild{rigid(s.button("web-page", "Page", nil, false, func() { w.tab = "" }))}
				} else {
					bar = []layout.FlexChild{rigid(s.button("web-text", "Text", nil, false, func() { w.tab = "text" }))}
				}
			}
			bar = append(bar, extra...)
		}
		parts = append(parts, gap(3), rigid(row(bar...)))
	}
	if end != nil {
		parts = append(parts, rigid(row(flex(s.label("Isolated Chrome", 12, s.muted, false)), rigid(end))))
	}
	return pad(12, 6, col(parts...))(g)
}

func (s *screen) webEdit(field *widget.Editor, hint string) W {
	return func(g C) D {
		if s.busy() {
			g = g.Disabled()
		}
		return s.formEdit(field, hint)(g)
	}
}
