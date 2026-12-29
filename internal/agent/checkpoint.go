package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Keep one undo delta, never a chain of full sessions. The ordinal belongs to
// the original conversation, so references survive repeated compactions.
type sourceQuote struct {
	Entry int    `json:"entry"`
	Text  string `json:"text"`
}
type undoPoint struct {
	Prefix  []llm.Message `json:"prefix"`
	Prior   string        `json:"prior"`
	Sources int           `json:"sources"`
}
type historyRecord struct {
	Offset  int           `json:"offset"`
	Sources []sourceQuote `json:"sources,omitempty"`
	Undo    *undoPoint    `json:"undo,omitempty"`
}

func (h historyRecord) evidence() string {
	var b strings.Builder
	for _, q := range h.Sources {
		fmt.Fprintf(&b, "[%d] %q\n", q.Entry, q.Text)
	}
	return b.String()
}

func (input *summaryInput) checkpoint() (historyRecord, error) {
	h := input.record
	h.Sources = append([]sourceQuote(nil), h.Sources...)
	h.Undo = &undoPoint{Prefix: input.prefix, Prior: input.prior, Sources: len(h.Sources)}
	for i, m := range input.prefix {
		var quote string
		switch {
		case m.Role == llm.RoleUser:
			quote = m.Text
		case m.Role == llm.RoleTool && (strings.HasPrefix(m.Text, "User declined") || strings.HasPrefix(m.Text, "User denied")):
			quote = "Prior refusal for " + m.ToolName + " (" + m.ToolCallID + "): " + m.Text
		default:
			continue
		}
		if n := len(h.Sources); n == 0 || h.Sources[n-1].Text != quote {
			h.Sources = append(h.Sources, sourceQuote{Entry: h.Offset + i + 1, Text: quote})
		}
	}
	h.Offset += len(input.prefix)
	if len(h.evidence()) > 48000 {
		return historyRecord{}, fmt.Errorf("exact instruction history has reached its limit. Fork or start a new session")
	}
	raw, err := json.Marshal(h)
	if err != nil || len(raw) > 8<<20 {
		return historyRecord{}, fmt.Errorf("a safe undo snapshot would exceed 8 MiB or contain unfinished tool arguments")
	}
	return h, nil
}

func (p *Processor) SavedConversation() ([]llm.Message, string, []string, json.RawMessage, error) {
	c := p.ctxMgr
	c.mu.Lock()
	msgs, summary, pins, h := append([]llm.Message(nil), c.messages...), c.summary, append([]string(nil), c.pinned...), c.history
	c.mu.Unlock()
	data, err := json.Marshal(h)
	return msgs, summary, pins, data, err
}

func (p *Processor) RestoreConversation(messages []llm.Message, summary string, pinned []string, mode types.AgentMode, data json.RawMessage) error {
	if len(data) == 0 {
		p.Restore(messages, summary, pinned, mode)
		return nil
	}
	var h historyRecord
	if json.Unmarshal(data, &h) != nil || h.Offset < 0 || len(h.evidence()) > 48000 {
		return fmt.Errorf("invalid saved instruction history")
	}
	for i := range h.Sources {
		h.Sources[i].Text = security.Redact(h.Sources[i].Text)
	}
	if u := h.Undo; u != nil {
		if u.Sources < 0 || u.Sources > len(h.Sources) || len(u.Prefix) > h.Offset {
			return fmt.Errorf("invalid saved undo boundary")
		}
		u.Prior = security.Redact(u.Prior)
		for i, m := range u.Prefix {
			u.Prefix[i] = redactMessage(m)
		}
	}
	p.Restore(messages, summary, pinned, mode)
	c := p.ctxMgr
	c.mu.Lock()
	c.history = h
	c.historyEpoch++
	c.mu.Unlock()
	return nil
}

// Undo only changes conversation data. Never restore permissions or execute a tool.
func (p *Processor) UndoCompaction(forget bool) string {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	h := &c.history
	u := h.Undo
	if u == nil {
		return "No previous compaction to undo."
	}
	h.Undo = nil
	c.draft = nil
	c.historyEpoch++
	if forget {
		return "Deleted the previous compaction snapshot."
	}
	c.messages = append(append([]llm.Message(nil), u.Prefix...), c.messages...)
	c.summary = u.Prior
	h.Offset -= len(u.Prefix)
	h.Sources = h.Sources[:u.Sources]
	return fmt.Sprintf("Restored %d messages. Later turns and files are unchanged.", len(u.Prefix))
}

func (p *Processor) CompactPreview() string {
	in := p.ctxMgr.summaryInput()
	if len(in.prefix) == 0 {
		return "Nothing to compact yet. A complete recent turn must remain."
	}
	text := in.transcript(p.summaryBudget(in))
	h, err := in.checkpoint()
	if err != nil {
		return err.Error()
	}
	if text == "" {
		return "Oldest turn exceeds the summary budget."
	}
	return fmt.Sprintf("Preview · summarize %d messages (~%d tokens), keep %d. One undo point will replace the previous one.\nExact source history, in order\n%s", len(in.prefix), estimateTokens(text), in.count-len(in.prefix), h.evidence())
}
