package tui

import (
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
)

type messageResults struct {
	generation int
	hits       []session.MessageHit
	partial    bool
	err        error
}

func (m *model) searchMessages(query string) (tea.Model, tea.Cmd) {
	if m.processing {
		m.appendError("Wait for the running turn to finish before switching chats.")
		return m, nil
	}
	m.closePicker()
	ctx, cancel := context.WithCancel(context.Background())
	m.picker = &selectionPicker{kind: "session", loading: true, cancel: cancel}
	gen, root := m.pickerGeneration, m.rootDir
	return m, func() tea.Msg {
		result := messageResults{generation: gen}
		result.partial, result.err = session.SearchMessages(ctx, root, query, nil, func(h session.MessageHit) { result.hits = append(result.hits, h) })
		return result
	}
}

func (m *model) receiveMessages(r messageResults) (tea.Model, tea.Cmd) {
	p := m.picker
	if p == nil || r.generation != m.pickerGeneration {
		return m, nil
	}
	if r.err != nil {
		m.closePicker()
		if !errors.Is(r.err, context.Canceled) {
			m.appendError(r.err.Error())
		}
		return m, nil
	}
	p.loading = false
	p.partial = r.partial
	p.matches = r.hits
	for _, h := range r.hits {
		date := h.Updated[:min(10, len(h.Updated))]
		p.items = append(p.items, pickerItem{label: h.Title, description: date + " · " + h.Excerpt, value: h.ID})
	}
	p.filter()
	return m, nil
}

func (m *model) revealMessage(h session.MessageHit) (tea.Model, tea.Cmd) {
	d, err := session.Resolve(m.rootDir, h.ID)
	if err != nil || d.UpdatedAt != h.Updated {
		m.appendError("Saved chat changed or disappeared. Search again.")
		return m, nil
	}
	_, cmd := m.resumeSession(h.ID)
	if m.sessionID != h.ID {
		return m, cmd
	}
	msgs, _, _, _ := m.proc.Snapshot()
	if h.Index >= len(msgs) {
		m.appendError("Saved chat changed. Search again.")
		return m, cmd
	}
	target := msgs[h.Index]
	kind := entryUser
	if target.Role == llm.RoleAssistant {
		kind = entryAssistant
	}
	// Count identical replies from the end to disambiguate repeated prompts.
	count := 0
	for _, msg := range msgs[h.Index:] {
		if msg.Role == target.Role && msg.Text == target.Text {
			count++
		}
	}
	for i := len(m.history) - 1; i >= 0; i-- {
		row := m.history[i]
		if row.kind != kind || security.Redact(row.raw) != target.Text {
			continue
		}
		count--
		if count > 0 {
			continue
		}
		offset := 0
		for j := 0; j < i; j++ {
			offset += strings.Count(m.history[j].rendered, "\n") + strings.Count(entrySeparator(m.history[j+1].kind, m.history[j].kind), "\n")
		}
		m.followOutput = false
		m.vp.SetYOffset(offset)
		return m, cmd
	}
	m.appendError("Message is no longer in this view. Search again.")
	return m, cmd
}
