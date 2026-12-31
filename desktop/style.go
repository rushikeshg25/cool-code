package main

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type C = layout.Context
type D = layout.Dimensions
type W = layout.Widget
type ink = color.NRGBA
type palette struct{ bg, rail, card, hover, border, fg, muted, accent, onAccent, tint, warn ink }

func rgb(v int) ink {
	return ink{R: byte((v >> 16) & 0xff), G: byte((v >> 8) & 0xff), B: byte(v & 0xff), A: 255}
}

// The terminal prompt and mint accent come from the Cool-Code wordmark.
var dark = palette{
	bg: rgb(0x0c0f12), rail: rgb(0x101418), card: rgb(0x161b20), hover: rgb(0x1e252a), border: rgb(0x293138),
	fg: rgb(0xeaf0f3), muted: rgb(0xa1adb6), accent: rgb(0x81e5d1), onAccent: rgb(0x0b292b), tint: rgb(0x192e2e), warn: rgb(0xff9e92),
}
var light = palette{
	bg: rgb(0xfcfcfb), rail: rgb(0xf1f5f4), card: rgb(0xffffff), hover: rgb(0xe8eeec), border: rgb(0xd4dddc),
	fg: rgb(0x182327), muted: rgb(0x53636b), accent: rgb(0x086a61), onAccent: rgb(0xffffff), tint: rgb(0xdbeee9), warn: rgb(0xb03630),
}
var rigid = layout.Rigid

func flex(w W) layout.FlexChild { return layout.Flexed(1, w) }
func row(children ...layout.FlexChild) W {
	return func(g C) D { return (layout.Flex{Alignment: layout.Middle}).Layout(g, children...) }
}
func col(children ...layout.FlexChild) W {
	return func(g C) D { return (layout.Flex{Axis: layout.Vertical}).Layout(g, children...) }
}
func gap(n unit.Dp) layout.FlexChild { return rigid(layout.Spacer{Width: n, Height: n}.Layout) }
func space() layout.FlexChild        { return flex(func(g C) D { return D{Size: g.Constraints.Min} }) }
func pad(x, y unit.Dp, w W) W {
	return func(g C) D { return (layout.Inset{Left: x, Right: x, Top: y, Bottom: y}).Layout(g, w) }
}
func wide(w W) W { return func(g C) D { g.Constraints.Min.X = g.Constraints.Max.X; return w(g) } }
func width(n unit.Dp, w W) W {
	return func(g C) D {
		v := min(g.Dp(n), g.Constraints.Max.X)
		g.Constraints.Min.X = v
		g.Constraints.Max.X = v
		return w(g)
	}
}
func center(w W) W { return func(g C) D { return layout.Center.Layout(g, w) } }
func surface(bg, edge ink, r unit.Dp, w W) W {
	return func(g C) D {
		rec := op.Record(g.Ops)
		var d D
		if edge.A != 0 {
			d = widget.Border{Color: edge, CornerRadius: r, Width: 1}.Layout(g, w)
		} else {
			d = w(g)
		}
		call := rec.Stop()
		if bg.A != 0 {
			paint.FillShape(g.Ops, bg, clip.UniformRRect(image.Rectangle{Max: d.Size}, g.Dp(r)).Op(g.Ops))
		}
		call.Add(g.Ops)
		return d
	}
}
func (s *screen) label(t string, size unit.Sp, c ink, bold bool) W {
	return func(g C) D {
		l := material.Label(s.theme, size, t)
		l.Color = c
		l.MaxLines = 1
		if bold {
			l.Font.Weight = font.SemiBold
		}
		return l.Layout(g)
	}
}

// Gio's monospace font has no tab glyph. Expand only for display so
// copied code, attachments and raw tool output retain their original tabs.
func codeDisplay(text string) string {
	return strings.ReplaceAll(text, "\t", "    ")
}

func (s *screen) body(t string, c ink, mono bool) W {
	if mono {
		t = codeDisplay(t)
	}
	return func(g C) D {
		l := material.Label(s.theme, 15, t)
		l.Color = c
		l.LineHeight = 20
		if mono {
			l.Font.Typeface = "monospace"
			l.TextSize = 13
			l.LineHeight = 17
		}
		return l.Layout(g)
	}
}
func (s *screen) edit(e *widget.Editor, hint string) W {
	return func(g C) D {
		ed := material.Editor(s.theme, e, hint)
		ed.TextSize = 14
		ed.Color = s.fg
		ed.HintColor = s.muted
		border := s.border
		if g.Focused(e) {
			border = s.accent
		}
		return wide(surface(s.card, border, 8, pad(12, 10, ed.Layout)))(g)
	}
}
func (s *screen) icon(data []byte, c ink, n unit.Dp) W {
	return func(g C) D {
		i := s.glyphs[&data[0]]
		if i == nil {
			var err error
			i, err = widget.NewIcon(data)
			if err != nil {
				panic(err)
			}
			s.glyphs[&data[0]] = i
		}
		g.Constraints = layout.Exact(image.Pt(g.Dp(n), g.Dp(n)))
		return i.Layout(g, c)
	}
}

func sidebarIcon(c ink) W { return panelIcon(c, false) }
func panelIcon(c ink, right bool) W {
	return surface(ink{}, c, 3, func(g C) D {
		sz := image.Pt(g.Dp(16), g.Dp(14))
		x := g.Dp(5)
		if right {
			x = sz.X - x
		}
		divider := image.Rect(x, 0, x+g.Dp(1), sz.Y)
		paint.FillShape(g.Ops, c, clip.Rect(divider).Op())
		return D{Size: sz}
	})
}

// The terminal prompt identifies the desktop app and the command palette.
func terminalIcon(c ink) W {
	return func(g C) D {
		n := g.Dp(16)
		scale := float32(n) / 16
		var path clip.Path
		path.Begin(g.Ops)
		path.MoveTo(f32.Pt(2, 4).Mul(scale))
		path.LineTo(f32.Pt(6, 8).Mul(scale))
		path.LineTo(f32.Pt(2, 12).Mul(scale))
		path.MoveTo(f32.Pt(8, 12).Mul(scale))
		path.LineTo(f32.Pt(14, 12).Mul(scale))
		paint.FillShape(g.Ops, c, clip.Stroke{Path: path.End(), Width: 1.6 * scale}.Op())
		return D{Size: image.Pt(n, n)}
	}
}

func (s *screen) click(id string, fn func(), draw func(bg, fg ink) W, selected bool) W {
	return func(g C) D {
		btn := s.buttons[id]
		if btn == nil {
			btn = &widget.Clickable{}
			s.buttons[id] = btn
		}
		if fn == nil {
			g = g.Disabled()
		}
		s.activate(g, btn, fn, id == "surface-"+asidePanel || strings.HasPrefix(id, "agent") || strings.HasPrefix(id, "dock-agent") || strings.HasPrefix(id, "inspect-child"))
		bg, fg := ink{}, s.muted
		if selected {
			bg = s.tint
			fg = s.accentText
		}
		if fn == nil {
			fg.A = 120
		} else if btn.Hovered() || g.Focused(btn) {
			bg = s.hover
			fg = s.fg
		}
		return btn.Layout(g, func(g C) D {
			if fn != nil {
				pointer.CursorPointer.Add(g.Ops)
			}
			return draw(bg, fg)(g)
		})
	}
}
func (s *screen) button(id, t string, icon []byte, selected bool, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		var children []layout.FlexChild
		if icon != nil {
			children = append(children, rigid(s.icon(icon, fg, 15)))
		}
		if t != "" {
			if icon != nil {
				children = append(children, gap(8))
			}
			children = append(children, rigid(s.label(t, 13, fg, selected)))
		}
		return surface(bg, ink{}, 6, pad(8, 7, row(children...)))
	}, selected)
}
func (s *screen) primary(id, t string, ic []byte, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		c, text := s.accent, s.onAccent
		if bg == s.hover {
			c, text = s.fg, s.bg
		}
		if fn == nil {
			c, text = s.border, s.muted
		}
		var children []layout.FlexChild
		if ic != nil {
			children = append(children, rigid(s.icon(ic, text, 18)))
		}
		if t != "" {
			if ic != nil {
				children = append(children, gap(7))
			}
			children = append(children, rigid(s.label(t, 14, text, true)))
		}
		if t == "" {
			return surface(c, ink{}, 16, pad(7, 7, center(row(children...))))
		}
		return surface(c, ink{}, 7, pad(12, 7, center(row(children...))))
	}, false)
}
func (s *screen) list(l *widget.List, n int, f layout.ListElement) W {
	return func(g C) D {
		list := material.List(s.theme, l)
		// Retain the full drag target with a quieter indicator.
		list.Track.MinorPadding = 3
		list.Indicator.MinorWidth, list.Indicator.CornerRadius = 4, 2
		list.Indicator.Color, list.Indicator.HoverColor = mix(s.bg, s.muted, 55), s.muted
		return list.Layout(g, n, f)
	}
}
