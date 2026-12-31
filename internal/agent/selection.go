package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/tools"
)

// Preview and delivery use the same resolver, including for queued turns.
func (p *Processor) SelectLines(ctx context.Context, ref string) (tools.LineSelection, error) {
	if p.Rule("read_file") != "" {
		return tools.LineSelection{}, errors.New("line selection blocked by read_file permissions")
	}
	p.mu.Lock()
	tc := p.toolCtx
	p.mu.Unlock()
	tc.Ctx = ctx
	return tools.SelectLines(tc, ref)
}

func (p *Processor) VerifySelections(ctx context.Context, lines []tools.LineSelection) (string, error) {
	var out strings.Builder
	for _, old := range lines {
		next, err := p.SelectLines(ctx, old.Reference())
		if err != nil {
			return "", err
		}
		if next != old {
			return "", fmt.Errorf("%s changed. Remove and select the lines again to confirm.", old.Path)
		}
		fmt.Fprintf(&out, "\n\n[Selected project lines %s]\n%s", next.Reference(), next.Text)
		if out.Len() > tools.MaxTurnBytes {
			return "", errors.New("attachments exceed 24 KiB, remove a range")
		}
	}
	return out.String(), nil
}

// The transient text is joined to a copy of the first provider request only.
// The saved conversation, later turns and forks retain the question alone.
func (p *Processor) ProcessWithContext(ctx context.Context, query string, r Reporter, extra string) (string, error) {
	if len(extra) > tools.MaxTurnBytes {
		return "", errors.New("attached context exceeds 24 KiB")
	}
	return p.processPrompt(ctx, query, r, nil, extra)
}
