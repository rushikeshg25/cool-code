package agent

import "github.com/rushikeshg25/cool-code/internal/llm"

// TranscriptCursor points into a particular conversation revision. Appends
// leave earlier offsets intact. Compaction, undo and restore invalidate them.
type TranscriptCursor struct {
	before int
	epoch  uint64
}

// TranscriptPage returns a copy of recent display messages, oldest first.
// Start with a nil cursor. A stale cursor starts over at the latest page.
// This never trims the agent's context or alters what is saved or forked.
func (p *Processor) TranscriptPage(cursor *TranscriptCursor, rows, bytes int) (messages []llm.Message, summary string, next *TranscriptCursor, reset bool) {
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
	messages = append([]llm.Message(nil), c.messages[first:end]...)
	if first > 0 {
		next = &TranscriptCursor{before: first, epoch: c.historyEpoch}
	} else {
		summary = c.summary
	}
	return
}
