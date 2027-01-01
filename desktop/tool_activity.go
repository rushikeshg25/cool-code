package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const toolPrefix = "Tool · "

// Named agents keep their own clickable entry and inspector.
func (m *entry) groupedTool() bool {
	return m.child == nil && strings.HasPrefix(m.role, toolPrefix)
}

func (s *screen) toolsRunning() bool {
	for i := len(s.messages) - 1; i >= 0 && s.messages[i].groupedTool(); i-- {
		if s.messages[i].running {
			return true
		}
	}
	return false
}

// Parallel workers can finish in any order. Only the ordered result retires
// the slot, so a second batch can safely reuse the same indexes.
func (s *screen) receiveTool(e event) {
	if e.kind == "tool-start" {
		if !s.toolsRunning() {
			s.toolStarted = time.Now()
		}
		s.add(entry{role: toolPrefix + toolAction(e.toolLabel), toolLabel: e.toolLabel, toolSlot: e.toolSlot, running: true})
		return
	}
	if e.toolSlot != 0 {
		for i := len(s.messages) - 1; i >= 0; i-- {
			m := &s.messages[i]
			if m.toolSlot != e.toolSlot {
				continue
			}
			m.running, m.failed = false, e.failed
			if e.kind == "tool" {
				m.toolSlot, m.role, m.body = 0, toolPrefix+e.name, e.text
				if !strings.Contains(m.toolLabel, "  ") {
					m.toolLabel = e.toolLabel
				}
				s.find.scanned = min(s.find.scanned, i)
			}
			return
		}
	}
	// Blocked requests, discovery and automatic checks have no start event.
	if e.kind == "tool" {
		s.add(entry{role: toolPrefix + e.name, body: e.text, failed: e.failed, toolLabel: e.toolLabel})
	}
}

func (s *screen) finishTools() {
	for i := range s.messages {
		m := &s.messages[i]
		if m.toolSlot != 0 {
			m.toolSlot, m.running, m.failed = 0, false, true
			m.body = "Interrupted before a result arrived."
			s.find.scanned = min(s.find.scanned, i)
		}
	}
}

// Keep the original message indexes for find, pagination, forks and the
// reading position. A folded group just gives its following rows zero height.
func (s *screen) setToolsOpen(i int, open bool) {
	if !s.messages[i].groupedTool() {
		return
	}
	for i > 0 && s.messages[i-1].groupedTool() {
		i--
	}
	for ; i < len(s.messages) && s.messages[i].groupedTool(); i++ {
		s.messages[i].toolsOpen = open
		if !open {
			delete(s.expanded, i)
		}
	}
}

func toolAction(label string) string {
	action, _, _ := strings.Cut(label, "  ")
	return action
}

func (m *entry) toolName() string { return strings.TrimPrefix(m.role, toolPrefix) }

// Live declines arrive as Blocked. Saved results retain the original tool
// name, so only recognize the specific gate responses on failed calls.
func (m *entry) declineLabel() string {
	if !m.failed {
		return ""
	}
	switch m.body {
	case "User declined to run a potentially dangerous tool.":
		return "Action declined"
	case "User declined to run tests.":
		return "Tests declined"
	case "User declined to apply edits.":
		return "Edit declined"
	}
	if strings.HasPrefix(m.body, "User denied ") && strings.HasSuffix(m.body, " for this session.") {
		return "Tool blocked"
	}
	return ""
}

// File tool labels retain their target across live events and saved chats.
// A completed operation should no longer read as if it is in progress.
var fileOutcomes = map[string]struct{ success, failure string }{
	"Reading file":     {"Read", "Couldn’t read"},
	"Creating file":    {"Created", "Couldn’t create"},
	"Editing file":     {"Edited", "Couldn’t edit"},
	"Formatting file":  {"Formatted", "Couldn’t format"},
	"Reading git diff": {"Read diff for", "Couldn’t read diff for"},
}

// The list shows the operation, never a preview of stdout or file contents.
func (m *entry) toolCaption() string {
	if m.child != nil {
		return m.child.name + " · " + short(m.child.task, 120)
	}
	if reason := m.declineLabel(); reason != "" {
		return reason
	}
	label := m.toolLabel
	if action, file, ok := strings.Cut(label, "  "); ok && !m.running {
		if outcome, known := fileOutcomes[action]; known {
			verb := outcome.success
			if m.failed {
				verb = outcome.failure
			}
			label = verb + " " + file
		}
	}
	if m.toolSlot == 0 && (m.toolName() == "shell_command" || m.toolName() == "run_tests") {
		if command, rest, ok := strings.Cut(m.body, "  ·  "); ok {
			status, _, _ := strings.Cut(rest, "\n")
			label = short(command, 130) + " · " + status
		}
	}
	if label == "" {
		label = strings.ReplaceAll(m.toolName(), "_", " ")
	}
	return strings.Join(strings.Fields(short(label, 160)), " ")
}

type toolSummary struct {
	title    string
	running  bool
	single   bool
	failed   int
	declined int
}

func summarizeTools(rows []entry) toolSummary {
	var sum toolSummary
	var total, active, reads, commands, searches, edits int
	for i := range rows {
		m := &rows[i]
		if !m.groupedTool() {
			break
		}
		total++
		if m.failed {
			sum.failed++
			if m.declineLabel() != "" {
				sum.declined++
			}
		}
		if m.running {
			active++
			sum.title = toolAction(m.toolLabel)
		}
		switch m.toolName() {
		case "read_file", "open_file_at":
			reads++
		case "shell_command", "run_tests", "verify":
			commands++
		case "grep", "glob", "find_symbol", "web_search":
			searches++
		case "new_file", "edit_file", "apply_patch", "replace_in_files", "format_file", "rename_file":
			edits++
		}
	}
	sum.single = total == 1
	if active > 0 {
		sum.running = true
		if active > 1 {
			sum.title = fmt.Sprintf("Running %d tools", active)
		}
		if total > active {
			sum.title += fmt.Sprintf(" · %d done", total-active)
		}
		return sum
	}
	if sum.single && sum.failed > 0 {
		if sum.declined > 0 {
			sum.title = rows[0].declineLabel()
			return sum
		}
		switch rows[0].toolName() {
		case "Blocked":
			sum.title = "Tool blocked"
		case "shell_command":
			sum.title = "Command failed"
		case "run_tests", "verify":
			sum.title = "Tests failed"
		default:
			sum.title = "Tool failed"
		}
		return sum
	}
	if sum.failed > 0 {
		sum.title = fmt.Sprintf("%d tool calls", total)
		return sum
	}
	if sum.single {
		switch rows[0].toolName() {
		case "run_tests", "verify":
			sum.title = "Ran tests"
		case "browser":
			sum.title = "Used browser"
		case "git_status":
			sum.title = "Checked Git status"
		case "git_diff":
			sum.title = "Read Git diff"
		}
		if sum.title != "" {
			return sum
		}
	}
	var parts []string
	add := func(n int, verb, noun, plural string) {
		if n == 0 {
			return
		}
		if n != 1 {
			noun = plural
		}
		if len(parts) == 0 {
			verb = strings.ToUpper(verb[:1]) + verb[1:]
		}
		parts = append(parts, verb+" "+strconv.Itoa(n)+" "+noun)
	}
	add(commands, "ran", "command", "commands")
	add(reads, "read", "file", "files")
	add(searches, "ran", "search", "searches")
	add(edits, "made", "edit", "edits")
	add(total-commands-reads-searches-edits, "used", "tool", "tools")
	if len(parts) > 2 {
		sum.title = fmt.Sprintf("Used %d tools", total)
	} else {
		sum.title = strings.Join(parts, " and ")
	}
	return sum
}
