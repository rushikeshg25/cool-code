package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Only observations after the most recent structured edit can verify it.
// A successful unrelated command must not erase a failed check.
type turnChecks struct {
	edited, tested bool
	lastTest       string
	failed         map[string]bool
}

func (v *turnChecks) observe(name string, result types.ToolResult) {
	if !v.edited {
		return
	}
	var info struct {
		Command string
		Success bool
		Exit    *int `json:"exit_code"`
	}
	if json.Unmarshal([]byte(result.LLMResult), &info) != nil || info.Command == "" || info.Exit == nil {
		v.failed[name] = true
		return
	}
	if name == "run_tests" {
		v.lastTest = info.Command
	}
	key := name + "\x00" + info.Command
	if result.Failed || !info.Success || *info.Exit != 0 {
		v.failed[key] = true
		return
	}
	delete(v.failed, key)
	if name == "run_tests" {
		v.tested = true
	}
}

func runTestCommand(tc tools.Context, command string) types.ToolResult {
	args, _ := json.Marshal(map[string]any{"command": command, "timeout": 120})
	return tools.Run(tc, "run_tests", args)
}

// This command comes only from the operator, never from a model or project.
// Run it after the model stops calling tools and before publishing its answer.
func (p *Processor) checkedAnswer(ctx context.Context, v turnChecks, draft string, r Reporter) (string, error) {
	if !v.edited {
		return draft, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	note := "Unverified edits · no successful test command observed after the last edit."
	if v.tested {
		note = "Test command passed after the last edit. No independent check configured."
	}
	if cmd := p.checks.verify; cmd != "" {
		if r != nil {
			r.Status("Running independent verification…")
		}
		tc := p.toolCtx
		tc.Ctx = ctx
		result := runTestCommand(tc, cmd)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if r != nil {
			r.Tool("verify", checkDisplay(result), result.Failed)
		}
		if result.Failed {
			return "Independent verification failed. Completion withheld.\n\n" + tools.Untrusted("Independent check", checkDisplay(result)), nil
		}
		note = "Independent check passed · " + strconv.Quote(security.SanitizeLine(security.Redact(cmd)))
	}
	if len(v.failed) > 0 {
		return fmt.Sprintf("Verification incomplete · %d failed check(s) since the last edit. Review the failures before retrying.", len(v.failed)), nil
	}
	return note + "\n\n" + draft, nil
}

// A sole, successful final test may supply its own brief conclusion. Require
// separate operator verification before skipping the last model round.
func (p *Processor) finishSummary(v turnChecks, calls []llm.ToolCall, results []*types.ToolResult, executed []bool) string {
	if p.checks.verify == "" || !v.edited || !v.tested || len(v.failed) > 0 || len(calls) != 1 || calls[0].Name != "run_tests" || !executed[0] || results[0] == nil || results[0].Failed || p.PendingMessageCount() > 0 {
		return ""
	}
	var a struct{ FinishSummary, Command string }
	if json.Unmarshal(calls[0].Arguments, &a) != nil {
		return ""
	}
	text := strings.TrimSpace(a.FinishSummary)
	if text == "" || len(text) > 1200 {
		return ""
	}
	return security.Redact(text + "\n\n" + results[0].Display + " · " + strconv.Quote(security.SanitizeLine(a.Command)))
}

var boundaryNumber = regexp.MustCompile("(?i)\\b(?:width|length|size|limit|maximum|minimum|threshold|capacity|count)\\s*(?:of\\s+|is\\s+|[=:]\\s*)?([0-9]{1,8})\\b")

// Produce concrete test candidates locally. Only numeric data and fixed text
// enter the system prompt. Never promote a free-form user string to it.
func edgeCases(query string) string {
	q := strings.ToLower(query)
	matches := func(terms ...string) bool {
		for _, s := range terms {
			if strings.Contains(q, s) {
				return true
			}
		}
		return false
	}
	lines := []string{"Choose relevant regression cases. Cross input classes with boundaries. State expected behavior before running tests."}
	if match := boundaryNumber.FindStringSubmatch(q); match != nil {
		n, _ := strconv.Atoi(match[1])
		lines = append(lines, fmt.Sprintf("Check values %d, %d and %d where valid.", n-1, n, n+1))
	} else {
		lines = append(lines, "Try just below, at and above the limit.")
	}
	if matches("wrap", "spacing", "whitespace", "line break", "newline", "string", "paragraph") {
		lines = append(lines, "Combine empty, spaces-only, tabs, trailing newlines and ordinary text with each relevant size.")
	}
	if matches("lookup", "search", "find", "match", "resolve", "select", "name") {
		lines = append(lines, "Exercise absent, single and duplicate matches, precedence across sources, and empty primary or fallback collections.")
	}
	if matches("list", "array", "slice", "collection", "index") {
		lines = append(lines, "Cover empty, singleton and multiple elements, especially the first and last positions.")
	}
	return strings.Join(lines, " ")
}

func (p *Processor) testGuidance(messages []llm.Message) string {
	if p.Mode() != types.ModeAgent {
		return ""
	}
	var guidance string
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == llm.RoleUser {
			q := strings.ToLower(messages[i].Text)
			if strings.Contains(q, "fix") || strings.Contains(q, "regression") || strings.Contains(q, "bug") || strings.Contains(q, "test") {
				guidance = "\n\n" + edgeCases(q)
			}
			break
		}
	}
	if p.checks.test != "" {
		guidance += "\nThe operator enabled automatic tests after each edit batch. Use the returned results instead of repeating the same test."
	}
	if p.checks.verify != "" {
		guidance += "\nA separate operator check runs before completion. On a sole final run_tests request, use finishSummary for a short conditional final answer if no other steps remain."
	}
	return guidance
}
