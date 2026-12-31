package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

// The rest of the browser controls only apply to a live page. Keep them
// out of ordinary coding requests, including after the session closes.
var openBrowserDef = llm.ToolDef{
	Name:        "browser",
	Description: "Open an HTTP(S) URL in isolated Chrome for JavaScript or UI testing. Returns page text and enables mouse, keyboard and inspection tools.",
	Parameters: map[string]any{
		"type": "object", "properties": map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"navigate"}},
			"url":    map[string]any{"type": "string"},
		}, "required": []string{"action", "url"}},
}.WithCachedSize()

func (p *Processor) BrowserActive() bool {
	return p.toolCtx.Browser != nil && p.toolCtx.Browser.Active()
}

// CloseBrowser drops live page state before the terminal reuses a processor.
func (p *Processor) CloseBrowser() error {
	if p.toolCtx.Browser != nil {
		return p.toolCtx.Browser.Close()
	}
	return nil
}

// Browse sends an operator action through the same session rule and
// confirmation checks as a model tool call. Manual actions stay out of chat.
func (p *Processor) Browse(ctx context.Context, action tools.BrowserAction) (string, error) {
	b := p.toolCtx.Browser
	if b == nil {
		return "", errors.New("this thread has no browser")
	}
	if action.Action == "close" {
		return "", b.Close()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, err := json.Marshal(action)
	if err != nil {
		return "", err
	}
	if denied, reason := p.gate(llm.ToolCall{Name: "browser", Arguments: args}); denied {
		return "", errors.New(reason)
	}
	return b.Run(ctx, action)
}

// BrowserPreview captures only the local view of an already approved action.
func (p *Processor) BrowserPreview(ctx context.Context) (tools.BrowserPreview, error) {
	if p.Rule("browser") == "deny" || p.toolCtx.Browser == nil {
		return tools.BrowserPreview{}, errors.New("browser view unavailable for this thread")
	}
	return p.toolCtx.Browser.Preview(ctx)
}
