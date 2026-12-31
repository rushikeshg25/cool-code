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
	{"/explore ", "Ask a read-only agent to investigate a task"},
	{"/browser", "Open the isolated browser"},
	{"/terminal", "Open the local project terminal"},
	{"/connect", "Manage provider credentials"},
	{"/model", "Choose model and reasoning"},
	{"/theme", "Preview and edit colors"},
	{"/shortcuts", "Show keyboard shortcuts"},
	{"/effort", "Choose reasoning effort"},
	{"/projects", "Manage projects and actions"},
	{"/search", "Search project contents"},
	{"/files ", "List files, optionally matching a pattern"},
	{"/file ", "Preview a project file"},
	{"/attach ", "Attach lines once · @path#20-45"},
	{"/diff", "Show working changes"},
	{"/review", "Send a diff for review"},
	{"/tasks", "Open activity"},
	{"/tools", "List available tools"},
	{"/permissions", "Set tool rules and test approvals"},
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
	case "/terminal":
		s.openPanel("Terminal")
		return
	case "/browser":
		s.openPanel("Browser")
		return
	case "/projects":
		s.show("Projects")
		return
	case "/search":
		s.show("Search project")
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
	case "/model":
		s.openModelMenu(false)
		return
	case "/effort":
		s.openModelMenu(true)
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
	case "Changes":
		s.diffKeys(g)
		return
	case notePanel:
		s.commentInput(g)
		return
	case "Keyboard shortcuts":
		if s.keys.record == "" && !s.keys.json {
			before := s.pageSearch.Text()
			for {
				if _, ok := s.pageSearch.Update(g); !ok {
					break
				}
			}
			if s.pageSearch.Text() != before {
				s.panelList.ScrollTo(0)
			}
		}
		return
	case "Search project":
		if _, enter := searchKeys(g, &s.pageSearch); enter {
			s.searchProject()
		}
		return
	case "Open project":
		s.updateProjects(g)
		return
	case "Run command", "Browser":
		field := &s.pageSearch
		switch s.panel {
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
				case "Browser":
					if field == &s.web.typing {
						s.browse("type")
					} else {
						s.browse("navigate")
					}
				default:
					s.runStaged()
				}
				return
			}
		}
	case "Commands":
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
	matches := s.commands()
	if choose(len(matches)) {
		s.stageCommand(matches[s.pageIndex].command)
	}
}
