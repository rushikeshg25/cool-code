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
	"gioui.org/layout"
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
	if s.compact && s.drawer && s.pending == nil {
		return s.sidebar(g)
	}
	var children []layout.FlexChild
	if !s.compact && !s.collapsed {
		children = append(children, rigid(width(228, s.sidebar)), rigid(s.divider))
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

func (s *screen) sideAction(label, shortcut string, ic []byte, fn func()) W {
	return wide(s.click(label, fn, func(bg, fg ink) W {
		return surface(bg, ink{}, 6, pad(9, 7, row(rigid(s.icon(ic, fg, 16)), gap(9), flex(s.label(label, 13, s.fg, false)), rigid(s.label(shortcut, 11, fg, false)))))
	}, false))
}
func (s *screen) filteredThreads() []thread {
	filter := strings.ToLower(strings.TrimSpace(s.search.Text()))
	rows := s.chats
	if filter != "" {
		rows = nil
		for _, c := range s.chats {
			if strings.Contains(strings.ToLower(c.title+" "+c.id), filter) {
				rows = append(rows, c)
			}
		}
	}
	return rows
}
func (s *screen) sidebar(g C) D {
	rows := s.filteredThreads()
	threads := s.list(&s.threads, len(rows), func(g C, i int) D {
		item := rows[i]
		selected := item.id == s.active.id
		if s.searching {
			selected = i == s.threadIndex
		}
		return pad(0, 1, wide(s.click("thread"+item.id, s.action("open", item.id), func(bg, fg ink) W {
			if selected {
				fg = s.fg
			}
			return surface(bg, ink{}, 6, pad(10, 8, row(flex(s.label(item.title, 13, fg, false)), gap(6), rigid(s.label(age(item.updated), 11, s.muted, false)))))
		}, selected)))(g)
	})
	if len(rows) == 0 {
		empty := "No saved threads"
		if strings.TrimSpace(s.search.Text()) != "" {
			empty = "No matching threads"
		}
		threads = pad(11, 7, s.label(empty, 12, s.muted, false))
	}
	search := s.sideAction("Search", shortcutLabel("K"), icons.ActionSearch, s.idle(s.openSearch))
	if s.searching {
		search = row(flex(s.edit(&s.search, "Search threads")), rigid(s.button("close-search", "", icons.NavigationClose, false, s.closeSearch)))
	}
	newLabel := "New thread"
	if _, ok := s.drafts[""]; ok {
		newLabel = "Resume draft"
	}
	theme := icons.DeviceBrightnessHigh
	if s.light {
		theme = icons.DeviceBrightnessLow
	}
	project := s.button("project", "", icons.FileFolderOpen, false, s.goTo("Open project"))
	if s.compact {
		project = s.button("close-drawer", "Chat", icons.NavigationArrowBack, false, s.toggleSidebar)
	}
	newThread := s.sideAction(newLabel, shortcutLabel("N"), icons.EditorModeEdit, s.action("open", ""))
	help := s.button("help", "Commands", icons.ActionHelpOutline, s.panel == "Commands", s.goTo("Commands"))
	keys := s.button("keys", "", icons.HardwareKeyboard, s.panel == "Keyboard shortcuts", s.goTo("Keyboard shortcuts"))
	settings := s.button("settings", "Settings", icons.ActionSettings, s.panel == "Settings" || s.parentPanel() == "Settings", s.goTo("Settings"))
	choose, toggleTheme := s.goTo("Themes"), s.toggleTheme
	if s.themes != nil {
		choose = nil
		if s.themes.edit {
			toggleTheme = nil
		}
	}
	appearance := s.button("appearance", "", icons.ImagePalette, s.panel == "Themes", choose)
	toggle := s.button("theme", "", theme, false, toggleTheme)
	if g.Constraints.Max.Y < g.Dp(380) {
		return surface(s.rail, ink{}, 0, pad(10, 6, col(
			rigid(row(flex(newThread), rigid(project))), rigid(search), gap(4), flex(threads),
			rigid(row(flex(settings), rigid(s.button("commands-icon", "", icons.ActionHelpOutline, false, s.goTo("Commands"))), rigid(keys), rigid(appearance), rigid(toggle))))))(g)
	}
	return surface(s.rail, ink{}, 0, pad(10, 9, col(
		rigid(row(gap(9), rigid(s.icon(icons.ActionCode, s.fg, 18)), gap(7), flex(s.label("Cool-Code", 14, s.fg, true)), rigid(project))),
		gap(12), rigid(newThread), rigid(search),
		gap(18), rigid(row(gap(9), flex(s.label("Project", 12, s.muted, false)), rigid(s.button("reload", "", icons.NavigationRefresh, false, s.action("refresh", ""))))),
		rigid(wide(s.button("current-project", filepath.Base(s.root), icons.FileFolder, false, s.goTo("Open project")))),
		gap(5), flex(threads), rigid(row(flex(help), rigid(keys))), rigid(row(flex(settings), rigid(appearance), rigid(toggle))))))(g)
}

func (s *screen) header(g C) D {
	caption := s.active.title
	if s.pending != nil {
		caption = "Waiting for you"
	}
	if caption == "" {
		caption = "New thread"
	}
	compact := g.Constraints.Max.X < g.Dp(575)
	label := func(name string) string {
		if compact {
			return ""
		}
		return name
	}
	tools := []layout.FlexChild{
		rigid(s.button("menu", "", icons.ActionViewWeek, false, s.toggleSidebar)),
		gap(6), flex(s.label(caption, 13, s.fg, true)),
	}
	if s.zoom != 0 {
		tools = append(tools, rigid(s.button("zoom", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })))
	}
	if g.Constraints.Max.X >= g.Dp(440) {
		tools = append(tools, rigid(s.button("subagents", label("Subagents"), icons.SocialPeopleOutline, s.panel == "Subagents" || s.agents != "", func() {
			if s.pending == nil {
				s.openPanel("Subagents")
			}
		})), rigid(s.button("browser", label("Browser"), icons.ActionLanguage, s.panel == "Browser", func() {
			if s.pending == nil {
				s.openPanel("Browser")
			}
		})))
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
	d := pad(12, 6, row(tools...))(g)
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
		case "Themes":
			if g.Constraints.Max.X >= g.Dp(800) {
				s.split = true
				return row(flex(s.conversation), rigid(s.divider), rigid(width(352, s.themeView)))(g)
			}
			return layout.N.Layout(g, width(440, s.themeView))
		case "Changes", "Git status", "Files", "File preview", "Activity", "Subagents":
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
	directory := filepath.Base(s.root)
	if len(s.messages) == 0 && !s.more {
		return center(width(682, pad(20, 6, col(
			rigid(row(rigid(s.icon(icons.FileFolderOpen, s.muted, 15)), gap(7), rigid(s.label(short(directory, 24), 13, s.fg, true)), gap(7), rigid(s.label("/   New thread", 13, s.muted, false)))),
			gap(13), rigid(s.composer),
		))))(g)
	}
	count := len(s.messages)
	if s.more {
		count++
	}
	if s.follow {
		s.history.ScrollTo(count)
		s.follow = false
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
	return layout.N.Layout(g, width(796, col(flex(timeline), rigid(pad(22, 8, s.composer)))))
}

func (s *screen) picker(id, text string, fn func()) W {
	return s.click(id, fn, func(bg, fg ink) W {
		return surface(bg, ink{}, 5, pad(6, 5, row(rigid(s.label(text, 13, fg, false)), gap(4), rigid(s.icon(icons.NavigationExpandMore, fg, 13)))))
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
	mode := s.statusMode()
	send := s.submit
	icon := icons.NavigationArrowUpward
	hint := "Ask about " + filepath.Base(s.root) + "…"
	if len(s.messages) > 0 {
		hint = "Ask a follow-up…"
	}
	if mode == "agent" && !s.info.status.ReadOnly {
		hint = "Ask a question or describe a change…"
	} else if mode == "plan" {
		hint = "Describe what to plan…"
	}
	if s.busy() {
		if s.current.action == "query" && !s.stopping {
			hint = "Queue a follow-up…"
		} else {
			hint = "Draft a message…"
		}
		send = s.stop
		icon = icons.AVStop
	}
	controls := []layout.FlexChild{
		rigid(s.button("attach", "", icons.ContentAdd, false, s.goTo("Commands"))),
		rigid(s.picker("mode", strings.ToUpper(mode[:1])+mode[1:], s.goTo("Mode"))), space()}
	maxLen := 20
	if g.Constraints.Max.X < g.Dp(495) {
		maxLen = 12
	}
	if compact {
		maxLen = 13
		if g.Constraints.Max.X < g.Dp(300) {
			maxLen = 6
		}
	}
	controls = append(controls, rigid(s.picker("model", short(model, maxLen), s.goTo("Connection"))))
	if !compact && supportsEffort(s.info.provider) {
		controls = append(controls, rigid(s.picker("reason", effort, s.goTo("Effort"))))
	}
	controls = append(controls, gap(6), rigid(s.primary("submit", "", icon, send)))
	border := s.border
	if g.Focused(&s.editor) {
		border = mix(s.border, s.fg, 20)
	}
	box := surface(s.card, border, 12, pad(10, 10, col(
		rigid(pad(6, 4, func(g C) D {
			g.Constraints.Min.Y = g.Dp(42)
			g.Constraints.Max.Y = g.Dp(132)
			ed := material.Editor(s.theme, &s.editor, hint)
			ed.TextSize = 15
			ed.HintColor = s.muted
			ed.Color = s.fg
			return ed.Layout(g)
		})), gap(6), rigid(row(controls...)))))
	label := s.accessLabel()
	if s.busy() {
		label = s.status
	}
	var footer []layout.FlexChild
	if s.branch != "" && !compact {
		footer = append(footer, rigid(s.button("branch", s.branch, icons.CommunicationCallSplit, false, s.action("git_status", ""))))
	}
	footer = append(footer, flex(s.button("policy", label, icons.ActionVerifiedUser, false, s.goTo("Permissions"))))
	if !compact && s.info.status.MessageCount > 0 {
		footer = append(footer, rigid(s.label(s.usage(), 12, s.muted, false)))
	}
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
	parts = append(parts, rigid(box), gap(2), rigid(row(footer...)))
	return col(parts...)(g)
}
func (s *screen) statusMode() string {
	if s.info.status.Mode.Valid() {
		return string(s.info.status.Mode.Workflow())
	}
	return "agent"
}
func (s *screen) accessLabel() string {
	if s.statusMode() == "plan" || s.info.status.ReadOnly {
		return "Read only"
	}
	return s.policy()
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
func (s *screen) usage() string {
	v := s.info.status
	t := strconv.Itoa(v.TotalTokens)
	if v.Estimated {
		t = "≈" + t
	}
	if v.MaxTokens > 0 {
		t += fmt.Sprintf(" / %d", v.MaxTokens)
	}
	t += " tokens"
	if v.CostKnown {
		t += fmt.Sprintf(" · $%.4f", v.SessionCost)
	}
	return t
}

func (s *screen) message(g C, i int) D {
	m := s.messages[i]
	key := strconv.Itoa(i)
	copyButton := s.button("copy"+key, "", icons.ContentContentCopy, false, func() {
		g.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(m.body))})
	})
	if m.role == "Cool-Code" {
		return pad(30, 8, func(g C) D {
			return (layout.Flex{Alignment: layout.Start}).Layout(g,
				flex(pad(0, 4, s.markdown(m.body))), gap(8), rigid(copyButton))
		})(g)
	}
	if m.role == "You" {
		return pad(24, 18, wide(func(g C) D {
			return layout.E.Layout(g, func(g C) D {
				g.Constraints.Max.X = g.Constraints.Max.X * 9 / 10
				return row(rigid(copyButton), gap(4),
					rigid(surface(s.hover, ink{}, 10, pad(14, 9, s.body(m.body, s.fg, false)))))(g)
			})
		}))(g)
	}
	c := s.muted
	if m.failed {
		c = s.warn
	}
	tool := strings.HasPrefix(m.role, "Tool ·")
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
func (s *screen) markdown(body string) W {
	if !strings.Contains(body, "\x60\x60\x60") && !strings.Contains(body, "# ") {
		return s.body(body, s.fg, false)
	}
	var rows []layout.FlexChild
	for i, part := range strings.Split(body, "\x60\x60\x60") {
		if i%2 == 1 {
			if _, code, ok := strings.Cut(part, "\n"); ok {
				part = code
			}
			rows = append(rows, rigid(wide(surface(s.rail, s.border, 9, pad(14, 12, s.body(strings.TrimSuffix(part, "\n"), s.fg, true))))))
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
