package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/widget"
)

const (
	commentsPanel = "Review comments"
	notePanel     = "Add comment"
)

type commentState struct {
	diff      diffIndex
	nav       diffNavigation
	selecting bool
	row, end  int
	replace   int // one-based when editing an existing note
	note      widget.Editor
	lastLine  widget.Editor
}

func (s *screen) showDiff() {
	c := &s.comments
	*c = commentState{diff: indexDiff(s.lines, s.inspectArg)}
	c.nav = navigationFor(c.diff)
	if src := s.current.source; src != nil {
		row, err := c.diff.locate(*src)
		if err != nil {
			s.pageError = err.Error()
		} else {
			c.row, c.end = row, src.end
			if i := s.current.editNote; i > 0 {
				c.replace = i
				s.beginComment(row, src.end)
				return
			}
			s.panelList.ScrollTo(max(0, row-2))
		}
		if s.current.reselect > 0 {
			c.replace = s.current.reselect
			s.pickComment()
		}
	}
}

func (s *screen) pickComment() {
	c := &s.comments
	if c.diff.problem != "" {
		s.pageError = c.diff.problem
		return
	}
	if c.row == 0 {
		for i := range c.diff.lines {
			if _, ok := c.diff.points[i]; ok {
				c.row = i
				break
			}
		}
	}
	if c.row == 0 {
		s.pageError = "No changed lines to comment on."
		return
	}
	c.end = c.diff.points[c.row].line
	c.selecting = true
	c.nav.choosing = false
	s.pageError = ""
	s.panelList.ScrollTo(max(0, c.row-2))
	s.focus = nil
}

func (s *screen) diffKeys(g C) {
	c := &s.comments
	if s.busy() || s.find.open {
		return
	}
	for {
		ev, ok := g.Event(key.Filter{Name: "R", Required: key.ModShortcut | key.ModShift})
		if !ok {
			break
		}
		if k := ev.(key.Event); k.State == key.Press {
			s.pickComment()
		}
	}
	if !c.selecting {
		return
	}
	g.Execute(key.FocusCmd{})
	for {
		ev, ok := g.Event(key.Filter{Name: key.NameUpArrow, Optional: key.ModShift}, key.Filter{Name: key.NameDownArrow, Optional: key.ModShift}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			return
		}
		k := ev.(key.Event)
		if k.State != key.Press {
			continue
		}
		if k.Name == key.NameReturn || k.Name == key.NameEnter {
			s.beginComment(c.row, c.end)
			return
		}
		step := 1
		if k.Name == key.NameUpArrow {
			step = -1
		}
		if k.Modifiers.Contain(key.ModShift) {
			if _, err := c.diff.anchor(c.row, c.end+step); err == nil {
				c.end += step
			}
		} else {
			for i := c.row + step; i >= 0 && i < len(c.diff.lines); i += step {
				if p, ok := c.diff.points[i]; ok {
					c.row, c.end = i, p.line
					break
				}
			}
		}
		s.panelList.ScrollTo(max(0, c.row+c.end-c.diff.points[c.row].line-2))
	}
}

func (s *screen) beginComment(row, end int) {
	c := &s.comments
	if _, err := c.diff.anchor(row, end); err != nil {
		s.pageError = err.Error()
		return
	}
	c.row, c.end, c.selecting = row, end, false
	c.note = widget.Editor{Submit: true}
	if c.replace > len(s.extras.comments) {
		c.replace = 0
		s.pageError = "This comment is no longer in the draft."
		return
	}
	if c.replace > 0 {
		c.note.SetText(s.extras.comments[c.replace-1].note)
	}
	c.lastLine = widget.Editor{SingleLine: true, Submit: true}
	c.lastLine.SetText(strconv.Itoa(end))
	s.show(notePanel)
	s.focus = &c.note
}

func (s *screen) commentInput(g C) {
	c := &s.comments
	for _, ed := range []*widget.Editor{&c.lastLine, &c.note} {
		for {
			ev, ok := ed.Update(g)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				if ed == &c.lastLine {
					s.focus = &c.note
				} else {
					s.saveComment()
				}
				return
			}
		}
	}
}

func (s *screen) commentDraft() (diffAnchor, error) {
	c := &s.comments
	end, _ := strconv.Atoi(strings.TrimSpace(c.lastLine.Text()))
	return c.diff.anchor(c.row, end)
}

func (s *screen) leaveNote() {
	c := &s.comments
	c.replace = 0
	c.note = widget.Editor{}
	s.show("Changes")
	s.panelList.ScrollTo(max(0, c.row-2))
}

func (s *screen) saveComment() {
	c := &s.comments
	a, err := s.commentDraft()
	if err != nil {
		s.pageError = err.Error()
		return
	}
	text := strings.TrimSpace(c.note.Text())
	if text == "" || len(text) > 2048 {
		s.pageError = "Enter a comment up to 2 KiB."
		return
	}
	if _, err = c.diff.locate(a); err != nil {
		s.pageError = err.Error()
		return
	}
	n := diffComment{a, text}
	if c.replace > 0 {
		s.extras.comments[c.replace-1] = n
	} else {
		if len(s.extras.comments) >= 12 {
			s.pageError = "Send or remove a comment first (12 per prompt)."
			return
		}
		s.extras.comments = append(s.extras.comments, n)
	}
	s.leaveNote()
}

func (s *screen) commentButton() W {
	label := fmt.Sprintf("Comments (%d)", len(s.extras.comments))
	return s.button("draft-comments", label, nil, false, s.goTo(commentsPanel))
}

func (s *screen) commentFooter() W {
	if s.comments.selecting {
		return row(flex(s.label("↑ ↓ select · Shift extends", 12, s.muted, false)),
			rigid(s.button("confirm-range", "Comment", nil, true, func() { s.beginComment(s.comments.row, s.comments.end) })))
	}
	end := s.label(shortcutLabel("Shift+R"), 11, s.muted, false)
	if n := len(s.extras.comments); n > 0 {
		end = s.button("list-comments", fmt.Sprintf("Comments (%d)", n), nil, false, s.goTo(commentsPanel))
	}
	return row(flex(s.button("pick-comment", "Add comment", nil, false, s.idle(s.pickComment))), rigid(end))
}

func (s *screen) diffLine(g C, i int, line string) D {
	c := &s.comments
	p, ok := c.diff.points[i]
	if !ok {
		return s.codeLine(line)(g)
	}
	active := i == c.row || c.selecting && i > c.row && i <= c.row+c.end-c.diff.points[c.row].line
	marker := strconv.Itoa(p.line)
	for _, n := range s.extras.comments {
		a := n.anchor
		if a.target == c.diff.target && a.path == p.path && a.side == p.side && p.line == a.start {
			marker = "• " + marker
			break
		}
	}
	return wide(s.click("diff-line-"+strconv.Itoa(i), s.idle(func() { s.beginComment(i, p.line) }), func(bg, fg ink) W {
		return surface(bg, ink{}, 4, row(rigid(width(52, s.label(marker, 11, fg, false))), flex(s.codeLine(line))))
	}, active))(g)
}

func (s *screen) commentRows() []W {
	var rows []W
	if len(s.extras.comments) == 0 {
		return []W{s.caption("Choose a line in Changes to add a comment.", s.muted)}
	}
	for i, n := range s.extras.comments {
		id := fmt.Sprintf("review-%d-", i)
		source := func(edit, replace bool) func() {
			return s.idle(func() {
				r := request{action: "git_diff", value: n.anchor.target, source: &n.anchor}
				if replace {
					r.reselect = i + 1
				}
				if edit {
					r.editNote = i + 1
				}
				s.show("")
				s.start(r)
			})
		}
		actions := row(
			rigid(s.button(id+"edit", "Edit", nil, false, source(true, false))),
			rigid(s.button(id+"source", "Source", nil, false, source(false, false))),
			rigid(s.button(id+"move", "Reselect", nil, false, source(false, true))))
		remove := s.button(id+"remove", "Remove", nil, false, func() {
			s.extras.comments = slices.Delete(s.extras.comments, i, i+1)
			if len(s.extras.comments) == 0 {
				s.show("")
			}
		})
		rows = append(rows, surface(s.card, s.border, 9, pad(10, 8, col(
			rigid(row(flex(s.caption(n.anchor.label(), s.muted)), rigid(remove))), gap(5),
			rigid(s.body(n.anchor.excerpt, s.muted, true)), gap(6),
			rigid(s.caption(n.note, s.fg)), gap(6), rigid(actions)))))
	}
	return rows
}
