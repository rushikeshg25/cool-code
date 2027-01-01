package main

import (
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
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
	if s.dialogOpen() {
		s.shell(g.Disabled())
		return s.dialog(g)
	}
	return s.shell(g)
}

func (s *screen) shell(g C) D {
	if s.modelMenu != nil {
		s.modelBackdrop(g)
	}
	if s.bar.open || s.menu != nil {
		s.filterBackdrop(g)
	}
	if s.compact && s.drawer && s.pending == nil {
		s.speech.stopDictation()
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
	if dockPage(s.panel) && s.pending == nil {
		return row(append(children, flex(s.workspaceView))...)(g)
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
		if rows[i].hit != nil {
			return s.messageResult(rows[i], i)(g)
		}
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
	if s.searching {
		toggle := s.button("messages-toggle", "Search messages", icons.ActionSearch, s.bar.messages != nil, func() {
			if s.bar.messages == nil {
				s.searchMessages()
			} else {
				s.stopMessageSearch()
				s.threadIndex = 0
				s.threads.ScrollTo(0)
				s.focus = &s.search
			}
		})
		if m := s.bar.messages; m != nil && m.note != "" {
			note := pad(10, 4, s.caption(m.note, s.muted))
			if len(rows) == 0 {
				threads = note
			} else {
				threads = col(rigid(note), flex(threads))
			}
		}
		threads = col(rigid(toggle), flex(threads))
	}
	if s.prefsError != "" {
		threads = col(rigid(pad(8, 4, s.body(s.prefsError, s.warn, false))), flex(threads))
	}
	return s.sidebarFrame(g, threads, shortWindow)
}

func (s *screen) centerPane(g C) D {
	s.split = false
	if s.pending != nil {
		return s.promptView(g)
	}
	if s.dialogOpen() {
		return s.conversation(g)
	}
	if s.panel != "" {
		return s.panelView(g)
	}
	return s.conversation(g)
}

func (s *screen) conversation(g C) D {
	if len(s.messages) == 0 && !s.more {
		return s.welcome(g)
	}
	count := len(s.messages)
	if s.more {
		count++
	}
	historyRow := func(g C, i int) D {
		if s.more {
			if i == 0 {
				return pad(24, 8, center(s.button("older", "Load earlier messages", icons.NavigationExpandLess, false, s.action("older", ""))))(g)
			}
			i--
		}
		if s.find.chat && s.find.selected(i) {
			if s.messages[i].role == "Cool-Code" {
				d := s.message(g, i)
				s.highlightReply(g, s.messages[i].rendered)
				return d
			}
			return wide(surface(s.tint, s.border, 6, func(g C) D { return s.message(g, i) }))(g)
		}
		return s.message(g, i)
	}
	scrollable := func(g C) D {
		wasReading := s.history.Position.BeforeEnd
		// A resize can rewrap every visible reply. Keep following the end
		// only if the user was already there, including at a new zoom level.
		viewport := g.Constraints.Max.Mul(100).Div(max(1, g.Dp(100)))
		if s.follow || (viewport != s.historyViewport && !s.history.Position.BeforeEnd) {
			s.history.ScrollTo(count)
			s.follow = false
		}
		s.historyViewport = viewport
		anchor := s.readingAnchor(g)
		s.updateProgress(g, count)
		// Keep text at a readable width, but let the list receive wheel
		// and trackpad events anywhere in the conversation pane.
		d := s.history.Layout(g, count, func(g C, i int) D {
			row := layout.N.Layout(g, width(chatWidth, func(g C) D { return historyRow(g, i) }))
			s.progress.heights[i] = row.Size.Y
			if i == s.history.Position.First {
				s.positionChatRow(g, i, anchor)
			}
			return row
		})
		s.drawProgress(g, d.Size.Y)
		if wasReading != s.history.Position.BeforeEnd {
			// The composer (including Jump to latest) is laid out first.
			g.Execute(op.InvalidateCmd{})
		}
		return d
	}
	// A short pane can otherwise show just one line of the matching reply.
	// Keep Stop, recording controls and the anchored model menu reachable.
	if s.find.chat && s.find.open && g.Constraints.Max.Y < g.Dp(220) && !s.busy() && s.speech.task == nil && s.modelMenu == nil {
		return wide(scrollable)(g)
	}
	inset := pad(22, 12, s.composer)
	if g.Constraints.Max.Y < g.Dp(320) {
		inset = pad(12, 4, s.composer)
	}
	composer := func(g C) D { return layout.N.Layout(g, width(chatWidth, inset)) }
	return wide(col(flex(scrollable), rigid(composer)))(g)
}

func (s *screen) composer(g C) D {
	send := s.submit
	icon := icons.NavigationArrowUpward
	hint := "Ask about this project, @ for files, / for commands"
	if g.Constraints.Max.X < g.Dp(480) {
		hint = "Ask about this project…"
	}
	if len(s.messages) > 0 {
		hint = "Ask a follow-up…"
	}
	if s.busy() && s.modelMenu == nil {
		if s.current.action == "query" && !s.stopping {
			hint = "Queue a follow-up…"
			if s.chatOptions.Steer {
				hint = "Steer this turn…"
			}
		} else {
			hint = "Draft a message…"
		}
		send = s.stop
		icon = icons.AVStop
	} else if s.editor.Len() == 0 && len(s.extras.comments) == 0 {
		send = nil
	}
	controls := []layout.FlexChild{
		rigid(s.toolButton("commands", "Commands", icons.NavigationApps, s.goTo("Commands"))),
	}
	if s.history.Position.BeforeEnd && (s.more || len(s.messages) > 0) {
		controls = append(controls, gap(2), rigid(s.toolButton("jump-latest", "Jump to latest", icons.NavigationArrowDownward, func() {
			s.follow = true
			s.history.Position.BeforeEnd = false
		})))
	}
	controls = append(controls, gap(6), flex(func(g C) D {
		return layout.E.Layout(g, s.modelButton)
	}))
	if t := s.speech.task; t != nil && t.dictation && !s.busy() {
		send = nil
	}
	controls = append(controls, gap(4), rigid(s.micButton), gap(6), rigid(s.sendButton(icon, send)))
	border := s.border
	if g.Focused(&s.editor) {
		border = mix(s.border, s.accentText, 23)
	}
	// Trade blank space for reading room on short windows. Keep the
	// editor scrollable and the toolbar at its normal hit target size.
	x, y, spacing, footerGap := unit.Dp(12), unit.Dp(12), unit.Dp(12), unit.Dp(8)
	minHeight, maxHeight := g.Dp(38), g.Dp(132)
	if g.Constraints.Max.Y < g.Dp(300) {
		x, y, spacing, footerGap = 7, 6, 4, 2
		minHeight, maxHeight = g.Dp(22), g.Dp(42)
	}
	box := surface(s.card, border, 13, pad(x, y, col(
		rigid(pad(6, 4, func(g C) D {
			// Reserve room for the toolbar and footer on short or zoomed windows.
			g.Constraints.Max.Y = min(maxHeight, max(g.Dp(22), g.Constraints.Max.Y-g.Dp(88)))
			g.Constraints.Min.Y = min(minHeight, g.Constraints.Max.Y)
			ed := material.Editor(s.theme, &s.editor, hint)
			ed.TextSize = 15
			ed.HintColor = s.muted
			ed.Color = s.fg
			return ed.Layout(g)
		})), gap(spacing), rigid(row(controls...)))))
	var parts []layout.FlexChild
	if _, _, _, ok := s.atFile(); ok && (s.panel == "" || s.split) {
		parts = append(parts, rigid(s.button("at-file", "Choose file · Tab", icons.FileAttachment, false, s.chooseFile)))
	}
	if len(s.extras.comments) > 0 {
		parts = append(parts, rigid(s.commentButton()))
	}
	if o := s.extras.output; o != nil {
		parts = append(parts, rigid(s.outputChip(o)))
	}
	for i, l := range s.extras.lines {
		parts = append(parts, rigid(s.lineChip(i, l)))
	}
	if len(s.queue) > 0 {
		parts = append(parts, rigid(s.queueBar))
	}
	if v := &s.speech; !s.dialogOpen() && (v.task != nil || v.problem != "") {
		parts = append(parts, rigid(s.voiceStatus), gap(4))
	}
	parts = append(parts, rigid(s.previewMarkdown), rigid(box), gap(footerGap), rigid(s.composerFooter))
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
	if s.busy() && s.modelMenu == nil {
		if !s.stopping && !s.history.Position.BeforeEnd && s.toolsRunning() {
			policy = pad(8, 7, s.label(shortcutLabel(".")+" to stop", 12, s.muted, false))
		} else {
			policy = pad(8, 7, row(rigid(s.icon(icons.AVPlaylistPlay, s.accentText, 15)), gap(8), rigid(s.label(s.status, 13, s.muted, false))))
		}
	} else {
		policy = s.button("policy", s.policy(), icons.ActionVerifiedUser, false, s.goTo("Permissions"))
	}
	// Keep the hit target on the label. The rest of this flex slot is blank.
	footer = append(footer, flex(func(g C) D { return layout.W.Layout(g, policy) }))
	if !s.chrome.hideUsage && !compact && s.info.status.MessageCount > 0 {
		label := s.contextLabel()
		if v := s.info.status; v.CostKnown && g.Constraints.Max.X >= g.Dp(560) {
			label += fmt.Sprintf(" · $%.4f", v.SessionCost)
		}
		hint := s.usage()
		if s.info.status.MaxTokens <= 0 {
			hint = "View context usage"
		}
		footer = append(footer, gap(4), rigid(s.hintButton("context-usage", hint, func() {
			s.toggleTool("Activity")
		}, func(fg ink) W { return s.label(label, 12, fg, false) })))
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

func tokenDigits(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

func (s *screen) contextLabel() string {
	v := s.info.status
	if v.MaxTokens <= 0 {
		count := tokenDigits(v.TotalTokens) + " tokens"
		if v.Estimated {
			return "Est. " + count
		}
		return count
	}
	percent := 100 * float64(v.TotalTokens) / float64(v.MaxTokens)
	if percent > 0 && percent < 0.1 {
		return "<0.1% context used"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", percent), ".0") + "% context used"
}

func (s *screen) usage() string {
	v := s.info.status
	t := tokenDigits(v.TotalTokens)
	if v.Estimated {
		t = "Estimated " + t
	}
	if v.MaxTokens > 0 {
		t += " of " + tokenDigits(v.MaxTokens)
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
		copyText := func() {
			g.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(body))})
			s.copied = id
			s.copiedUntil = g.Now.Add(1500 * time.Millisecond)
		}
		if label == "" {
			return s.toolButton(id, "Copy", icon, copyText)(g)
		}
		return s.button(id, label, icon, false, copyText)(g)
	}
}

func (s *screen) message(g C, i int) D {
	m := s.messages[i]
	if m.groupedTool() {
		return s.toolRow(g, i)
	}
	key := strconv.Itoa(i)
	copyButton := s.copyAction("copy"+key, "", m.body)
	if m.role == "Cool-Code" {
		return pad(30, 8, func(g C) D {
			body := pad(0, 4, s.answerBody(key, &s.messages[i]))
			actions := copyButton
			// Keep the same text width when the completed reply becomes forkable.
			if m.fork != nil || s.streamRow == i+1 {
				var onFork func()
				if m.fork != nil {
					onFork = s.idle(func() {
						s.show("")
						s.start(request{action: "fork", fork: m.fork})
					})
				}
				fork := s.toolButton("fork-response-"+key, "Fork from here", icons.EditorMergeType, onFork)
				actions = row(rigid(copyButton), gap(2), rigid(fork))
				if g.Constraints.Max.X < g.Dp(410) {
					return col(rigid(body), rigid(actions))(g)
				}
			}
			return (layout.Flex{Alignment: layout.Start}).Layout(g, flex(body), gap(8), rigid(actions))
		})(g)
	}
	if m.role == "You" {
		prompt := wide(func(g C) D {
			return layout.E.Layout(g, func(g C) D {
				bubble := surface(s.hover, ink{}, 10, pad(14, 9, s.body(m.body, s.fg, false)))
				actions := copyButton
				if m.fork != nil {
					edit := s.toolButton("edit-prompt-"+key, "Edit prompt", icons.EditorModeEdit, s.idle(func() {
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
		})
		if m.unanswered {
			prompt = col(rigid(prompt), gap(5), rigid(wide(func(g C) D {
				return layout.E.Layout(g, s.caption("No reply was saved for this message.", s.muted))
			})))
		}
		return pad(24, 10, prompt)(g)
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
	head := []layout.FlexChild{flex(s.label(m.role, 14, c, true))}
	if tool {
		head = append(head, rigid(s.button("hide"+key, "Collapse", nil, false, func() { delete(s.expanded, i) })))
	}
	head = append(head, rigid(copyButton))
	return pad(30, 8, col(rigid(row(head...)), rigid(s.body(m.body, s.fg, tool))))(g)
}
