package main

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Matches refer to loaded chat rows or inspector lines, never hidden history.
type findState struct {
	input   widget.Editor
	open    bool
	chat    bool
	seek    bool
	query   string
	scanned int
	matches []int
	index   int
}

func (s *screen) openFind() {
	chat := s.panel == ""
	switch s.panel {
	case "", "Files", "File preview", "Git status", "Changes":
	case "Browser":
		if len(s.web.snapshot) > 0 && s.browserRule != "deny" {
			s.web.menu = false
			s.web.tab = "text"
			break
		}
		fallthrough
	default:
		if !s.split || !dockPage(s.panel) {
			return
		}
		// Tools without a search view can still sit beside a searchable chat.
		chat = true
	}
	if s.searching {
		s.closeSearch()
	}
	s.drawer = false
	s.comments.nav.choosing = false
	s.find.open = true
	s.find.chat = chat
	s.find.input.SetCaret(s.find.input.Len(), 0)
	s.focus = &s.find.input
}

func (s *screen) closeFind() {
	s.find = findState{input: widget.Editor{SingleLine: true}}
	s.focus = &s.editor
}

func (f *findState) selected(i int) bool {
	return f.open && f.index < len(f.matches) && f.matches[f.index] == i
}

func (s *screen) updateFind(g C) {
	f := &s.find
	step, submit := searchKeys(g, &f.input)
	query := strings.ToLower(strings.TrimSpace(f.input.Text()))
	changed := query != f.query
	if changed {
		f.query, f.index, f.scanned, f.seek = query, 0, 0, false
		f.matches = f.matches[:0]
	}
	if query == "" {
		return
	}
	if !f.chat && s.panel == "Browser" {
		if changed {
			for i, line := range s.web.snapshot {
				if strings.Contains(strings.ToLower(line), query) {
					f.matches = append(f.matches, i)
				}
			}
		}
	} else if !f.chat {
		if changed {
			for i, line := range s.lines {
				if strings.Contains(strings.ToLower(s.inspectorText(line)), query) {
					f.matches = append(f.matches, i)
				}
			}
		}
	} else if f.scanned != len(s.messages) || len(f.matches) > 0 && f.matches[len(f.matches)-1] >= f.scanned {
		// Only rescan from the first changed row when a response streams.
		cut, _ := slices.BinarySearch(f.matches, f.scanned)
		f.matches = f.matches[:cut]
		for i := f.scanned; i < len(s.messages); i++ {
			m := s.messages[i]
			if strings.Contains(strings.ToLower(m.body), query) || strings.Contains(strings.ToLower(m.toolLabel), query) ||
				(m.role != "Cool-Code" && strings.Contains(strings.ToLower(m.role), query)) {
				f.matches = append(f.matches, i)
			}
		}
		f.scanned = len(s.messages)
	}
	if f.index >= len(f.matches) {
		f.index = 0
	}
	if submit && step == 0 {
		step = 1
	}
	if step != 0 || changed {
		s.moveFind(step)
	}
}

func (s *screen) moveFind(step int) {
	f := &s.find
	n := len(f.matches)
	if n == 0 {
		return
	}
	f.index = ((f.index+step)%n + n) % n
	i := f.matches[f.index]
	if !f.chat && s.panel == "Browser" {
		s.web.list.ScrollTo(i)
		return
	}
	if !f.chat {
		s.panelList.ScrollTo(i)
		return
	}
	s.follow = false
	if strings.HasPrefix(s.messages[i].role, "Tool ·") {
		s.setToolsOpen(i, true)
		s.expanded[i] = true
	}
	if s.more {
		i++
	}
	f.seek = true
	s.history.ScrollTo(i)
}

func (s *screen) findBar(g C) D {
	hint := "Find in chat"
	if !s.find.chat {
		hint = "Find in " + s.panel
		if s.panel == "Browser" {
			hint = "Find in page text"
		}
	}
	n := len(s.find.matches)
	var prev, next func()
	count := ""
	if n > 0 {
		count = fmt.Sprintf("%d/%d", s.find.index+1, n)
		prev, next = func() { s.moveFind(-1) }, func() { s.moveFind(1) }
	} else if s.find.query != "" {
		count = "0"
		if g.Constraints.Max.X >= g.Dp(420) {
			count = "No matches"
		}
	}
	return pad(12, 4, row(flex(s.edit(&s.find.input, hint)), gap(8), rigid(s.label(count, 12, s.muted, false)),
		rigid(s.toolButton("find-previous", "Previous match", icons.NavigationExpandLess, prev)),
		rigid(s.toolButton("find-next", "Next match", icons.NavigationExpandMore, next)),
		rigid(s.toolButton("find-close", "Close Find", icons.NavigationClose, s.closeFind))))(g)
}
