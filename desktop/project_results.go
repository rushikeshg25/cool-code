package main

import (
	"fmt"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/widget"
)

type projectMatch struct {
	path    string
	line    int
	preview string
}

func (m projectMatch) matches(body string, offset int) bool {
	index := m.line - 1 - offset
	lines := strings.SplitN(body, "\n", index+2)
	if index < 0 || index >= len(lines) {
		return false
	}
	line := lines[index]
	prefix, truncated := strings.CutSuffix(m.preview, " [line truncated]")
	return line == m.preview || (truncated && strings.HasPrefix(line, prefix))
}

func (s *screen) openMatch(i int) {
	if i < 0 || i >= len(s.results) || s.busy() || s.pending != nil {
		return
	}
	s.pageIndex = i
	m := s.results[i]
	s.start(request{action: "read_file", value: m.path, dialog: true, line: m.line, match: &m})
}

func (s *screen) updateProjectResults(g C) {
	before := s.pageSearch.Text()
	step, enter := searchKeys(g, &s.pageSearch)
	if before != s.pageSearch.Text() {
		s.results, s.lines = nil, nil
		s.pageError = ""
		s.pageIndex = 0
	}
	if len(s.results) == 0 {
		if enter {
			s.searchProject()
		}
		return
	}
	if step != 0 {
		s.pageIndex = max(0, min(len(s.results)-1, s.pageIndex+step))
		s.panelList.ScrollTo(s.pageIndex)
	}
	if enter {
		s.openMatch(s.pageIndex)
	}
}

func (s *screen) projectResultRows() []W {
	rows := make([]W, 0, len(s.results))
	for i, m := range s.results {
		hit := wide(s.click("match-"+strconv.Itoa(i), s.idle(func() { s.openMatch(i) }), func(bg, fg ink) W {
			return surface(bg, ink{}, 6, pad(8, 6, row(rigid(width(50, s.label(strconv.Itoa(m.line), 12, fg, false))), flex(s.label(strings.TrimSpace(m.preview), 13, s.fg, false)))))
		}, s.pageIndex == i))
		if i == 0 || s.results[i-1].path != m.path {
			n := 1
			for i+n < len(s.results) && s.results[i+n].path == m.path {
				n++
			}
			head := row(flex(s.label(m.path, 13, s.fg, true)), rigid(s.label(strconv.Itoa(n), 12, s.muted, false)))
			hit = col(rigid(pad(8, 6, head)), rigid(hit))
		}
		rows = append(rows, hit)
	}
	return rows
}

func lineBounds(text string) (int, int) {
	a, b, span := strings.Cut(strings.TrimSpace(text), "-")
	lo, _ := strconv.Atoi(a)
	if !span {
		return lo, lo
	}
	hi, _ := strconv.Atoi(b)
	return lo, hi
}

func (s *screen) selectLine(n int, extend bool) {
	lo, hi := lineBounds(s.lineRange.Text())
	if !extend || lo <= 0 || hi < lo {
		s.lineAnchor = n
	} else if s.lineAnchor != lo && s.lineAnchor != hi {
		s.lineAnchor = lo
	}
	a, b := min(n, s.lineAnchor), max(n, s.lineAnchor)
	value := strconv.Itoa(a)
	if a != b {
		value = fmt.Sprintf("%d-%d", a, b)
	}
	s.lineRange.SetText(value)
	s.lineRange.SetCaret(len(value), len(value))
}

// Use one-based source coordinates for both docked and dialog previews.
// Selecting a line only updates the range. Attaching is a separate action.
func (s *screen) sourceRow(g C, n int, text string) D {
	if strings.HasPrefix(text, "[Read truncated; continue with startLine=") {
		return s.caption(text, s.muted)(g)
	}
	id := "source-" + strconv.Itoa(n)
	btn := s.buttons[id]
	if btn == nil {
		btn = &widget.Clickable{}
		s.buttons[id] = btn
	}
	if event, ok := btn.Update(g); ok {
		s.after = func() { s.selectLine(n, event.Modifiers.Contain(key.ModShift)) }
	}
	lo, hi := lineBounds(s.lineRange.Text())
	bg, fg := ink{}, s.muted
	if n >= lo && n <= hi && lo > 0 {
		bg, fg = s.tint, s.accentText
	} else if btn.Hovered() || g.Focused(btn) {
		bg, fg = s.hover, s.fg
	}
	return btn.Layout(g, func(g C) D {
		pointer.CursorPointer.Add(g.Ops)
		if text == "" {
			text = " "
		}
		return wide(surface(bg, ink{}, 4, pad(5, 2, row(rigid(width(52, s.label(strconv.Itoa(n), 12, fg, false))), flex(s.body(text, s.fg, true))))))(g)
	})
}
