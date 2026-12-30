package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImageRequestEncoding(t *testing.T) {
	req := Request{Messages: []Message{{Role: RoleUser, Text: "what changed", Image: &InlineImage{MIME: "image/png", Data: "cGl4ZWxz"}}}}
	open, _ := (&openaiProvider{}).buildBody(req)
	anthropic, _ := (&anthropicProvider{}).buildBody(req)
	google := (&googleProvider{}).buildBody(req)
	for want, body := range map[string]any{"image_url": open, "media_type": anthropic, "inlineData": google} {
		raw, err := json.Marshal(body)
		if err != nil || !strings.Contains(string(raw), want) || !strings.Contains(string(raw), "cGl4ZWxz") || !strings.Contains(string(raw), "what changed") {
			t.Errorf("invalid %s request: %v", want, err)
		}
	}
	if SupportsImages("unknown", "gpt-4o") || SupportsImages("openai", "text-only") || !SupportsImages("openrouter", "anthropic/claude-sonnet-4") {
		t.Fatal("unexpected image capability")
	}
}
