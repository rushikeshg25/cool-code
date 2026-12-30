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
	"github.com/rushikeshg25/cool-code/internal/types"
)

type thread struct{ id, title, updated string }
type chat struct {
	thread
	proc    *agent.Processor
	reports []entry
}

// Explicit choices outlive the two-processor cache, but never include
// credentials, endpoints, permission rules or a grant to run commands.
type modelChoice struct{ provider, model, effort string }

type workspace struct {
	choices          map[string]modelChoice
	root             string
	active, previous *chat
	chats            []thread
	cursor           *agent.TranscriptCursor
}

func (w *workspace) close() {
	for _, c := range []*chat{w.active, w.previous} {
		if c != nil {
			c.proc.Close()
		}
	}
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
				return short(security.SanitizeLine(security.Redact(m.Text)), 90)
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
	w.chats = nil
	for _, d := range session.List(w.root) {
		w.chats = append(w.chats, thread{d.ID, preview(d.Messages), d.UpdatedAt})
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
	if choice, ok := w.choices[id]; ok {
		selected, err := llm.ConfigForModel(cfg.LLM, choice.provider, choice.model)
		if err != nil {
			return fmt.Errorf("restore thread model: %w", err)
		}
		selected.ReasoningEffort = choice.effort
		cfg.LLM = selected
	}
	p, err := agent.New(w.root, cfg, agent.Options{Mode: types.ModeAgent, AllowMissingKey: true})
	if err != nil {
		return err
	}
	c := &chat{thread: thread{session.NewID(), "New thread", ""}, proc: p}
	if d != nil {
		if err := app.Restore(p, d); err != nil {
			p.Close()
			return err
		}
		for _, dir := range d.ExtraDirs {
			_, _ = p.AddDir(dir)
		}
		c.thread = thread{d.ID, preview(d.Messages), d.UpdatedAt}
	}
	if w.previous != nil {
		w.previous.proc.Close()
	}
	if w.active != nil && (w.active.id == c.id || w.active.updated == "") {
		w.active.proc.Close()
		w.active = nil
	}
	w.previous, w.active = w.active, c
	return nil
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
	c.updated = d.UpdatedAt
	c.title = preview(d.Messages)
	w.chats = slices.DeleteFunc(w.chats, func(t thread) bool { return t.id == c.id })
	w.chats = append([]thread{c.thread}, w.chats...)
	return nil
}

type info struct {
	active                    thread
	chats                     []thread
	status                    agent.Status
	provider, model, effort   string
	connected, actions, edits bool
	customConnection          bool
	testGrants                int
	browserActive             bool
	browserRule, exploreRule  string
	reports                   []entry
}

func (w *workspace) info() info {
	s := info{chats: slices.Clone(w.chats)}
	if c := w.active; c != nil {
		p := c.proc
		cfg := p.LLMConfig()
		s.active = c.thread
		s.status = p.GetStatus()
		s.provider = llm.ResolveProvider(cfg)
		s.model = cfg.Model
		s.effort = cfg.ReasoningEffort
		s.connected = p.Connected()
		s.customConnection = llm.UsesCustomConnection(cfg)
		s.testGrants = p.TestGrantCount()
		s.browserActive = p.BrowserActive()
		s.browserRule = p.Rule("browser")
		s.exploreRule = p.Rule("spawn_agent")
		s.reports = slices.Clone(c.reports)
		s.actions, s.edits = p.ApprovalChecks()
	}
	return s
}

type request struct {
	action, value, provider, key string
	resumeDraft                  bool
	browser                      tools.BrowserAction
}

func supportsEffort(provider string) bool { return provider != "google" && provider != "anthropic" }

func configure(p *agent.Processor, r request) error {
	cfg := p.LLMConfig()
	if r.action == "effort" {
		if r.value == "default" {
			r.value = ""
		}
		if !config.ValidReasoningEffort(r.value) || r.value != "" && !supportsEffort(llm.ResolveProvider(cfg)) {
			return errors.New("this provider cannot send that effort level")
		}
		cfg.ReasoningEffort = r.value
	} else {
		if !slices.Contains(llm.ProviderNames(), r.provider) || strings.TrimSpace(r.value) == "" {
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
	}
	return p.ConfigureLLM(cfg)
}

func (w *workspace) inspect(ctx context.Context, name, arg string) (string, error) {
	p := w.active.proc
	args := map[string]any{}
	switch name {
	case "git_status":
	case "git_diff":
		args["staged"] = arg == "staged"
	case "glob":
		if arg == "" {
			arg = "**/*"
		}
		args["pattern"] = arg
	case "read_file":
		args["absolutePath"] = w.path(arg)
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
	result := tools.RunReadOnly(tools.Context{RootDir: w.root, Config: config.Load(w.root), GitIgnore: project.NewGitIgnoreChecker(w.root), Ctx: ctx}, name, raw)
	if result.Failed {
		return "", errors.New(result.Display + " · " + result.LLMResult)
	}
	if name == "glob" && result.LLMResult == "" {
		return "No matching files.", nil
	}
	return clean(result.LLMResult), nil
}
func (w *workspace) path(s string) string {
	if filepath.IsAbs(s) {
		return s
	}
	return filepath.Join(w.root, s)
}

func (w *workspace) run(ctx context.Context, r request, b *bridge) error {
	if r.action == "open" || r.action == "start" {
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
		return nil
	}
	if w.active == nil {
		return errors.New("open a project thread first")
	}
	p := w.active.proc
	switch r.action {
	case "older":
		if w.cursor != nil {
			w.history(b, true)
		}
		return nil
	case "refresh":
		w.list()
		return nil
	case "fork":
		id := session.NewID()
		if err := app.Save(p, id); err != nil {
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
		b.note("Forked into an independent thread.")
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
			return fmt.Errorf("list %s models: %w", providerLabel(r.provider), err)
		}
		if len(models) == 0 {
			return errors.New("no compatible models returned. Enter a model ID manually")
		}
		slices.SortFunc(models, func(a, b llm.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
		catalog := llm.ModelCatalog{Models: models}
		b.emit(event{kind: "catalog", catalog: &catalog})
		return nil
	case "model", "effort":
		if err := configure(p, r); err != nil {
			return err
		}
		cfg := p.LLMConfig()
		if w.choices == nil {
			w.choices = make(map[string]modelChoice)
		}
		w.choices[draftKey(w.active.thread)] = modelChoice{llm.ResolveProvider(cfg), cfg.Model, cfg.ReasoningEffort}
		return nil
	case "mode":
		mode := types.AgentMode(r.value)
		if !mode.Valid() {
			return errors.New("choose Agent or Plan")
		}
		p.SetMode(mode)
		if w.active.updated != "" {
			return w.save()
		}
		return nil
	case "git_status", "git_diff", "glob", "read_file":
		body, err := w.inspect(ctx, r.action, r.value)
		if err == nil {
			b.emit(event{kind: "inspect", name: r.action, text: body})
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
		answer, err := p.Explore(ctx, r.value, b)
		if err != nil {
			msg := err.Error()
			if ctx.Err() != nil {
				msg = "Subagent stopped."
			}
			answer = strings.TrimSpace(msg + "\n" + answer)
		}
		c := w.active
		c.reports = append(c.reports, entry{clean(r.value), clean(answer), err != nil})
		if len(c.reports) > 20 {
			c.reports = slices.Clone(c.reports[len(c.reports)-20:])
		}
		return err
	case "query":
		if !p.Connected() {
			return p.SetupError()
		}
		b.user(r.value)
		_, err = p.ProcessQuery(ctx, r.value, b)
		persist = true
	case "review":
		var reply string
		reply, err = p.Review(ctx, r.value, b)
		if err == nil {
			b.Assistant(reply)
		}
	case "image":
		path, q, _ := strings.Cut(r.value, " ")
		if q == "" {
			return errors.New("use /image path.png question")
		}
		b.user("[Image] " + q)
		_, err = p.ProcessImage(ctx, w.path(path), q, b)
		persist = true
	case "btw":
		var answer string
		answer, err = p.PrepareAside()(ctx, r.value)
		if err == nil {
			b.note(answer)
		}
	case "context":
		b.note(p.BudgetDetails() + "\nPinned files\n" + strings.Join(p.PinnedFiles(), "\n"))
	case "tools":
		b.note(p.ToolMenu(r.value))
	case "checks":
		b.note(p.Checks(r.value))
	case "permissions":
		before := p.ReadOnly()
		b.note(p.Permissions(strings.Fields(r.value)))
		persist = w.active.updated != "" && before != p.ReadOnly()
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
