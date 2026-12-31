package main

import (
	"fmt"
	"strconv"

	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type changedFile struct {
	path                  string
	first, added, removed int
}
type changeLocation struct {
	file, header, row int
}
type diffNavigation struct {
	files    []changedFile
	hunks    []changeLocation
	choosing bool
	list     widget.List
}

// Reuse the comment index so a line of source that resembles a Git header
// cannot create a new file entry. Counts refer only to complete text hunks.
func navigationFor(d diffIndex) diffNavigation {
	var nav diffNavigation
	nav.list.Axis = layout.Vertical
	if d.problem != "" {
		return nav
	}
	for i, line := range d.lines {
		p, ok := d.points[i]
		if !ok || len(line) == 0 || (line[0] != '+' && line[0] != '-') {
			continue
		}
		n := len(nav.hunks)
		if n == 0 || nav.hunks[n-1].header != p.hunk-1 {
			path := p.path
			// A replacement can start on the old path. Prefer the new one.
			for j := i; d.points[j].hunk == p.hunk; j++ {
				if next := d.points[j]; next.side == "new" {
					path = next.path
					break
				}
			}
			if len(nav.files) == 0 || nav.files[len(nav.files)-1].path != path {
				nav.files = append(nav.files, changedFile{path: path, first: n})
			}
			nav.hunks = append(nav.hunks, changeLocation{len(nav.files) - 1, p.hunk - 1, i})
		}
		f := &nav.files[len(nav.files)-1]
		if line[0] == '+' {
			f.added++
		} else {
			f.removed++
		}
	}
	return nav
}

func (s *screen) jumpChange(index int) {
	c := &s.comments
	if index < 0 || index >= len(c.nav.hunks) {
		return
	}
	h := c.nav.hunks[index]
	c.nav.choosing = false
	c.row, c.end = h.row, c.diff.points[h.row].line
	s.panelList.ScrollTo(h.header)
}

func (s *screen) currentChange() int {
	c := &s.comments
	visible := s.panelList.Position
	target := c.row
	if target == 0 || visible.Count > 0 && (target < visible.First || target >= visible.First+visible.Count) {
		target = visible.First
	}
	index := 0
	for i, h := range c.nav.hunks {
		if h.header > target {
			break
		}
		index = i
	}
	return index
}

func (s *screen) changeBar(g C) D {
	nav := &s.comments.nav
	index := s.currentChange()
	file := nav.hunks[index].file
	pick := s.button("changes-files", nav.files[file].path, icons.NavigationExpandMore, nav.choosing, func() {
		nav.choosing = !nav.choosing
		if nav.choosing {
			nav.list.ScrollTo(file)
		}
	})
	var prev, next func()
	if index > 0 {
		prev = func() { s.jumpChange(index - 1) }
	}
	if index+1 < len(nav.hunks) {
		next = func() { s.jumpChange(index + 1) }
	}
	return row(flex(pick), gap(8), rigid(s.label(fmt.Sprintf("%d / %d", index+1, len(nav.hunks)), 12, s.muted, false)),
		rigid(s.toolButton("change-prev", "Previous change", icons.NavigationArrowUpward, prev)),
		rigid(s.toolButton("change-next", "Next change", icons.NavigationArrowDownward, next)))(g)
}

func (s *screen) changeFiles(g C) D {
	nav := &s.comments.nav
	file := nav.hunks[s.currentChange()].file
	return s.list(&nav.list, len(nav.files), func(g C, i int) D {
		f := nav.files[i]
		return wide(s.click("change-file-"+strconv.Itoa(i), func() { s.jumpChange(f.first) }, func(bg, fg ink) W {
			return surface(bg, ink{}, 6, pad(9, 8, row(flex(s.label(f.path, 13, s.fg, i == file)), gap(6), rigid(s.label(fmt.Sprintf("+%d", f.added), 12, s.accentText, false)), gap(6), rigid(s.label(fmt.Sprintf("−%d", f.removed), 12, s.warn, false)))))
		}, file == i))(g)
	})(g)
}
