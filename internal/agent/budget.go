package agent

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/llm"
)

// The configuration caps input. A known model window must fit both directions.
func (p *Processor) limits(output int) (input, reserve int) {
	reserve = 4096
	if n := p.cfg.LLM.MaxTokens; n != nil && *n > 0 {
		reserve = *n
	}
	if output > 0 {
		reserve = min(output, reserve)
	}
	input = p.ctxMgr.maxTokens
	if window := p.contextWindow(); window > 0 {
		input = min(input, window-reserve)
	}
	p.mu.Lock()
	scale := p.inputScale
	p.mu.Unlock()
	if scale > 100 {
		input = int(float64(input) * 100 / float64(scale))
	}
	return max(0, input), reserve
}

// Never enlarge a request based on an optimistic estimate. Reset on a
// provider change. Cap outliers so a single atypical reply cannot stop work.
func (p *Processor) calibrate(req llm.Request, reported int) {
	if reported <= 0 {
		return
	}
	scale := min(200, max(100, int(100*float64(reported)/float64(requestSize(req)))))
	p.mu.Lock()
	p.inputScale = scale
	p.mu.Unlock()
}

func (p *Processor) summaryBudget(in *summaryInput) int {
	limit, _ := p.limits(2048)
	return min(summaryInputBudget, limit-estimateTokens(compactionPrompt+compactionCorrection)-128) - estimateTokens(in.prior+in.record.evidence()) - 48
}

func requestSize(req llm.Request) int {
	// Match json.Marshal of the current menu, including brackets and commas.
	schemaBytes := 2
	if req.Tools == nil {
		schemaBytes = len("null")
	}
	for i, d := range req.Tools {
		if i > 0 {
			schemaBytes++
		}
		schemaBytes += d.JSONSize()
	}
	n := estimateTokens(req.System) + (schemaBytes+3)/4 + 16 + len(req.Tools)*8
	for _, m := range req.Messages {
		n += messageTokens(m) + 8 + estimateTokens(m.ToolName+m.ToolCallID)
	}
	return n
}

func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func repeatableRead(m llm.Message) bool {
	if m.Role != llm.RoleTool || m.Failed || len(m.Text) < 1024 || strings.HasPrefix(m.Text, "User declined") || strings.HasPrefix(m.Text, "[") {
		return false
	}
	switch m.ToolName {
	case "read_file", "open_file_at", "grep", "glob", "list_recent_files":
		return true
	}
	return false
}

// Keep the earliest full result to preserve the request prefix. Compare
// actual redacted output, never just paths or arguments. Each call still
// runs and retains its own result ID and complete saved transcript.
func foldReads(messages []llm.Message, size int) int {
	type observation struct{ tool, text string }
	seen := make(map[observation]int)
	ordinal := 0
	for i, m := range messages {
		if m.Role == llm.RoleTool {
			ordinal++
		}
		if !repeatableRead(m) {
			continue
		}
		key := observation{m.ToolName, m.Text}
		if first, ok := seen[key]; ok {
			text := fmt.Sprintf("[Output identical to tool result #%d above.]", first)
			size -= estimateTokens(m.Text) - estimateTokens(text)
			messages[i].Text = text
		} else {
			seen[key] = ordinal
		}
	}
	return size
}

// Mask only repeatable observations on a private request slice. If exact
// folding alone cannot fit, shorten oldest reads first, then fold only
// surviving full copies so a reference can never target a shortened result.
func trimReads(req *llm.Request, target int) int {
	size := requestSize(*req)
	if size <= target {
		return foldReads(req.Messages, size)
	}
	folded := append([]llm.Message(nil), req.Messages...)
	if n := foldReads(folded, size); n <= target {
		req.Messages = folded
		return n
	}
	for i, m := range req.Messages {
		if i >= len(req.Messages)-2 || size <= target {
			break
		}
		if !repeatableRead(m) {
			continue
		}
		text := shorten(m.Text, 320) + fmt.Sprintf("\n[Older %s output shortened from %d bytes. Re-read the original path or range if needed.]", m.ToolName, len(m.Text))
		size -= estimateTokens(m.Text) - estimateTokens(text)
		req.Messages[i].Text = text
	}
	return foldReads(req.Messages, size)
}

// Choose the oldest complete turns that leave roughly half the input budget.
// The current user turn is indivisible, including any open tool pairs.
func (c *contextManager) pressureInput(keep int) *summaryInput {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := 0
	for i := len(c.messages) - 1; i > 0; i-- {
		m := c.messages[i]
		keep -= messageTokens(m) + 8
		if m.Role == llm.RoleUser {
			if keep < 0 && end > 0 {
				break
			}
			end = i
			if keep <= 0 {
				break
			}
		}
	}
	return &summaryInput{prefix: c.messages[:end:end], count: len(c.messages), prior: c.summary, epoch: c.historyEpoch, record: c.history}
}

func (p *Processor) nextRequest(ctx context.Context, reporter Reporter, recovery bool) (llm.Request, error) {
	limit, _ := p.limits(0)
	if recovery {
		limit = limit * 3 / 4
	}
	target := limit * 85 / 100
	defs := p.availableTools()
	var req llm.Request
	for pass := 0; ; pass++ {
		sys, msgs := p.ctxMgr.requestContext()
		sys += p.testGuidance(msgs)
		req = llm.Request{System: sys, Messages: msgs, Tools: defs, Temperature: p.cfg.LLM.Temperature}
		size := trimReads(&req, target)
		if size <= target && !recovery {
			return req, nil
		}
		if pass == 0 && p.cfg.CompactAfter() > 0 {
			fixed := requestSize(llm.Request{System: sys, Tools: defs})
			input := p.ctxMgr.pressureInput(max(0, (limit-fixed)/2))
			if len(input.prefix) > 0 {
				if reporter != nil {
					reporter.Status("Compacting older turns…")
				}
				note := p.compactInput(ctx, false, input)
				if reporter != nil && note != "" {
					reporter.Compacted(note)
				}
				if ctx.Err() != nil {
					return req, ctx.Err()
				}
				if strings.HasPrefix(note, "Compacted ") {
					continue
				}
			}
		}
		if size <= limit {
			return req, nil
		}
		return req, fmt.Errorf("request needs about %d input tokens, budget %d. No turn was dropped. Unpin large files, shorten the current turn or use /compact", size, limit)
	}
}

// RequestBudget estimates the next input before a new prompt or one-time
// attachments. The local input limit can differ from the model window.
type RequestBudget struct {
	Input, InputLimit, OutputReserve    int
	System, Tools, ToolCount, AfterTrim int
}

func (p *Processor) RequestBudget() RequestBudget {
	sys, msgs := p.ctxMgr.requestContext()
	sys += p.testGuidance(msgs)
	defs := p.availableTools()
	req := llm.Request{System: sys, Messages: msgs, Tools: defs}
	n := requestSize(req)
	limit, out := p.limits(0)
	return RequestBudget{
		Input: n, InputLimit: limit, OutputReserve: out,
		System: estimateTokens(sys), Tools: requestSize(llm.Request{Tools: defs}), ToolCount: len(defs),
		AfterTrim: trimReads(&req, limit*85/100),
	}
}

func (p *Processor) BudgetDetails() string {
	b := p.RequestBudget()
	effort := p.cfg.LLM.ReasoningEffort
	if effort == "" {
		effort = "provider default"
	} else if p.provider != nil && (p.provider.Name() == "google" || p.provider.Name() == "anthropic") {
		effort += " (omitted by adapter)"
	} else {
		effort += " (requested, effect unverified)"
	}
	return "Effort · " + effort + "\n" + fmt.Sprintf("Next request estimate ~%d / %d input tokens · %d output reserved\nSystem ~%d · tools %d (~%d tokens) · after trimming ~%d", b.Input, b.InputLimit, b.OutputReserve, b.System, b.ToolCount, b.Tools, b.AfterTrim)
}
