package tui

import (
	"fmt"
	"github.com/rushikeshg25/cool-code/internal/types"
	"strings"
)

// The global YOLO/confirmEdits switches are defaults. An explicit tool rule
// wins, and a single custom rule must not describe every other tool.
func (m *model) policy(names []string, ask bool) string {
	states := map[string]bool{}
	for _, name := range names {
		rule := m.proc.Rule(name)
		if rule == "" {
			if ask {
				rule = "ask"
			} else {
				rule = "auto"
			}
		}
		states[rule] = true
	}
	switch {
	case len(states) > 1:
		return "mixed"
	case states["deny"]:
		return "blocked"
	case states["ask"]:
		return "review"
	default:
		return "auto"
	}
}

func (m *model) policies() (string, string) {
	actions, edits := m.proc.ApprovalChecks()
	commands := m.policy([]string{"shell_command", "run_tests", "lint_fix", "background_process"}, actions)
	if m.proc.TestGrantCount() > 0 {
		commands = "scoped"
	}
	return commands, m.policy([]string{"edit_file", "new_file", "apply_patch"}, edits)
}

func (m *model) permissionBadge() string {
	if m.mode != types.ModeAgent {
		return subtleStyle.Render("Read only")
	}
	commands, edits := m.policies()
	switch {
	case commands == "review" && edits == "review":
		return sidebarDone.Render("Review commands + edits")
	case commands == "auto" && edits == "auto":
		return confirmTitle.Render("Approvals off")
	default:
		return subtleStyle.Render(strings.ToUpper(commands[:1]) + commands[1:] + " commands · " + edits + " edits")
	}
}

func (m *model) permissionDetails() string {
	if m.proc.ReadOnly() {
		return "Read only · Edits and commands are blocked across modes. Use /permissions read-only off to unlock Agent."
	}
	if m.mode == types.ModePlan {
		return "Read only · Plan blocks commands and edits. Use /agent to switch back."
	}
	commands, edits := m.policies()
	describe := map[string]string{"review": "Ask each time", "auto": "Automatic", "blocked": "Blocked", "mixed": "Mixed · see tool rules", "scoped": fmt.Sprintf("Scoped · %d approved test commands", m.proc.TestGrantCount())}
	details := "Agent permissions\nCommands and tests   " + describe[commands] + "\nEdits with previews  " + describe[edits]
	if m.proc.YOLO() {
		details += "\nYOLO is on. Explicit ask and deny rules still apply."
	}
	if edits == "auto" {
		details += "\nUse /permissions ask edit_file to review file edits."
	}
	return details
}
