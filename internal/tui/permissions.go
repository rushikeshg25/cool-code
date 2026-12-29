package tui

import (
	"strings"

	"github.com/rushikeshg25/cool-code/internal/types"
)

func (m *model) permissionBadge() string {
	if m.mode != types.ModeAgent {
		return subtleStyle.Render("Read only")
	}
	actions, edits := m.proc.ApprovalChecks()
	switch {
	case !actions && !edits:
		return confirmTitle.Render("Approvals off")
	case !actions:
		return confirmTitle.Render("Auto commands · review edits")
	case edits:
		return sidebarDone.Render("Review commands + edits")
	default:
		return subtleStyle.Render("Review commands · auto edits")
	}
}

func (m *model) permissionDetails() string {
	if m.mode != types.ModeAgent {
		return "Read only · " + strings.ToUpper(string(m.mode)) + "\nCommand execution and edits are blocked. Use /impl to switch to Agent."
	}
	actions, edits := m.proc.ApprovalChecks()
	describe := func(ask bool) string {
		if ask {
			return "Ask each time"
		}
		return "Automatic"
	}
	details := "Agent permissions\nCommands and sensitive actions   " + describe(actions) + "\nEdits with previews              " + describe(edits)
	if m.proc.YOLO() {
		return details + "\nYOLO is on. Use /yolo off to restore the original approval settings."
	}
	if !edits {
		details += "\nTo review edits, set features.confirmEdits to true with config set before starting a new session."
	}
	return details
}
