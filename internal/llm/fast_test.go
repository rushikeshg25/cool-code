package llm

import (
	"encoding/json"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/config"
)

func TestFastTierRequiresSupportAndExplicitOptIn(t *testing.T) {
	t.Setenv("COOLCODE_API_BASE_URL", "")
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("COOLCODE_API_KEY", "test")
	var cfg config.LLM
	if err := json.Unmarshal([]byte(`{"model":"gpt-6-astra","provider":"openai","serviceTier":"fast"}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if FastTier(cfg, nil) != "fast" || cfg.ServiceTier != "" {
		t.Fatal("incorrect public tier or project enabled fast mode")
	}
	cfg.BaseURL = "https://example.test/v1"
	if FastTier(cfg, nil) != "" {
		t.Fatal("custom endpoint inherited OpenAI availability")
	}
	for _, tier := range []string{"", "fast", "priority", "unknown"} {
		cfg.ServiceTier = tier
		p, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := p.(*openaiProvider).buildBody(Request{})
		got, ok := body["service_tier"]
		if ok != (tier == "fast" || tier == "priority") || ok && got != tier {
			t.Errorf("tier %q sent %v", tier, got)
		}
	}
	cfg.ServiceTier = "fast"
	next, err := ConfigForModel(cfg, "openai", "another-model")
	if err != nil || next.ServiceTier != "" {
		t.Fatal("fast mode leaked to a different model")
	}
	models := []ModelInfo{{Provider: "openai", ID: cfg.Model, FastTier: "priority"}}
	if FastTier(cfg, models) != "priority" || FastTier(next, models) != "" {
		t.Fatal("failed to scope advertised tier")
	}
	cfg.Provider = "openrouter"
	if FastTier(cfg, models) != "" {
		t.Fatal("unrelated provider offered fast mode")
	}
}
