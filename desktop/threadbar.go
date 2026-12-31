package main

import (
	"image"
	"strings"
	"time"

	"gioui.org/f32"
	gioevent "gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const (
	allThreads = iota
	recentThreads
	draftThreads
	pinnedThreads
	archivedThreads
)

var threadFilters = [...]string{"All threads", "Last 7 days", "With drafts", "Pinned", "Archived"}

type threadBarState struct {
	messages       *messageSearch
	filter, choice int
	open           bool
	hint           string
	hintAt         time.Time
}

func (s *screen) filteredThreads() []thread {
	if m := s.bar.messages; m != nil {
		return m.rows
	}
	return s.threadSource(strings.ToLower(strings.TrimSpace(s.search.Text())))
}
func (s *screen) threadSource(query string) []thread {
	if query == "" && s.bar.filter == allThreads {
		return s.chats
	}
	var rows []thread
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	source := s.chats
	if s.bar.filter == archivedThreads {
		source = s.archived
	}
	for _, c := range source {
		switch s.bar.filter {
		case pinnedThreads:
			if !c.prefs.Pinned {
				continue
			}
		case recentThreads:
			if at, err := time.Parse(time.RFC3339Nano, c.updated); err != nil || at.Before(cutoff) {
				continue
			}
		case draftThreads:
			_, draft := s.drafts[c.id]
			if c.id == s.active.id {
				draft = s.editor.Len() > 0 || len(s.queue) > 0
			}
			if !draft {
				continue
			}
		}
		if query == "" || strings.Contains(strings.ToLower(c.title+" "+c.id), query) {
			rows = append(rows, c)
		}
	}
	return rows
}

func (s *screen) setThreadFilter(i int) {
	s.bar.open = false
	s.bar.filter = i
	if s.bar.messages != nil {
		s.searchMessages()
	}
	s.threadIndex = 0
	s.threads.ScrollTo(0)
	s.focus = &s.search
}

// Keep the same footprint when the search label becomes an editor.
func (s *screen) threadBar(g C) D {
	bar := &s.bar
	search := wide(s.click("Search", s.idle(s.openSearch), func(bg, fg ink) W {
		return surface(bg, ink{}, 7, pad(8, 6, row(rigid(s.icon(icons.ActionSearch, fg, 18)), gap(8), flex(s.label("Search", 14, fg, false)))))
	}, false))
	if s.searching {
		hint := "Search"
		if bar.filter != allThreads {
			hint = threadFilters[bar.filter]
		}
		ed := material.Editor(s.theme, &s.search, hint)
		ed.TextSize, ed.Color, ed.HintColor = 13, s.fg, s.muted
		closeSearch := s.button("close-search", "", icons.NavigationClose, false, func() {
			s.closeSearch()
			s.drawer = s.compact
		})
		search = surface(s.card, s.border, 7, row(gap(8), rigid(s.icon(icons.ActionSearch, s.muted, 18)), gap(8), flex(pad(0, 6, ed.Layout)), rigid(closeSearch)))
	}
	filter := s.click("thread-filter", s.idle(func() {
		if !s.searching {
			s.openSearch()
		}
		bar.choice = bar.filter
		bar.open = !bar.open
		s.focus = &s.search
	}), func(bg, fg ink) W {
		return func(g C) D {
			semantic.LabelOp("Filter threads").Add(g.Ops)
			return surface(bg, ink{}, 7, pad(6, 6, s.icon(icons.ContentFilterList, fg, 20)))(g)
		}
	}, bar.filter != allThreads || bar.open)
	_, draft := s.drafts[""]
	label := "New thread"
	if draft {
		label = "Resume draft"
	}
	newThread := s.click(label, s.action("open", ""), func(bg, fg ink) W {
		if bg.A == 0 {
			bg = s.card
			if !s.busy() {
				fg = s.fg
			}
		}
		return surface(bg, ink{}, 8, pad(7, 7, composeIcon(fg, label, draft)))
	}, false)
	line := g
	line.Constraints.Max.Y = min(g.Dp(32), g.Constraints.Max.Y)
	line.Constraints.Min.Y = line.Constraints.Max.Y
	d := row(flex(search), gap(4), rigid(filter), gap(3), rigid(newThread))(line)
	if bar.open {
		s.threadFilterMenu(g, d.Size)
	} else {
		s.threadHints(g, d.Size, label)
	}
	return d
}

// Defer the menu and its dismiss target so filtering never shifts the list.
func (s *screen) filterBackdrop(g C) {
	if _, ok := g.Event(pointer.Filter{Target: &s.bar, Kinds: pointer.Press}); ok {
		if s.menu != nil {
			s.closeThreadMenu()
		} else {
			s.bar.open = false
			s.focus = &s.search
		}
		return
	}
	rec := op.Record(g.Ops)
	area := clip.Rect{Max: g.Constraints.Max}.Push(g.Ops)
	gioevent.Op(g.Ops, &s.bar)
	area.Pop()
	op.Defer(g.Ops, rec.Stop())
}

func (s *screen) threadFilterMenu(g C, size image.Point) {
	var rows []layout.FlexChild
	for i, title := range threadFilters {
		rows = append(rows, rigid(wide(s.click("filter-"+title, func() { s.setThreadFilter(i) }, func(bg, fg ink) W {
			check := layout.Spacer{Width: 16, Height: 16}.Layout
			if i == s.bar.filter {
				check = s.icon(icons.ActionDone, s.fg, 16)
			}
			return surface(bg, ink{}, 5, pad(9, 7, row(flex(s.label(title, 13, s.fg, false)), gap(8), rigid(check))))
		}, i == s.bar.choice))))
	}
	rec := op.Record(g.Ops)
	w := min(g.Dp(154), size.X)
	at := op.Offset(image.Pt(max(0, size.X-w-g.Dp(35)), size.Y+g.Dp(4))).Push(g.Ops)
	g.Constraints.Min.X, g.Constraints.Max.X = w, w
	g.Constraints.Min.Y = 0
	surface(s.card, s.border, 9, pad(4, 4, col(rows...)))(g)
	at.Pop()
	op.Defer(g.Ops, rec.Stop())
}

func (s *screen) threadHints(g C, size image.Point, label string) {
	var hint string
	right := size.X
	switch {
	case s.buttons[label].Hovered():
		hint = label + "   " + shortcutLabel("N")
	case s.buttons["thread-filter"].Hovered():
		hint = "Filter threads"
		right -= g.Dp(35)
	case !s.searching && s.buttons["Search"].Hovered():
		hint = "Search   " + shortcutLabel("K")
		right = 0
	}
	if hint == "" || s.busy() {
		s.bar.hint = ""
		return
	}
	if hint != s.bar.hint {
		s.bar.hint = hint
		s.bar.hintAt = g.Now.Add(450 * time.Millisecond)
	}
	if g.Now.Before(s.bar.hintAt) {
		g.Execute(op.InvalidateCmd{At: s.bar.hintAt})
		return
	}
	rec := op.Record(g.Ops)
	g.Constraints.Min = image.Point{}
	call := op.Record(g.Ops)
	d := surface(s.card, s.border, 6, pad(9, 6, s.label(hint, 12, s.fg, false)))(g)
	draw := call.Stop()
	at := op.Offset(image.Pt(max(right-d.Size.X, 0), size.Y+g.Dp(4))).Push(g.Ops)
	draw.Add(g.Ops)
	at.Pop()
	op.Defer(g.Ops, rec.Stop())
}

// An outlined pencil and page distinguish a new conversation from an edit.
func composeIcon(c ink, label string, draft bool) W {
	return func(g C) D {
		semantic.LabelOp(label).Add(g.Ops)
		n := g.Dp(18)
		scale := float32(n) / 18
		pt := func(x, y float32) f32.Point { return f32.Pt(x, y).Mul(scale) }
		var p clip.Path
		p.Begin(g.Ops)
		p.MoveTo(pt(10, 2))
		p.LineTo(pt(4, 2))
		p.QuadTo(pt(1.5, 2), pt(1.5, 4.5))
		p.LineTo(pt(1.5, 14))
		p.QuadTo(pt(1.5, 16.5), pt(4, 16.5))
		p.LineTo(pt(13.5, 16.5))
		p.QuadTo(pt(16, 16.5), pt(16, 14))
		p.LineTo(pt(16, 8))
		p.MoveTo(pt(6, 12))
		p.LineTo(pt(6.6, 9.2))
		p.LineTo(pt(14.4, 1.4))
		p.QuadTo(pt(15.6, .2), pt(16.7, 1.3))
		p.QuadTo(pt(17.8, 2.4), pt(16.6, 3.6))
		p.LineTo(pt(8.8, 11.4))
		p.Close()
		paint.FillShape(g.Ops, c, clip.Stroke{Path: p.End(), Width: 1.35 * scale}.Op())
		if draft {
			paint.FillShape(g.Ops, c, clip.Ellipse(image.Rect(n-g.Dp(2), -g.Dp(5), n+g.Dp(3), 0)).Op(g.Ops))
		}
		return D{Size: image.Pt(n, n)}
	}
}
