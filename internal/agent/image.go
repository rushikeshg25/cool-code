package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

func (p *Processor) ProcessImage(ctx context.Context, path, query string, r Reporter) (string, error) {
	if p.provider == nil || !llm.SupportsImages(p.provider.Name(), p.provider.Model()) {
		return "", errors.New("image support unknown for this model. Nothing sent. Choose a supported model or describe the screenshot in text")
	}
	if p.Rule("view_image") != "" || p.Rule("read_file") != "" {
		return "", errors.New("image attachment blocked by session permissions")
	}
	if strings.TrimSpace(query) == "" {
		return "", errors.New("include a question about the selected image")
	}
	tc := p.toolCtx
	tc.Ctx = ctx
	data, mime, err := tools.SelectedImage(tc, path)
	if err != nil {
		return "", err
	}
	image := &llm.InlineImage{MIME: mime, Data: base64.StdEncoding.EncodeToString(data)}
	return p.processQuery(ctx, "[User-selected image, available on this request only]\n"+query, r, image)
}
