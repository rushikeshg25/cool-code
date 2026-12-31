package main

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type budgetView struct {
	agent.RequestBudget
	pins []string
}

func (s *screen) loadBudget(unpin string) func() {
	return s.idle(func() {
		s.pageError = ""
		s.start(request{action: "budget", value: unpin})
	})
}

func (s *screen) budgetRows() []W {
	b := s.budget
	if b == nil {
		return []W{s.option("activity-context", "Pinned files and budget", "", icons.ActionSubject, false, s.loadBudget(""))}
	}
	rows := []W{row(flex(s.section("Next input · estimated tokens")),
		rigid(s.toolButton("budget-refresh", "Recalculate", icons.NavigationRefresh, s.loadBudget(""))),
		rigid(s.toolButton("budget-hide", "Collapse", icons.NavigationExpandLess, func() { s.budget = nil })))}
	add := func(label string, n int) {
		rows = append(rows, pad(9, 4, row(flex(s.label(label, 13, s.muted, false)), gap(8), rigid(s.label(tokenDigits(n), 13, s.fg, false)))))
	}
	add("System and pinned files", b.System)
	add(fmt.Sprintf("Tools (%d)", b.ToolCount), b.Tools)
	add("History and overhead", max(0, b.Input-b.System-b.Tools))
	rows = append(rows, pad(9, 5, s.lineRule))
	add("Total before draft", b.Input)
	if b.AfterTrim < b.Input {
		add("After trimming older reads", b.AfterTrim)
	}
	add("Input budget", b.InputLimit)
	add("Reply reserve", b.OutputReserve)
	if b.AfterTrim > b.InputLimit {
		rows = append(rows, pad(9, 4, s.caption("Over budget. Unpin files or preview compaction.", s.warn)))
	}
	rows = append(rows, s.section("Pinned files"))
	if len(b.pins) == 0 {
		rows = append(rows, pad(9, 4, s.caption("No pinned files.", s.muted)))
	}
	for i, path := range b.pins {
		label := path
		if rel, err := filepath.Rel(s.root, path); err == nil && filepath.IsLocal(rel) {
			label = rel
		}
		rows = append(rows, pad(9, 2, row(flex(s.label(clean(label), 13, s.fg, false)), gap(6), rigid(s.button("unpin-"+strconv.Itoa(i), "Unpin", nil, false, s.loadBudget(path))))))
	}
	return rows
}
