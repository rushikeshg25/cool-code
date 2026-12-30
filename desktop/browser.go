package main

import (
	"image"
	"strings"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type browserPanel struct {
	address, typing widget.Editor
	tab, problem    string
	snapshot, log   []string
	frame           paint.ImageOp
	click           gesture.Click
	keyboard        bool
}

func (w *browserPanel) clearPreview() {
	w.frame = paint.ImageOp{}
	w.snapshot, w.log = nil, nil
	w.tab, w.problem = "", ""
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
	w.snapshot = strings.Split(e.preview.Snapshot, "\n")
	w.address = widget.Editor{SingleLine: true}
	w.address.SetText(e.preview.Location)
	w.address.SetCaret(w.address.Len(), w.address.Len())
}

func (s *screen) browserSummary() string {
	switch {
	case s.browserRule == "deny" || s.info.status.ReadOnly:
		return "Blocked by this thread’s permissions"
	case s.statusMode() != "agent":
		return "Switch to Agent mode to browse"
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

// The click handler is clipped and positioned with the fitted image. The
// browser receives viewport pixels, independent of zoom or window scale.
func (s *screen) browserImage(g C) D {
	w := &s.web
	d := (widget.Image{Src: w.frame, Fit: widget.Contain}).Layout(g)
	if d.Size.X < 1 || d.Size.Y < 1 {
		return d
	}
	defer clip.Rect{Max: d.Size}.Push(g.Ops).Pop()
	w.click.Add(g.Ops)
	for {
		ev, ok := w.click.Update(g.Source)
		if !ok {
			break
		}
		if s.busy() || ev.Kind != gesture.KindClick || !ev.Position.In(image.Rectangle{Max: d.Size}) {
			continue
		}
		size := w.frame.Size()
		a := tools.BrowserAction{Action: "point", X: ev.Position.X * size.X / d.Size.X, Y: ev.Position.Y * size.Y / d.Size.Y}
		s.after = func() {
			w.problem = ""
			s.startForm(request{action: "browser", browser: a})
		}
	}
	if !s.busy() {
		pointer.CursorPointer.Add(g.Ops)
	}
	return d
}

func (s *screen) browserView(g C, parent string) D {
	w := &s.web
	small := g.Constraints.Max.X < g.Dp(530)
	shortWindow := g.Constraints.Max.Y < g.Dp(340)
	button := func(action, label string, ic []byte) W {
		return s.button("web-"+action, label, ic, w.tab == action, s.idle(func() { s.browse(action) }))
	}
	head := []layout.FlexChild{rigid(s.button("back", parent, icons.NavigationArrowBack, false, s.back)), gap(8), flex(s.label("Browser", 17, s.fg, true))}
	if s.busy() {
		head = append(head, rigid(s.button("web-stop", "Stop", icons.AVStop, false, s.stop)))
	} else if s.browserActive {
		head = append(head, rigid(button("close", "End session", icons.NavigationClose)))
	}
	if s.statusMode() != "agent" || s.browserRule == "deny" || s.info.status.ReadOnly {
		items := []layout.FlexChild{rigid(s.caption(s.browserSummary()+".", s.muted))}
		if s.info.status.ReadOnly || s.browserRule == "deny" {
			items = append(items, gap(10), rigid(s.button("browser-permissions", "Permissions", icons.ActionVerifiedUser, true, s.idle(func() { s.openPanel("Permissions") }))))
		} else {
			items = append(items, gap(10), rigid(s.button("browser-mode", "Choose mode", icons.EditorModeEdit, true, s.idle(func() { s.openPanel("Mode") }))))
		}
		return pad(14, 9, col(rigid(row(head...)), flex(center(col(items...)))))(g)
	}
	active := s.browserActive || w.frame.Size().X > 0
	var nav []layout.FlexChild
	if active {
		nav = append(nav, rigid(button("back", "", icons.NavigationArrowBack)), rigid(button("forward", "", icons.NavigationArrowForward)), rigid(button("reload", "", icons.NavigationRefresh)))
	}
	nav = append(nav, flex(s.webEdit(&w.address, "http://localhost:3000")), gap(5), rigid(s.primary("web-go", "Go", nil, s.idle(func() { s.browse("navigate") }))))
	parts := []layout.FlexChild{rigid(row(head...)), gap(4), rigid(row(nav...)), gap(5)}
	var body W
	switch {
	case !active:
		body = center(width(440, pad(8, 2, col(rigid(s.caption("Enter a URL to open an isolated Chrome session for this thread. The agent can use the same page. Avoid entering secrets.", s.muted))))))
	case w.tab != "":
		lines := w.log
		if w.tab == "text" {
			lines = w.snapshot
		}
		body = s.list(&s.panelList, len(lines), func(g C, i int) D { return pad(6, 1, s.body(lines[i], s.fg, true))(g) })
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
	} else if s.busy() && !shortWindow {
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
				bar = append(bar, rigid(s.button("web-tab-"+tab.action, tab.label, nil, w.tab == tab.action, func() { w.tab = tab.action; s.panelList.ScrollTo(0) })))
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
