package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/rushikeshg25/cool-code/internal/mobile"
	"image"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/rushikeshg25/cool-code/desktop/voice"
	"golang.org/x/term"
)

const title = "Cool-Code Desktop"

var version = "dev"

var mobileAddress string

func main() {
	flag.StringVar(&mobileAddress, "mobile", "", "Share this project at a private IP:port until the window closes")
	if len(os.Args) == 2 && os.Args[1] == "--voice-worker" {
		_ = voice.Worker(os.Stdin, os.Stdout)
		return
	}
	showVersion := flag.Bool("version", false, "Print the desktop version")
	resume := flag.String("resume", "", "Resume a saved thread in this directory")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [-resume ID] [directory]\n", filepath.Base(os.Args[0]))
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(title, version)
		return
	}
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	root, err := startupRoot(flag.Arg(0), *resume, term.IsTerminal(int(os.Stdin.Fd())))
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		w := new(app.Window)
		w.Option(app.Title(title), app.Size(1140, 760), app.MinSize(600, 520))
		if err := run(w, root, *resume); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

func projectRoot(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errors.New("select a project directory")
	}
	return filepath.EvalSymlinks(abs)
}

type screen struct {
	phone                      *mobile.Host
	phoneNext                  string
	chooser                    *fileChooser
	jobView                    jobView
	library                    projectLibrary
	visited                    []projectView
	projectForm                projectForm
	paste                      *projectPaste
	keys                       keyState
	aside                      asideState
	fileOverlay                *fileOverlay
	alternateOpen              bool
	chatOptions                chatOptions
	compact, drawer, searching bool
	zoom, threadIndex          int
	focusChoice                bool
	modelMenu                  *modelMenu
	find                       findState
	bar                        threadBarState
	chrome                     windowChrome
	preferences                preferenceState
	speech                     speechState
	menu                       *threadMenu
	branch                     string
	drafts                     map[string]draft
	extras                     promptExtras
	comments                   commentState
	queueExtras                []promptExtras
	queueList                  *widget.List
	lineRange                  widget.Editor
	lineAnchor                 int
	results                    []projectMatch
	recovery                   *recovery
	root                       string
	theme                      *material.Theme
	palette
	applied          palette
	themeName        string
	themes           *themePanel
	accentText       ink
	light, collapsed bool
	buttons          map[string]*widget.Clickable
	glyphs           map[*byte]*widget.Icon
	after            func()
	jobs             chan job
	events           chan event
	lifetime         context.Context
	cancel           context.CancelFunc
	current          request
	copied           string
	copiedUntil      time.Time
	info
	status, tasks                          string
	toolStarted                            time.Time
	queue                                  []string
	paused, stopping                       bool
	messages                               []entry
	follow, split, more                    bool
	streamRow                              int // One-based index, zero when no assistant response is streaming.
	expanded                               map[int]bool
	editor, search, answer, secret, path   widget.Editor
	focus                                  *widget.Editor
	history, threads, panelList            widget.List
	historyViewport                        image.Point
	progress                               chatProgress
	panel, selectedProvider                string
	parents                                []panelLocation
	pageError, formAction, rulesText       string
	budget                                 *budgetView
	inspectArg, commandPrefix, filePattern string
	pageSearch                             widget.Editor
	pageIndex, credentialRow               int
	lines                                  []string
	pending                                *prompt
	web                                    browserPanel
	dock                                   toolDock
	side                                   sidebarSplit
	terminal                               terminalPanel
	invalidate                             func()
	crew                                   agentShelf
}

func run(w *app.Window, root, resume string) error {
	ctx, shutdown := context.WithCancel(context.Background())
	s := &screen{root: root, theme: material.NewTheme(), lifetime: ctx, jobs: make(chan job, 1), events: make(chan event, 128),
		buttons: map[string]*widget.Clickable{}, glyphs: map[*byte]*widget.Icon{}, expanded: map[int]bool{}}
	for _, l := range []*widget.List{&s.history, &s.threads, &s.panelList} {
		l.Axis = layout.Vertical
	}
	s.loadThemes()
	s.invalidate = w.Invalidate
	s.loadLibrary()
	s.chatOptions, _ = readLocal[chatOptions](chatFile)
	if root == "" {
		selected, err := s.chooseProject(w)
		if err != nil || selected == "" {
			shutdown()
			return err
		}
		root, s.root = selected, selected
	}
	if mobileAddress != "" {
		h, code, err := mobile.Listen(root, mobileAddress, "Desktop")
		if err != nil {
			shutdown()
			return err
		}
		defer h.Close()
		s.phone = h
		mobile.PrintPairing(os.Stderr, code)
		go forwardPhone(h, s.events, w.Invalidate)
	}
	s.beginRecovery(true)
	defer s.endRecovery()
	s.loadKeys()
	w.Option(app.Title(title + " · " + filepath.Base(root)))
	defer s.closeTerminals()
	defer s.speech.shutdown()
	s.editor.Submit = true
	s.focus = &s.editor
	for _, e := range []*widget.Editor{&s.search, &s.find.input, &s.secret, &s.answer, &s.path} {
		e.SingleLine = true
	}
	s.secret.Mask = '•'
	done := make(chan struct{})
	go func() {
		defer close(done)
		runWorker(ctx, root, s.jobs, func(e event) {
			select {
			case s.events <- e:
				w.Invalidate()
			case <-ctx.Done():
			}
		})
	}()
	defer func() { shutdown(); <-done }()
	s.start(request{action: "start", value: resume})
	var ops op.Ops
	for {
		switch ev := w.Event().(type) {
		case app.DestroyEvent:
			return ev.Err
		case app.ViewEvent:
			matchEGLDisplay(ev)
		case app.FrameEvent:
			g := app.NewContext(&ops, ev)
			for n := len(s.events); n > 0; n-- {
				s.receive(<-s.events)
			}
			if root != s.root {
				root = s.root
				w.Option(app.Title(title + " · " + filepath.Base(root)))
			}
			g = s.update(g)
			s.layout(g)
			if s.after != nil {
				fn := s.after
				s.after = nil
				fn()
				w.Invalidate()
			}
			s.captureDraft()
			ev.Frame(g.Ops)
		}
	}
}
func (s *screen) busy() bool { return s.cancel != nil }
func (s *screen) start(r request) {
	if s.busy() {
		return
	}
	if s.phone != nil {
		switch r.action {
		case "project", "add-dir":
			s.closePhone()
		case "query":
			s.phone.Begin()
		}
	}
	s.budget = nil
	if r.action == "open" && r.value == "" {
		_, saved := s.drafts[""]
		r.resumeDraft = saved || (s.active.updated == "" && (s.editor.Len() > 0 || len(s.queue) > 0))
	}
	ctx, cancel := context.WithCancel(s.lifetime)
	s.cancel = cancel
	s.status = "Working…"
	if r.action == "query" {
		r.mailbox = &turnMailbox{}
	}
	s.current = r
	if r.action == "attach" {
		r.extras = s.extras
	}
	if r.action == "image" {
		r.originalSize = s.chatOptions.OriginalSize
	}
	s.current.key = ""
	s.current.fork = nil
	s.current.organize = nil
	s.current.browser.Text = ""
	s.current.browser.URL = ""
	s.jobs <- job{ctx, r}
}
func (s *screen) stop() {
	if s.busy() {
		s.stopping = true
		s.phoneNext = ""
		if s.phone != nil {
			s.phone.Dismiss()
		}
		s.cancel()
		s.pending = nil
		s.status = "Stopping…"
	}
}
func (s *screen) show(panel string) {
	s.cancelProjectPaste()
	s.modelMenu = nil
	s.speech.stopDictation()
	if panel == "Voice" {
		s.speech.refresh()
	}
	s.menu = nil
	if s.searching {
		s.closeSearch()
	}
	if s.find.open {
		s.closeFind()
	}
	if s.formAction == "catalog" && s.busy() {
		s.stop()
	}
	s.parents = nil
	s.pageError, s.formAction, s.rulesText = "", "", ""
	s.pageSearch = widget.Editor{SingleLine: true}
	s.pageIndex = 0
	s.themes = nil
	if panel == "Themes" {
		s.themes = s.loadThemes()
	}
	if !dockPage(panel) || !dockPage(s.panel) {
		s.dock.full = false
	}
	s.dock.dragging, s.dock.hover = false, false
	if panel != agentPanel {
		s.crew.selected = nil
		s.crew.choosing = false
	}
	s.panel = panel
	s.jobView = jobView{}
	s.budget = nil
	s.results = nil
	s.focus = &s.editor
	if panel == "Settings" {
		s.focus = &s.preferences.search
	}
	s.keys.record = ""
	if panel == "Keyboard shortcuts" {
		s.keys.add, s.keys.json = false, false
		s.loadKeys()
		s.pageSearch.SingleLine = true
		s.focus = &s.pageSearch
	}
	if panel == "Search project" {
		s.pageSearch.SingleLine = true
		s.focus = &s.pageSearch
		s.lines = nil
	}
	if panel == "Chat" {
		opt, err := readLocal[chatOptions](chatFile)
		if err != nil {
			s.pageError = err.Error()
		} else {
			s.chatOptions = opt
		}
	}
	s.dock.focusLauncher = panel == launcher
	s.web.menu = false
	if !s.inSettings() {
		s.preferences = preferenceState{}
	}
	s.focusChoice = panel == "Themes"
	s.split = false
	s.drawer = false
	s.panelList.Position = layout.Position{}
	s.secret = widget.Editor{Mask: '•', SingleLine: true}
	if panel == "Commands" || panel == "Run command" {
		s.focus = &s.pageSearch
	}
	if panel == "Connection" {
		s.selectProvider(s.info.provider)
	}
	if panel == launcher {
		s.focus = nil
	}
	if panel == "Terminal" {
		s.focus = nil
		s.terminal.focus = true
	}
	if panel == "Browser" {
		s.web.address.SingleLine = true
		s.web.typing.SingleLine = true
		s.focus = &s.web.address
	}
	if panel == "Projects" {
		s.projectPage("", "")
		s.loadLibrary()
	}
	if panel == "Open project" {
		s.loadLibrary()
		s.path = widget.Editor{SingleLine: true}
		s.focus = &s.path
	}
}
func (s *screen) add(row entry) {
	if n := len(s.messages); n > 0 && row.groupedTool() && s.messages[n-1].toolsOpen {
		row.toolsOpen = true
	}
	s.messages = append(s.messages, row)
	if !s.history.Position.BeforeEnd {
		s.follow = true
	}
}
func (s *screen) receive(e event) {
	if e.phone != nil {
		e.phone.Finish(s.fromPhone(e.phone))
		return
	}
	if s.phone != nil {
		s.relayPhone(e)
	}
	switch e.kind {
	case "budget":
		if s.panel == "Activity" {
			s.budget = e.budget
		}
	case "preview-thread":
		s.showFileOverlay("Recent messages", "", 0)
		s.fileOverlay.excerpts = e.messages
	case "matches":
		s.receiveMatches(e)
	case "draft-error":
		s.status = e.text
		s.pageError = e.text
	case "speech":
		s.receiveSpeech(*e.speech)
	case "branch":
		if e.name == s.root {
			s.branch = e.text
		}
	case "older":
		s.progress = chatProgress{}
		s.crew.restore(e, true)
		s.find.scanned = 0
		// Prepend without resetting the draft, live tool rows or follow state.
		n := len(e.messages)
		expanded := make(map[int]bool, len(s.expanded))
		for i, open := range s.expanded {
			expanded[i+n] = open
		}
		s.expanded = expanded
		s.messages = append(e.messages, s.messages...)
		if n < len(s.messages) && s.messages[n].toolsOpen {
			s.setToolsOpen(n, true)
		}
		s.copied = ""
		s.more = e.more
		s.follow = false
		s.history.ScrollTo(max(0, n-3))
	case "history":
		if s.overlayOpen() {
			s.closeOverlay()
		}
		if s.current.action == "project" {
			s.activateProject(s.current.value, e.name)
		}
		s.filePattern = ""
		s.more = e.more
		s.messages = e.messages
		s.progress = chatProgress{}
		s.comments = commentState{}
		s.copied = ""
		s.expanded = map[int]bool{}
		s.streamRow = 0
		s.history.Position = layout.Position{}
		s.follow = true
		if s.chatOptions.LastPrompt && (s.current.action == "start" || s.current.action == "project" || s.current.action == "open" || s.current.action == "navigate") {
			for i := len(s.messages) - 1; i >= 0; i-- {
				if s.messages[i].role == "You" {
					s.history.ScrollTo(i)
					s.follow = false
					break
				}
			}
		}
		s.crew.restore(e, false)
		s.tasks = ""
		s.show("")
	case "prompt":
		if s.stopping || e.prompt.ctx != nil && e.prompt.ctx.Err() != nil {
			return
		}
		s.speech.stopDictation()
		if s.overlayOpen() {
			s.closeOverlay()
		}
		s.pending = e.prompt
		if s.searching {
			s.closeSearch()
		}
		if s.find.open {
			s.closeFind()
		}
		s.drawer = false
		s.answer.SetText("")
		s.panelList.Position = layout.Position{}
		if s.pending.question {
			s.focus = &s.answer
		}
	case "status":
		if !s.stopping {
			s.status = e.text
		}
	case "catalog":
		if s.formAction == "catalog" && !s.stopping && s.modelMenu != nil {
			s.modelMenu.models = e.catalog.Models
			s.modelMenu.index = 0
			s.modelMenu.list.ScrollTo(0)
		}
	case "action-output":
		status := "Completed"
		if e.failed {
			status = "Failed"
		}
		s.showOutput("Project action · "+status+" · "+e.name, e.text, 0)
	case "aside-answer":
		s.aside.rows = append(s.aside.rows, entry{role: "Cool-Code", body: e.text})
		s.aside.list.ScrollTo(len(s.aside.rows))
	case "attached":
		if c := s.current.chooser; c != nil {
			if c != s.chooser {
				return
			}
			s.insertMention(c, e.selection.Path)
		}
		s.extras.lines = append(s.extras.lines, e.selection)
		s.focus = &s.editor
	case "rejected":
		s.restoreRejected()
	case "inspect":
		if c := s.current.chooser; c != nil {
			if c != s.chooser {
				return
			}
			if e.name == "glob" {
				c.paths, c.limited = e.paths, e.more
				c.filter()
				return
			}
		}
		if e.name == "grep" {
			if s.panel == "Search project" && strings.TrimSpace(s.pageSearch.Text()) == s.current.value {
				s.results = e.matches
				s.lines = nil
				if len(e.matches) == 0 {
					s.lines = []string{"No matching lines."}
				} else if strings.HasSuffix(e.text, "[Results truncated; narrow path, include, or pattern.]") {
					s.lines = []string{"Showing the first 100 results. Narrow your search."}
				}
				s.panelList.ScrollTo(0)
				s.pageIndex = 0
			}
			return
		}
		s.lineAnchor = s.current.line
		s.lineRange = widget.Editor{SingleLine: true}
		if s.current.line > 0 {
			s.lineRange.SetText(fmt.Sprint(s.current.line))
		}
		if s.current.dialog {
			if s.current.match != nil {
				s.showFileOverlay(s.current.value, e.text, max(1, s.current.line-e.lineOffset-2))
				s.fileOverlay.offset = e.lineOffset
			} else {
				s.showFileOverlay(s.current.value, e.text, s.current.line)
			}
			s.fileOverlay.canAttach = true
			return
		}
		s.inspectArg = s.current.value
		if e.name == "glob" {
			s.filePattern = s.inspectArg
		}
		text := e.text
		if e.name != "read_file" {
			text = strings.TrimRight(text, "\r\n")
		}
		s.lines = strings.Split(text, "\n")
		s.show(map[string]string{"git_status": "Git status", "git_diff": "Changes", "glob": "Files", "read_file": "File preview"}[e.name])
		if e.name == "git_diff" {
			s.showDiff()
		}
		if s.current.line > 0 {
			s.panelList.ScrollTo(min(s.current.line-1, len(s.lines)-1))
		}
	case "browser":
		if s.panel == "Browser" && s.find.open {
			s.closeFind()
		}
		s.web.receive(e)
	case "browserLog":
		s.web.tab = e.name
		s.web.log = strings.Split(e.text, "\n")
		s.web.list.ScrollTo(0)
	case "child":
		s.crew.update(s.active.id, e.child)
	case "childResult":
		a := s.crew.batch[e.child.Index]
		delete(s.crew.batch, e.child.Index)
		s.add(entry{role: "Tool · spawn_agent", body: e.text, failed: e.failed, child: a})
	case "tasks":
		s.tasks = e.text
	case "tool-start", "tool-finish", "tool":
		s.receiveTool(e)
	case "delta":
		if s.streamRow == 0 {
			s.add(entry{role: "Cool-Code"})
			s.streamRow = len(s.messages)
		}
		s.find.scanned = min(s.find.scanned, s.streamRow-1)
		s.messages[s.streamRow-1].body += e.text
		if !s.history.Position.BeforeEnd {
			s.follow = true
		}
	case "discard", "Cool-Code":
		// Other reporters may have appended tool rows between deltas.
		if s.streamRow > 0 {
			i := s.streamRow - 1
			s.find.scanned = min(s.find.scanned, i)
			s.streamRow = 0
			if e.kind == "discard" {
				s.messages = slices.Delete(s.messages, i, i+1)
				s.progress = chatProgress{}
				s.expanded = map[int]bool{}
			} else {
				s.messages[i].body = e.text
				s.messages[i].fork = e.fork
				if !s.history.Position.BeforeEnd {
					s.follow = true
				}
			}
		} else if e.kind != "discard" {
			s.add(entry{role: e.kind, body: e.text, fork: e.fork})
		}
	case "done":
		if h := s.current.hit; h != nil && !e.failed {
			for i, row := range s.messages {
				if row.savedIndex == h.Index+1 {
					s.history.ScrollTo(i)
					s.follow = false
					break
				}
			}
		}
		s.finishTools()
		if s.active.id != e.state.active.id {
			s.aside = asideState{}
			s.web = browserPanel{}
		} else if !e.state.browserActive || e.state.browserRule == "deny" {
			problem := s.web.problem
			s.web.clearPreview()
			if e.failed && s.current.action == "browser" {
				s.web.problem = problem
			}
		}
		s.crew.finish()
		s.recordThread(e.state.active)
		if s.recovery != nil && s.active.id != "" && s.active.id == e.state.active.id && draftKey(s.active) != draftKey(e.state.active) {
			s.recovery.observe(s.root, draftKey(s.active), savedDraft{})
		}
		s.switchDraft(e.state.active)
		if s.current.action == "edit-prompt" && !e.failed && s.active.id != e.state.active.id {
			s.editor.SetText(s.current.value)
			s.editor.SetCaret(s.editor.Len(), s.editor.Len())
			s.focus = &s.editor
		}
		problem := s.prefsError
		s.info = *e.state
		if s.current.action == "organize" {
			if e.failed {
				s.prefsError = problem
			} else {
				s.threadIndex = 0
				s.threads.ScrollTo(0)
			}
		}
		s.current.chooser = nil
		s.current.extras = promptExtras{}
		s.cancel()
		s.cancel = nil
		s.pending = nil
		s.status = ""
		s.streamRow = 0
		interrupted := e.failed || s.stopping
		s.stopping = false
		if action := s.formAction; action != "" {
			s.formAction = ""
			if action == "connect" && !interrupted {
				s.providerMenu(s.current.provider, false)
				return
			} else if action == "picker" {
				if !interrupted {
					s.closeModelMenu()
				}
			} else if !interrupted && action != "catalog" && action != "permissions" && action != "browser" {
				s.back()
			}
		}
		if m := s.current.mailbox; m != nil {
			s.prependPrompts(m.take())
			s.current.mailbox = nil
		}
		if s.phoneNext != "" {
			text := s.phoneNext
			s.phoneNext = ""
			s.start(request{action: "query", value: text})
			return
		}
		if s.current.action == "query" && len(s.queue) > 0 {
			if interrupted {
				s.paused = true
			} else if !s.paused {
				s.sendNext()
			}
		}
	default:
		if e.kind == "Workspace" && s.formAction == "permissions" {
			s.rulesText = e.text
			s.panelList.ScrollTo(0)
			return
		}
		if e.failed && s.current.action == "grep" && s.panel == "Search project" {
			s.pageError = e.text
			return
		}
		if e.failed && s.current.action == "btw" {
			s.aside.rows = append(s.aside.rows, entry{role: "Error", body: e.text, failed: true})
			s.aside.list.ScrollTo(len(s.aside.rows))
			return
		}
		if c := s.current.chooser; e.failed && c != nil {
			if c == s.chooser {
				s.fileOverlay = nil
				c.problem = e.text
				c.focus = true
			}
			return
		}
		if e.failed && s.current.action == "budget" {
			if s.panel == "Activity" {
				s.pageError = e.text
			}
			return
		}
		if e.failed && s.current.action == "preview-thread" {
			s.showFileOverlay("Thread preview", e.text, 0)
			return
		}
		if e.failed && s.current.dialog {
			s.showFileOverlay(s.current.value, e.text, 0)
			return
		}
		if e.failed && s.current.action == "organize" {
			s.prefsError = e.text
			return
		}
		if e.failed && s.current.action == "browser" && s.formAction == "" {
			s.web.problem = e.text
			return
		}
		if e.failed && s.current.action == "explore" && s.stopping {
			return // The individual report already shows that this task stopped.
		}
		if e.failed && s.current.action == "catalog" && s.formAction == "" {
			return
		}
		if e.failed && s.formAction != "" {
			s.pageError = e.text
			if s.formAction == "browser" {
				s.web.problem = ""
			}
			if s.stopping {
				s.pageError = "Request cancelled."
			}
			return
		}
		if e.failed {
			s.show("")
		}
		s.add(entry{role: e.kind, body: e.text, failed: e.failed, fork: e.fork})
	}
}
func (s *screen) respond(d decision) {
	p := s.pending
	if p == nil {
		return
	}
	s.pending = nil
	if s.phone != nil {
		s.phone.Dismiss()
	}
	s.focus = &s.editor
	select {
	case p.reply <- d:
	default:
	}
}
func (s *screen) focusChat() {
	if s.split && dockPage(s.panel) {
		if s.find.open && s.find.chat {
			s.closeFind()
		}
		s.focus = &s.editor
		return
	}
	s.show("")
}

func (s *screen) submit() { s.submitWith(false) }
func (s *screen) submitWith(opposite bool) {
	if t := s.speech.task; t != nil && t.dictation {
		return
	}
	raw := strings.TrimSpace(s.editor.Text())
	if raw == "" && len(s.extras.comments) > 0 {
		raw = "Address the attached diff comments."
	}
	if raw == "" || s.pending != nil {
		return
	}
	if s.busy() {
		if !s.stopping && s.current.action == "query" && !strings.HasPrefix(raw, "/") {
			if s.extras.empty() && s.chatOptions.Steer != opposite && s.current.mailbox != nil {
				s.current.mailbox.send(raw)
				s.status = "Steering…"
			} else {
				s.queuePrompt(raw, s.takeExtras())
			}
			s.editor.SetText("")
		}
		return
	}
	s.follow = true
	s.history.Position.BeforeEnd = false
	if !strings.HasPrefix(raw, "/") {
		if !s.connected {
			s.show("Connection")
			return
		}
		s.editor.SetText("")
		s.focusChat()
		s.start(request{action: "query", value: raw, extras: s.takeExtras()})
		return
	}
	s.editor.SetText("")
	s.runCommand(raw)
}

func (s *screen) runCommand(raw string) {
	name, rest, _ := strings.Cut(raw, " ")
	arg := strings.TrimSpace(rest)
	s.show("")
	switch name {
	case "/terminal":
		s.show("Terminal")
	case "/browser":
		s.show("Browser")
		if arg != "" {
			s.web.address.SetText(arg)
		}
	case "/subagents", "/explore":
		switch {
		case arg != "":
			s.start(request{action: "explore", value: arg})
		case name == "/subagents" && s.crew.current() != nil:
			s.inspectAgent(s.crew.current())
		case s.editor.Len() == 0:
			s.editor.SetText("/explore ")
			s.editor.SetCaret(s.editor.Len(), s.editor.Len())
		}
	case "/settings":
		s.show("Settings")
	case "/theme", "/themes":
		s.show("Themes")
	case "/shortcuts":
		s.show("Keyboard shortcuts")
	case "/help":
		s.show("Commands")
	case "/btw":
		s.openAside()
		if arg != "" {
			s.aside.draft.SetText(arg)
			s.askAside()
		}
	case "/new":
		s.start(request{action: "open"})
	case "/sessions":
		s.openSearch()
		if q, ok := strings.CutPrefix(arg, "--text "); ok {
			s.search.SetText(q)
			s.searchMessages()
		} else {
			s.start(request{action: "refresh"})
		}
	case "/connect":
		s.show("Connection")
	case "/model":
		s.openModelMenu(false)
	case "/effort":
		if arg == "" {
			s.openModelMenu(true)
		} else {
			s.start(request{action: "effort", value: arg})
		}
	case "/projects":
		s.show("Projects")
	case "/search":
		s.show("Search project")
		s.pageSearch.SetText(arg)
		s.searchProject()
	case "/files":
		s.start(request{action: "glob", value: arg})
	case "/attach":
		s.start(request{action: "attach", value: arg})
	case "/file":
		s.filePattern = ""
		s.start(request{action: "read_file", value: arg})
	case "/diff":
		s.start(request{action: "git_diff", value: arg})
	case "/tasks":
		s.show("Activity")
	case "/fork", "/pin", "/unpin", "/add-dir", "/checks", "/permissions", "/tools", "/checkpoint", "/compact", "/review", "/image", "/context":
		s.start(request{action: strings.TrimPrefix(name, "/"), value: arg})
	default:
		s.editor.SetText(raw)
		s.show("Commands")
	}
}
func (s *screen) update(g layout.Context) C {
	if s.pending != nil && s.pending.ctx != nil && s.pending.ctx.Err() != nil {
		s.pending = nil
	}
	s.editor.Submit = !s.chatOptions.ModifiedEnter
	g = s.shortcuts(g)
	// Even while a popup owns input, the workspace behind it must reflow.
	s.compact = g.Constraints.Max.X < g.Dp(840) || (dockPage(s.panel) && g.Constraints.Max.X < g.Dp(930))
	if !s.compact {
		s.drawer = false
	} else if s.menu != nil {
		s.drawer = true
	}
	if s.compact || s.collapsed {
		s.side.splitGrip = splitGrip{}
	}
	if s.modelMenu != nil {
		s.updateModelMenu(g)
		if s.focus != nil {
			g.Execute(key.FocusCmd{Tag: s.focus})
			s.focus = nil
		}
		return g
	}
	if s.overlayOpen() {
		if f := s.fileOverlay; f != nil && f.output != nil {
			f.updateOutput(g)
		} else if f == nil && s.chooser != nil {
			s.updateChooser(g)
		}
		return g
	}
	if s.menu == nil && s.pending == nil && !s.drawer {
		s.updatePage(g)
	}
	if s.menu == nil && s.themes != nil && !s.drawer && s.pending == nil {
		s.updateThemes(g)
	}
	if s.searching && s.menu == nil {
		s.drawer = s.compact
		s.updateSearch(g)
	}
	// Search can open a menu on Return. Register its keys in that very
	// frame, before the next arrow can go to the search editor.
	if s.menu != nil {
		s.updateThreadMenu(g)
	} else if s.find.open {
		s.updateFind(g)
	}
	if s.pending == nil && s.menu == nil && (s.panel == "" || s.split) {
		s.pageChat(g)
		if _, _, _, ok := s.atFile(); ok && g.Focused(&s.editor) {
			if e, ok := g.Event(key.Filter{Focus: &s.editor, Name: key.NameTab}); ok && e.(key.Event).State == key.Press {
				s.chooseFile()
				return g
			}
		}
		for {
			ev, ok := s.editor.Update(g)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				s.submit()
				break
			}
		}
	}
	if s.focus != nil {
		g.Execute(key.FocusCmd{Tag: s.focus})
		s.focus = nil
	}
	return g
}
