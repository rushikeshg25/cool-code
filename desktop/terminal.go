package main

import (
	"image"
	"image/color"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"

	"charm.land/cvt"
	"gioui.org/font/opentype"
	"gioui.org/io/clipboard"
	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
	uv "github.com/charmbracelet/ultraviolet"
	"golang.org/x/exp/shiny/materialdesign/icons"
	"golang.org/x/image/font/gofont/gomono"
)

type terminalPanel struct {
	session *terminalSession
	focus   bool
	problem string
	scroll  widget.Scrollbar
	wheel   float32
	shaper  *text.Shaper
}

func (t *terminalPanel) close() { t.session.close() }

var terminalKeys = map[key.Name]rune{
	key.NameReturn: cvt.KeyEnter, key.NameEnter: cvt.KeyEnter, key.NameTab: cvt.KeyTab,
	key.NameDeleteBackward: cvt.KeyBackspace, key.NameDeleteForward: cvt.KeyDelete,
	key.NameLeftArrow: cvt.KeyLeft, key.NameRightArrow: cvt.KeyRight, key.NameUpArrow: cvt.KeyUp, key.NameDownArrow: cvt.KeyDown,
	key.NameHome: cvt.KeyHome, key.NameEnd: cvt.KeyEnd, key.NamePageUp: cvt.KeyPgUp, key.NamePageDown: cvt.KeyPgDown,
	key.NameEscape: cvt.KeyEscape,
}

func (t *terminalPanel) key(g C, k key.Event) {
	if k.State != key.Press {
		return
	}
	vt := t.session.vt
	if k.Modifiers.Contain(key.ModShortcut|key.ModShift) && k.Name == "V" {
		g.Execute(clipboard.ReadCmd{Tag: t})
		return
	}
	if k.Modifiers.Contain(key.ModShift) {
		switch k.Name {
		case key.NamePageUp:
			vt.SetScrollOffset(vt.ScrollOffset() + vt.Height() - 1)
			return
		case key.NamePageDown:
			vt.SetScrollOffset(vt.ScrollOffset() - vt.Height() + 1)
			return
		}
	}
	code, ok := terminalKeys[k.Name]
	if !ok && k.Modifiers.Contain(key.ModCtrl) && len(k.Name) == 1 {
		code = unicode.ToLower(rune(k.Name[0]))
	} else if !ok {
		return
	} // Printable keys arrive as EditEvent.
	var mod cvt.KeyMod
	if k.Modifiers.Contain(key.ModCtrl) {
		mod |= cvt.ModCtrl
	}
	if k.Modifiers.Contain(key.ModShift) {
		mod |= cvt.ModShift
	}
	if k.Modifiers.Contain(key.ModAlt) {
		mod |= cvt.ModAlt
	}
	vt.SetScrollOffset(0)
	vt.SendKey(cvt.KeyPressEvent{Code: code, Mod: mod})
}

func (t *terminalPanel) input(g C, lineHeight int) {
	vt := t.session.vt
	gioevent.Op(g.Ops, t)
	pointer.CursorText.Add(g.Ops)
	key.InputHintOp{Tag: t, Hint: key.HintText}.Add(g.Ops)
	if t.focus {
		t.focus = false
		g.Execute(key.FocusCmd{Tag: t})
	}
	for {
		ev, ok := g.Event(
			key.FocusFilter{Target: t}, key.Filter{Focus: t, Name: key.NameTab, Optional: key.ModShift},
			key.Filter{Focus: t, Optional: key.ModCtrl | key.ModShift | key.ModAlt | key.ModCommand},
			transfer.TargetFilter{Target: t, Type: "application/text"},
			pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -8192, Max: 8192}},
		)
		if !ok {
			return
		}
		switch e := ev.(type) {
		case pointer.Event:
			if e.Kind == pointer.Press {
				g.Execute(key.FocusCmd{Tag: t})
				continue
			}
			t.wheel += e.Scroll.Y / float32(lineHeight)
			vt.SetScrollOffset(vt.ScrollOffset() - int(t.wheel))
			t.wheel -= float32(int(t.wheel))
		case key.Event:
			if t.session.running() {
				t.key(g, e)
			}
		case key.EditEvent:
			if t.session.running() && e.Text != "" && strings.IndexFunc(e.Text, unicode.IsControl) < 0 {
				vt.SetScrollOffset(0)
				vt.SendText(e.Text)
			}
		case transfer.DataEvent:
			r := e.Open()
			data, err := io.ReadAll(io.LimitReader(r, 4097))
			r.Close()
			if !g.Focused(t) {
				continue
			}
			if err != nil || len(data) > 4096 || strings.IndexFunc(string(data), unicode.IsControl) >= 0 {
				t.problem = "Paste a single line, up to 4 KiB, without control characters."
				g.Execute(op.InvalidateCmd{}) // The footer was laid out before the grid handled the paste.
				continue
			}
			t.problem = ""
			vt.SetScrollOffset(0)
			vt.Paste(string(data))
		}
	}
}

func (s *screen) terminalView(g C) D {
	t := &s.terminal
	if t.shaper == nil {
		faces, err := opentype.ParseCollection(gomono.TTF)
		if err != nil {
			return s.caption(err.Error(), s.warn)(g)
		}
		t.shaper = text.NewShaper(text.WithCollection(faces))
	}
	if t.session == nil && t.problem == "" {
		var err error
		t.session, err = startTerminal(s.root, 80, 24, s.invalidate)
		if err != nil {
			t.problem = err.Error()
		}
	}
	restart := func() {
		t.close()
		t.session = nil
		t.focus = true
		t.problem = ""
		t.scroll = widget.Scrollbar{}
	}
	if t.session == nil {
		return pad(16, 10, col(rigid(s.caption(t.problem, s.warn)), gap(8), rigid(s.button("term-retry", "Retry", icons.NavigationRefresh, false, restart))))(g)
	}
	term := t.session
	term.dirty.Store(false)
	title := term.name + " · local"
	action := s.button("term-end", "End shell", icons.AVStop, false, func() { term.close() })
	if !term.running() {
		title = term.name + " · exited"
		action = s.button("term-new", "New shell", icons.ContentAdd, false, restart)
	}
	if term.overflow.Swap(false) {
		t.problem = "Terminal input buffer full. Check the current line before continuing."
	}
	selectOutput := s.button("term-select", "Find & select", icons.ActionSearch, false, func() {
		term.mu.Lock()
		history := term.vt.ScrollbackLen()
		if term.vt.IsAltScreen() {
			history = 0
		}
		first := history - term.vt.ScrollOffset()
		text := terminalRows(term.vt, -history, term.vt.Height())
		term.mu.Unlock()
		s.showOutput("Terminal", text, first)
	})
	head := row(flex(s.label(title, 13, s.fg, true)), rigid(selectOutput), rigid(s.toolButton("term-copy", "Copy view", icons.ContentContentCopy, func() {
		term.mu.Lock()
		view := terminalLines(term.vt)
		term.mu.Unlock()
		g.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(view))})
	})), rigid(action))
	body := surface(s.bg, s.border, 8, pad(10, 8, s.terminalGrid))
	note, c := "Only lines you attach go to chat.", s.muted
	if t.problem != "" {
		note, c = t.problem, s.warn
	}
	return pad(12, 6, col(rigid(head), gap(6), flex(body), gap(8), rigid(s.caption(note, c))))(g)
}

func terminalCell(v *cvt.Emulator, x, y int) *uv.Cell {
	if y < 0 {
		return v.ScrollbackCellAt(x, v.ScrollbackLen()+y)
	}
	return v.CellAt(x, y)
}

func terminalLines(v *cvt.Emulator) string {
	return terminalRows(v, -v.ScrollOffset(), v.Height()-v.ScrollOffset())
}

func terminalRows(v *cvt.Emulator, first, last int) string {
	var lines []string
	for y := first; y < last; y++ {
		var line strings.Builder
		for x := 0; x < v.Width(); x++ {
			if cell := terminalCell(v, x, y); cell != nil && cell.Style.Attrs&uv.AttrConceal == 0 {
				line.WriteString(cell.Content)
			} else {
				line.WriteByte(' ')
			}
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (s *screen) terminalGrid(g C) D {
	t := &s.terminal
	term := t.session
	vt := term.vt
	size := g.Constraints.Max
	defer clip.Rect{Max: size}.Push(g.Ops).Pop()
	bar := material.Scrollbar(s.theme, &t.scroll)
	barWidth := g.Dp(bar.Width())
	// Go Mono's advance is 0.6 em. Always give the shell the actual visible grid.
	step := float32(g.Sp(13)) * .6
	height := g.Sp(18)
	cols, rows := max(2, int(float32(size.X-barWidth)/step)), max(1, size.Y/height)
	term.mu.Lock()
	defer term.mu.Unlock()
	if cols != vt.Width() || rows != vt.Height() {
		if term.running() {
			if err := term.tty.Resize(cols, rows); err != nil {
				t.problem = err.Error()
			}
		}
		resizeTerminal(vt, cols, rows)
	}
	if n := vt.ScrollbackLen(); n > 0 && !vt.IsAltScreen() {
		total := float32(n + rows)
		offset := op.Offset(image.Pt(size.X-barWidth, 0)).Push(g.Ops)
		bar.Layout(g, layout.Vertical, float32(n-vt.ScrollOffset())/total, 1-float32(vt.ScrollOffset())/total)
		offset.Pop()
		vt.SetScrollOffset(vt.ScrollOffset() - int(math.Round(float64(t.scroll.ScrollDistance()*total))))
	}
	defer clip.Rect{Max: image.Pt(max(0, size.X-barWidth), size.Y)}.Push(g.Ops).Pop()
	t.input(g, height)
	for y := 0; y < rows; y++ {
		s.drawTerminalLine(g, vt, y, step, height)
	}
	if g.Focused(t) && term.running() && !vt.CursorHidden() && vt.ScrollOffset() == 0 {
		pos := vt.CursorPosition()
		x, y := int(float32(pos.X)*step), pos.Y*height
		paint.FillShape(g.Ops, s.accentText, clip.Rect(image.Rect(x, y, x+g.Dp(2), y+height)).Op())
	}
	return D{Size: size}
}

func terminalColor(c color.Color, fallback ink) ink {
	if c == nil {
		return fallback
	}
	return color.NRGBAModel.Convert(c).(ink)
}

// Shape runs of one style together rather than issuing one label per cell.
func (s *screen) drawTerminalLine(g C, vt *cvt.Emulator, row int, step float32, height int) {
	g.Constraints.Min = image.Point{}
	y := row - vt.ScrollOffset()
	for x := 0; x < vt.Width(); {
		cell := terminalCell(vt, x, y)
		if cell == nil || cell.Width == 0 || (cell.Content == " " && cell.Style.IsZero()) {
			x++
			continue
		}
		style := cell.Style
		start := x
		var b strings.Builder
		for cell != nil && cell.Style.Equal(&style) && cell.Width > 0 {
			b.WriteString(cell.Content)
			x += cell.Width
			if x >= vt.Width() {
				break
			}
			cell = terminalCell(vt, x, y)
		}
		fg, bg := terminalColor(style.Fg, s.fg), terminalColor(style.Bg, s.bg)
		if style.Attrs&uv.AttrReverse != 0 {
			fg, bg = bg, fg
		}
		if contrast(fg, bg) < 2.5 {
			fg = s.fg
		}
		at := image.Pt(int(float32(start)*step), row*height)
		if bg != s.bg {
			paint.FillShape(g.Ops, bg, clip.Rect(image.Rectangle{Min: at, Max: image.Pt(int(float32(x)*step), at.Y+height)}).Op())
		}
		if style.Attrs&uv.AttrConceal == 0 {
			label := material.Label(s.theme, 13, strings.TrimRight(b.String(), " "))
			label.Color, label.Shaper, label.MaxLines = fg, s.terminal.shaper, 1
			label.Font.Typeface = "Go Mono"
			o := op.Offset(at).Push(g.Ops)
			label.Layout(g)
			o.Pop()
		}
	}
}

// The emulator resets the scroll offset on resize. A saved offset counts from the
// live grid, so adjust for rows that move across its top edge. When width
// changes, soft wraps can also change the number of rows below the reader.
func resizeTerminal(v *cvt.Emulator, cols, rows int) {
	offset := v.ScrollOffset()
	if offset == 0 {
		v.Resize(cols, rows)
		return
	}
	oldY := v.CursorPosition().Y
	width := min(cols, v.Width())
	var anchor uv.Line
	if cols != v.Width() {
		line := v.Scrollback().Line(v.ScrollbackLen() - offset)
		// Resize can reuse the cells of the original line.
		anchor = slices.Clone(line[:min(len(line), width)])
	}
	v.Resize(cols, rows)
	n := v.ScrollbackLen()
	offset = min(n, max(0, offset+oldY-v.CursorPosition().Y))
	if len(anchor) > 0 {
		// Prefer the closest match if the output contains repeated lines.
		for delta := 0; delta <= max(offset, n-offset); delta++ {
			for _, at := range []int{offset + delta, offset - delta} {
				if at < 1 || at > n {
					continue
				}
				line := v.Scrollback().Line(n - at)
				if slices.EqualFunc(anchor, line[:min(len(line), width)], func(a, b uv.Cell) bool {
					return a.Content == b.Content && a.Width == b.Width
				}) {
					v.SetScrollOffset(at)
					return
				}
			}
		}
	}
	v.SetScrollOffset(offset)
}
