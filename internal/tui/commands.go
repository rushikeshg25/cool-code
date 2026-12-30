package tui

import (
	"path/filepath"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// slashCommand is a single in-session command. Reused for @-file suggestions,
// where name holds the project-relative path and desc is empty.
type slashCommand struct {
	name string
	desc string
}

// suggestKind is what the dropdown is currently completing.
type suggestKind int

const (
	suggestNone suggestKind = iota
	suggestCommand
	suggestFile
)

var commands = []slashCommand{
	{"/send", "Send queued follow-ups now, cancelling the active turn first"},
	{"/usage", "Show dev token usage, request/tool timing, and log path"},
	{"/tasks", "Show full task titles, status, and details"},
	{"/permissions", "Show rules · ask|deny|reset TOOL · clear-tests to revoke remembered tests"},
	{"/checkpoint", "Review the last edit batch · restore or forget"},
	{"/review", "Read-only review · working, staged, commit REF or base REF"},
	{"/tools", "Show tools and schema size · compact for discovery, all for full list"},
	{"/image", "Send a selected project PNG or JPEG · PATH QUESTION · check pixels for secrets first"},
	{"/checks", "Verify before completion (verify COMMAND) · test COMMAND or gopls PATH after edits · off"},
	{"/help", "Show available commands"},
	{"/connect", "Connect a model provider (API key)"},
	{"/plan", "Plan changes without editing files"},
	{"/ask", "Ask read-only questions"},
	{"/yolo", "Toggle action/edit approval bypass for this run: /yolo [on|off]"},
	{"/impl", "Implement changes using tools"},
	{"/effort", "Choose reasoning effort"},
	{"/add-dir", "Grant access to an additional directory (e.g. /add-dir ../other)"},
	{"/pin", "Pin a file into context (e.g. /pin src/main.go)"},
	{"/unpin", "Unpin a file (or list pinned files)"},
	{"/context", "Preview context, pinned files, and token usage"},
	{"/compact", "Summarize older turns · preview, draft, apply, undo, forget"},
	{"/model", "Choose a model from connected providers"},
	{"/cost", "Show token usage and estimated spend for this session"},
	{"/btw", "Ask a side question in a small window without changing this chat"},
	{"/fork", "Copy this conversation into a new chat and switch to it"},
	{"/sessions", "Find saved chats by prompt or ID (e.g. /sessions parser)"},
	{"/install-skill", "Install a skill from a local path or git URL"},
	{"/clear", "Clear the screen"},
	{"/exit", "Exit the session"},
}

// Resolve hidden aliases for both dispatch and the active-turn queue guard.
// Only names in commands appear in help and completion.
func commandName(token string) string {
	name := strings.ToLower(token)
	if name == "/quit" {
		return "/exit"
	}
	return name
}

func localCommand(input string) string {
	fields := strings.Fields(input)
	if len(fields) > 0 && strings.HasPrefix(fields[0], "/") {
		name := commandName(fields[0])
		for _, c := range commands {
			if strings.EqualFold(name, c.name) {
				return c.name
			}
		}
	}
	return ""
}

var modeCycle = []types.AgentMode{types.ModePlan, types.ModeAgent, types.ModeAsk}

// nextMode returns the next mode in the plan → agent → ask cycle.
func nextMode(mode types.AgentMode) types.AgentMode {
	for i, m := range modeCycle {
		if m == mode {
			return modeCycle[(i+1)%len(modeCycle)]
		}
	}
	return types.ModeAgent
}

// matchCommands returns commands whose name prefixes the first token, but only
// while the user is typing a command (input starts with "/").
func matchCommands(input string) []slashCommand {
	if !strings.HasPrefix(input, "/") {
		return nil
	}
	token := strings.Fields(input)
	if len(token) == 0 {
		return commands
	}
	first := token[0]
	if len(first) <= 1 {
		return commands
	}
	var out []slashCommand
	for _, c := range commands {
		if strings.HasPrefix(c.name, first) {
			out = append(out, c)
		}
	}
	return out
}

const maxFileSuggestions = 8

// atToken extracts a trailing "@<token>" mention from the input: the "@" must
// start the input or follow whitespace, and no whitespace may follow it. It
// returns the token after "@" and the byte index of the "@".
func atToken(s string) (token string, at int, ok bool) {
	i := strings.LastIndex(s, "@")
	if i < 0 {
		return "", 0, false
	}
	if i > 0 && s[i-1] != ' ' && s[i-1] != '\t' {
		return "", 0, false
	}
	rest := s[i+1:]
	if strings.ContainsAny(rest, " \t") {
		return "", 0, false
	}
	return rest, i, true
}

// matchFiles returns up to maxFileSuggestions project files matching token,
// ranking basename matches ahead of full-path matches.
func matchFiles(files []string, token string) []slashCommand {
	token = strings.ToLower(token)
	var byBase, byPath []slashCommand
	for _, f := range files {
		lower := strings.ToLower(f)
		base := strings.ToLower(filepath.Base(f))
		switch {
		case token == "" || strings.Contains(base, token):
			byBase = append(byBase, slashCommand{name: f})
		case strings.Contains(lower, token):
			byPath = append(byPath, slashCommand{name: f})
		}
	}
	out := append(byBase, byPath...)
	if len(out) > maxFileSuggestions {
		out = out[:maxFileSuggestions]
	}
	return out
}

// projectFiles lazily loads and caches the file list for @-mention completion:
// project-relative paths from the primary root plus absolute paths from any
// /add-dir directories (absolute so the reference is unambiguous).
func (m *model) projectFiles() []string {
	if m.fileCache == nil {
		m.fileCache = tools.ProjectFiles(m.rootDir)
		for _, dir := range m.proc.ExtraDirs() {
			m.fileCache = append(m.fileCache, tools.ProjectFilesAbs(dir)...)
		}
	}
	return m.fileCache
}
