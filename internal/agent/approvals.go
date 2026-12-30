package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Test approvals never apply to shell_command, edit tools or another root.
// Ignore presentation-only arguments (e.g. finishSummary).
type testGrant struct {
	Command   string
	Directory string
	Timeout   int
}

func (p *Processor) SetTestConfirmHandler(fn func(string) (bool, bool)) {
	p.confirmTest = fn
}

func (p *Processor) testApproval(call llm.ToolCall, reason string) (handled, allowed bool) {
	if call.Name != "run_tests" || p.confirmTest == nil || p.Mode() != types.ModeAgent || p.rules["run_tests"] != "" || p.rules["shell_command"] != "" {
		return false, false
	}
	var key testGrant
	if json.Unmarshal(call.Arguments, &key) != nil || key.Directory != p.rootDir || strings.TrimSpace(key.Command) == "" || strings.ContainsAny(key.Command, "\r\n\x00") || security.Redact(key.Command) != key.Command {
		return false, false
	}
	p.mu.Lock()
	granted := p.testGrants[key]
	p.mu.Unlock()
	if granted {
		return true, true
	}
	timeout := "default"
	if key.Timeout > 0 {
		timeout = fmt.Sprintf("%ds requested", key.Timeout)
	}
	yes, remember := p.confirmTest(reason + "\nTimeout · " + timeout + "\nSession approval repeats this exact command here, even if project files change.")
	if yes && remember {
		p.mu.Lock()
		if p.testGrants == nil {
			p.testGrants = map[testGrant]bool{}
		}
		p.testGrants[key] = true
		p.mu.Unlock()
	}
	return true, yes
}

func (p *Processor) TestGrantCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.testGrants)
}

// Summarize effective named rules separately from global approval defaults.
func (p *Processor) Rule(name string) string {
	if name == "open_file_at" || name == "read_file" {
		for _, action := range []string{"deny", "ask"} {
			if p.rules["read_file"] == action || p.rules["open_file_at"] == action {
				return action
			}
		}
	}
	return p.rules[name]
}

func (p *Processor) grantDetails() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.testGrants) == 0 {
		return ""
	}
	var lines []string
	for key := range p.testGrants {
		lines = append(lines, "run_tests · "+strconv.Quote(key.Command)+" in "+strconv.Quote(security.Redact(key.Directory))+fmt.Sprintf(" · timeout %d (0 = default)", key.Timeout))
	}
	sort.Strings(lines)
	return "\nApproved tests · /permissions clear-tests to revoke\n" + strings.Join(lines, "\n")
}
