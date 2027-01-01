package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

// Configure runs on the local owner. Network handlers never touch a processor.
func (h *Host) Configure(cfg config.LLM, rule func(string) string) {
	blocked := map[string]bool{}
	for _, name := range []string{"glob", "read_file", "git_diff"} {
		blocked[name] = rule(name) != ""
	}
	h.mu.Lock()
	if llm.ResolveProvider(h.cfg) != llm.ResolveProvider(cfg) || h.cfg.BaseURL != cfg.BaseURL {
		h.models = nil
	}
	h.cfg, h.blocked = cfg, blocked
	h.mu.Unlock()
	h.Model(cfg.Model, cfg.ReasoningEffort, cfg.ServiceTier != "")
}

func efforts(cfg config.LLM) []string {
	provider := llm.ResolveProvider(cfg)
	if provider == "google" || provider == "anthropic" {
		return nil
	}
	return []string{"minimal", "low", "medium", "high", "xhigh"}
}

// Model changes are limited to this connection. Never accept a remote key,
// provider, endpoint, command line, filesystem root or permission setting.
func (h *Host) Selection(a Action, current config.LLM) (config.LLM, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cfg := current
	switch a.Op {
	case "model":
		if !slices.ContainsFunc(h.models, func(m llm.ModelInfo) bool { return m.ID == a.Value && m.Provider == llm.ResolveProvider(cfg) }) {
			return cfg, errors.New("choose a listed model")
		}
		cfg.Model = a.Value
		cfg.ServiceTier = ""
		if !slices.Contains(efforts(cfg), cfg.ReasoningEffort) {
			cfg.ReasoningEffort = ""
		}
	case "effort":
		if a.Value != "" && !slices.Contains(efforts(cfg), a.Value) {
			return cfg, errors.New("unavailable reasoning level")
		}
		cfg.ReasoningEffort = a.Value
	case "fast":
		cfg.ServiceTier = ""
		if a.Value == "on" {
			cfg.ServiceTier = llm.FastTier(cfg, h.models)
			if cfg.ServiceTier == "" {
				return cfg, errors.New("Fast is unavailable")
			}
		}
	}
	return cfg, nil
}

func (h *Host) execute(ctx context.Context, a Action) (any, error) {
	h.mu.Lock()
	valid := h.state.Session != "" && a.Session == h.state.Session && a.Turn == h.state.Turn
	cfg, blocked := h.cfg, h.blocked
	h.mu.Unlock()
	if !valid {
		return nil, ErrStale
	}
	switch a.Op {
	case "files", "read", "diff", "models", "threads":
		select {
		case h.inspect <- struct{}{}:
			defer func() { <-h.inspect }()
		default:
			return nil, ErrBusy
		}
		switch a.Op {
		case "models":
			catalog, err := llm.ListModels(ctx, cfg)
			if err != nil {
				catalog = nil
			}
			h.mu.Lock()
			if a.Session != h.state.Session || cfg.Model != h.cfg.Model || cfg.BaseURL != h.cfg.BaseURL || llm.ResolveProvider(cfg) != llm.ResolveProvider(h.cfg) {
				h.mu.Unlock()
				return nil, ErrStale
			}
			h.models = catalog
			h.mu.Unlock()
			ids := []string{}
			for _, m := range catalog {
				if m.Provider == llm.ResolveProvider(cfg) && m.ID != "" {
					ids = append(ids, clean(m.ID))
				}
			}
			return map[string]any{"models": ids, "efforts": efforts(cfg), "fast": llm.FastTier(cfg, catalog) != "", "unavailable": err != nil}, nil
		case "threads":
			var rows []map[string]string
			for _, d := range session.List(h.root) {
				if len(d.ExtraDirs) != 0 || d.MessageCount == 0 {
					continue
				}
				title := d.UpdatedAt
				var msgs []struct{ Role, Text string }
				if json.Unmarshal(d.Messages, &msgs) == nil {
					for _, m := range msgs {
						if m.Role == "user" && !strings.HasPrefix(m.Text, "[SYSTEM:") {
							title = fmt.Sprintf("%.96s", clean(m.Text))
							break
						}
					}
				}
				rows = append(rows, map[string]string{"id": d.ID, "title": title})
				if len(rows) >= 80 {
					break
				}
			}
			return map[string]any{"threads": rows}, nil
		default:
			return h.inspectProject(ctx, a, blocked)
		}
	}
	if a.Op == "open" {
		d, err := session.Resolve(h.root, a.Value)
		if err != nil || len(d.ExtraDirs) > 0 {
			return nil, errors.New("select a saved chat for this project without extra directories")
		}
	}
	req := &Request{Action: a, reply: make(chan error, 1), ctx: ctx}
	select {
	case h.input <- req:
	case <-h.ctx.Done():
		return nil, ErrStale
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case err := <-req.reply:
		return map[string]bool{"ok": err == nil}, err
	case <-h.ctx.Done():
		return nil, ErrStale
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (h *Host) inspectProject(ctx context.Context, a Action, blocked map[string]bool) (any, error) {
	tc := tools.Context{RootDir: h.root, Config: config.Load(h.root), GitIgnore: project.NewGitIgnoreChecker(h.root), Ctx: ctx}
	args := map[string]any{}
	name := "git_diff"
	files := []string{}
	switch a.Op {
	case "files":
		name = "glob"
		args["pattern"] = "**/*"
		query := strings.ToLower(a.Value)
		tc.OnGlobFiles = func(paths []string) {
			for _, path := range paths {
				rel, err := filepath.Rel(h.root, path)
				if err == nil && filepath.IsLocal(rel) && strings.Contains(strings.ToLower(rel), query) && clean(rel) == rel {
					files = append(files, rel)
				}
				if len(files) == 250 {
					break
				}
			}
		}
	case "read":
		if !visibleFile(a.Value, tc) {
			return nil, errors.New("choose a project file")
		}
		name = "read_file"
		args["absolutePath"] = filepath.Join(h.root, a.Value)
	case "diff":
		args["staged"] = a.Value == "staged"
	}
	if blocked == nil || blocked[name] {
		return nil, errors.New("restricted by local tool permissions")
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	res := tools.RunReadOnly(tc, name, raw)
	if res.Failed {
		return nil, errors.New(clean(res.LLMResult))
	}
	return map[string]any{"text": clean(res.LLMResult), "files": files}, nil
}

// The phone may only open paths visible to the project browser, including
// after resolving a symlink. A client-supplied path is never trusted.
func visibleFile(path string, tc tools.Context) bool {
	if !filepath.IsLocal(path) {
		return false
	}
	abs, reason := tools.ResolveReadPath(filepath.Join(tc.RootDir, path), tc)
	if reason != "" {
		return false
	}
	root, err := filepath.EvalSymlinks(tc.RootDir)
	if err != nil {
		return false
	}
	target, err := filepath.Rel(root, abs)
	if err != nil || !filepath.IsLocal(target) {
		return false
	}
	for _, p := range []string{path, target} {
		if tc.GitIgnore(filepath.ToSlash(p)) {
			return false
		}
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if strings.HasPrefix(part, ".") {
				return false
			}
		}
	}
	return true
}
