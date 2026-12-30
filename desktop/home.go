package main

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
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
}

func (s *screen) projectName() string {
	if s.root == "" {
		return "Project"
	}
	return clean(filepath.Base(s.root))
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
	return s.click(id, fn, func(bg, fg ink) W {
		return func(g C) D {
			semantic.LabelOp(hint).Add(g.Ops)
			w := s.icon(icon, fg, 17)
			if id == "menu" || id == "show-sidebar" {
				w = sidebarIcon(fg)
			}
			if id == "open-dock" {
				w = panelIcon(fg, true)
			}
			if id == "terminal" {
				w = terminalIcon(fg)
			}
			d := surface(bg, ink{}, 7, pad(7, 7, w))(g)
			if !g.Enabled() || !s.buttons[id].Hovered() || s.web.menu {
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
			g.Constraints = layout.Constraints{Max: image.Pt(g.Dp(220), g.Dp(36))}
			tip := surface(s.card, s.border, 6, pad(9, 6, s.label(hint, 12, s.fg, false)))(g)
			draw := rec.Stop()
			x, y := d.Size.X-tip.Size.X, d.Size.Y+g.Dp(4)
			switch id {
			case "menu", "show-sidebar", "previous", "next":
				x = 0
			case "settings", "keys", "help", "commands", "attach", "sidebar-git":
				x, y = 0, -tip.Size.Y-g.Dp(4)
			case "reload", "voice-mic", "voice-finish":
				y = -tip.Size.Y - g.Dp(4)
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
	body := []layout.FlexChild{rigid(head), gap(10), rigid(s.threadBar), gap(9), flex(threads)}
	if shortWindow {
		body = []layout.FlexChild{rigid(row(flex(s.threadBar), rigid(s.toolButton("menu", "Toggle sidebar", nil, s.toggleSidebar)))), gap(6), flex(threads)}
	} else {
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
	project := s.projectName()
	meta := []layout.FlexChild{rigid(s.projectIcon(project)), gap(6)}
	if t.prefs.Pinned {
		meta = append(meta, rigid(s.icon(icons.ActionBookmark, s.muted, 12)), gap(4))
	}
	meta = append(meta, flex(s.label(project, 12, s.muted, false)))
	detail, icon := "Local", icons.HardwareComputer
	if t.parent != "" {
		detail, icon = "Fork", icons.EditorMergeType
	}
	if t.id == s.active.id {
		if s.branch != "" {
			detail, icon = s.branch, icons.CommunicationCallSplit
		}
		if s.pending != nil {
			detail, icon = "Needs input", icons.ActionHelpOutline
		} else if s.busy() && s.current.action == "query" {
			detail, icon = "Working…", icons.ActionHourglassEmpty
		}
	} else if _, ok := s.drafts[t.id]; ok {
		detail, icon = "Draft", icons.EditorModeEdit
	}
	return col(rigid(row(meta...)), gap(2), rigid(s.label(t.title, 14, fg, t.id == s.active.id)), gap(2),
		rigid(row(rigid(s.icon(icon, s.muted, 13)), gap(6), flex(s.label(detail, 12, s.muted, false)))))
}

func (s *screen) header(g C) D {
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
	if g.Constraints.Max.X >= g.Dp(560) {
		title := s.button("project", s.projectName(), icons.FileFolderOpen, false, s.goTo("Open project"))
		tools = append(tools, rigid(func(g C) D { g.Constraints.Max.X = min(g.Dp(220), g.Constraints.Max.X/4); return title(g) }), rigid(s.label("/", 14, s.muted, false)), gap(6))
	}
	tools = append(tools, flex(s.label(caption, 14, s.fg, false)))
	if s.zoom != 0 {
		tools = append(tools, rigid(s.button("zoom", fmt.Sprintf("%d%%", 100+s.zoom), nil, false, func() { s.zoom = 0 })))
	}
	if !dockPage(s.panel) && s.pending == nil {
		tools = append(tools, s.agentTabs("agent", g.Constraints.Max.X >= g.Dp(810))...)
		if g.Constraints.Max.X >= g.Dp(440) {
			tools = append(tools, rigid(s.toolButton("browser", "Browser", icons.ActionLanguage, func() { s.toggleTool("Browser") })), rigid(s.toolButton("terminal", "Terminal", nil, func() { s.toggleTool("Terminal") })))
		}
	}
	if !dockPage(s.panel) && g.Constraints.Max.X >= g.Dp(395) {
		tools = append(tools, rigid(s.toolButton("files", "Files", icons.ActionDescription, s.action("glob", ""))), rigid(s.toolButton("git", "Changes", icons.CommunicationCallSplit, s.action("git_diff", ""))))
	}
	if !dockPage(s.panel) && s.pending == nil {
		tools = append(tools, rigid(s.toolButton("activity", "Activity", icons.AVPlaylistAddCheck, func() { s.show("Activity") })))
	}
	if len(s.messages) > 0 {
		tools = append(tools, rigid(s.toolButton("fork", "Fork thread", icons.EditorMergeType, s.action("fork", ""))))
	}
	if !dockPage(s.panel) && s.pending == nil {
		tools = append(tools, rigid(s.toolButton("open-dock", "Open right pane", nil, func() { s.toggleTool(launcher) })))
	}
	return pad(12, 6, func(g C) D { return (layout.Flex{Alignment: layout.Middle, Gap: g.Dp(4)}).Layout(g, tools...) })(g)
}

func (s *screen) welcome(g C) D {
	title := "What should we work on?"
	if s.active.parent != "" {
		title = "Continue in this fork"
	}
	size := unit.Sp(30)
	if g.Constraints.Max.X < g.Dp(530) {
		size = 22
	}
	project := s.button("current-project", s.projectName(), icons.NavigationExpandMore, false, s.goTo("Open project"))
	parts := []layout.FlexChild{rigid(s.composer)}
	if g.Constraints.Max.Y >= g.Dp(312) && len(s.queue) == 0 {
		parts = append([]layout.FlexChild{rigid(center(s.label(title, size, s.fg, false))), gap(7), rigid(center(project)), gap(10)}, parts...)
	}
	if s.showProjectTools(g) && len(s.queue) == 0 {
		layout.NE.Layout(g, pad(14, 10, width(260, s.projectTools)))
	}
	return center(width(804, pad(22, 8, col(parts...))))(g)
}

func (s *screen) showProjectTools(g C) bool {
	return g.Constraints.Max.Y > g.Dp(640) && g.Constraints.Max.X > g.Dp(985)
}
func (s *screen) projectTools(g C) D {
	return surface(s.card, s.border, 15, pad(10, 8, col(
		rigid(wide(s.button("switch-project", s.projectName(), icons.HardwareComputer, false, s.goTo("Open project")))),
		rigid(wide(s.button("browse-project", "Browse files", icons.FileFolderOpen, false, s.action("glob", "")))),
		rigid(wide(s.terminalButton("project-terminal", "Open terminal", false, func() { s.toggleTool("Terminal") }))),
		rigid(pad(0, 5, s.lineRule)), rigid(wide(s.button("project-changes", "View changes", icons.CommunicationCallSplit, false, s.action("git_diff", "")))),
	)))(g)
}

func (s *screen) sendButton(icon []byte, fn func()) W {
	return s.click("submit", fn, func(bg, fg ink) W {
		fill, text := s.accent, s.onAccent
		if fn == nil {
			fill, text = s.hover, s.muted
		}
		if s.palette == dark {
			fill, text = rgb(0x6366db), rgb(0xffffff)
			if fn == nil {
				fill, text = rgb(0x1b1d40), rgb(0x9399dc)
			}
		}
		if s.busy() {
			fill, text = rgb(0xd83b43), rgb(0xffffff)
		}
		if bg.A != 0 {
			fill = mix(fill, text, 14)
		}
		return surface(fill, ink{}, 16, pad(7, 7, s.icon(icon, text, 18)))
	}, false)
}
