package main

import (
	"strings"

	"gioui.org/io/key"
)

type commandItem struct{ command, detail string }

var desktopCommands = []commandItem{
	{"/new", "Start a thread or resume a draft"},
	{"/sessions", "Find saved threads"},
	{"/fork", "Copy this thread"},
	{"/settings", "Open settings"},
	{"/subagents", "Start a read-only task or inspect subagent reports"},
	{"/browser", "Open the isolated browser"},
	{"/connect", "Select a provider and model"},
	{"/theme", "Preview and edit colors"},
	{"/shortcuts", "Show keyboard shortcuts"},
	{"/ask", "Explore without editing"},
	{"/plan", "Plan changes without editing"},
	{"/agent", "Allow edits and tools under your rules"},
	{"/effort", "Choose reasoning effort"},
	{"/files ", "List files, optionally matching a pattern"},
	{"/file ", "Preview a project file"},
	{"/diff", "Show working changes"},
	{"/review", "Send a diff for review"},
	{"/tasks", "Open activity"},
	{"/tools", "List available tools"},
	{"/permissions", "Inspect rules and test approvals"},
	{"/checks", "Inspect verification settings"},
	{"/checkpoint", "Inspect the edit checkpoint"},
	{"/context", "Show context usage and pinned files"},
	{"/pin ", "Pin a file to context"},
	{"/unpin ", "Remove a pinned file"},
	{"/add-dir ", "Allow another project directory"},
	{"/compact preview", "Preview what compaction would keep"},
	{"/compact draft", "Prepare a summary"},
	{"/compact apply", "Apply the draft summary"},
	{"/compact undo", "Restore the previous history"},
	{"/image ", "Ask about an image by path"},
	{"/btw ", "Ask a question outside this thread"},
}

func (s *screen) commands() []commandItem {
	q := strings.ToLower(strings.TrimSpace(s.pageSearch.Text()))
	if q == "" {
		return desktopCommands
	}
	var matches []commandItem
	for _, item := range desktopCommands {
		if strings.Contains(strings.ToLower(item.command+" "+item.detail), q) {
			matches = append(matches, item)
		}
	}
	return matches
}

// Keep the normal composer workflow when empty. With an existing draft,
// collect arguments separately so a command never consumes the draft.
func (s *screen) stageCommand(prefix string) {
	if s.busy() || s.pending != nil {
		return
	}
	switch prefix {
	case "/browser":
		s.openPanel("Browser")
		return
	case "/subagents":
		s.openPanel("Subagents")
		return
	case "/settings":
		s.openPanel("Settings")
		return
	case "/shortcuts":
		s.openPanel("Keyboard shortcuts")
		return
	case "/theme":
		s.openPanel("Themes")
		return
	case "/connect":
		s.openPanel("Connection")
		return
	case "/effort":
		s.openPanel("Effort")
		return
	case "/permissions":
		s.openPanel("Permissions")
		return
	}
	if s.editor.Len() == 0 {
		s.show("")
		s.editor.SetText(prefix)
		s.editor.SetCaret(s.editor.Len(), s.editor.Len())
		return
	}
	s.openPanel("Run command")
	s.commandPrefix = strings.TrimSpace(prefix)
}

func (s *screen) runStaged() {
	if s.panel != "Run command" || s.busy() || s.pending != nil {
		return
	}
	s.runCommand(strings.TrimSpace(s.commandPrefix + " " + s.pageSearch.Text()))
}

func (s *screen) updatePage(g C) {
	switch s.panel {
	case "Open project", "Run command", "Subagents", "Browser":
		field := &s.pageSearch
		switch s.panel {
		case "Open project":
			field = &s.path
		case "Subagents":
			field = &s.exploreTask
		case "Browser":
			field = &s.web.address
			if g.Focused(&s.web.typing) {
				field = &s.web.typing
			}
		}
		for {
			ev, ok := g.Event(key.Filter{Focus: field, Name: key.NameReturn}, key.Filter{Focus: field, Name: key.NameEnter})
			if !ok {
				return
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press && !s.busy() {
				for {
					if _, ok := field.Update(g); !ok {
						break
					}
				}
				switch s.panel {
				case "Open project":
					s.openProject()
				case "Browser":
					if field == &s.web.typing {
						s.browse("type")
					} else {
						s.browse("navigate")
					}
				case "Subagents":
					s.startExplore()
				default:
					s.runStaged()
				}
				return
			}
		}
	case "Commands":
	case "Connection":
		if len(s.catalog.Models) == 0 {
			return
		}
	default:
		return
	}
	before := s.pageSearch.Text()
	step, enter := searchKeys(g, &s.pageSearch)
	if s.pageSearch.Text() != before {
		s.pageIndex = 0
		s.panelList.ScrollTo(0)
	}
	if step == 0 && !enter {
		return
	}
	choose := func(n int) bool {
		if n == 0 {
			return false
		}
		s.pageIndex = min(n-1, max(0, s.pageIndex+step))
		pos := s.panelList.Position
		if s.pageIndex <= pos.First || s.pageIndex >= pos.First+pos.Count-1 {
			s.panelList.ScrollTo(max(0, s.pageIndex-1))
		}
		return enter && !s.busy()
	}
	if s.panel == "Commands" {
		matches := s.commands()
		if choose(len(matches)) {
			s.stageCommand(matches[s.pageIndex].command)
		}
	} else {
		models := s.modelResults()
		if choose(len(models)) {
			s.pickModel(models[s.pageIndex])
		}
	}
}
