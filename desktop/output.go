package main

import (
	"fmt"
	"strings"

	"gioui.org/io/key"
	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type outputSnippet struct{ source, text string }
type outputView struct {
	find  findState
	focus bool
}

// Freeze before selecting. Later PTY writes and browser events cannot change
// the text sent, and opening this view never executes the source again.
func (s *screen) showOutput(source, text string, first int) {
	s.showFileOverlay(clean(source), clean(text), first+1)
	s.lineAnchor = 0
	s.lineRange = widget.Editor{SingleLine: true}
	v := &outputView{focus: true}
	v.find.open = true
	v.find.input.SingleLine = true
	s.fileOverlay.output = v
}

func (f *fileOverlay) updateOutput(g C) {
	v := f.output
	search := &v.find
	if v.focus {
		g.Execute(key.FocusCmd{Tag: &search.input})
		v.focus = false
	}
	step, enter := searchKeys(g, &search.input)
	q := strings.ToLower(strings.TrimSpace(search.input.Text()))
	if q != search.query {
		search.query, search.index, search.matches = q, 0, nil
		if q != "" {
			for i, line := range f.lines {
				if strings.Contains(strings.ToLower(line), q) {
					search.matches = append(search.matches, i)
				}
			}
		}
		f.moveOutput(0)
	} else if step != 0 || enter {
		if step == 0 {
			step = 1
		}
		f.moveOutput(step)
	}
}

func (f *fileOverlay) moveOutput(step int) {
	find := &f.output.find
	if n := len(find.matches); n > 0 {
		find.index = ((find.index+step)%n + n) % n
		f.list.ScrollTo(find.matches[find.index])
	}
}

func (s *screen) outputSelection(f *fileOverlay) (*outputSnippet, string) {
	if s.extras.output != nil {
		return nil, "Remove the attached output to choose another."
	}
	a, b := lineBounds(s.lineRange.Text())
	if a < 1 || b < a || b > len(f.lines) {
		return nil, "Click a line, then Shift-click to select a range."
	}
	if b-a >= 500 {
		return nil, "Select up to 500 lines."
	}
	body := strings.Join(f.lines[a-1:b], "\n")
	if len(body) > tools.MaxSelectionBytes {
		return nil, "Select up to 8 KiB."
	}
	if strings.TrimSpace(body) == "" {
		return nil, "Choose a nonempty line."
	}
	return &outputSnippet{source: f.path, text: body}, fmt.Sprintf("Lines %d–%d · %d B · Check for secrets", a, b, len(body))
}

func (s *screen) outputDialog(g C, f *fileOverlay, head, list W) D {
	find := &f.output.find
	count := ""
	var prev, next func()
	if n := len(find.matches); n > 0 {
		count = fmt.Sprintf("%d / %d", find.index+1, n)
		prev = func() { f.moveOutput(-1) }
		next = func() { f.moveOutput(1) }
	} else if find.query != "" {
		count = "No matches"
	}
	search := row(flex(s.edit(&find.input, "Find in output")), gap(8), rigid(s.label(count, 12, s.muted, false)),
		rigid(s.toolButton("output-prev", "Previous match", icons.NavigationArrowUpward, prev)),
		rigid(s.toolButton("output-next", "Next match", icons.NavigationArrowDownward, next)))
	o, note := s.outputSelection(f)
	var add func()
	if o != nil {
		add = func() {
			// A single row can still reference the entire snapshot.
			o.text = strings.Clone(o.text)
			s.extras.output = o
			s.closeOverlay()
			s.terminal.focus = false
			s.focusChat()
		}
	}
	footer := row(flex(s.caption(note, s.muted)), gap(8), rigid(s.primary("attach-output", "Attach once", nil, add)))
	return pad(16, 12, col(rigid(head), gap(8), rigid(search), gap(10), flex(list), gap(8), rigid(footer)))(g)
}

func (s *screen) outputChip(o *outputSnippet) W {
	label := fmt.Sprintf("%s · %d B", o.source, len(o.text))
	return row(flex(s.button("output-chip", label, icons.FileAttachment, false, func() { s.showFileOverlay(label, o.text, 0) })),
		rigid(s.toolButton("output-remove", "Remove output", icons.NavigationClose, func() { s.extras.output = nil; s.focus = &s.editor })))
}
