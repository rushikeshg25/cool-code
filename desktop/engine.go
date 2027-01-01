// The window owns display state. A single worker owns the processors and all
// disk access. A request completes before a new thread or model can be selected.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/creds"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

const manualReportLimit = 20

type thread struct {
	id, title, updated, parent string
	prefs                      threadPrefs
	hit                        *session.MessageHit
}
type chat struct {
	thread
	proc    *agent.Processor
	reports []agent.SubagentProgress
	models  []llm.ModelInfo // immutable catalog for this connection
}

// Explicit choices outlive the two-processor cache, but never include
// credentials, endpoints, permission rules or a grant to run commands.
type modelChoice struct{ provider, model, effort string }

type workspace struct {
	choices          map[string]modelChoice
	root             string
	active, previous *chat
	chats            []thread
	projects         []string
	cursor           *agent.TranscriptCursor
	prefs            map[string]threadPrefs
	prefsError       string
}

func (w *workspace) close() {
	for _, c := range []*chat{w.active, w.previous} {
		if c != nil {
			c.proc.Close()
		}
	}
}

func savedThread(d *session.Data) thread {
	title := preview(d.Messages)
	if d.ForkedFrom != "" {
		title = "Fork · " + title
	}
	return thread{id: d.ID, title: title, updated: d.UpdatedAt, parent: d.ForkedFrom}
}

func preview(raw json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err == nil && t == json.Delim('[') {
		for dec.More() {
			var m llm.Message
			if dec.Decode(&m) != nil {
				break
			}
			if m.Role == llm.RoleUser && !strings.HasPrefix(m.Text, "[SYSTEM:") {
				question := strings.TrimPrefix(m.Text, agent.ImagePromptPrefix)
				return short(security.SanitizeLine(security.Redact(question)), 90)
			}
		}
	}
	return "Untitled chat"
}

func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Tool output can span megabytes. Stop decoding after the preview.
	cut, count := 0, 0
	for i := range s {
		if count == n {
			return s[:cut] + "…"
		}
		cut = i
		count++
	}
	return s
}

func (w *workspace) list() {
	w.loadPrefs()
	w.chats = nil
	sessions, projects := session.ListWithProjects(w.root)
	w.projects = projects
	for _, d := range sessions {
		w.chats = append(w.chats, savedThread(&d))
	}
}

// Check the saved revision even on a cache hit. A different CLI or desktop
// window may have updated this conversation since we last displayed it.
func (w *workspace) open(id string) error {
	var d *session.Data
	if id != "" {
		var err error
		d, err = session.Resolve(w.root, id)
		if err != nil {
			return err
		}
		id = d.ID
		if c := w.active; c != nil && c.id == d.ID && c.updated == d.UpdatedAt {
			return nil
		}
		if c := w.previous; c != nil && c.id == d.ID && c.updated == d.UpdatedAt {
			w.active, w.previous = w.previous, w.active
			return nil
		}
	}
	cfg := config.Load(w.root)
	configured := cfg.LLM.ReasoningEffort
	if id == "" {
		if opts, err := readLocal[chatOptions](chatFile); err == nil {
			applyDefaultEffort(&cfg.LLM, opts.DefaultEffort)
		}
	}
	if choice, ok := w.choices[id]; ok {
		selected, err := llm.ConfigForModel(cfg.LLM, choice.provider, choice.model)
		if err != nil {
			return fmt.Errorf("restore thread model: %w", err)
		}
		selected.ReasoningEffort = choice.effort
		cfg.LLM = selected
	}
	p, err := agent.New(w.root, cfg, agent.Options{AllowMissingKey: true})
	if err != nil {
		return err
	}
	c := &chat{thread: thread{id: session.NewID(), title: "New thread"}, proc: p}
	if d != nil {
		if err := app.Restore(p, d); err != nil {
			p.Close()
			return err
		}
		for _, dir := range d.ExtraDirs {
			_, _ = p.AddDir(dir)
		}
		c.thread = savedThread(d)
	}
	if w.previous != nil {
		w.previous.proc.Close()
	}
	if w.active != nil && (w.active.id == c.id || w.active.updated == "") {
		w.active.proc.Close()
		w.active = nil
	}
	w.previous, w.active = w.active, c
	if id == "" && cfg.LLM.ReasoningEffort != configured {
		w.rememberModel()
	}
	return nil
}

func (w *workspace) rememberModel() {
	cfg := w.active.proc.LLMConfig()
	if w.choices == nil {
		w.choices = make(map[string]modelChoice)
	}
	w.choices[draftKey(w.active.thread)] = modelChoice{llm.ResolveProvider(cfg), cfg.Model, cfg.ReasoningEffort}
}

func (w *workspace) save() error {
	c := w.active
	if c.updated != "" {
		d, err := session.Resolve(w.root, c.id)
		if err != nil || d.UpdatedAt != c.updated {
			return errors.New("saved thread changed elsewhere. Use /fork to keep your version")
		}
	}
	if err := app.Save(c.proc, c.id); err != nil {
		return fmt.Errorf("save thread: %w", err)
	}
	d, err := session.Resolve(w.root, c.id)
	if err != nil {
		return err
	}
	if choice, ok := w.choices[""]; c.updated == "" && ok {
		w.choices[c.id] = choice
		delete(w.choices, "")
	}
	c.thread = savedThread(d)
	w.chats = slices.DeleteFunc(w.chats, func(t thread) bool { return t.id == c.id })
	w.chats = append([]thread{c.thread}, w.chats...)
	return nil
}

type info struct {
	connection                config.LLM
	multiRoot                 bool
	monitor                   tools.JobMonitor
	active                    thread
	chats, archived           []thread
	projects                  []string
	prefsError                string
	status                    agent.Status
	provider, model, effort   string
	models                    []llm.ModelInfo
	fast, canFast             bool
	connected, actions, edits bool
	customConnection          bool
	toolRules                 []toolRule
	testGrants                int
	browserActive             bool
	browserRule               string
}

func (w *workspace) info() info {
	s := info{prefsError: w.prefsError, projects: w.projects}
	// Partition once per worker update, never sort the sidebar while drawing.
	// Keep the existing recency order within each group.
	s.chats = make([]thread, 0, len(w.chats))
	for _, t := range w.chats {
		prefs := w.prefs[t.id]
		if prefs.Archived {
			s.archived = append(s.archived, w.decorate(t))
		} else if prefs.Pinned {
			s.chats = append(s.chats, w.decorate(t))
		}
	}
	for _, t := range w.chats {
		if p := w.prefs[t.id]; !p.Archived && !p.Pinned {
			s.chats = append(s.chats, w.decorate(t))
		}
	}
	if c := w.active; c != nil {
		p := c.proc
		cfg := p.LLMConfig()
		s.active = w.decorate(c.thread)
		s.status = p.GetStatus()
		s.connection = cfg
		s.multiRoot = len(p.ExtraDirs()) > 0
		s.provider = llm.ResolveProvider(cfg)
		s.model = cfg.Model
		s.effort = cfg.ReasoningEffort
		s.models = c.models
		s.fast = cfg.ServiceTier != ""
		s.canFast = s.fast || llm.FastTier(cfg, c.models) != ""
		s.connected = p.Connected()
		s.customConnection = llm.UsesCustomConnection(cfg)
		s.testGrants = p.TestGrantCount()
		s.toolRules = snapshotRules(p)
		s.monitor = p.JobMonitor()
		s.browserActive = p.BrowserActive()
		s.browserRule = p.Rule("browser")
		s.actions, s.edits = p.ApprovalChecks()
	}
	return s
}

type request struct {
	phoneConfig                  *config.LLM
	chooser                      *fileChooser
	source                       *diffAnchor
	match                        *projectMatch
	reselect, editNote           int
	extras                       promptExtras
	hit                          *session.MessageHit
	script                       projectAction
	dialog                       bool
	line                         int
	mailbox                      *turnMailbox
	originalSize                 bool
	action, value, provider, key string
	resume                       string
	resumeDraft                  bool
	organize                     *threadChange
	fork                         *agent.ForkPoint
	browser                      tools.BrowserAction
}

func supportsEffort(provider string) bool { return provider != "google" && provider != "anthropic" }

func applyDefaultEffort(cfg *config.LLM, value string) {
	if value == "default" {
		cfg.ReasoningEffort = ""
	} else if value != "" && config.ValidReasoningEffort(value) && supportsEffort(llm.ResolveProvider(*cfg)) {
		cfg.ReasoningEffort = value
	}
}

func (c *chat) configure(r request) error {
	p := c.proc
	cfg := p.LLMConfig()
	switch r.action {
	case "fast":
		if cfg.ServiceTier != "" {
			cfg.ServiceTier = ""
		} else {
			cfg.ServiceTier = llm.FastTier(cfg, c.models)
			if cfg.ServiceTier == "" {
				return errors.New("Fast mode is unavailable for this model")
			}
		}
	case "effort":
		if r.value == "default" {
			r.value = ""
		}
		if !config.ValidReasoningEffort(r.value) || r.value != "" && !supportsEffort(llm.ResolveProvider(cfg)) {
			return errors.New("this provider cannot send that effort level")
		}
		cfg.ReasoningEffort = r.value
	case "model", "connect":
		if !slices.Contains(llm.ProviderNames(), r.provider) || (r.action == "model" && strings.TrimSpace(r.value) == "") {
			return errors.New("select a provider and enter a model ID")
		}
		var err error
		cfg, err = llm.ConfigForModel(cfg, r.provider, strings.TrimSpace(r.value))
		if err != nil {
			return err
		}
		if r.key != "" {
			if llm.UsesCustomConnection(cfg) {
				return errors.New("a custom connection is active. Configure its key in the environment and leave the key field empty")
			}
			if err := creds.SetAPIKey(r.provider, r.key); err != nil {
				return fmt.Errorf("store provider key: %w", err)
			}
		}
		if r.action == "connect" {
			// Resolve credentials locally. Change the chat only after an ID
			// has been selected from the composer, even on first setup.
			_, err := llm.New(cfg)
			return err
		}
	}
	reset := llm.ResolveProvider(cfg) != llm.ResolveProvider(p.LLMConfig()) || r.key != ""
	if reset {
		cfg.ServiceTier = ""
	}
	if err := p.ConfigureLLM(cfg); err != nil {
		return err
	}
	if reset {
		c.models = nil
	}
	return nil
}

func (w *workspace) inspect(ctx context.Context, name, arg string) (string, error) {
	return w.readInspection(ctx, request{action: name, value: arg}, &event{})
}

func (w *workspace) readInspection(ctx context.Context, r request, out *event) (string, error) {
	name, arg := r.action, r.value
	p := w.active.proc
	args := map[string]any{}
	switch name {
	case "git_status":
	case "git_diff":
		args["staged"] = arg == "staged"
	case "grep":
		args["pattern"], args["literal"], args["ignoreCase"] = arg, true, true
	case "glob":
		if arg == "" {
			arg = "**/*"
		}
		args["pattern"] = arg
	case "read_file":
		args["absolutePath"] = w.path(arg)
		if r.match != nil {
			out.lineOffset = max(0, r.line-1-8)
			args["startLine"], args["endLine"] = out.lineOffset+1, out.lineOffset+200
		}
	default:
		return "", errors.New("unknown inspector")
	}
	if p.Rule(name) != "" {
		return "", fmt.Errorf("%s is restricted by this thread’s permissions", name)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tc := tools.Context{RootDir: w.root, Config: config.Load(w.root), GitIgnore: project.NewGitIgnoreChecker(w.root), Ctx: ctx}
	if name == "glob" && r.chooser != nil {
		tc.OnGlobFiles = func(paths []string) {
			for _, path := range paths {
				if len(out.paths) >= 20000 {
					out.more = true
					break
				}
				rel, err := filepath.Rel(w.root, path)
				if err == nil && filepath.IsLocal(rel) && !strings.ContainsAny(rel, "\r\n\t") && clean(rel) == rel {
					out.paths = append(out.paths, rel)
				}
			}
		}
	}
	if name == "grep" {
		tc.OnGrepMatch = func(path string, line int, preview string) {
			rel, err := filepath.Rel(w.root, path)
			if err == nil && filepath.IsLocal(rel) && !strings.ContainsAny(rel, "\r\n\t") && clean(rel) == rel {
				out.matches = append(out.matches, projectMatch{rel, line, clean(preview)})
			}
		}
	}
	result := tools.RunReadOnly(tc, name, raw)
	body := clean(result.LLMResult)
	// A long line above a hit can exhaust the reader's 64 KiB budget.
	// Retry at the hit with the same permissions, deadline and size limit.
	if r.match != nil && out.lineOffset < r.line-1 && (result.Failed || !r.match.matches(body, out.lineOffset)) {
		out.lineOffset = r.line - 1
		args["startLine"] = r.line
		raw, err = json.Marshal(args)
		if err != nil {
			return "", err
		}
		result = tools.RunReadOnly(tc, name, raw)
		body = clean(result.LLMResult)
	}
	if result.Failed {
		return "", errors.New(result.Display + " · " + result.LLMResult)
	}
	if name == "glob" && result.LLMResult == "" {
		return "No matching files.", nil
	}
	if name == "read_file" && strings.Count(body, "\n") != strings.Count(result.LLMResult, "\n") {
		return "", errors.New("Redaction changed the line numbers. Choose a smaller range with /attach.")
	}
	if r.match != nil && !r.match.matches(body, out.lineOffset) {
		return "", errors.New("This result changed. Search again to see the current line.")
	}
	return body, nil
}
func (w *workspace) path(s string) string {
	if filepath.IsAbs(s) {
		return s
	}
	return filepath.Join(w.root, s)
}

func (w *workspace) run(ctx context.Context, r request, b *bridge) error {
	if r.action == "project" {
		return w.switchProject(ctx, r, b)
	}
	if r.action == "open" || r.action == "navigate" || r.action == "start" {
		if r.action == "start" {
			w.list()
		}
		if r.value == "" && !r.resumeDraft {
			delete(w.choices, "")
		}
		if err := w.open(r.value); err != nil {
			return err
		}
		w.history(b, false)
		if h := r.hit; h != nil {
			if w.active.updated != h.Updated {
				return errors.New("Saved chat changed. Search again.")
			}
			for w.cursor != nil && w.cursor.Before() > h.Index {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				w.history(b, true)
			}
		}
		return nil
	}
	if w.active == nil {
		return errors.New("open a project thread first")
	}
	p := w.active.proc
	switch r.action {
	case "project-action":
		return w.runAction(ctx, r.script, b)
	case "preview-thread":
		rows, err := session.PreviewMessages(w.root, r.value)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("no saved messages to preview")
		}
		out := event{kind: "preview-thread"}
		for _, row := range rows {
			role := "Assistant"
			if row.Role == "user" {
				role = "You"
			}
			out.messages = append(out.messages, entry{role: role, body: row.Excerpt})
		}
		b.emit(out)
		return nil
	case "organize":
		return w.organizeThread(r.organize, b)
	case "older":
		if w.cursor != nil {
			w.history(b, true)
		}
		return nil
	case "refresh":
		w.list()
		return nil
	case "fork", "edit-prompt":
		if r.action == "edit-prompt" && r.fork == nil {
			return errors.New("Select an earlier text prompt to edit.")
		}
		id := session.NewID()
		if err := app.SaveThrough(p, id, w.active.id, r.fork); err != nil {
			return err
		}
		w.list()
		if choice, ok := w.choices[draftKey(w.active.thread)]; ok {
			w.choices[id] = choice
		}
		if err := w.open(id); err != nil {
			return err
		}
		w.history(b, false)
		return nil
	case "catalog":
		if !slices.Contains(llm.ProviderNames(), r.provider) {
			return errors.New("choose a provider first")
		}
		cfg, err := llm.ConfigForModel(p.LLMConfig(), r.provider, p.LLMConfig().Model)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		models, err := llm.ListModels(ctx, cfg)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return errors.New("Model search timed out. Retry or enter an ID.")
			}
			return fmt.Errorf("Retry or enter a model ID (%w)", err)
		}
		if len(models) == 0 {
			return errors.New("No compatible models found. Enter a model ID.")
		}
		slices.SortFunc(models, func(a, b llm.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
		if r.provider == llm.ResolveProvider(p.LLMConfig()) {
			w.active.models = models
		}
		catalog := llm.ModelCatalog{Models: models}
		b.emit(event{kind: "catalog", catalog: &catalog})
		return nil
	case "connect":
		return w.active.configure(r)
	case "phone-model":
		if r.phoneConfig == nil {
			return errors.New("missing model configuration")
		}
		if err := p.ConfigureLLM(*r.phoneConfig); err != nil {
			return err
		}
		w.rememberModel()
		return nil
	case "model", "effort", "fast":
		if err := w.active.configure(r); err != nil {
			return err
		}
		w.rememberModel()
		return nil
	case "attach":
		if len(r.extras.lines) >= 3 {
			return errors.New("remove a selection before adding another (three per prompt)")
		}
		line, err := p.SelectLines(ctx, r.value)
		if err == nil {
			b.emit(event{kind: "attached", selection: line})
		}
		return err
	case "git_status", "git_diff", "glob", "read_file", "grep":
		out := event{kind: "inspect", name: r.action}
		body, err := w.readInspection(ctx, r, &out)
		if err == nil {
			out.text = body
			b.emit(out)
		}
		return err
	}
	b.bind(p)
	persist := false
	var err error
	switch r.action {
	case "browser":
		out, err := p.Browse(ctx, r.browser)
		if err != nil {
			return err
		}
		switch r.browser.Action {
		case "close":
			b.emit(event{kind: "browser"})
		case "console", "network":
			b.emit(event{kind: "browserLog", name: r.browser.Action, text: clean(out)})
		default:
			return b.refreshBrowser(p)
		}
		return nil
	case "explore":
		b.manualID = ""
		answer, err := p.Explore(ctx, r.value, b)
		if b.manualID == "" {
			return err // Declined before starting.
		}
		state := "completed"
		if err != nil {
			state = "failed"
			if ctx.Err() != nil {
				state = "cancelled"
			} else {
				answer = strings.TrimSpace(err.Error() + "\n" + answer)
			}
		}
		result := agent.SubagentProgress{Index: -1, ID: b.manualID, Task: clean(r.value), State: state, Report: clean(answer)}
		b.emit(event{kind: "child", child: result})
		c := w.active
		c.reports = append(c.reports, result)
		if len(c.reports) > manualReportLimit {
			c.reports = slices.Clone(c.reports[len(c.reports)-manualReportLimit:])
		}
		return err
	case "query":
		if !p.Connected() {
			return p.SetupError()
		}
		extra, problem := r.extras.verify(ctx, w)
		if problem != nil {
			b.emit(event{kind: "rejected"})
			return problem
		}
		b.emit(event{kind: "You", text: clean(r.value), fork: p.PromptPoint(r.value)})
		release := r.mailbox.bind(p)
		_, err = p.ProcessWithContext(ctx, r.value, b, extra)
		release()
		persist = true
	case "review":
		var reply string
		reply, err = p.Review(ctx, r.value, b)
		if err == nil {
			b.emit(event{kind: "Cool-Code", text: clean(reply), fork: p.ReviewPoint(r.value, reply)})
		}
	case "image":
		path, q, _ := strings.Cut(r.value, " ")
		if q == "" {
			return errors.New("use /image path.png question")
		}
		b.user("[Image] " + q)
		_, err = p.ProcessAttachment(ctx, w.path(path), q, b, !r.originalSize)
		persist = true
	case "btw":
		var answer string
		answer, err = p.PrepareAside()(ctx, r.value)
		if err == nil {
			b.line("aside-answer", answer)
		}
	case "budget":
		if r.value != "" {
			if !slices.Contains(p.PinnedFiles(), r.value) {
				return errors.New("file is no longer pinned")
			}
			p.UnpinFile(r.value)
			if err := w.save(); err != nil {
				return fmt.Errorf("unpinned locally only: %w", err)
			}
		}
		b.emit(event{kind: "budget", budget: &budgetView{p.RequestBudget(), p.PinnedFiles()}})
	case "context":
		b.note(p.BudgetDetails() + "\nPinned files\n" + strings.Join(p.PinnedFiles(), "\n"))
	case "tools":
		b.note(p.ToolMenu(r.value))
	case "checks":
		b.note(p.Checks(r.value))
	case "permissions":
		before := p.InheritedDenials()
		b.note(p.Permissions(strings.Fields(r.value)))
		persist = w.active.updated != "" && !slices.Equal(before, p.InheritedDenials())
	case "checkpoint":
		b.note(p.EditCheckpoint(r.value))
	case "compact":
		var note string
		switch r.value {
		case "preview":
			note = p.CompactPreview()
		case "draft":
			note = p.DraftSummary(ctx)
		case "apply":
			note = p.ApplyDraft()
			persist = true
		case "undo", "forget":
			note = p.UndoCompaction(r.value == "forget")
			persist = true
		case "":
			note = p.Compact(ctx)
			persist = true
		default:
			return errors.New("use /compact preview, draft, apply, undo or forget")
		}
		if persist {
			w.history(b, false)
		}
		b.note(note)
	case "pin", "unpin", "add-dir":
		if r.value == "" {
			return errors.New("supply a project path")
		}
		path := w.path(r.value)
		switch r.action {
		case "pin":
			err = p.PinFile(path)
		case "unpin":
			p.UnpinFile(path)
		case "add-dir":
			_, err = p.AddDir(r.value)
		}
		if err == nil {
			persist = true
			b.note("Pinned files\n" + strings.Join(p.PinnedFiles(), "\n") + "\nAdditional directories\n" + strings.Join(p.ExtraDirs(), "\n"))
		}
	default:
		return errors.New("unknown command. Use /help to see desktop commands")
	}
	if persist {
		err = errors.Join(err, w.save())
	}
	return err
}
