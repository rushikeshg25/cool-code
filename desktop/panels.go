package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/rushikeshg25/cool-code/internal/security"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Keep the escaped command and directory from the gate intact. Only fold
// metadata we can identify exactly. Other tools and questions pass through.
func (p *prompt) presentation(root string) (heading, project, text string) {
	heading, project, text = "Approval required", strconv.Quote(security.Redact(root)), p.title
	commandText := func(body string) string {
		command, rest, _ := strings.Cut(body, "\n")
		dir, notes, _ := strings.Cut(rest, "\n")
		if dir != "Directory: "+project {
			return body
		}
		if notes == "" {
			return command
		}
		return command + "\n" + notes
	}
	const testPrefix = "project code execution (run_tests): "
	const shellPrefix = "shell command: "
	scope := "\nOne action · shell_command · " + project
	switch {
	case p.question:
		heading = "Question"
	case p.test && strings.HasPrefix(text, testPrefix):
		heading, text = "Run tests?", commandText(strings.TrimPrefix(text, testPrefix))
	case strings.HasPrefix(text, shellPrefix) && strings.HasSuffix(text, scope):
		heading = "Run shell command?"
		text = commandText(strings.TrimSuffix(strings.TrimPrefix(text, shellPrefix), scope))
	case text == "Apply this edit once? "+project:
		heading, text = "Apply this edit once?", ""
	}
	if p.detail != "" {
		if text != "" {
			text += "\n\n"
		}
		text += p.detail
	}
	return
}

func (s *screen) promptView(g C) D {
	p := s.pending
	heading, project, text := p.presentation(s.root)
	compact := g.Constraints.Max.X < g.Dp(540) || g.Constraints.Max.Y < g.Dp(340)
	lines := strings.Split(text, "\n")
	list := s.list(&s.panelList, 1+len(lines)+len(p.choices), func(g C, i int) D {
		if i == 0 {
			return pad(5, 4, s.caption("Project · "+project, s.muted))(g)
		}
		i--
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
	// Short prompts hug their content. Long diffs scroll between the title
	// and fixed action row, even when the window is narrow or zoomed.
	var margin, spacing, inset unit.Dp = 22, 14, 12
	var size unit.Sp = 20
	if compact {
		margin, spacing, inset, size = 10, 6, 5, 16
	}
	content := surface(s.card, s.border, 10, pad(inset, inset, list))
	return center(width(760, pad(margin, spacing, col(
		rigid(s.label(heading, size, s.fg, true)), gap(spacing),
		flex(func(g C) D {
			g.Constraints.Min.Y = 0
			return content(g)
		}),
		rigid(answer), gap(spacing), rigid(row(buttons...)),
	))))(g)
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
	switch s.panel {
	case "Projects":
		rows = s.projectRows()
	case "Chat":
		rows = s.chatRows()
	case "Settings":
		rows = s.settingsRows()
	case "Connection":
		title = "Providers"
		rows, footer = s.connectionRows(g)
	case "Permissions":
		add(s.section("Default for this thread"))
		add(pad(9, 2, s.label(s.policy(), 16, s.fg, true)))
		if s.rulesText != "" && s.current.value == "" {
			add(pad(9, 3, s.caption(s.rulesText, s.fg)))
			add(s.button("rules", "Hide rule details", icons.NavigationExpandLess, false, func() { s.rulesText = "" }))
		} else {
			add(s.option("rules", "View rules and test approvals", "", icons.ActionVerifiedUser, false, s.permissionAction("")))
		}
		if s.testGrants > 0 {
			add(s.option("clear-tests", fmt.Sprintf("Clear test approvals (%d)", s.testGrants), "", icons.ActionRestore, false, s.permissionAction("clear-tests")))
		}
		add(s.section("Tool permissions"))
		add(pad(9, 0, s.ruleEditor))
		note("Select a tool, then choose a rule. Changes clear test approvals and automatic checks.")
		if q := strings.ToLower(strings.TrimSpace(s.pageSearch.Text())); q == "read_file" || q == "open_file_at" {
			note("read_file and open_file_at share the stricter rule. Reset both names to restore the default.")
		}
		rows = append(rows, s.toolRuleRows()...)
	case "Activity":
		add(s.option("activity-Browser", "Browser", s.browserSummary(), icons.ActionLanguage, false, func() { s.openPanel("Browser") }))
		rows = append(rows, s.jobRows(g)...)
		add(s.section("Context"))
		note(s.usage())
		if s.busy() {
			note(s.status)
		}
		if s.tasks != "" {
			note(s.tasks)
		}
		rows = append(rows, s.budgetRows()...)
		for _, item := range []struct{ label, action, arg string }{
			{"Available tools", "tools", ""}, {"Verification settings", "checks", ""},
			{"Edit checkpoint", "checkpoint", ""}, {"Preview compaction", "compact", "preview"},
		} {
			add(s.option("activity-"+item.action, item.label, "", icons.ActionSubject, false, s.action(item.action, item.arg)))
		}
		add(s.section("Tool results"))
		empty := true
		for i := range s.messages {
			if strings.HasPrefix(s.messages[i].role, toolPrefix) {
				empty = false
				add(pad(8, 1, s.toolLine(i, true)))
			}
		}
		if empty {
			note("No tool results here yet.")
		}
	case "Keyboard shortcuts":
		rows, top = s.bindingRows()
	case "Search project":
		top = row(flex(s.edit(&s.pageSearch, "Search in project files")), gap(8), rigid(s.button("search-project", "Search", icons.ActionSearch, false, s.idle(s.searchProject))))
		rows = s.projectResultRows()
		for _, line := range s.lines {
			note(line)
		}
	case "Run command":
		add(s.section("Command"))
		add(pad(9, 1, s.body(s.commandPrefix, s.fg, true)))
		add(s.edit(&s.pageSearch, "Arguments, if needed"))
		note("Your message draft will stay in the composer.")
		footer = row(space(), rigid(s.primary("run-command", "Run command", nil, s.idle(s.runStaged))))
	case commentsPanel:
		rows = s.commentRows()
		footer = s.caption("Included with your next message. Nothing is posted to GitHub.", s.muted)
	case notePanel:
		parent = "Changes"
		c := &s.comments
		if c.replace > 0 {
			title = "Edit comment"
		}
		if a, err := s.commentDraft(); err == nil {
			note(a.label())
			add(pad(9, 4, s.body(a.excerpt, s.muted, true)))
		} else {
			note(err.Error())
		}
		add(row(rigid(s.label("Through line", 13, s.muted, false)), gap(8), flex(s.edit(&c.lastLine, "End line"))))
		add(s.edit(&c.note, "Leave a note for the agent…"))
		footer = row(space(), rigid(s.button("cancel-note", "Cancel", nil, false, s.leaveNote)), gap(5), rigid(s.primary("save-note", "Save comment", nil, s.saveComment)))
	case "Changes", "Git status":
		staged := s.inspectArg == "staged"
		title = "Changes"
		top = row(
			rigid(s.button("gitWorking", "Working", nil, s.panel == "Changes" && !staged, s.action("git_diff", ""))),
			rigid(s.button("gitStaged", "Staged", nil, s.panel == "Changes" && staged, s.action("git_diff", "staged"))),
			rigid(s.button("gitStatus", "Status", nil, s.panel == "Git status", s.action("git_status", ""))))
		if s.panel == "Changes" {
			footer = s.commentFooter()
			c := &s.comments
			if len(c.nav.hunks) > 0 && !s.find.open && !c.selecting {
				top = col(rigid(top), rigid(s.changeBar))
				if c.nav.choosing {
					list = s.changeFiles
					footer = nil
				}
			}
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
		footer = s.attachLines(s.inspectArg)
	case "Files":
		trailing = s.button("find-files", "Find", icons.ActionSearch, false, s.openFind)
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
	var parts []layout.FlexChild
	if !s.inSettings() {
		parts = append(parts, rigid(row(head...)), gap(spacing))
	}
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
	return layout.N.Layout(g, width(910, content))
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
	if s.panel == "File preview" {
		return s.sourceRow(g, i+1, line)
	}
	if s.panel == "Changes" {
		return s.diffLine(g, i, line)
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
