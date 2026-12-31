package llm

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/config"
)

// TestLiveToolRoundTrip is opt-in. Each named model gets at most two
// completions. Only a synthetic tool is offered. No project data is sent.
func TestLiveToolRoundTrip(t *testing.T) {
	name := os.Getenv("COOLCODE_LIVE_PROVIDER")
	ids := os.Getenv("COOLCODE_LIVE_MODELS")
	if name == "" && ids == "" {
		t.Skip("set COOLCODE_LIVE_PROVIDER and COOLCODE_LIVE_MODELS to enable paid requests")
	}
	if !slices.Contains(ProviderNames(), name) || ids == "" {
		t.Fatal("specify one supported provider and a comma-separated model list")
	}
	for _, id := range strings.Split(ids, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			t.Fatal("empty model ID")
		}
		t.Run(id, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			provider, err := New(config.LLM{Provider: name, Model: id})
			if err != nil {
				t.Fatal(err)
			}
			req := Request{
				MaxTokens: 512,
				Messages:  []Message{{Role: RoleUser, Text: "Call lookup once with key test. Return only the exact value it gives you."}},
				Tools: []ToolDef{{
					Name:        "lookup",
					Description: "Returns a short value for a key.",
					Parameters: map[string]any{
						"type":       "object",
						"properties": map[string]any{"key": map[string]any{"type": "string"}},
						"required":   []string{"key"},
					},
				}},
			}
			start := time.Now()
			first, err := provider.(Streamer).Stream(ctx, req, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			if len(first.ToolCalls) != 1 || first.ToolCalls[0].Name != "lookup" {
				t.Fatal("expected one lookup call")
			}
			call := first.ToolCalls[0]
			var args struct{ Key string }
			if call.ID == "" || json.Unmarshal(call.Arguments, &args) != nil || args.Key != "test" {
				t.Fatal("invalid tool ID or arguments")
			}
			const value = "CEDAR-7913"
			req.Messages = append(req.Messages, first, Message{Role: RoleTool, ToolCallID: call.ID, ToolName: call.Name, Text: value})
			var streamed strings.Builder
			final, err := provider.(Streamer).Stream(ctx, req, func(s string) { streamed.WriteString(s) })
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(final.Text) != value || final.Text != streamed.String() || len(final.ToolCalls) != 0 {
				t.Fatal("stream did not return the tool value exactly")
			}
			t.Logf("ms=%d input=%d output=%d", time.Since(start).Milliseconds(), first.Usage.Input+final.Usage.Input, first.Usage.Output+final.Usage.Output)
		})
	}
}

// TestLiveCatalog checks discovery without sending a generation request.
func TestLiveCatalog(t *testing.T) {
	name := os.Getenv("COOLCODE_LIVE_CATALOG")
	if name == "" {
		t.Skip("set COOLCODE_LIVE_CATALOG to a provider name")
	}
	if !slices.Contains(ProviderNames(), name) {
		t.Fatal("unsupported provider")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	models, err := ListModels(ctx, config.LLM{Provider: name, Model: "discovery"})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) == 0 {
		t.Fatal("no chat models returned")
	}
	t.Logf("%d chat models", len(models))
	for _, m := range models {
		if m.Provider != name || m.ID == "" {
			t.Fatal("invalid catalog entry")
		}
	}
}
