package main

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

type windowChrome struct {
	outside   widget.Clickable
	trail     []string
	index     int
	hint      string
	hintAt    time.Time
	hideUsage bool

	startHeading, startActions bool
}

func (s *screen) projectName() string {
	if s.root == "" {
		return "Project"
	}
	return s.library.label(s.root)
}

// Keep only saved IDs in navigation history. A new chat gets its ID on
// first save. Navigating back never submits its unsent draft.
func (s *screen) recordThread(t thread) {
	if t.updated == "" || t.id == "" {
		return
	}
	c := &s.chrome
	if len(c.trail) > 0 {
		if c.trail[c.index] == t.id {
			return
		}
		if s.current.action == "navigate" {
			if c.index > 0 && c.trail[c.index-1] == t.id {
				c.index--
				return
			}
			if c.index+1 < len(c.trail) && c.trail[c.index+1] == t.id {
				c.index++
				return
			}
		}
		c.trail = c.trail[:c.index+1]
	}
	c.trail = append(c.trail, t.id)
	if len(c.trail) > 80 {
		c.trail = c.trail[1:]
	}
	c.index = len(c.trail) - 1
}

func (s *screen) historyAction(delta int) func() {
	c := &s.chrome
	index := c.index + delta
	if s.active.updated == "" {
		if delta > 0 {
			return nil
		}
		index = c.index
	}
	if index < 0 || index >= len(c.trail) {
		return nil
	}
	id := c.trail[index]
	if !slices.ContainsFunc(s.chats, func(t thread) bool { return t.id == id }) {
		return nil
	}
	return s.action("navigate", id)
}

func (s *screen) toolButton(id, hint string, icon []byte, fn func()) W {
	return s.hintButton(id, hint, fn, func(fg ink) W {
		switch id {
		case "menu", "show-sidebar":
			return sidebarIcon(fg)
		case "open-dock":
			return panelIcon(fg, true)
		case "terminal":
			return terminalIcon(fg)
		}
		return s.icon(icon, fg, 17)
	})
}

func (s *screen) hintButton(id, hint string, fn func(), content func(ink) W) W {
	return s.click(id, fn, func(bg, fg ink) W {
		return func(g C) D {
			semantic.LabelOp(hint).Add(g.Ops)
			d := surface(bg, ink{}, 7, pad(7, 7, content(fg)))(g)
			if !g.Enabled() || !s.buttons[id].Hovered() || s.web.menu || (s.modelMenu != nil && id != "refresh-models") {
				if s.chrome.hint == id {
					s.chrome.hint = ""
				}
				return d
			}
			if s.chrome.hint != id {
				s.chrome.hint = id
				s.chrome.hintAt = g.Now.Add(400 * time.Millisecond)
			}
			if g.Now.Before(s.chrome.hintAt) {
				g.Execute(op.InvalidateCmd{At: s.chrome.hintAt})
				return d
			}
			rec := op.Record(g.Ops)
			available := g.Constraints.Max.X
			g.Constraints = layout.Constraints{Max: image.Pt(g.Dp(220), g.Dp(36))}
			if id == "context-usage" {
				g.Constraints.Max.X = g.Dp(340)
			}
			tip := surface(s.card, s.border, 6, pad(9, 6, s.label(hint, 12, s.fg, false)))(g)
			draw := rec.Stop()
			x, y := d.Size.X-tip.Size.X, d.Size.Y+g.Dp(4)
			switch id {
			case "menu", "show-sidebar", "previous", "next":
				x = 0
			case "settings", "keys", "help", "commands", "jump-latest", "attach", "sidebar-git":
				x, y = 0, -tip.Size.Y-g.Dp(4)
			case "context-usage":
				// Use spare footer space before covering the composer.
				if available-d.Size.X-tip.Size.X >= g.Dp(220) {
					x, y = -tip.Size.X-g.Dp(6), (d.Size.Y-tip.Size.Y)/2
				} else {
					y = -tip.Size.Y - g.Dp(4)
				}
			case "reload", "voice-mic", "voice-finish":
				y = -tip.Size.Y - g.Dp(4)
			}
			if strings.HasPrefix(id, "edit-prompt-") {
				x = 0
			} else if strings.HasPrefix(id, "fork-response-") {
				x /= 2
			}
			rec = op.Record(g.Ops)
			at := op.Offset(image.Pt(x, y)).Push(g.Ops)
			draw.Add(g.Ops)
			at.Pop()
			op.Defer(g.Ops, rec.Stop())
			return d
		}
	}, false)
}

func (s *screen) sidebarFrame(g C, threads W, shortWindow bool) D {
	head := row(rigid(s.toolButton("menu", "Toggle sidebar", nil, s.toggleSidebar)), gap(7),
		flex(s.label("Cool-Code", 14, s.fg, true)),
		rigid(s.toolButton("previous", "Back", icons.NavigationArrowBack, s.historyAction(-1))),
		rigid(s.toolButton("next", "Forward", icons.NavigationArrowForward, s.historyAction(1))))
	archive := wide(s.click("archived-threads", s.idle(func() {
		s.openSearch()
		s.setThreadFilter(archivedThreads)
	}), func(bg, fg ink) W {
		return surface(bg, ink{}, 6, pad(8, 6, row(flex(s.label("Archived", 12, fg, false)), rigid(s.label(fmt.Sprint(len(s.archived)), 12, fg, false)), gap(6), rigid(s.icon(icons.NavigationChevronRight, fg, 14)))))
	}, s.bar.filter == archivedThreads))
	foot := row(rigid(s.toolButton("settings", "Settings", icons.ActionSettings, s.goTo("Settings"))), gap(4),
		rigid(s.toolButton("sidebar-git", "Changes", icons.CommunicationCallSplit, s.action("git_diff", ""))), gap(4),
		rigid(s.toolButton("help", "Commands", icons.NavigationApps, s.goTo("Commands"))), gap(4),
		rigid(s.toolButton("keys", "Keyboard shortcuts", icons.HardwareKeyboard, s.goTo("Keyboard shortcuts"))), space(),
		rigid(s.toolButton("reload", "Refresh threads", icons.NavigationRefresh, s.action("refresh", ""))))
	// History is already scoped to this folder. Keep the switcher accessible
	// even after scrolling through a long list of threads.
	marker := s.icon(icons.FileFolderOpen, s.accentText, 16)
	if s.library[s.library.owner(s.root)].Icon != "" {
		marker = s.badge(s.root)
	}
	project := wide(s.click("switch-project", s.goTo("Open project"), func(bg, fg ink) W {
		return surface(bg, ink{}, 7, pad(9, 7, row(
			rigid(marker), gap(8),
			flex(s.label(s.projectName(), 13, s.fg, true)),
			rigid(s.icon(icons.NavigationExpandMore, fg, 15)))))
	}, false))
	body := []layout.FlexChild{rigid(head), gap(10), rigid(s.threadBar), gap(12), rigid(project), gap(4), flex(threads)}
	if shortWindow {
		body = []layout.FlexChild{rigid(row(flex(s.threadBar), rigid(s.toolButton("menu", "Toggle sidebar", nil, s.toggleSidebar)))), gap(6), flex(threads)}
	} else if len(s.archived) > 0 || s.bar.filter == archivedThreads {
		body = append(body, gap(4), rigid(archive), gap(3))
	}
	body = append(body, rigid(foot))
	paint.FillShape(g.Ops, s.rail, clip.Rect{Max: g.Constraints.Max}.Op())
	return pad(10, 7, col(body...))(g)
}

func initials(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(parts) == 0 {
		return "·"
	}
	first := []rune(parts[0])
	if len(parts) > 1 {
		first = []rune{first[0], []rune(parts[1])[0]}
	}
	return strings.ToUpper(string(first[:min(2, len(first))]))
}

func (s *screen) projectIcon(name string) W {
	choices := [...]int{0xaa99f5, 0x77acff, 0xeaaf66, 0x85cbc1, 0xe98a9e}
	hash := 0
	for _, r := range name {
		hash = (hash*31 + int(r)) % len(choices)
	}
	fg := rgb(choices[hash])
	if s.light {
		fg = mix(fg, s.fg, 55)
	}
	return surface(mix(s.rail, fg, 16), ink{}, 4, func(g C) D {
		g.Constraints = layout.Exact(image.Pt(g.Dp(18), g.Dp(17)))
		return center(s.label(initials(name), 9, fg, true))(g)
	})
}

func (s *screen) threadDetails(t thread, fg ink) W {
	var parts []layout.FlexChild
	if t.prefs.Pinned {
		parts = append(parts, rigid(s.icon(icons.ActionBookmark, s.accentText, 13)), gap(5))
	}
	parts = append(parts, flex(s.label(t.title, 13, fg, t.id == s.active.id)))
	status := ""
	if t.id == s.active.id {
		if s.pending != nil {
			status = "Needs input"
		} else if s.busy() && s.current.action == "query" {
			status = "Working"
		}
	} else if _, ok := s.drafts[t.id]; ok {
		status = "Draft"
	}
	if status != "" {
		parts = append(parts, gap(5), rigid(s.label(status, 11, s.accentText, true)))
	} else if t.parent != "" {
		parts = append(parts, gap(5), rigid(s.icon(icons.EditorMergeType, s.muted, 14)))
	}
	return row(parts...)
}

func (s *screen) header(g C) D {
	// The header sees the entire pane before the composer is laid out.
	// Place the project switcher and quick actions only once.
	start := len(s.messages) == 0 && !s.more && s.pending == nil
	s.chrome.startHeading = start && len(s.queue) == 0 && !s.find.open && g.Constraints.Max.Y >= g.Dp(360)
	s.chrome.startActions = s.chrome.startHeading && s.active.parent == "" && !dockPage(s.panel) && g.Constraints.Max.X >= g.Dp(634)
	caption := s.active.title
	if s.pending != nil {
		caption = "Waiting for you"
	} else if caption == "" || s.active.updated == "" && len(s.messages) == 0 {
		caption = "New thread"
	}
	tools := []layout.FlexChild{}
	if s.compact || s.collapsed {
		tools = append(tools, rigid(s.toolButton("show-sidebar", "Show sidebar", nil, s.toggleSidebar)))
	}
	// A named agent tab also needs room beside the thread title.
	available := g.Constraints.Max.X
	showTools := !dockPage(s.panel) && s.pending == nil
	if showTools && s.crew.current() != nil {
		available -= g.Dp(110)
	}
	if available >= g.Dp(560) && !start {
		title := s.button("project", s.projectName(), icons.FileFolderOpen, false, s.goTo("Open project"))
		tools = append(tools, rigid(func(g C) D { g.Constraints.Max.X = min(g.Dp(220), g.Constraints.Max.X/4); return title(g) }), rigid(s.label("/", 14, s.muted, false)), gap(6))
	}
	if start && !s.chrome.startHeading {
		project := s.button("current-project", s.projectName(), icons.FileFolderOpen, false, s.goTo("Open project"))
		tools = append(tools, flex(func(g C) D { return layout.W.Layout(g, project) }))
	} else {
		tools = append(tools, flex(s.label(caption, 14, s.fg, false)))
	}
	if s.zoom != 0 {
		tools = append(tools, rigid(s.button("zoom", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })))
	}
	// All tools stay available from the right pane on compact layouts.
	if showTools {
		tools = append(tools, s.agentTabs("agent", g.Constraints.Max.X >= g.Dp(810))...)
		if available >= g.Dp(540) {
			tools = append(tools, rigid(s.toolButton("browser", "Browser", icons.ActionLanguage, func() { s.toggleTool("Browser") })))
			if !s.chrome.startActions {
				tools = append(tools,
					rigid(s.toolButton("terminal", "Terminal", nil, func() { s.toggleTool("Terminal") })),
					rigid(s.toolButton("files", "Files", icons.ActionDescription, s.action("glob", ""))),
					rigid(s.toolButton("git", "Changes", icons.CommunicationCallSplit, s.action("git_diff", ""))))
			}
		}
		if available >= g.Dp(380) {
			tools = append(tools, rigid(s.toolButton("activity", "Activity", icons.AVPlaylistAddCheck, func() { s.show("Activity") })))
		}
	}
	if len(s.messages) > 0 {
		tools = append(tools, rigid(s.toolButton("fork", "Fork thread", icons.EditorMergeType, s.action("fork", ""))))
	}
	if showTools {
		tools = append(tools, rigid(s.toolButton("open-dock", "Open right pane", nil, func() { s.toggleTool(launcher) })))
	}
	return pad(12, 6, func(g C) D { return (layout.Flex{Alignment: layout.Middle, Gap: g.Dp(4)}).Layout(g, tools...) })(g)
}

func (s *screen) welcome(g C) D {
	parts := []layout.FlexChild{rigid(s.composer)}
	if s.chrome.startHeading {
		parts = append([]layout.FlexChild{rigid(s.projectHeading), gap(14)}, parts...)
	}
	return center(width(804, pad(22, 8, col(parts...))))(g)
}

// Put the checkout and its shortcuts on the same baseline as the prompt.
// The header still provides the tools when a split leaves little room.
func (s *screen) projectHeading(g C) D {
	project := s.click("current-project", s.goTo("Open project"), func(bg, fg ink) W {
		return func(g C) D {
			semantic.LabelOp("Switch project").Add(g.Ops)
			// Reserve room for the chevron when the folder name is long.
			name := func(g C) D {
				g.Constraints.Max.X = max(0, g.Constraints.Max.X-g.Dp(26))
				return s.label(s.projectName(), 23, s.fg, true)(g)
			}
			return surface(bg, ink{}, 8, pad(7, 4, row(rigid(name), gap(6), rigid(s.icon(icons.NavigationExpandMore, fg, 18)))))(g)
		}
	}, false)
	mark := surface(s.accent, ink{}, 9, pad(8, 8, terminalIcon(s.onAccent)))
	parts := []layout.FlexChild{rigid(mark), gap(4), flex(func(g C) D { return layout.W.Layout(g, project) })}
	if s.active.parent != "" {
		parts = append(parts, rigid(s.label("Fork", 13, s.muted, false)))
	} else if s.chrome.startActions {
		parts = append(parts,
			rigid(s.button("browse-project", "Files", icons.FileFolderOpen, false, s.action("glob", ""))), gap(4),
			rigid(s.terminalButton("project-terminal", "Terminal", false, func() { s.toggleTool("Terminal") })), gap(4),
			rigid(s.button("project-changes", "Changes", icons.CommunicationCallSplit, false, s.action("git_diff", ""))))
	}
	return row(parts...)(g)
}

func (s *screen) sendButton(icon []byte, fn func()) W {
	return s.click("submit", fn, func(bg, fg ink) W {
		fill, text := s.accent, s.onAccent
		if fn == nil {
			fill, text = s.tint, mix(s.muted, s.accentText, 45)
		}
		if s.busy() && s.modelMenu == nil {
			fill, text = rgb(0xd83b43), rgb(0xffffff)
		}
		if bg.A != 0 {
			fill = mix(fill, text, 14)
		}
		return surface(fill, ink{}, 16, pad(7, 7, s.icon(icon, text, 18)))
	}, false)
}
