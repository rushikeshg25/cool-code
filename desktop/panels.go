package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) promptView(g C) D {
	p := s.pending
	heading := "Approval required"
	if p.question {
		heading = "The agent has a question"
	}
	compact := g.Constraints.Max.X < g.Dp(540) || g.Constraints.Max.Y < g.Dp(340)
	text := p.title
	if compact {
		text = s.root + "\n" + text
	}
	if p.detail != "" {
		text += "\n\n" + p.detail
	}
	lines := strings.Split(text, "\n")
	list := s.list(&s.panelList, len(lines)+len(p.choices), func(g C, i int) D {
		if i < len(lines) {
			return s.codeLine(lines[i])(g)
		}
		answer := p.choices[i-len(lines)]
		return pad(0, 4, wide(s.click(fmt.Sprintf("option%p-%d", p, i), func() { s.respond(decision{allow: true, answer: answer}) }, func(bg, fg ink) W {
			return surface(bg, s.border, 8, pad(12, 9, s.body(answer, s.fg, false)))
		}, false)))(g)
	})
	stop := "Stop"
	if compact {
		stop = ""
	}
	buttons := []layout.FlexChild{rigid(s.button("cancelturn", stop, icons.AVStop, false, s.stop)), space()}
	var answer W = func(C) D { return D{} }
	id := fmt.Sprintf("%p", p)
	if p.question {
		answer = pad(0, 8, s.edit(&s.answer, "Or type your own answer"))
		buttons = append(buttons, rigid(s.button("dismiss"+id, "Dismiss", nil, false, func() { s.respond(decision{}) })), gap(8),
			rigid(s.primary("answer"+id, "Reply", icons.ContentSend, func() {
				if text := strings.TrimSpace(s.answer.Text()); text != "" {
					s.respond(decision{allow: true, answer: text})
				}
			})))
	} else {
		buttons = append(buttons, rigid(s.button("deny"+id, "Deny", nil, false, func() { s.respond(decision{}) })), gap(8))
		if p.test {
			remember := s.button("remember"+id, "Allow this test in this chat", nil, true, func() { s.respond(decision{allow: true, remember: true}) })
			if compact {
				answer = pad(0, 2, func(g C) D { return layout.E.Layout(g, remember) })
			} else {
				buttons = append(buttons, rigid(remember), gap(8))
			}
		}
		buttons = append(buttons, rigid(s.primary("allow"+id, "Allow once", icons.ActionDone, func() { s.respond(decision{allow: true}) })))
	}
	if compact {
		return pad(12, 6, col(rigid(s.label(heading, 16, s.fg, true)), gap(5),
			flex(surface(s.card, s.border, 8, pad(8, 5, list))), gap(4), rigid(answer), rigid(row(buttons...))))(g)
	}
	return pad(22, 18, col(rigid(s.label(heading, 21, s.fg, true)), gap(7), rigid(s.body(s.root, s.muted, false)), gap(14),
		flex(surface(s.card, s.border, 10, pad(14, 12, list))), rigid(answer), gap(14), rigid(row(buttons...))))(g)
}

func (s *screen) panelView(g C) D {
	var rows []W
	var top, footer, list W
	title := s.panel
	parent := s.parentPanel()
	if parent == "" {
		parent = "Chat"
	}
	var trailing W
	add := func(w W) { rows = append(rows, w) }
	note := func(text string) { add(pad(9, 4, s.caption(text, s.muted))) }
	var choices []string
	active, first := 0, 0
	choice := func(name, value, description, action string, selected bool) {
		id := "pick" + action + value
		if len(choices) == 0 {
			first = len(rows)
		}
		if selected {
			active = len(choices)
		}
		choices = append(choices, id)
		add(s.option(id, name, description, nil, selected, s.idle(func() { s.startForm(request{action: action, value: value}) })))
	}
	switch s.panel {
	case "Settings":
		rows = s.settingsRows()
	case "Connection":
		title = "Provider and model"
		if len(s.catalog.Models) > 0 {
			parent = "Back"
			title = providerLabel(s.selectedProvider) + " models"
			top = s.edit(&s.pageSearch, "Filter models")
			list = s.modelList()
		} else {
			rows, footer = s.connectionRows(g)
		}
	case "Mode":
		for _, opt := range []struct{ value, label, detail string }{
			{"agent", "Agent", "Ask questions, investigate or request changes within your permissions."},
			{"plan", "Plan", "Investigate and propose steps for review. No edits or commands."},
		} {
			choice(opt.label, opt.value, opt.detail, "mode", s.statusMode() == opt.value)
		}
		if s.info.status.ReadOnly {
			note("Read only is on in Permissions. Switching modes keeps it on.")
		}
		note("Changing mode clears test approvals and automatic checks for this thread.")
	case "Effort":
		title = "Reasoning effort"
		if !supportsEffort(s.provider) {
			note(providerLabel(s.provider) + " manages reasoning effort. This connection only supports the default.")
		}
		for _, level := range []string{"default", "minimal", "low", "medium", "high", "xhigh"} {
			if level != "default" && !supportsEffort(s.provider) {
				continue
			}
			label := strings.ToUpper(level[:1]) + level[1:]
			if level == "xhigh" {
				label = "Extra high"
			}
			choice(label, level, "", "effort", level == s.effort || level == "default" && s.effort == "")
		}
		if supportsEffort(s.provider) {
			note("The selected model determines which levels are available. Higher effort may take longer.")
		}
	case "Open project":
		add(s.section("Project directory"))
		add(s.formEdit(&s.path, "Enter a folder path"))
		note("Open a trusted folder in a separate window. Relative paths start in " + s.root + ".")
		footer = row(space(), rigid(s.primary("open-project", "Open window", icons.FileFolderOpen, s.idle(s.openProject))))
	case "Permissions":
		add(s.section("This thread"))
		toggle, label := "read-only on", "Read only  ·  Off"
		if s.info.status.ReadOnly {
			toggle, label = "read-only off", "Read only  ·  On"
		}
		add(s.option("read-only", label, "Block edits, commands and browser actions in both modes.", icons.ActionLock, s.info.status.ReadOnly, s.permissionAction(toggle)))
		if s.statusMode() == "plan" {
			note("Plan always blocks edits and commands.")
		}
		note("Agent defaults · " + s.policy() + ". Changes to access clear test approvals and automatic checks.")
		if s.rulesText != "" {
			add(pad(9, 3, s.caption(s.rulesText, s.fg)))
		}
		add(s.option("rules", "Show rules and test approvals", fmt.Sprintf("Test approvals in this thread  ·  %d", s.testGrants), icons.ActionVerifiedUser, false, s.permissionAction("")))
		clear := s.permissionAction("clear-tests")
		if s.testGrants == 0 {
			clear = nil
		}
		add(s.option("clear-tests", "Clear test approvals", "", icons.ActionRestore, false, clear))
		add(s.section("Tool name"))
		add(s.formEdit(&s.pageSearch, "For example, edit_file"))
		add(row(rigid(s.button("rule-ask", "Ask first", nil, false, s.permissionAction("ask"))),
			rigid(s.button("rule-deny", "Deny", nil, false, s.permissionAction("deny"))),
			rigid(s.button("rule-reset", "Reset", nil, false, s.permissionAction("reset")))))
		note("Reset restores the default rule for this tool.")
	case "Browser":
		return s.browserView(g, parent)
	case "Subagents":
		return s.subagentView(g, parent)
	case "Activity":
		add(s.option("activity-Subagents", "Subagents", s.explorerSummary(), icons.SocialPeopleOutline, false, func() { s.openPanel("Subagents") }))
		add(s.option("activity-Browser", "Browser", s.browserSummary(), icons.ActionLanguage, false, func() { s.openPanel("Browser") }))
		add(s.section("Context"))
		note(s.usage())
		if s.busy() {
			note(s.status)
		}
		if s.agents != "" {
			note(s.agents)
		}
		if s.tasks != "" {
			note(s.tasks)
		}
		for _, item := range []struct{ label, action, arg string }{
			{"Pinned files and budget", "context", ""}, {"Available tools", "tools", ""}, {"Verification settings", "checks", ""},
			{"Edit checkpoint", "checkpoint", ""}, {"Preview compaction", "compact", "preview"},
		} {
			add(s.option("activity-"+item.action, item.label, "", icons.ActionSubject, false, s.action(item.action, item.arg)))
		}
		add(s.section("Tool results"))
		empty := true
		for _, m := range s.messages {
			if strings.HasPrefix(m.role, "Tool ·") {
				empty = false
				c := s.muted
				if m.failed {
					c = s.warn
				}
				add(pad(8, 4, s.body(m.role+"\n"+m.body, c, true)))
			}
		}
		if empty {
			note("No tool results in the loaded messages.")
		}
	case "Keyboard shortcuts":
		for _, pair := range shortcutGuide() {
			action, keys := s.label(pair[0], 13, s.fg, false), s.label(pair[1], 13, s.muted, false)
			if g.Constraints.Max.X < g.Dp(420) {
				add(pad(4, 2, col(rigid(action), gap(2), rigid(keys))))
			} else {
				add(pad(5, 3, row(flex(action), gap(8), rigid(keys))))
			}
		}
	case "Commands":
		top = s.edit(&s.pageSearch, "Find a command")
		for i, item := range s.commands() {
			add(s.option("pick"+item.command, strings.TrimSpace(item.command), item.detail, nil, i == s.pageIndex, s.idle(func() { s.stageCommand(item.command) })))
		}
		if len(rows) == 0 {
			note("No matching commands.")
		}
		footer = s.caption("Use ↑ and ↓ to choose, then Enter to prepare a command.", s.muted)
	case "Run command":
		add(s.section("Command"))
		add(pad(9, 1, s.body(s.commandPrefix, s.fg, true)))
		add(s.edit(&s.pageSearch, "Arguments, if needed"))
		note("Your message draft will stay in the composer.")
		footer = row(space(), rigid(s.primary("run-command", "Run command", nil, s.idle(s.runStaged))))
	case "Changes", "Git status":
		staged := s.inspectArg == "staged"
		title = "Changes"
		top = row(
			rigid(s.button("gitWorking", "Working", nil, s.panel == "Changes" && !staged, s.action("git_diff", ""))),
			rigid(s.button("gitStaged", "Staged", nil, s.panel == "Changes" && staged, s.action("git_diff", "staged"))),
			rigid(s.button("gitStatus", "Status", nil, s.panel == "Git status", s.action("git_status", ""))))
		if s.panel == "Changes" {
			target := "working"
			if staged {
				target = "staged"
			}
			trailing = s.button("review", "Review", nil, true, s.action("review", target))
		}
	case "File preview":
		parent = "Files"
		title = filepath.Base(s.inspectArg)
		top = s.caption(s.previewPath(), s.muted)
	case "Files":
		trailing = s.button("find-files", "Find", icons.ActionSearch, false, s.openFind)
	}
	if len(choices) > 0 {
		s.focusPicker(g, choices, active, first)
	}
	if list == nil {
		if len(rows) > 0 {
			list = s.list(&s.panelList, len(rows), func(g C, i int) D { return pad(2, 3, rows[i])(g) })
		} else {
			list = s.list(&s.panelList, len(s.lines), func(g C, i int) D {
				line := s.lines[i]
				if s.find.selected(i) {
					return wide(surface(s.tint, s.border, 4, func(g C) D { return s.inspectorLine(g, i, line) }))(g)
				}
				return s.inspectorLine(g, i, line)
			})
		}
	}
	head := []layout.FlexChild{rigid(s.button("back", parent, icons.NavigationArrowBack, false, s.back)), gap(8), flex(s.label(title, 17, s.fg, true))}
	if trailing != nil {
		head = append(head, rigid(trailing))
	}
	inset, spacing := unit.Dp(12), unit.Dp(10)
	if g.Constraints.Max.Y < g.Dp(330) {
		inset, spacing = 5, 4
	}
	parts := []layout.FlexChild{rigid(row(head...)), gap(spacing)}
	if top != nil {
		parts = append(parts, rigid(top), gap(8))
	}
	parts = append(parts, flex(list))
	if s.pageError != "" {
		problem := material.Label(s.theme, 13, s.pageError)
		problem.Color = s.warn
		problem.LineHeight = 18
		problem.MaxLines = max(2, g.Constraints.Max.Y/g.Dp(90))
		parts = append(parts, gap(5), rigid(problem.Layout))
	}
	if footer != nil {
		parts = append(parts, gap(8), rigid(footer))
	}
	content := pad(16, inset, col(parts...))
	switch s.panel {
	case "Files", "File preview", "Changes", "Git status", "Activity":
		return content(g)
	}
	return layout.N.Layout(g, width(680, content))
}

func (s *screen) previewPath() string {
	if rel, err := filepath.Rel(s.root, s.inspectArg); err == nil {
		return rel
	}
	return s.inspectArg
}

func (s *screen) inspectorText(line string) string {
	if s.panel == "Files" && filepath.IsAbs(line) {
		if rel, err := filepath.Rel(s.root, line); err == nil {
			return rel
		}
	}
	return line
}
func (s *screen) inspectorLine(g C, i int, line string) D {
	if s.panel == "Files" && filepath.IsAbs(line) {
		return wide(s.button("file"+strconv.Itoa(i), s.inspectorText(line), icons.ActionCode, false, s.action("read_file", line)))(g)
	}
	if s.panel == "Changes" {
		return s.codeLine(line)(g)
	}
	return s.body(line, s.fg, true)(g)
}

func (s *screen) codeLine(line string) W {
	c, bg := s.fg, ink{}
	switch {
	case strings.HasPrefix(line, "+++ "), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "@@"):
		c = s.muted
	case strings.HasPrefix(line, "+"):
		c, bg = rgb(0x97d4ad), rgb(0x203329)
		if s.light {
			c, bg = rgb(0x266c46), rgb(0xe6f4ea)
		}
	case strings.HasPrefix(line, "-"):
		c, bg = s.warn, rgb(0x392625)
		if s.light {
			bg = rgb(0xffeeeb)
		}
	}
	if line == "" {
		line = " "
	}
	return wide(surface(bg, ink{}, 0, pad(5, 1, s.body(line, c, true))))
}
