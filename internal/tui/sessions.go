package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func (m *model) openSessionPicker(query string) {
	if m.processing {
		m.appendError("Wait for the running turn to finish before switching chats.")
		return
	}
	sessions := session.List(m.rootDir)
	if len(sessions) == 0 {
		m.appendSystem("No saved sessions for this directory.")
		return
	}
	m.closePicker()
	p := &selectionPicker{kind: "session", query: security.SanitizeLine(query), searching: query != ""}
	for _, s := range sessions {
		details := fmt.Sprintf("%d messages", s.MessageCount)
		if s.MessageCount == 1 {
			details = "1 message"
		}
		if types.AgentMode(s.Mode).Valid() {
			label := string(types.AgentMode(s.Mode).Workflow())
			if s.ReadOnly || types.AgentMode(s.Mode) == types.ModeAsk {
				label += " · read only"
			}
			details = label + " · " + details
		}
		if updated, err := time.Parse(time.RFC3339Nano, s.UpdatedAt); err == nil {
			details += " · " + updated.Local().Format("2006-01-02 15:04")
		}
		p.items = append(p.items, pickerItem{label: sessionPreview(s.Messages), description: details, value: s.ID})
	}
	p.filter()
	m.picker = p
}

// Read only as far as the first visible user prompt. Keep transcript bodies
// out of the picker and apply current redaction rules to older snapshots.
func sessionPreview(raw json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return "Untitled chat"
	}
	for dec.More() {
		var msg llm.Message
		if err := dec.Decode(&msg); err != nil {
			break
		}
		if msg.Role != llm.RoleUser || strings.HasPrefix(msg.Text, "[SYSTEM:") {
			continue
		}
		if text := security.SanitizeLine(security.Redact(msg.Text)); text != "" {
			return truncate(text, 160)
		}
	}
	return "Untitled chat"
}

func (m *model) renderSessionPicker() string {
	p := m.picker
	n := len(p.filtered)
	title := fmt.Sprintf("Resume a session  ·  %d saved", len(p.items))
	filter := faintStyle.Render("/ Search by prompt or ID")
	if p.searching {
		title = fmt.Sprintf("Resume a session  ·  %d of %d", n, len(p.items))
		query := ansi.TruncateLeft(p.query, ansi.StringWidth(p.query)-m.width+4, "…")
		filter = promptGlyph.Render("/ ") + query + "▏"
	}
	lines := []string{menuTitle.Render(title), filter}
	start, end := visibleWindow(n, p.selected, m.menuLimit())
	for i := start; i < end; i++ {
		item := p.items[p.filtered[i]]
		label := item.label
		if item.value == m.sessionID {
			label = "(current) " + label
		}
		// Keep the copyable short ID aligned even for wide Unicode prompts.
		short := item.value[:8]
		space := m.width - len(short) - 2 // selection marker
		label = truncate(fmt.Sprintf("%d. %s", i+1, label), space-2)
		row := label + strings.Repeat(" ", maxInt(2, space-ansi.StringWidth(label))) + short
		if i == p.selected {
			lines = append(lines, menuSel.Render("› "+row))
		} else {
			lines = append(lines, menuNorm.Render("  "+row))
		}
	}
	if n == 0 {
		lines = append(lines, "No matching chats. Try another search.")
	} else {
		item := p.items[p.filtered[p.selected]]
		lines = append(lines, subtleStyle.Render(item.description))
	}
	hint := "↑/↓ move · Enter resume · Esc back"
	if p.searching {
		hint += " · Ctrl+U clear"
	} else {
		hint += " · 1–9 quick resume"
	}
	lines = append(lines, faintStyle.Render(hint))
	for i, line := range lines {
		lines[i] = m.truncateToWidth(line)
	}
	return strings.Join(lines, "\n")
}
