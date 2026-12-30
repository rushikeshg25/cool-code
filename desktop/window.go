package main

import (
	"fmt"
	"image"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) divider(g C) D {
	sz := image.Pt(g.Dp(1), g.Constraints.Max.Y)
	paint.FillShape(g.Ops, s.border, clip.Rect{Max: sz}.Op())
	return D{Size: sz}
}

func (s *screen) applyPalette() {
	current := s.applied
	if s.themes != nil && s.pending == nil {
		current = s.themes.preview
	}
	if current.bg.A == 0 {
		current = dark
	}
	if current != s.palette {
		s.palette = current
		s.light = luminance(s.bg) > luminance(s.fg)
		s.accentText = s.accent
		if contrast(s.accent, s.bg) < 4.5 || contrast(s.accent, s.tint) < 4.5 {
			s.accentText = s.fg
		}
	}
	s.theme.Fg = s.fg
	s.theme.Bg = s.bg
	s.theme.ContrastBg = s.accent
	s.theme.ContrastFg = s.onAccent
}

func (s *screen) layout(g C) D {
	s.applyPalette()
	paint.Fill(g.Ops, s.bg)
	if s.bar.open || s.menu != nil {
		s.filterBackdrop(g)
	}
	if s.compact && s.drawer && s.pending == nil {
		return s.sidebar(g)
	}
	var children []layout.FlexChild
	if !s.compact && !s.collapsed {
		left := s.sidebarWidth(g)
		defer s.sidebarHandle(g, left)
		children = append(children, rigid(func(g C) D {
			g.Constraints.Min.X, g.Constraints.Max.X = left, left
			return s.sidebar(g)
		}), rigid(s.divider))
	}
	body := []layout.FlexChild{rigid(s.header)}
	if s.find.open {
		body = append(body, rigid(s.findBar))
	}
	children = append(children, flex(col(append(body, flex(s.centerPane))...)))
	return row(children...)(g)
}

func (s *screen) idle(f func()) func() {
	if s.busy() {
		return nil
	}
	return f
}
func (s *screen) action(a, arg string) func() {
	return s.idle(func() { s.show(""); s.start(request{action: a, value: arg}) })
}
func (s *screen) goTo(panel string) func() { return s.idle(func() { s.show(panel) }) }

func age(stamp string) string {
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return ""
	}
	elapsed := time.Since(at)
	switch {
	case elapsed < time.Minute:
		return "now"
	case elapsed < time.Hour:
		return fmt.Sprintf("%dm", int(elapsed.Minutes()))
	case elapsed < 24*time.Hour:
		return fmt.Sprintf("%dh", int(elapsed.Hours()))
	default:
		return at.Local().Format("Jan 2")
	}
}

func (s *screen) commandsButton(id string, compact bool) W {
	label := "Commands"
	if compact {
		label = ""
	}
	return s.button(id, label, icons.NavigationApps, s.panel == "Commands", s.goTo("Commands"))
}

func (s *screen) terminalButton(id, label string, selected bool, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		content := terminalIcon(fg)
		if label != "" {
			content = row(rigid(content), gap(8), rigid(s.label(label, 13, fg, selected)))
		}
		return surface(bg, ink{}, 6, pad(8, 7, content))
	}, selected)
}

func (s *screen) sidebar(g C) D {
	defer s.drawThreadMenu(g)
	rows := s.filteredThreads()
	shortWindow := g.Constraints.Max.Y < g.Dp(380)
	threads := s.list(&s.threads, len(rows), func(g C, i int) D {
		return s.threadRow(g, rows[i], i, shortWindow)
	})
	if len(rows) == 0 {
		empty := "No saved threads"
		if strings.TrimSpace(s.search.Text()) != "" || s.bar.filter != allThreads {
			empty = "No matching threads"
			if s.bar.filter == archivedThreads && len(s.archived) == 0 {
				empty = "No archived threads"
			}
		}
		threads = pad(11, 7, s.label(empty, 12, s.muted, false))
	}
	if s.prefsError != "" {
		threads = col(rigid(pad(8, 4, s.body(s.prefsError, s.warn, false))), flex(threads))
	}
	project := s.button("project", "", icons.FileFolderOpen, false, s.goTo("Open project"))
	if s.compact {
		project = s.button("close-drawer", "Chat", icons.NavigationArrowBack, false, s.toggleSidebar)
	}

	help := s.commandsButton("help", false)
	keys := s.button("keys", "", icons.HardwareKeyboard, s.panel == "Keyboard shortcuts", s.goTo("Keyboard shortcuts"))
	settings := s.button("settings", "Settings", icons.ActionSettings, s.panel == "Settings" || s.parentPanel() == "Settings", s.goTo("Settings"))
	if shortWindow {
		return surface(s.rail, ink{}, 0, pad(10, 6, col(
			rigid(row(flex(s.threadBar), gap(4), rigid(project))), gap(6), flex(threads),
			rigid(row(flex(settings), rigid(s.commandsButton("commands-icon", true)), rigid(keys))))))(g)
	}
	return surface(s.rail, ink{}, 0, pad(10, 9, col(
		rigid(row(gap(6), rigid(surface(s.accent, ink{}, 6, pad(3, 3, terminalIcon(s.onAccent)))), gap(9), flex(s.label("Cool-Code", 15, s.fg, true)), rigid(project))),
		gap(8), rigid(s.threadBar),
		gap(8), rigid(row(gap(9), flex(s.label("Project", 12, s.muted, false)), rigid(s.button("reload", "", icons.NavigationRefresh, false, s.action("refresh", ""))))),
		rigid(wide(s.button("current-project", filepath.Base(s.root), icons.FileFolder, false, s.goTo("Open project")))),
		gap(5), flex(threads), gap(8), rigid(row(rigid(help), space(), rigid(keys))), gap(3), rigid(wide(settings)))))(g)
}

func (s *screen) header(g C) D {
	caption := s.active.title
	if s.pending != nil {
		caption = "Waiting for you"
	} else if caption == "" || (s.active.updated == "" && len(s.messages) == 0) {
		caption = "Chat"
	}
	compact := g.Constraints.Max.X < g.Dp(750) || (s.zoom != 0 && g.Constraints.Max.X < g.Dp(810))
	label := func(name string) string {
		if compact {
			return ""
		}
		return name
	}
	tools := []layout.FlexChild{
		rigid(s.click("menu", s.toggleSidebar, func(bg, fg ink) W {
			return surface(bg, ink{}, 6, pad(8, 9, sidebarIcon(fg)))
		}, false)),
		flex(s.label(caption, 13, s.fg, true)),
	}
	if s.zoom != 0 {
		tools = append(tools, rigid(s.button("zoom", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })))
	}
	if !dockPage(s.panel) && s.pending == nil {
		tools = append(tools, s.agentTabs("agent", g.Constraints.Max.X >= g.Dp(870))...)
	}
	if g.Constraints.Max.X >= g.Dp(440) {
		if !dockPage(s.panel) {
			tools = append(tools, rigid(s.button("browser", label("Browser"), icons.ActionLanguage, false, func() { s.toggleTool("Browser") })),
				rigid(s.terminalButton("terminal", label("Terminal"), false, func() { s.toggleTool("Terminal") })))
		}
	}
	tools = append(tools,
		rigid(s.button("files", label("Files"), icons.ActionDescription, s.panel == "Files", s.action("glob", ""))),
		rigid(s.button("git", label("Changes"), icons.CommunicationCallSplit, s.panel == "Changes", s.action("git_diff", ""))),
		rigid(s.button("activity", label("Activity"), icons.AVPlaylistAddCheck, s.panel == "Activity", func() {
			if s.pending == nil {
				s.show("Activity")
			}
		})),
		rigid(s.button("fork", "", icons.EditorMergeType, false, s.action("fork", ""))),
	)
	d := pad(12, 8, func(g C) D {
		return (layout.Flex{Alignment: layout.Middle, Gap: g.Dp(4)}).Layout(g, tools...)
	})(g)
	paint.FillShape(g.Ops, s.border, clip.Rect(image.Rect(0, d.Size.Y-1, d.Size.X, d.Size.Y)).Op())
	return d
}

func (s *screen) centerPane(g C) D {
	s.split = false
	if s.pending != nil {
		return s.promptView(g)
	}
	if s.panel != "" {
		switch s.panel {
		case "Browser", "Terminal", agentPanel:
			return s.workspaceView(g)
		case "Themes":
			if g.Constraints.Max.X >= g.Dp(800) {
				s.split = true
				return row(flex(s.conversation), rigid(s.divider), rigid(width(352, s.themeView)))(g)
			}
			return layout.N.Layout(g, width(440, s.themeView))
		case "Changes", "Git status", "Files", "File preview", "Activity":
			if g.Constraints.Max.X >= g.Dp(860) {
				s.split = true
				return row(flex(s.conversation), rigid(s.divider), layout.Flexed(.9, s.panelView))(g)
			}
		}
		return s.panelView(g)
	}
	return s.conversation(g)
}

func (s *screen) conversation(g C) D {
	if len(s.messages) == 0 && !s.more {
		label := "New thread"
		if s.active.parent != "" {
			label = "Fork"
		}
		project := func(g C) D {
			// Reserve space for the separator and title on narrow windows.
			g.Constraints.Max.X = max(0, g.Constraints.Max.X-g.Sp(100)-g.Dp(24))
			return s.label(filepath.Base(s.root), 17, s.fg, true)(g)
		}
		heading := row(rigid(s.icon(icons.FileFolderOpen, s.accentText, 20)), gap(9),
			rigid(project), gap(12), rigid(s.label("/", 16, s.muted, false)), gap(12),
			flex(s.label(label, 16, s.muted, false)))
		return center(width(682, pad(20, 6, col(rigid(heading), gap(18), rigid(s.composer)))))(g)
	}
	count := len(s.messages)
	if s.more {
		count++
	}
	timeline := s.list(&s.history, count, func(g C, i int) D {
		if s.more {
			if i == 0 {
				return pad(24, 8, center(s.button("older", "Load earlier messages", icons.NavigationExpandLess, false, s.action("older", ""))))(g)
			}
			i--
		}
		if s.panel == "" && s.find.selected(i) {
			return wide(surface(s.tint, s.border, 6, func(g C) D { return s.message(g, i) }))(g)
		}
		return s.message(g, i)
	})
	// Float above the history so appearing or disappearing does not change
	// the viewport height or pull someone away from what they are reading.
	scrollable := func(g C) D {
		// A resize can rewrap every visible reply. Keep following the end
		// only if the user was already there, including at a new zoom level.
		viewport := g.Constraints.Max.Mul(100).Div(max(1, g.Dp(100)))
		if s.follow || (viewport != s.historyViewport && !s.history.Position.BeforeEnd) {
			s.history.ScrollTo(count)
			s.follow = false
		}
		s.historyViewport = viewport
		d := timeline(g)
		if s.history.Position.BeforeEnd {
			g.Constraints.Min = d.Size
			jump := s.button("jump-latest", "Latest", icons.NavigationArrowDownward, false, func() {
				s.follow = true
				s.history.Position.BeforeEnd = false
			})
			layout.S.Layout(g, center(pad(0, 5, surface(s.card, s.border, 16, jump))))
		}
		return d
	}
	return layout.N.Layout(g, width(796, col(flex(scrollable), rigid(pad(22, 12, s.composer)))))
}

func (s *screen) picker(id, text string, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		// Leave the chevron visible even for a long provider/model ID.
		label := func(g C) D {
			g.Constraints.Max.X = max(0, g.Constraints.Max.X-g.Dp(20))
			return s.label(text, 13, fg, false)(g)
		}
		return surface(bg, ink{}, 6, pad(8, 7, row(rigid(label), gap(5), rigid(s.icon(icons.NavigationExpandMore, fg, 14)))))
	}, false)
}
func (s *screen) composer(g C) D {
	compact := g.Constraints.Max.X < g.Dp(390)
	model := s.model
	if !s.connected {
		model = "Connect model"
	}
	effort := s.effort
	if effort == "" {
		effort = "Default"
	}
	send := s.submit
	icon := icons.NavigationArrowUpward
	hint := "Ask a question or describe a change…"
	if len(s.messages) > 0 {
		hint = "Ask a follow-up…"
	}
	if s.busy() {
		if s.current.action == "query" && !s.stopping {
			hint = "Queue a follow-up…"
		} else {
			hint = "Draft a message…"
		}
		send = s.stop
		icon = icons.AVStop
	} else if s.editor.Len() == 0 {
		send = nil
	}
	controls := []layout.FlexChild{
		rigid(s.commandsButton("commands", g.Constraints.Max.X < g.Dp(500))),
		gap(6),
		flex(func(g C) D {
			return layout.E.Layout(g, s.picker("model", model, s.goTo("Connection")))
		}),
	}
	if !compact && supportsEffort(s.info.provider) {
		controls = append(controls, gap(4), rigid(s.picker("reason", effort, s.goTo("Effort"))))
	}
	controls = append(controls, gap(10), rigid(s.primary("submit", "", icon, send)))
	border := s.border
	if g.Focused(&s.editor) {
		border = mix(s.border, s.accentText, 24)
	}
	box := surface(s.card, border, 16, pad(12, 12, col(
		rigid(pad(6, 4, func(g C) D {
			// Reserve room for the toolbar and footer on short or zoomed windows.
			g.Constraints.Max.Y = min(g.Dp(132), max(g.Dp(22), g.Constraints.Max.Y-g.Dp(88)))
			g.Constraints.Min.Y = min(g.Dp(48), g.Constraints.Max.Y)
			ed := material.Editor(s.theme, &s.editor, hint)
			ed.TextSize = 16
			ed.HintColor = s.muted
			ed.Color = s.fg
			return ed.Layout(g)
		})), gap(12), rigid(row(controls...)))))
	var parts []layout.FlexChild
	if n := len(s.queue); n > 0 {
		state := "queued"
		if s.paused || s.stopping {
			state = "paused"
		}
		controls := []layout.FlexChild{
			rigid(s.label(fmt.Sprintf("%d %s", n, state), 12, s.fg, true)), gap(8),
			flex(s.label(clean(short(s.queue[0], 80)), 12, s.muted, false)),
		}
		if s.paused {
			controls = append(controls, rigid(s.button("resume-queue", "Resume", nil, true, s.idle(s.sendNext))))
		}
		if s.editor.Len() == 0 {
			controls = append(controls, rigid(s.button("edit-queue", "Edit", nil, false, s.editNext)))
		}
		controls = append(controls, rigid(s.button("remove-queue", "Remove", nil, false, s.removeNext)))
		parts = append(parts, rigid(pad(6, 3, row(controls...))))
	}
	parts = append(parts, rigid(box), gap(8), rigid(s.composerFooter))
	return col(parts...)(g)
}

func (s *screen) composerFooter(g C) D {
	compact := g.Constraints.Max.X < g.Dp(390)
	var footer []layout.FlexChild
	if s.branch != "" && !compact {
		footer = append(footer, rigid(func(g C) D {
			g.Constraints.Max.X = min(g.Dp(196), g.Constraints.Max.X/4)
			return s.button("branch", s.branch, icons.CommunicationCallSplit, false, s.action("git_status", ""))(g)
		}), gap(5), rigid(func(g C) D {
			g.Constraints.Max.Y = g.Dp(14)
			return s.divider(g)
		}), gap(5))
	}
	var policy W
	if s.busy() {
		policy = pad(8, 7, row(rigid(s.icon(icons.AVPlaylistPlay, s.accentText, 15)), gap(8), rigid(s.label(s.status, 13, s.muted, false))))
	} else {
		policy = s.button("policy", s.policy(), icons.ActionVerifiedUser, false, s.goTo("Permissions"))
	}
	// Keep the hit target on the label. The rest of this flex slot is blank.
	footer = append(footer, flex(func(g C) D { return layout.W.Layout(g, policy) }))
	if !compact && s.info.status.MessageCount > 0 {
		var usage string
		if g.Constraints.Max.X < g.Dp(560) {
			usage = s.tokenCount() + " tokens"
		} else {
			usage = s.usage()
		}
		footer = append(footer, gap(8), rigid(s.label(usage, 12, s.muted, false)), gap(6))
	}
	return row(footer...)(g)
}

func (s *screen) policy() string {
	if s.actions && s.edits {
		return "Review commands & edits"
	}
	if s.actions {
		return "Review commands"
	}
	if s.edits {
		return "Review edits"
	}
	return "Automatic"
}
func (s *screen) tokenCount() string {
	v := s.info.status
	t := strconv.Itoa(v.TotalTokens)
	if v.Estimated {
		t = "≈" + t
	}
	return t
}

func (s *screen) usage() string {
	v := s.info.status
	t := s.tokenCount()
	if v.MaxTokens > 0 {
		t += fmt.Sprintf(" / %d", v.MaxTokens)
	}
	t += " tokens"
	if v.CostKnown {
		t += fmt.Sprintf(" · $%.4f", v.SessionCost)
	}
	return t
}

func (s *screen) copyAction(id, label, body string) W {
	return func(g C) D {
		icon := icons.ContentContentCopy
		if s.copied == id && g.Now.Before(s.copiedUntil) {
			g.Execute(op.InvalidateCmd{At: s.copiedUntil})
			icon = icons.ActionDone
		}
		return s.button(id, label, icon, false, func() {
			g.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(body))})
			s.copied = id
			s.copiedUntil = g.Now.Add(1500 * time.Millisecond)
		})(g)
	}
}

func (s *screen) message(g C, i int) D {
	m := s.messages[i]
	key := strconv.Itoa(i)
	copyButton := s.copyAction("copy"+key, "", m.body)
	if m.role == "Cool-Code" {
		return pad(30, 8, func(g C) D {
			body := pad(0, 4, s.markdown(key, m.body))
			actions := copyButton
			if m.fork != nil {
				fork := s.button("fork-response-"+key, "Fork", icons.EditorMergeType, false, s.idle(func() {
					s.show("")
					s.start(request{action: "fork", fork: m.fork})
				}))
				actions = row(rigid(copyButton), gap(2), rigid(func(g C) D {
					semantic.LabelOp("Fork from here").Add(g.Ops)
					return fork(g)
				}))
				if g.Constraints.Max.X < g.Dp(410) {
					return col(rigid(body), rigid(actions))(g)
				}
			}
			return (layout.Flex{Alignment: layout.Start}).Layout(g, flex(body), gap(8), rigid(actions))
		})(g)
	}
	if m.role == "You" {
		return pad(24, 14, wide(func(g C) D {
			return layout.E.Layout(g, func(g C) D {
				bubble := surface(s.hover, ink{}, 10, pad(14, 9, s.body(m.body, s.fg, false)))
				actions := copyButton
				if m.fork != nil {
					edit := s.button("edit-prompt-"+key, "Edit", icons.EditorModeEdit, false, s.idle(func() {
						s.show("")
						s.start(request{action: "edit-prompt", fork: m.fork, value: m.body})
					}))
					actions = row(rigid(edit), gap(2), rigid(copyButton))
				}
				if g.Constraints.Max.X < g.Dp(410) {
					return col(rigid(bubble), rigid(actions))(g)
				}
				g.Constraints.Max.X = g.Constraints.Max.X * 9 / 10
				return row(rigid(actions), gap(4), rigid(bubble))(g)
			})
		}))(g)
	}
	c := s.muted
	if m.failed {
		c = s.warn
	}
	tool := strings.HasPrefix(m.role, "Tool ·")
	if m.child != nil && !s.expanded[i] {
		a := m.child
		return pad(24, 2, wide(s.click("inspect-child"+key, func() { s.inspectAgent(a) }, func(bg, fg ink) W {
			return surface(bg, ink{}, 7, pad(8, 6, row(rigid(s.icon(icons.SocialPersonOutline, c, 16)), gap(6),
				rigid(s.label(a.name, 13, fg, true)), gap(8), flex(s.label(a.task, 13, c, false)), rigid(s.icon(icons.NavigationChevronRight, c, 15)))))
		}, s.panel == agentPanel && s.crew.selected == a)))(g)
	}
	if tool && !s.expanded[i] {
		return pad(24, 2, wide(s.click("expand"+key, func() { s.expanded[i] = true }, func(bg, fg ink) W {
			return surface(bg, ink{}, 7, pad(8, 6, row(rigid(s.icon(icons.NavigationChevronRight, c, 16)), gap(6), flex(s.label(strings.TrimPrefix(m.role, "Tool · ")+"    "+strings.ReplaceAll(short(m.body, 140), "\n", " "), 13, c, false)))))
		}, false)))(g)
	}
	head := []layout.FlexChild{flex(s.label(m.role, 14, c, true))}
	if tool {
		head = append(head, rigid(s.button("hide"+key, "Collapse", nil, false, func() { delete(s.expanded, i) })))
	}
	head = append(head, rigid(copyButton))
	return pad(30, 8, col(rigid(row(head...)), rigid(s.body(m.body, s.fg, tool))))(g)
}

// Keep fenced code intact. Only style block-level markup, never interpret
// assistant text as interactive links, executable actions or HTML.
func (s *screen) markdown(key, body string) W {
	if !strings.Contains(body, "\x60\x60\x60") && !strings.Contains(body, "# ") {
		return s.body(body, s.fg, false)
	}
	var rows []layout.FlexChild
	for i, part := range strings.Split(body, "\x60\x60\x60") {
		if i%2 == 1 {
			language := "Code"
			if tag, code, ok := strings.Cut(part, "\n"); ok {
				if tag = strings.TrimSpace(tag); tag != "" {
					language = short(tag, 28)
				}
				part = code
			}
			code := strings.TrimSuffix(part, "\n")
			copyCode := s.copyAction("copy-code-"+key+"-"+strconv.Itoa(i), "Copy code", code)
			head := row(flex(s.label(language, 12, s.muted, false)), rigid(copyCode))
			rows = append(rows, gap(6), rigid(wide(surface(s.rail, s.border, 9, pad(12, 8, col(rigid(head), gap(4), rigid(s.body(code, s.fg, true)), gap(5)))))), gap(6))
		} else {
			for _, line := range strings.Split(strings.TrimSpace(part), "\n") {
				if strings.HasPrefix(line, "#") && strings.HasPrefix(strings.TrimLeft(line, "#"), " ") {
					rows = append(rows, rigid(pad(0, 4, s.body(strings.TrimLeft(line, "# "), s.accentText, false))))
				} else {
					rows = append(rows, rigid(s.body(line, s.fg, false)))
				}
			}
		}
	}
	return col(rows...)
}
