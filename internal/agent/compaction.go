package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
)

// Entries are immutable after append. Capture the exact prefix and boundary
// before waiting for a provider, without holding the history lock over I/O.
type summaryInput struct {
	prior  string
	prefix []llm.Message
	count  int
	epoch  uint64
	record historyRecord
	draft  bool
	next   *historyRecord
}

func (c *contextManager) summaryInput() *summaryInput {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.summaryEndLocked()
	return &summaryInput{record: c.history, prior: c.summary, prefix: c.messages[:end:end], count: len(c.messages), epoch: c.historyEpoch}
}

func (c *contextManager) applySummary(input *summaryInput, summary string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(input.prefix) == 0 || input.epoch != c.historyEpoch || input.count != len(c.messages) {
		return false
	}
	if input.next == nil {
		h, err := input.checkpoint()
		if err != nil {
			return false
		}
		input.next = &h
	}
	c.draft = nil
	c.history = *input.next
	c.historyEpoch++
	c.summary = summary
	c.messages = append([]llm.Message(nil), c.messages[len(input.prefix):]...)
	return true
}

// Only summarize a contiguous prefix of complete turns. If the next turn
// would overflow, keep that whole turn verbatim, including all tool results.
func (input *summaryInput) transcript(budget int) string {
	var b strings.Builder
	start, offset := 0, 0
	for i, m := range input.prefix {
		if m.Role == llm.RoleUser {
			start, offset = i, b.Len()
		}
		line := summaryLine(m)
		budget -= estimateTokens(line + "\n")
		if line == "" || budget < 0 {
			input.prefix = input.prefix[:start]
			return b.String()[:offset]
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return b.String()
}

func summaryLine(m llm.Message) string {
	// Private reasoning is neither necessary nor authoritative execution evidence.
	m.Reasoning = ""
	// Bound large results before encoding. Keep the tail for exit codes and
	// final diagnostics. Never truncate user instructions.
	const half = 4000
	if m.Role != llm.RoleUser && len(m.Text) > 2*half {
		a, b := half, len(m.Text)-half
		for a > 0 && !utf8.RuneStart(m.Text[a]) {
			a--
		}
		for b < len(m.Text) && !utf8.RuneStart(m.Text[b]) {
			b++
		}
		m.Text = m.Text[:a] + " [TRUNCATED transcript entry] " + m.Text[b:]
	}
	// A cancelled stream may contain unfinished JSON. Quote that argument
	// without mutating the actual tool call.
	m.ToolCalls = append([]llm.ToolCall(nil), m.ToolCalls...)
	for j := range m.ToolCalls {
		if !json.Valid(m.ToolCalls[j].Arguments) {
			m.ToolCalls[j].Arguments, _ = json.Marshal(string(m.ToolCalls[j].Arguments))
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(raw)
}

// Catch categorical denials of requirements. A specific missing detail
// ("the target branch is unspecified") is legitimate and must survive.
const requirementNoun = `(?:requirements|constraints|instructions)`
const missingStatus = `(?:unknown|unspecified|unidentified|unavailable|missing|not (?:known|specified|provided|identified|stated|given|listed|defined|present|included))`

const requirementQualifier = `(?:(?:the|those|these|any|two|user|original|pending|explicit) )*`

var deniedRequirements = regexp.MustCompile(`(?:` +
	// "The pending requirements are unspecified."
	`(?:^|[[:punct:]] |(?:the|those|these|original|pending|user|two|both) )` +
	requirementNoun + `(?: are| were| remain| still| currently| have been|:)* ` + missingStatus +
	// "The transcript does not identify what those requirements are."
	`|\b(?:does not|did not|cannot|can't|doesn't|didn't) (?:identify|specify|state|list|provide|define|determine) (?:what )?` +
	requirementQualifier + requirementNoun +
	`|\bno (?:explicit |user )*` + requirementNoun + ` (?:were |are |have been )?(?:provided|given|stated|specified|listed)` +
	// "Recover the original requirements."
	`|\b(?:recover|rediscover|missing) (?:the |those |these )?(?:original|pending) ` + requirementNoun +
	`)\b`)

var summaryFormatting = strings.NewReplacer("*", "", "_", " ", "`", "", "aren't", "are not", "weren't", "were not", "aren’t", "are not", "weren’t", "were not", "’", "'")

func deniesRequirements(text string) bool {
	text = summaryFormatting.Replace(strings.ToLower(text))
	return deniedRequirements.MatchString(strings.Join(strings.Fields(text), " "))
}

func (p *Processor) compact(ctx context.Context, manual bool) string {
	return p.compactInput(ctx, manual, p.ctxMgr.summaryInput())
}

func (p *Processor) compactInput(ctx context.Context, manual bool, input *summaryInput) string {
	if len(input.prefix) == 0 {
		if manual {
			return "Nothing to compact yet. A complete recent turn must remain."
		}
		return ""
	}
	p.mu.Lock()
	provider := p.provider
	p.mu.Unlock()
	if provider == nil {
		return "Compaction skipped. Configure a provider first."
	}
	var prior string
	if input.prior != "" {
		prior = "Summary of the conversation before this excerpt:\n" + input.prior + "\n\n"
	}
	if len(input.record.Sources) > 0 {
		prior += "Exact historical evidence. Later user corrections override earlier ones.\n" + input.record.evidence() + "\n"
	}
	text := input.transcript(p.summaryBudget(input))
	if text == "" {
		return "Compaction skipped. The oldest turn exceeds the summary budget. History unchanged."
	}
	h, err := input.checkpoint()
	if err != nil {
		return "Compaction skipped. " + err.Error() + ". History unchanged."
	}
	input.next = &h
	req := llm.Request{
		System:    compactionPrompt,
		MaxTokens: 2048,
		Messages:  []llm.Message{{Role: llm.RoleUser, Text: prior + text}},
	}
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return "Compaction cancelled. History unchanged."
		}
		resp, _, err := p.completeMetered(ctx, "compaction", provider, req, nil)
		if ctx.Err() != nil {
			return "Compaction cancelled. History unchanged."
		}
		if err != nil {
			return "Compaction failed. History unchanged. " + security.Redact(err.Error())
		}
		summary := strings.TrimSpace(security.Redact(resp.Text))
		if summary == "" || len(resp.ToolCalls) > 0 {
			return "Compaction skipped. Expected a text summary. History unchanged."
		}
		if deniesRequirements(summary) {
			req.System = compactionPrompt + "\n" + compactionCorrection
			continue
		}
		summary += h.outcomeSummary()
		if input.draft {
			c := p.ctxMgr
			c.mu.Lock()
			c.draft = &draftSummary{input, summary}
			c.mu.Unlock()
			return "Draft only. Use /compact apply to accept.\n" + summary
		}
		if !p.ctxMgr.applySummary(input, summary) {
			return "Compaction skipped. Conversation changed while summarizing."
		}
		return fmt.Sprintf("Compacted %d messages into a summary; %d kept.", len(input.prefix), input.count-len(input.prefix))
	}
	return "Compaction skipped. Both summaries denied user requirements. History unchanged."
}

type draftSummary struct {
	input *summaryInput
	text  string
}

func (p *Processor) DraftSummary(ctx context.Context) string {
	in := p.ctxMgr.summaryInput()
	in.draft = true
	return p.compactInput(ctx, true, in)
}

func (p *Processor) ApplyDraft() string {
	c := p.ctxMgr
	c.mu.Lock()
	draft := c.draft
	c.draft = nil
	c.mu.Unlock()
	if draft == nil {
		return "No compaction draft. Use /compact draft."
	}
	if !c.applySummary(draft.input, draft.text) {
		return "Conversation changed. Generate a fresh draft."
	}
	return fmt.Sprintf("Compacted %d messages. Use /compact undo to restore.", len(draft.input.prefix))
}
