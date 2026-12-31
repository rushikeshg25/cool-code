package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/tools"
)

// ImagePromptPrefix records why the attachment is absent from saved history.
const ImagePromptPrefix = "[User-selected image, available on this request only]\n"

func (p *Processor) ProcessImage(ctx context.Context, path, query string, r Reporter) (string, error) {
	return p.processImage(ctx, path, query, r, tools.SelectedImage)
}

// ProcessAttachment applies desktop size preferences after permission checks.
func (p *Processor) ProcessAttachment(ctx context.Context, path, query string, r Reporter, resize bool) (string, error) {
	return p.processImage(ctx, path, query, r, func(tc tools.Context, name string) ([]byte, string, error) {
		return tools.SelectedAttachment(tc, name, resize)
	})
}
func (p *Processor) processImage(ctx context.Context, path, query string, r Reporter, load func(tools.Context, string) ([]byte, string, error)) (string, error) {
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
	data, mime, err := load(tc, path)
	if err != nil {
		return "", err
	}
	image := &llm.InlineImage{MIME: mime, Data: base64.StdEncoding.EncodeToString(data)}
	return p.processQuery(ctx, ImagePromptPrefix+query, r, image)
}
