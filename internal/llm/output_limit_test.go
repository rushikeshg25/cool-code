package llm

import "testing"

func TestOutputLimit(t *testing.T) {
	for _, tc := range []struct{ configured, requested, want int }{
		{4096, 2048, 2048}, {1024, 2048, 1024}, {4096, 0, 4096}, {0, 2048, 2048},
	} {
		req := Request{MaxTokens: tc.requested}
		base := baseProvider{maxTokens: tc.configured}
		openAI, _ := (&openaiProvider{base}).buildBody(req)
		anthropic, _ := (&anthropicProvider{base}).buildBody(req)
		google := (&googleProvider{base}).buildBody(req)
		generation, _ := google["generationConfig"].(map[string]any)
		base.kind = "openrouter"
		router, _ := (&openaiProvider{base}).buildBody(req)
		for name, got := range map[string]any{"openai": openAI["max_completion_tokens"], "openrouter": router["max_tokens"], "google": generation["maxOutputTokens"], "anthropic": anthropic["max_tokens"]} {
			if got != tc.want {
				t.Errorf("%s: configured %d, requested %d, sent %v, want %d", name, tc.configured, tc.requested, got, tc.want)
			}
		}
	}
}

func TestOutputLimitCLIProxy(t *testing.T) {
	p := &openaiProvider{baseProvider{kind: "cliproxy", maxTokens: 4096}}
	body, _ := p.buildBody(Request{MaxTokens: 2048})
	if body["max_completion_tokens"] != 2048 {
		t.Fatal("proxy ignored the compaction output limit")
	}
}
