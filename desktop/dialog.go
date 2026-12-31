package main

import (
	"image"
	"path/filepath"
	"strconv"
	"strings"

	gioevent "gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) dialogOpen() bool {
	if s.pending != nil || s.drawer {
		return false
	}
	if s.overlayOpen() {
		return true
	}
	switch s.panel {
	case "Commands", "Run command", "Open project", notePanel, commentsPanel:
		return true
	}
	return s.inSettings()
}

func (s *screen) dialog(g C) D {
	size := image.Pt(g.Dp(590), g.Dp(430))
	margin := g.Dp(32)
	var projects []string
	if s.panel == "Open project" {
		// Size to the unfiltered list so the search field stays still as
		// the query changes. Keep space for a pasted path or an error.
		projects = s.libraryPaths()
		size.Y = min(size.Y, g.Dp(152)+max(1, len(projects))*g.Dp(54))
	}
	content := func(g C) D { return s.searchDialog(g, projects) }
	if s.panel == commentsPanel || s.panel == notePanel {
		if s.panel == notePanel {
			size.Y = g.Dp(300)
			if a, err := s.commentDraft(); err == nil {
				size.Y += g.Dp(19) * min(10, strings.Count(a.excerpt, "\n"))
			}
		}
		content = s.panelView
	}
	if s.panel == "Run command" {
		size.Y = g.Dp(300)
		content = s.panelView
	}
	if s.inSettings() {
		size = image.Pt(g.Dp(1310), g.Dp(980))
		margin = g.Dp(68)
		content = s.settingsDialog
	}
	if s.chooser != nil && s.fileOverlay == nil {
		// Base height on the full list so filtering never moves the input.
		size.Y = min(size.Y, g.Dp(108)+g.Dp(36)*max(2, len(s.chooser.paths)))
		content = s.chooserView
	} else if s.queueList != nil {
		size.Y = min(size.Y, g.Dp(100)+len(s.queue)*g.Dp(80))
		content = s.queueView
	} else if s.fileOverlay != nil {
		size = image.Pt(g.Dp(900), g.Dp(720))
		if f := s.fileOverlay; f.excerpts != nil {
			size = image.Pt(g.Dp(590), g.Dp(82)+g.Dp(84)*len(f.excerpts))
		} else if f.canAttach || f.output != nil {
			chrome := g.Dp(130)
			if f.output != nil {
				chrome = g.Dp(190)
			}
			size.Y = min(size.Y, chrome+len(f.lines)*g.Dp(24))
		}
		content = s.overlayView
	}
	if g.Constraints.Max.X < g.Dp(700) || g.Constraints.Max.Y < g.Dp(480) {
		margin = g.Dp(8)
	}
	size.X = min(size.X, max(1, g.Constraints.Max.X-margin))
	size.Y = min(size.Y, max(1, g.Constraints.Max.Y-margin))
	// Block pointer input to the chat even over blank parts of the dialog.
	shade := ink{A: 190}
	if s.light {
		shade.A = 92
	}
	paint.Fill(g.Ops, shade)
	if s.chrome.outside.Clicked(g) && s.root != "" {
		s.after = s.back
		if s.overlayOpen() {
			s.after = s.closeOverlay
		}
	}
	s.chrome.outside.Layout(g, func(g C) D { return D{Size: g.Constraints.Max} })
	return layout.Center.Layout(g, func(g C) D {
		g.Constraints = layout.Exact(size)
		defer clip.UniformRRect(image.Rectangle{Max: size}, g.Dp(16)).Push(g.Ops).Pop()
		gioevent.Op(g.Ops, &s.chrome)
		return surface(s.bg, s.border, 16, content)(g)
	})
}

func (s *screen) lineRule(g C) D {
	size := image.Pt(g.Constraints.Max.X, 1)
	paint.FillShape(g.Ops, s.border, clip.Rect{Max: size}.Op())
	return D{Size: size}
}

func (s *screen) keycap(text string) W {
	return surface(s.hover, ink{}, 4, pad(5, 3, s.label(text, 12, s.muted, false)))
}

func (s *screen) searchInput(ed *widget.Editor, hint string) W {
	field := material.Editor(s.theme, ed, hint)
	field.TextSize = 14
	field.Color, field.HintColor = s.fg, s.muted
	return field.Layout
}

func (s *screen) projectResults() []string {
	return s.filterProjects(s.libraryPaths())
}

func (s *screen) filterProjects(paths []string) []string {
	q := strings.ToLower(strings.TrimSpace(s.path.Text()))
	if q == "" {
		return paths
	}
	// A path is an explicit choice. Never silently open a similarly named
	// saved directory in place of a typed path.
	if filepath.IsAbs(q) || strings.ContainsAny(q, "/") || strings.ContainsRune(q, filepath.Separator) {
		return nil
	}
	var results []string
	for _, p := range paths {
		if strings.Contains(strings.ToLower(p+" "+s.library.label(p)), q) {
			results = append(results, p)
		}
	}
	return results
}

func (s *screen) pickProject(i int) {
	paths := s.projectResults()
	if i < 0 || i >= len(paths) || s.busy() {
		return
	}
	if paths[i] == s.root {
		s.back()
		return
	}
	s.path.SetText(paths[i])
	s.openProject()
}

func (s *screen) updateProjects(g C) {
	before := s.path.Text()
	s.updateProjectPaste(g)
	step, enter := searchKeys(g, &s.path)
	if before != s.path.Text() {
		s.cancelProjectPaste()
		s.pageIndex = 0
		s.pageError = ""
		s.panelList.ScrollTo(0)
	}
	n := len(s.projectResults())
	s.pageIndex = max(0, min(n-1, s.pageIndex+step))
	pos := s.panelList.Position
	if step != 0 && (s.pageIndex <= pos.First || s.pageIndex >= pos.First+pos.Count-1) {
		s.panelList.ScrollTo(max(0, s.pageIndex-1))
	}
	if !enter || s.busy() || s.paste != nil {
		return
	}
	if n == 0 {
		s.openProject()
		return
	}
	s.pickProject(s.pageIndex)
}

func (s *screen) projectRow(i int, path string) W {
	name := s.library.label(path)
	detail := clean(path)
	if path == s.root {
		detail = "Current  ·  " + detail
	}
	return wide(s.click("recent-project-"+strconv.Itoa(i), s.idle(func() { s.pickProject(i) }), func(bg, fg ink) W {
		items := []layout.FlexChild{rigid(s.badge(path)), gap(9), flex(col(rigid(s.label(name, 14, s.fg, false)), gap(3), rigid(s.label(detail, 12, s.muted, false))))}
		if i < 9 {
			items = append(items, gap(8), rigid(s.keycap(strings.TrimSuffix(shortcutLabel(""), "+"))), gap(3), rigid(s.keycap(strconv.Itoa(i+1))))
		}
		return surface(bg, ink{}, 8, pad(9, 7, row(items...)))
	}, i == s.pageIndex))
}

func (s *screen) searchDialog(g C, projects []string) D {
	input, title := s.searchInput(&s.pageSearch, "Search commands…"), "Commands"
	var list W
	var count int
	action := "Select"
	if s.panel == "Open project" {
		input, title = s.searchInput(&s.path, "Search or paste a path…"), "Projects"
		paths := s.filterProjects(projects)
		count = len(paths)
		list = s.list(&s.panelList, len(paths), func(g C, i int) D { return s.projectRow(i, paths[i])(g) })
		if len(paths) == 0 {
			if strings.TrimSpace(s.path.Text()) == "" {
				action = ""
				list = layoutTop(pad(9, 5, s.caption("Enter the full path to a project folder you trust.", s.muted)))
			} else {
				action = "Open"
				list = layoutTop(s.option("open-folder", "Open folder", "", icons.FileFolderOpen, false, s.idle(s.openProject)))
			}
		}
	} else {
		matches := s.commands()
		count = len(matches)
		list = s.list(&s.panelList, len(matches), func(g C, i int) D {
			item := matches[i]
			return s.option("pick"+item.command, item.command, item.detail, nil, i == s.pageIndex, s.idle(func() { s.stageCommand(item.command) }))(g)
		})
		if len(matches) == 0 {
			action = ""
			list = layoutTop(s.section("No matching commands"))
		}
	}
	leading := s.toolButton("dialog-back", "Back", icons.NavigationArrowBack, s.back)
	if s.root == "" && s.panel == "Open project" {
		leading = pad(7, 7, s.icon(icons.ActionSearch, s.muted, 17))
	}
	bar := []layout.FlexChild{rigid(leading), gap(4), flex(input)}
	if s.panel == "Open project" {
		paste := s.toolButton("paste-project", "Paste folder path", icons.ContentContentPaste, func() { s.requestProjectPaste(g) })
		bar = append(bar, gap(6), rigid(paste))
	}
	var keys []layout.FlexChild
	if count > 1 {
		keys = append(keys, rigid(s.keycap("↑")), gap(3), rigid(s.keycap("↓")), gap(5), rigid(s.label("Navigate", 13, s.muted, false)), gap(14))
	}
	if action != "" {
		keys = append(keys, rigid(s.keycap("Enter")), gap(5), rigid(s.label(action, 13, s.muted, false)), gap(14))
	}
	if count <= 1 || g.Constraints.Max.X >= g.Dp(350) {
		keys = append(keys, rigid(s.keycap("Esc")), gap(5), rigid(s.label("Back", 13, s.muted, false)))
	}
	parts := []layout.FlexChild{rigid(pad(10, 10, row(bar...))), rigid(pad(8, 1, s.section(title))), flex(pad(8, 0, list))}
	if s.pageError != "" {
		parts = append(parts, rigid(pad(16, 6, s.caption(s.pageError, s.warn))))
	}
	parts = append(parts, rigid(s.lineRule), rigid(wide(surface(s.rail, ink{}, 0, pad(16, 10, row(keys...))))))
	return col(parts...)(g)
}

func layoutTop(w W) W { return func(g C) D { return layout.N.Layout(g, w) } }
