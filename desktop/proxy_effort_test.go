package main

import (
	"slices"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/config"
)

func TestProxyReasoningOptions(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  []string
	}{
		{"gpt-6-astra", []string{"default", "low", "medium", "high", "xhigh", "max"}},
		{"gpt-6.3-astra", []string{"default", "low", "medium", "high", "xhigh", "max"}},
		{"gpt-5.6-luna", []string{"default", "low", "medium", "high", "xhigh", "max"}},
		{"codex-auto-review", []string{"default", "low", "medium", "high", "xhigh"}},
		{"private", []string{"default", "minimal", "low", "medium", "high", "xhigh"}},
	} {
		s, _ := keyboard(t)
		s.info = info{provider: "cliproxy", model: tc.model, effort: "high", connected: true}
		s.openModelMenu(true)
		if got := s.modelOptions(); !slices.Equal(got, tc.want) || got[s.modelMenu.index] != "high" {
			t.Errorf("%s options %v, cursor %d", tc.model, got, s.modelMenu.index)
		}
	}
	cfg := config.LLM{Provider: "cliproxy", Model: "gpt-6-astra"}
	applyDefaultEffort(&cfg, "max")
	if cfg.ReasoningEffort != "max" {
		t.Error("missing max default")
	}
	applyDefaultEffort(&cfg, "minimal")
	if cfg.ReasoningEffort != "max" {
		t.Error("unsupported minimal replaced a valid default")
	}
}
