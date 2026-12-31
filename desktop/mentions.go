package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type fileChooser struct {
	start, end     int
	fragment       string
	priorRange     string
	priorAnchor    int
	input          widget.Editor
	list           widget.List
	focus          bool
	paths, matches []string
	index          int
	problem        string
	limited        bool
}

// Tab or a click explicitly begins discovery. Ordinary prompts, email
// addresses and pasted paths must never cause a filesystem scan.
func (s *screen) atFile() (int, int, string, bool) {
	if s.busy() || s.pending != nil || s.overlayOpen() || s.modelMenu != nil || s.menu != nil || s.searching {
		return 0, 0, "", false
	}
	end, other := s.editor.Selection()
	if end == 0 || end != other {
		return 0, 0, "", false
	}
	draft := s.editor.Text()
	if !strings.Contains(draft, "@") {
		return 0, 0, "", false
	}
	text := []rune(draft)
	if end > len(text) || end < len(text) && !unicode.IsSpace(text[end]) {
		return 0, 0, "", false
	}
	start := end
	for start > 0 && !unicode.IsSpace(text[start-1]) {
		start--
	}
	if start >= end || text[start] != '@' {
		return 0, 0, "", false
	}
	part := string(text[start+1 : end])
	return start, end, part, !strings.ContainsAny(part, "@#")
}

func (s *screen) chooseFile() {
	start, end, part, ok := s.atFile()
	if !ok {
		return
	}
	c := &fileChooser{start: start, end: end, fragment: part, focus: true}
	c.priorRange, c.priorAnchor = s.lineRange.Text(), s.lineAnchor
	c.input.SingleLine = true
	c.input.SetText(part)
	c.input.SetCaret(c.input.Len(), c.input.Len())
	c.list.Axis = layout.Vertical
	s.speech.stopDictation()
	s.chooser = c
	s.start(request{action: "glob", chooser: c})
}

func (c *fileChooser) filter() {
	c.matches = nil
	c.index = 0
	c.list.ScrollTo(0)
	q := strings.ToLower(strings.TrimSpace(filepath.ToSlash(c.input.Text())))
	for _, path := range c.paths {
		if strings.Contains(strings.ToLower(filepath.ToSlash(path)), q) {
			c.matches = append(c.matches, path)
		}
	}
}

func (s *screen) updateChooser(g C) {
	c := s.chooser
	if c.focus {
		g.Execute(key.FocusCmd{Tag: &c.input})
		c.focus = false
	}
	before := c.input.Text()
	step, enter := searchKeys(g, &c.input)
	if before != c.input.Text() {
		c.filter()
	}
	if len(c.matches) == 0 {
		return
	}
	if step != 0 {
		c.index = max(0, min(len(c.matches)-1, c.index+step))
		c.list.ScrollTo(c.index)
	}
	if enter {
		s.previewChoice(c.index)
	}
}

func (s *screen) previewChoice(i int) {
	c := s.chooser
	if c == nil || s.busy() || i < 0 || i >= len(c.matches) {
		return
	}
	c.index = i
	c.problem = ""
	s.start(request{action: "read_file", value: c.matches[i], dialog: true, chooser: c})
}

func (s *screen) chooserView(g C) D {
	c := s.chooser
	head := row(rigid(s.icon(icons.ActionSearch, s.muted, 17)), gap(8), flex(s.edit(&c.input, "Filter project files")), rigid(s.toolButton("cancel-mention", "Close", icons.NavigationClose, s.closeOverlay)))
	list := s.list(&c.list, len(c.matches), func(g C, i int) D {
		return wide(s.button("suggest-"+strconv.Itoa(i), c.matches[i], icons.ActionCode, c.index == i, s.idle(func() { s.previewChoice(i) })))(g)
	})
	note := fmt.Sprintf("%d files · ↑ ↓ to move · Enter to preview", len(c.matches))
	if len(c.matches) == 1 {
		note = "1 file · Enter to preview"
	}
	if c.limited {
		note = "Showing matches from the first 20,000 files"
	}
	if len(c.matches) == 0 && !c.limited {
		note = "No matching files"
	}
	if s.busy() {
		note = "Loading…"
	}
	if c.problem != "" {
		note = c.problem
	}
	return pad(14, 10, col(rigid(head), gap(8), rigid(s.lineRule), flex(list), rigid(s.lineRule), gap(9), rigid(s.caption(note, s.muted))))(g)
}

func (s *screen) insertMention(c *fileChooser, path string) {
	// Replace only the original fragment, and only after selection succeeds.
	text := []rune(s.editor.Text())
	if c.end <= len(text) && string(text[c.start:c.end]) == "@"+c.fragment {
		s.editor.SetCaret(c.start, c.end)
		s.editor.Insert(filepath.ToSlash(path))
	}
	s.finishChooser()
	s.focusChat()
}

// A docked file can have its own pending line selection behind the picker.
func (s *screen) finishChooser() {
	s.lineAnchor = s.chooser.priorAnchor
	s.lineRange.SetText(s.chooser.priorRange)
	s.fileOverlay = nil
	s.chooser = nil
	s.focus = &s.editor
}
