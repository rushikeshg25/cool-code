package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func (p *Processor) BrowserActive() bool {
	return p.toolCtx.Browser != nil && p.toolCtx.Browser.Active()
}

// Browse sends an operator action through the same mode, session rule, and
// confirmation checks as a model tool call. Manual actions stay out of chat.
func (p *Processor) Browse(ctx context.Context, action tools.BrowserAction) (string, error) {
	b := p.toolCtx.Browser
	if b == nil {
		return "", errors.New("this thread has no browser")
	}
	if action.Action == "close" {
		return "", b.Close()
	}
	if p.Mode() != types.ModeAgent {
		return "", errors.New("switch to Agent mode to use the browser")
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
	if p.Mode() != types.ModeAgent || p.Rule("browser") == "deny" || p.toolCtx.Browser == nil {
		return tools.BrowserPreview{}, errors.New("browser view unavailable for this thread")
	}
	return p.toolCtx.Browser.Preview(ctx)
}
