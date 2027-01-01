package main

import (
	"image"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Two opposing gradients meet at the highlight. Clip them to the glyphs,
// keeping the background, icon and disclosure arrow still.
func (s *screen) shimmer(g C, title string) D {
	g.Constraints.Min.X = 0
	measure := op.Record(g.Ops)
	d := s.label(title, 13, s.muted, false)(g)
	measure.Stop()
	radius := g.Dp(42)
	elapsed := max(0, g.Now.Sub(s.toolStarted).Milliseconds())
	x := int(elapsed%1500)*(d.Size.X+2*radius)/1500 - radius
	draw := func(left, right, edge int) {
		if right <= left {
			return
		}
		bounds := clip.Rect(image.Rect(left, 0, right, d.Size.Y)).Push(g.Ops)
		material := op.Record(g.Ops)
		paint.LinearGradientOp{
			Stop1: f32.Pt(float32(edge), 0), Color1: s.muted,
			Stop2: f32.Pt(float32(x), 0), Color2: s.fg,
		}.Add(g.Ops)
		widget.Label{MaxLines: 1}.Layout(g, s.theme.Shaper, font.Font{Typeface: s.theme.Face}, 13, title, material.Stop())
		bounds.Pop()
	}
	draw(0, min(x, d.Size.X), x-radius)
	draw(max(x, 0), d.Size.X, x+radius)
	g.Execute(op.InvalidateCmd{At: g.Now.Add(time.Second / 30)})
	return d
}

func (s *screen) toolRow(g C, i int) D {
	first := i == 0 || !s.messages[i-1].groupedTool()
	open := s.messages[i].toolsOpen
	if !first && !open {
		return D{}
	}
	var parts []layout.FlexChild
	if first {
		summary := summarizeTools(s.messages[i:])
		chevron := icons.NavigationChevronRight
		if open {
			chevron = icons.NavigationExpandMore
		}
		header := s.click("tools-"+strconv.Itoa(i), func() { s.setToolsOpen(i, !open) }, func(bg, fg ink) W {
			icon := terminalIcon(fg)
			if strings.HasPrefix(summary.title, "Read") {
				icon = s.icon(icons.ActionDescription, fg, 15)
			}
			if summary.failed > 0 {
				icon = s.icon(icons.AlertErrorOutline, s.warn, 15)
			}
			label := func(g C) D {
				g.Constraints.Min.X = 0
				if summary.running && g.Enabled() && !s.stopping {
					return s.shimmer(g, summary.title)
				}
				return s.label(summary.title, 13, fg, false)(g)
			}
			items := []layout.FlexChild{rigid(icon), gap(7), flex(label)}
			if summary.failed > 0 && !summary.single {
				if summary.declined > 0 {
					items = append(items, gap(8), rigid(s.label(strconv.Itoa(summary.declined)+" blocked", 12, s.warn, false)))
				}
				if failed := summary.failed - summary.declined; failed > 0 {
					items = append(items, gap(8), rigid(s.label(strconv.Itoa(failed)+" failed", 12, s.warn, false)))
				}
			}
			items = append(items, gap(4), rigid(s.icon(chevron, fg, 14)))
			return surface(bg, ink{}, 6, pad(6, 6, row(items...)))
		}, false)
		parts = append(parts, rigid(pad(24, 3, func(g C) D { return layout.W.Layout(g, header) })))
	}
	if open {
		parts = append(parts, rigid(pad(45, 0, s.toolLine(i, false))))
	}
	return col(parts...)(g)
}

func (s *screen) toolLine(i int, activity bool) W {
	m := &s.messages[i]
	key := strconv.Itoa(i)
	open := s.expanded[i]
	toggle := func() { s.expanded[i] = !open }
	if activity {
		key = "activity-" + key
		open = m.activityOpen
		toggle = func() { m.activityOpen = !open }
	}
	if m.toolSlot != 0 {
		toggle = nil
	}
	button := s.click("expand"+key, toggle, func(bg, fg ink) W {
		icon := icons.ActionDone
		switch {
		case m.failed:
			icon, fg = icons.AlertErrorOutline, s.warn
		case m.running:
			icon, fg = icons.ActionHourglassEmpty, s.accentText
		case open:
			icon = icons.NavigationExpandMore
		}
		return surface(bg, ink{}, 5, pad(6, 4, row(rigid(s.icon(icon, fg, 13)), gap(7), flex(s.label(m.toolCaption(), 12, fg, false)))))
	}, false)
	if !open || m.toolSlot != 0 {
		return wide(button)
	}
	output := func(g C) D {
		label := material.Label(s.theme, 11.5, codeDisplay(m.body))
		label.Font.Typeface = "monospace"
		label.Color, label.LineHeight, label.LineHeightScale = s.fg, 16, 1
		return label.Layout(g)
	}
	head := row(flex(button), rigid(s.copyAction("copy"+key, "", m.body)))
	return pad(0, 2, surface(s.card, ink{}, 6, col(rigid(head), rigid(pad(10, 6, output)))))
}
