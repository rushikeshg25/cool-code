package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
)

// Keep one undo delta, never a chain of full sessions. The ordinal belongs to
// the original conversation, so references survive repeated compactions.
type sourceQuote struct {
	Entry   int    `json:"entry"`
	Text    string `json:"text"`
	Outcome bool   `json:"outcome,omitempty"`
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

// Extract only the harness envelope. A file containing JSON, a model claim,
// or a line from stdout cannot establish that a command actually ran.
func executionOutcome(m llm.Message, calls map[string]string) string {
	if m.ToolCallID == "" || calls[m.ToolCallID] != m.ToolName {
		return ""
	}
	switch m.ToolName {
	case "shell_command", "run_tests", "lint_fix":
	default:
		return ""
	}
	var result struct {
		Exit      *int  `json:"exit_code"`
		Success   *bool `json:"success"`
		Cancelled bool  `json:"cancelled"`
		TimedOut  bool  `json:"timed_out"`
	}
	if json.Unmarshal([]byte(m.Text), &result) != nil || result.Exit == nil || result.Success == nil {
		return ""
	}
	status := "failed"
	switch {
	case result.Cancelled:
		status = "cancelled"
	case result.TimedOut:
		status = "timed out"
	case *result.Success && *result.Exit == 0 && !m.Failed:
		status = "succeeded"
	}
	return fmt.Sprintf("%s %s (exit code %d)", m.ToolName, status, *result.Exit)
}

// Keep the latest outcomes visible even when the prose omits a failure.
// The exact history alongside the summary retains the earlier entries.
func (h historyRecord) outcomeSummary() string {
	var lines []string
	for i := len(h.Sources) - 1; i >= 0 && len(lines) < 6; i-- {
		q := h.Sources[i]
		if q.Outcome {
			lines = append(lines, fmt.Sprintf("[%d] %s", q.Entry, q.Text))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\nRecorded command results (newest first)\n" + strings.Join(lines, "\n")
}

func (input *summaryInput) checkpoint() (historyRecord, error) {
	h := input.record
	h.Sources = append([]sourceQuote(nil), h.Sources...)
	h.Undo = &undoPoint{Prefix: input.prefix, Prior: input.prior, Sources: len(h.Sources)}
	calls := make(map[string]string)
	for i, m := range input.prefix {
		var quote string
		outcome := false
		switch {
		case m.Role == llm.RoleAssistant:
			clear(calls)
			for _, call := range m.ToolCalls {
				calls[call.ID] = call.Name
			}
			continue
		case m.Role == llm.RoleUser:
			clear(calls)
			quote = m.Text
		case m.Role == llm.RoleTool && (strings.HasPrefix(m.Text, "User declined") || strings.HasPrefix(m.Text, "User denied")):
			quote = "Prior refusal for " + m.ToolName + " (" + m.ToolCallID + "): " + m.Text
		case m.Role == llm.RoleTool:
			quote = executionOutcome(m, calls)
			if quote == "" {
				continue
			}
			outcome = true
		default:
			continue
		}
		if n := len(h.Sources); outcome || n == 0 || h.Sources[n-1].Outcome || h.Sources[n-1].Text != quote {
			h.Sources = append(h.Sources, sourceQuote{Entry: h.Offset + i + 1, Text: quote, Outcome: outcome})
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
	return p.SavedConversationAt(nil)
}

// SavedConversationAt keeps the current project settings and limits the
// conversation and compaction evidence to the chosen reply. Nil saves it all.
func (p *Processor) SavedConversationAt(point *ForkPoint) ([]llm.Message, string, []string, json.RawMessage, error) {
	c := p.ctxMgr
	if point != nil && point.owner != c {
		return nil, "", nil, nil, fmt.Errorf("this reply belongs to another thread")
	}
	c.mu.Lock()
	source, summary, h := c.messages, c.summary, c.history
	if point != nil {
		source, summary, h = point.prefix, point.summary, point.history
	}
	pins := append([]string(nil), c.pinned...)
	c.mu.Unlock()
	msgs := append([]llm.Message(nil), source...)
	if point != nil {
		if point.reviewPrompt != "" {
			msgs = append(msgs, llm.Message{Role: llm.RoleUser, Text: point.reviewPrompt}, llm.Message{Role: llm.RoleAssistant, Text: point.reviewReply})
		} else if !point.beforePrompt {
			// An assistant can introduce a tool in the same message. Its calls
			// and results are beyond this boundary. Never leave a dangling call.
			msgs[len(msgs)-1].ToolCalls = nil
		}
	}
	data, err := json.Marshal(h)
	return msgs, summary, pins, data, err
}

func (p *Processor) RestoreConversation(messages []llm.Message, summary string, pinned []string, data json.RawMessage) error {
	var h historyRecord
	if len(data) > 8<<20 || (len(data) > 0 && json.Unmarshal(data, &h) != nil) || h.Offset < 0 || len(h.evidence()) > 48000 {
		return fmt.Errorf("invalid saved instruction history")
	}
	for i := range h.Sources {
		q := &h.Sources[i]
		if q.Entry <= 0 || q.Entry > h.Offset || i > 0 && h.Sources[i-1].Entry >= q.Entry {
			return fmt.Errorf("invalid saved evidence reference")
		}
		q.Text = security.Redact(q.Text)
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
	if err := p.CloseBrowser(); err != nil {
		return fmt.Errorf("cannot close the previous browser session: %w", err)
	}
	p.Restore(messages, summary, pinned)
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
