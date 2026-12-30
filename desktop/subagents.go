package main

import (
	"fmt"
	"strings"

	"gioui.org/layout"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) explorerSummary() string {
	if s.agents != "" {
		return "Running · " + strings.SplitN(s.agents, "\n", 2)[0]
	}
	if s.exploreRule == "deny" {
		return "Blocked by this thread’s permissions"
	}
	return "Investigate a task and read reports"
}

func (s *screen) startExplore() {
	if s.busy() || s.pending != nil {
		return
	}
	task := strings.TrimSpace(s.exploreTask.Text())
	if task == "" {
		s.pageError = "Enter a task to investigate."
		s.focus = &s.exploreTask
		return
	}
	if !s.connected {
		s.pageError = "Connect a provider to start a subagent."
		return
	}
	if s.exploreRule == "deny" {
		s.pageError = "Subagents are blocked in Permissions."
		return
	}
	s.startForm(request{action: "explore", value: task})
}

func (s *screen) subagentView(g C, parent string) D {
	var rows []W
	if s.agents != "" {
		rows = append(rows, s.section("In progress"))
		for i, line := range strings.Split(s.agents, "\n") {
			if line != "" {
				detail := s.caption(line, s.accentText)
				if stop := s.childStops[i]; stop != nil {
					detail = row(flex(detail), rigid(s.button(fmt.Sprintf("stop-subagent-%d", i), "Stop", nil, false, stop)))
				}
				rows = append(rows, pad(9, 4, detail))
			}
		}
	}
	var reports []entry
	for i := len(s.reports) - 1; i >= 0; i-- {
		reports = append(reports, s.reports[i])
	}
	for i := len(s.messages) - 1; i >= 0; i-- {
		m := s.messages[i]
		if m.role != "Tool · spawn_agent" {
			continue
		}
		title, text, ok := strings.Cut(m.body, "\n")
		if !ok {
			title, text = "Thread task", m.body
		}
		reports = append(reports, entry{title, text, m.failed})
	}
	if len(reports) == 0 && s.agents == "" {
		rows = append(rows, s.section("Read-only exploration"), pad(9, 2, s.caption("Ask a focused question about this project. Subagents can inspect files and search. They cannot edit, run commands, open the browser or delegate.", s.muted)))
	} else if len(reports) > 0 {
		rows = append(rows, s.section(fmt.Sprintf("Reports  ·  %d", len(reports))))
		for _, r := range reports {
			state, c := "Completed", s.muted
			if r.failed {
				state, c = "Failed", s.warn
				if strings.HasPrefix(r.body, "[subagent cancelled]") || strings.HasPrefix(r.body, "Subagent stopped.") {
					state = "Stopped"
				}
			}
			rows = append(rows, pad(9, 6, col(rigid(s.label(state, 12, c, true)), gap(4), rigid(s.caption(r.role, s.fg)), gap(6), rigid(s.body(r.body, s.muted, false)))))
		}
	}
	title := []layout.FlexChild{rigid(s.button("back", parent, icons.NavigationArrowBack, false, s.back)), gap(8), flex(s.label("Subagents", 17, s.fg, true))}
	if s.busy() {
		title = append(title, rigid(s.button("stop-explore", "Stop turn", icons.AVStop, false, s.stop)))
	}
	parts := []layout.FlexChild{rigid(row(title...)), gap(8)}
	switch {
	case s.exploreRule == "deny":
		parts = append(parts, rigid(s.caption("Blocked by this thread’s spawn_agent rule.", s.warn)))
	case !s.connected:
		parts = append(parts, rigid(s.button("explore-connect", "Connect a provider", icons.ActionSettingsEthernet, false, s.idle(func() { s.openPanel("Connection") }))))
	case !s.busy():
		parts = append(parts, rigid(row(flex(s.formEdit(&s.exploreTask, "What should I investigate?")), gap(6), rigid(s.primary("start-explore", "Run", nil, s.startExplore)))))
	}
	if s.pageError != "" {
		parts = append(parts, gap(5), rigid(s.caption(short(s.pageError, 130), s.warn)))
	}
	parts = append(parts, gap(6), flex(s.list(&s.panelList, len(rows), func(g C, i int) D { return rows[i](g) })))
	return pad(14, 9, col(parts...))(g)
}
