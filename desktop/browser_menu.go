package main

import (
	"fmt"
	"image"
	"math"

	gioevent "gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) browserMenu(g C) {
	w := &s.web
	if w.outside.Clicked(g) {
		w.menu = false
	}
	w.outside.Layout(g, func(g C) D { return D{Size: g.Constraints.Max} })
	option := func(id, title, hint string, run func()) W {
		return wide(s.click("web-"+id, run, func(bg, fg ink) W {
			c := s.fg
			if run == nil {
				c = fg
			}
			return surface(bg, ink{}, 5, pad(8, 6, row(flex(s.label(title, 13, c, false)), rigid(s.label(hint, 12, s.muted, false)))))
		}, false))
	}
	action := func(name, label string) W {
		return option(name, label, "", s.idle(func() { s.browse(name) }))
	}
	text := func() {
		w.menu = false
		w.tab = "text"
		w.list.ScrollTo(0)
	}
	change := func(delta int) func() {
		return func() {
			w.zoom = min(200, max(0, w.zoom+delta))
			if w.zoom == 0 {
				w.pan = image.Point{}
			}
		}
	}
	zoom := row(flex(s.label("Preview zoom", 13, s.fg, false)), rigid(s.button("web-smaller", "", icons.ContentRemove, false, change(-25))),
		rigid(s.button("web-reset", fmt.Sprintf("%d%%", w.zoom+100), nil, false, change(-200))), rigid(s.button("web-larger", "", icons.ContentAdd, false, change(25))))
	rows := []W{
		option("find", "Find in page text", shortcutLabel("F"), s.openFind),
		option("text", "Page text", "", text), action("snapshot", "Refresh preview"),
		action("console", "Console"), action("network", "Network"),
		pad(6, 4, s.lineRule), pad(8, 3, zoom), pad(6, 4, s.lineRule),
		action("PageUp", "Page up"), action("PageDown", "Page down"),
		pad(6, 4, s.lineRule), action("close", "End session"),
	}
	w.options.Axis = layout.Vertical
	contents := s.list(&w.options, len(rows), func(g C, i int) D { return rows[i](g) })
	layout.NE.Layout(g, pad(8, 0, width(252, surface(s.card, s.border, 12, func(g C) D {
		rec := op.Record(g.Ops)
		dims := pad(5, 5, contents)(g)
		call := rec.Stop()
		defer clip.Rect{Max: dims.Size}.Push(g.Ops).Pop()
		gioevent.Op(g.Ops, &w.menu)
		call.Add(g.Ops)
		return dims
	}))))
}

// Scale the local frame only. Gio applies the inverse translation to pointer
// events, so browserImage still maps clicks against the entire Chrome viewport.
func (s *screen) browserCanvas(g C) D {
	w := &s.web
	if w.zoom == 0 {
		return center(s.browserImage)(g)
	}
	viewport := g.Constraints.Max
	frame := w.frame.Size()
	if frame.X == 0 || frame.Y == 0 {
		return D{Size: viewport}
	}
	defer clip.Rect{Max: viewport}.Push(g.Ops).Pop()
	barWidth := g.Dp(material.Scrollbar(s.theme, &w.vertical).Width())
	area := viewport.Sub(image.Pt(barWidth, barWidth))
	if area.X <= 0 || area.Y <= 0 {
		return D{Size: viewport}
	}
	scale := min(float64(area.X)/float64(frame.X), float64(area.Y)/float64(frame.Y)) * float64(100+w.zoom) / 100
	size := image.Pt(int(math.Round(float64(frame.X)*scale)), int(math.Round(float64(frame.Y)*scale)))
	scroll := func(bar *widget.Scrollbar, axis layout.Axis, at image.Point, offset, visible, total int) int {
		if total <= visible {
			return 0
		}
		offset = max(0, min(offset, total-visible))
		defer op.Offset(at).Push(g.Ops).Pop()
		ctx := g
		ctx.Constraints = layout.Exact(axis.Convert(image.Pt(visible, barWidth)))
		material.Scrollbar(s.theme, bar).Layout(ctx, axis, float32(offset)/float32(total), float32(offset+visible)/float32(total))
		return max(0, min(total-visible, offset+int(math.Round(float64(bar.ScrollDistance())*float64(total)))))
	}
	w.pan.X = scroll(&w.horizontal, layout.Horizontal, image.Pt(0, area.Y), w.pan.X, area.X, size.X)
	w.pan.Y = scroll(&w.vertical, layout.Vertical, image.Pt(area.X, 0), w.pan.Y, area.Y, size.Y)
	defer clip.Rect{Max: area}.Push(g.Ops).Pop()
	at := image.Pt(max(0, (area.X-size.X)/2), max(0, (area.Y-size.Y)/2)).Sub(w.pan)
	defer op.Offset(at).Push(g.Ops).Pop()
	g.Constraints = layout.Exact(size)
	s.browserImage(g)
	return D{Size: viewport}
}
