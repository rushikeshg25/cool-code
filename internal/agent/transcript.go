package agent

import (
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
)

// Keep thread provenance separate from messages sent to the model.
func (p *Processor) ForkedFrom() string {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.forkedFrom
}

func (p *Processor) SetForkedFrom(id string) {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forkedFrom = id
}

// ForkPoint anchors an action immediately before a prompt or after a reply.
// Entries are immutable after append, as in summaryInput. Share the bounded
// prefix until the user forks, even if the next turn compacts the conversation.
type ForkPoint struct {
	owner                     *contextManager
	prefix                    []llm.Message
	summary                   string
	history                   historyRecord
	reviewPrompt, reviewReply string
	beforePrompt              bool
}

// Caller holds c.mu. Display row numbers cannot account for hidden messages.
func (c *contextManager) replyPoint(end int) *ForkPoint {
	if end == 0 || c.messages[end-1].Role != llm.RoleAssistant || c.messages[end-1].Text == "" {
		return nil
	}
	return &ForkPoint{owner: c, prefix: c.messages[:end:end], summary: c.summary, history: c.history}
}

// Text prompts can be edited in an independent branch. Never turn an
// internal reminder, slash command or missing one-shot image into a prompt.
func (c *contextManager) promptPoint(end int, text string) *ForkPoint {
	t := strings.TrimSpace(text)
	if t == "" || strings.HasPrefix(t, "/") || strings.HasPrefix(t, "[SYSTEM:") || strings.HasPrefix(t, "[User-selected image, available on this request only]") {
		return nil
	}
	return &ForkPoint{owner: c, prefix: c.messages[:end:end], summary: c.summary, history: c.history, beforePrompt: true}
}

// PromptPoint runs before ProcessQuery appends the user's message.
func (p *Processor) PromptPoint(text string) *ForkPoint {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.promptPoint(len(c.messages), text)
}

// ReplyPoint is captured when the reporter receives a complete assistant message.
func (p *Processor) ReplyPoint() *ForkPoint {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.replyPoint(len(c.messages))
}

// ReviewPoint includes a standalone review only in the new thread.
func (p *Processor) ReviewPoint(target, reply string) *ForkPoint {
	prompt := strings.TrimSpace("/review " + target)
	prompt, reply = security.Redact(prompt), security.Redact(reply)
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	return &ForkPoint{owner: c, prefix: c.messages[:len(c.messages):len(c.messages)], summary: c.summary, history: c.history,
		reviewPrompt: prompt, reviewReply: reply}
}

type TranscriptEntry struct {
	Index int
	llm.Message
	Fork *ForkPoint
}

// TranscriptCursor points into a particular conversation revision. Appends
// leave earlier offsets intact. Compaction, undo and restore invalidate them.
type TranscriptCursor struct {
	before int
	epoch  uint64
}

// Before is the exclusive end of the next older page.
func (c *TranscriptCursor) Before() int { return c.before }

// TranscriptPage returns a copy of recent display messages, oldest first.
// Start with a nil cursor. A stale cursor starts over at the latest page.
// This never trims the agent's context or alters what is saved or forked.
func (p *Processor) TranscriptPage(cursor *TranscriptCursor, rows, bytes int) (messages []TranscriptEntry, summary string, next *TranscriptCursor, reset bool) {
	c := p.ctxMgr
	c.mu.Lock()
	defer c.mu.Unlock()
	end := len(c.messages)
	reset = cursor == nil || cursor.epoch != c.historyEpoch || cursor.before > end
	if !reset {
		end = cursor.before
	}
	first := end
	for first > 0 && end-first < max(1, rows) {
		size := len(c.messages[first-1].Text)
		// Keep even an oversized message whole and make progress on every call.
		if first < end && size > bytes {
			break
		}
		bytes -= size
		first--
	}
	messages = make([]TranscriptEntry, 0, end-first)
	for i := first; i < end; i++ {
		m := c.messages[i]
		point := c.replyPoint(i + 1)
		if m.Role == llm.RoleUser {
			point = c.promptPoint(i, m.Text)
		}
		messages = append(messages, TranscriptEntry{Index: i, Message: m, Fork: point})
	}
	if first > 0 {
		next = &TranscriptCursor{before: first, epoch: c.historyEpoch}
	} else {
		summary = c.summary
	}
	return
}
