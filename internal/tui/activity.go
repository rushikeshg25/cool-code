package tui

import (
	"fmt"
	"slices"
	"time"
)

type toolStartMsg struct {
	index, total int
	label        string
	started      time.Time
}

type toolFinishMsg struct {
	index  int
	failed bool
}

func (b *bridge) ToolStarted(index, total int, label string) {
	b.prog.Send(toolStartMsg{index, total, label, time.Now()})
}

func (b *bridge) ToolFinished(index int, failed bool) {
	b.prog.Send(toolFinishMsg{index, failed})
}

type toolProgress struct {
	total, finished, failed int
	running                 []toolStartMsg
}

func (p *toolProgress) finish(msg toolFinishMsg) {
	for i, run := range p.running {
		if run.index == msg.index {
			p.running = slices.Delete(p.running, i, i+1)
			p.finished++
			if msg.failed {
				p.failed++
			}
			return
		}
	}
}

func (m *model) liveToolLines() []string {
	p := m.tools
	var lines []string
	if p.total > 1 {
		title := activityStyle.Render(fmt.Sprintf("%d/%d tools finished", p.finished, p.total))
		if p.failed > 0 {
			title += errorStyle.Render(fmt.Sprintf(" · %d failed", p.failed))
		}
		lines = append(lines, m.truncateToWidth(m.sp.View()+title+faintStyle.Render("  ·  Esc cancel")))
	}
	limit := minInt(3, len(p.running))
	for _, run := range p.running[:limit] {
		prefix := toolGlyph.Render("  ├─ ")
		hint := ""
		if p.total == 1 {
			prefix = m.sp.View()
			hint = faintStyle.Render("  ·  Esc cancel")
		}
		elapsed := fmt.Sprintf("%ds  ", int(time.Since(run.started).Seconds()))
		lines = append(lines, m.truncateToWidth(prefix+subtleStyle.Render(elapsed)+activityStyle.Render(run.label)+hint))
	}
	if extra := len(p.running) - limit; extra > 0 {
		lines = append(lines, m.truncateToWidth(faintStyle.Render(fmt.Sprintf("  └─ %d more running", extra))))
	}
	return lines
}
