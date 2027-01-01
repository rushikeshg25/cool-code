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
	browserOnly    bool
	lastTest       string
	formatFailed   map[string]bool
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
	note := "Unverified edits · no passing `run_tests` check since the last change. Shell commands don’t count."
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
	if len(v.formatFailed) > 0 {
		return fmt.Sprintf("Formatting incomplete · %d failed format check(s), %d other failed check(s).", len(v.formatFailed), len(v.failed)), nil
	}
	if len(v.failed) > 0 {
		return fmt.Sprintf("Verification incomplete · %d failed check(s) since the last edit. Review the failures before retrying.", len(v.failed)), nil
	}
	// Page interactions may have side effects, so keep the verification
	// and failure checks above. Browsing alone is no evidence of a file edit.
	if v.browserOnly && p.checks.verify == "" {
		return draft, nil
	}
	return note + "\n\n" + draft, nil
}

// An explicit conditional reply can accompany a final test or a completed
// task list. The latter uses existing evidence without repeating a test.
func (p *Processor) finishSummary(v turnChecks, calls []llm.ToolCall, results []*types.ToolResult, executed []bool) string {
	if p.checks.verify == "" || !v.edited || !v.tested || len(v.formatFailed) > 0 || len(v.failed) > 0 || len(calls) != 1 || results[0] == nil || results[0].Failed || p.PendingMessageCount() > 0 {
		return ""
	}
	var a struct {
		FinishSummary string
		Command       string
		Items         []types.TaskItem
	}
	if json.Unmarshal(calls[0].Arguments, &a) != nil {
		return ""
	}
	text := strings.TrimSpace(a.FinishSummary)
	if text == "" || len(text) > 1200 {
		return ""
	}
	switch calls[0].Name {
	case "check_format":
		if !executed[0] {
			return ""
		}
		return security.Redact(text + "\n\nFormatting clean · test command passed · " + strconv.Quote(security.SanitizeLine(v.lastTest)))
	case "run_tests":
		if !executed[0] {
			return ""
		}
		return security.Redact(text + "\n\n" + results[0].Display + " · " + strconv.Quote(security.SanitizeLine(a.Command)))
	case updateTaskListTool:
		if len(a.Items) == 0 {
			return ""
		}
		for _, item := range a.Items {
			if item.Status != types.TaskDone {
				return ""
			}
		}
		return security.Redact(text + "\n\nTest command passed · " + strconv.Quote(security.SanitizeLine(v.lastTest)))
	}
	return ""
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
	lines := []string{"Pick a minimal set of regression cases that distinguish behaviors. Extend existing tables. Avoid exhaustive combinations and cases already covered. State expected behavior before running tests."}
	if match := boundaryNumber.FindStringSubmatch(q); match != nil {
		n, _ := strconv.Atoi(match[1])
		lines = append(lines, fmt.Sprintf("Check values %d, %d and %d where valid.", n-1, n, n+1))
	} else if matches("limit", "threshold", "width", "length", "size", "capacity") {
		lines = append(lines, "Try just below, at and above the relevant limit.")
	}
	if matches("wrap", "spacing", "whitespace", "line break", "newline", "string", "paragraph") {
		lines = append(lines, "Combine empty, spaces-only, tabs, trailing newlines and ordinary text with each relevant size.")
	}
	if matches("lookup", "search", "find", "match", "resolve", "select", "name") {
		lines = append(lines, "Exercise absent, single and duplicate matches, precedence across sources, and empty primary or fallback collections.")
	}
	if matches("list", "array", "slice", "collection", "index") {
		lines = append(lines, "Consider empty or multiple elements where iteration order matters.")
	}
	return strings.Join(lines, " ")
}

func (p *Processor) testGuidance(messages []llm.Message) string {
	var guidance string
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == llm.RoleUser {
			q := strings.ToLower(messages[i].Text)
			if strings.Contains(q, "fix") || strings.Contains(q, "regression") || strings.Contains(q, "bug") || strings.Contains(q, "test") {
				guidance = "\n\nFor implementation requests only: " + edgeCases(q)
			}
			break
		}
	}
	if p.checks.test != "" {
		guidance += "\nThe operator enabled automatic tests after each edit batch. Use the returned results instead of repeating the same test."
	}
	if p.checks.verify != "" {
		guidance += "\nUse check_format for Go formatting checks instead of shell commands. A separate operator check runs before completion. When all tests have passed, answer directly or include the final answer as finishSummary on the last update_task_list marking all tasks done. Never repeat a test to attach a summary. A final clean check_format can also carry finishSummary. If a test is still needed as the sole last action, run_tests can carry finishSummary instead."
	}
	return guidance
}

// Only dispatched actions reach this point. A failed external process can
// still have written files. Never infer purity from its command string.
func (v *turnChecks) record(call llm.ToolCall, r types.ToolResult, changed bool) {
	switch call.Name {
	case "diagnostics":
		// An operator-authorized query does not change workspace files.
	case "run_tests":
		v.observe(call.Name, r)
	case "check_format":
		var a struct{ Paths []string }
		_ = json.Unmarshal(call.Arguments, &a)
		key, _ := json.Marshal(a.Paths)
		if r.Failed {
			if v.formatFailed == nil {
				v.formatFailed = map[string]bool{}
			}
			v.formatFailed[string(key)] = true
		} else {
			delete(v.formatFailed, string(key))
		}
	case "edit_file", "new_file", "apply_patch":
		if changed && !r.Failed {
			*v = turnChecks{edited: true, failed: map[string]bool{}}
		}
	case "background_process":
		var a struct{ Action string }
		_ = json.Unmarshal(call.Arguments, &a)
		if a.Action == "start" {
			v.invalidate(call.Name)
		}
	default:
		if tools.IsMutating(call.Name) {
			v.invalidate(call.Name)
		}
	}
}

func (v *turnChecks) invalidate(tool string) {
	v.browserOnly = tool == "browser" && (!v.edited || v.browserOnly)
	v.edited = true
	v.tested = false
	v.lastTest = ""
	if v.failed == nil {
		v.failed = map[string]bool{}
	}
}
