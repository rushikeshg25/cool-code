package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func acquire(ctx context.Context, slots chan struct{}) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// Session controls can only be changed through the operator UI between turns.
type checkOptions struct {
	test, gopls, verify string
	server              os.FileInfo
}

// Recheck the approved file at dispatch. Replacing a selected executable
// requires a new opt-in, as does changing roots, mode or permissions.
func (p *Processor) trustedGopls() string {
	if p.Mode() != types.ModeAgent || p.checks.server == nil || p.Rule("diagnostics") != "" || p.Rule("shell_command") != "" {
		return ""
	}
	info, err := os.Lstat(p.checks.gopls)
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, p.checks.server) || info.Size() != p.checks.server.Size() || !info.ModTime().Equal(p.checks.server.ModTime()) {
		return ""
	}
	return p.checks.gopls
}

func (p *Processor) ResetSessionControls() {
	p.stopDetailedTrace()
	p.discovered = nil
	p.toolCtx.Outputs.Clear()
	p.rules = nil
	p.mu.Lock()
	p.testGrants = nil
	p.mu.Unlock()
	p.edits = nil
	p.checks = checkOptions{}
	p.ctxMgr.mu.Lock()
	p.ctxMgr.draft = nil
	p.ctxMgr.mu.Unlock()
}

func (p *Processor) writeHint() string {
	if p.ReadOnly() {
		return "Edits and commands require Agent with Read only turned off in Permissions."
	}
	return "Switch to Agent after approving the plan."
}

func (p *Processor) Permissions(args []string) string {
	if len(args) > 0 && args[0] == "read-only" {
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			return "Usage: /permissions read-only on|off"
		}
		p.SetReadOnly(args[1] == "on")
		args = nil
	}
	if len(args) == 1 && args[0] == "clear-tests" {
		p.mu.Lock()
		p.testGrants = nil
		p.mu.Unlock()
		return "Session test approvals cleared. Use /checks off to stop automatic checks."
	}
	if len(args) > 0 {
		if len(args) != 2 {
			return "Usage: /permissions ask|deny|reset TOOL"
		}
		action, name := args[0], args[1]
		if _, ok := tools.Lookup(name); !ok && name != "view_image" && name != discoveryDef.Name && name != spawnAgentTool {
			return "Unknown tool. Use /permissions to see active rules."
		}
		switch action {
		case "ask", "deny":
			if p.rules == nil {
				p.rules = make(map[string]string)
			}
			p.rules[name] = action
		case "reset":
			delete(p.rules, name)
		default:
			return "Usage: /permissions ask|deny|reset TOOL"
		}
		p.checks = checkOptions{}
		p.mu.Lock()
		p.testGrants = nil
		p.mu.Unlock()
	}
	var lines []string
	for name, action := range p.rules {
		lines = append(lines, name+" · "+action)
	}
	sort.Strings(lines)
	access := "off"
	if p.ReadOnly() {
		access = "on"
	}
	return fmt.Sprintf("Thread read-only setting · %s · /permissions read-only on|off\nSession rules · %d available tools · /permissions ask|deny|reset TOOL\n%s", access, len(p.availableTools()), strings.Join(lines, "\n")) + p.grantDetails()
}

func (p *Processor) Checks(value string) string {
	if value == "off" {
		p.checks = checkOptions{}
		return "Automatic checks off."
	}
	if p.Mode() != types.ModeAgent {
		return "Automatic checks require Agent mode. " + p.writeHint()
	}
	if value != "" {
		kind, command, _ := strings.Cut(value, " ")
		command = strings.TrimSpace(command)
		if command == "" || security.Redact(command) != command || strings.ContainsAny(command, "\r\n\x00") {
			return "Supply a single explicit command without secrets."
		}
		switch kind {
		case "test", "verify":
			if p.rules["run_tests"] != "" || p.rules["shell_command"] != "" {
				return "Session rules prevent automatic test execution."
			}
			if kind == "verify" {
				p.checks.verify = command
			} else {
				p.checks.test = command
			}
		case "gopls":
			info, err := os.Lstat(command)
			if !filepath.IsAbs(command) || err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || tools.EnsureAbsoluteWithinRoots(command, p.toolCtx.Roots()) == "" {
				return "Select a trusted absolute gopls executable outside the project."
			}
			if p.rules["shell_command"] != "" || p.Rule("diagnostics") != "" {
				return "Session rules prevent automatic diagnostics."
			}
			p.checks.gopls = command
			p.checks.server = info
		default:
			return "Usage: /checks verify COMMAND, /checks test COMMAND, /checks gopls ABSOLUTE_PATH or /checks off"
		}
	}
	if p.checks == (checkOptions{}) {
		return "Automatic checks off. /checks verify COMMAND runs before completion. /checks test COMMAND or /checks gopls ABSOLUTE_PATH authorizes checks after edit batches and Go navigation for this session."
	}
	return fmt.Sprintf("After each edit batch in %q · tests %q · gopls %q · before completion %q · /checks off", p.rootDir, p.checks.test, p.checks.gopls, p.checks.verify)
}

func (p *Processor) runChecks(ctx tools.Context, calls []llm.ToolCall, results []*types.ToolResult, r Reporter, v *turnChecks) {
	if p.Mode() != types.ModeAgent || p.checks == (checkOptions{}) {
		return
	}
	var target *types.ToolResult
	for i, call := range calls {
		if results[i] != nil && !results[i].Failed && tools.EditPreview(call.Name, call.Arguments) != "" {
			target = results[i]
		}
	}
	if target == nil {
		return
	}
	report := func(name string, result types.ToolResult) {
		v.observe(name, result)
		if r != nil {
			r.Tool(name, checkDisplay(result), result.Failed)
		}
		target.LLMResult += "\n" + tools.Untrusted("Automatic "+name+" result", result.Display+"\n"+shorten(result.LLMResult, 6000))
		target.Failed = target.Failed || result.Failed
	}
	if exe := p.trustedGopls(); exe != "" {
		if r != nil {
			r.Status("Checking changed Go files…")
		}
		if result, ok := p.edits.GoDiagnostics(ctx, exe); ok {
			report("gopls", result)
		}
	} else if p.checks.gopls != "" {
		report("gopls", types.ToolResult{Display: "gopls changed or unavailable", LLMResult: "Re-enable a trusted executable with /checks gopls PATH.", Failed: true})
	}
	if command := p.checks.test; command != "" && command != v.lastTest && ctx.Context().Err() == nil {
		if r != nil {
			r.Status("Running approved tests…")
		}
		report("run_tests", runTestCommand(ctx, command))
	}
}

// Only explicitly authorized automatic checks show diagnostic excerpts.
// Other shell results keep the existing transcript policy.
func checkDisplay(result types.ToolResult) string {
	var info struct{ Command, CWD, Stdout, Stderr string }
	if !result.Failed || json.Unmarshal([]byte(result.LLMResult), &info) != nil || info.Command == "" {
		return result.Display
	}
	clean := func(s string) string { return shorten(security.SanitizeLine(security.Redact(s)), 240) }
	msg := fmt.Sprintf("%s · %q in %q. Review before retrying.", result.Display, clean(info.Command), clean(info.CWD))
	count := 0
	for line := range strings.SplitSeq(info.Stderr+"\n"+info.Stdout, "\n") {
		if text := clean(line); text != "" {
			msg += fmt.Sprintf("\nCheck output · %q", text)
			count++
			if count == 3 {
				break
			}
		}
	}
	return msg
}

func (p *Processor) EditCheckpoint(arg string) string {
	switch arg {
	case "":
		return p.edits.Preview(p.toolCtx)
	case "forget":
		p.edits = nil
		return "Edit checkpoint cleared."
	case "restore":
		if p.Mode() != types.ModeAgent {
			return "File restoration requires Agent mode. " + p.writeHint()
		}
		if err := p.edits.Restore(p.toolCtx); err != nil {
			return "Restore refused. " + err.Error()
		}
		p.edits = nil
		p.ctxMgr.refreshTree()
		return "Restored the last structured edit batch. Conversation unchanged."
	default:
		return "Usage: /checkpoint [restore|forget]"
	}
}
