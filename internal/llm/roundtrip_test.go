package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/config"
)

func TestGeminiSignedParallelCalls(t *testing.T) {
	t.Setenv("COOLCODE_API_KEY", "fixture")
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			const reply = `{"candidates":[{"content":{"parts":[{"text":"Checking."},{"functionCall":{"name":"lookup","args":{"x":1}},"thoughtSignature":"opaque+/="},{"functionCall":{"name":"lookup","args":{"x":2}}}]}}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":7,"thoughtsTokenCount":11}}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if stream {
					fmt.Fprintf(w, "data: %s\n\n", reply)
				} else {
					io.WriteString(w, reply)
				}
			}))
			defer srv.Close()
			p, err := New(config.LLM{Provider: "google", Model: "gemini-test", BaseURL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			var msg Message
			if stream {
				msg, err = p.(Streamer).Stream(t.Context(), Request{}, func(string) {})
			} else {
				msg, err = p.Complete(t.Context(), Request{})
			}
			if err != nil || len(msg.ToolCalls) != 2 {
				t.Fatalf("calls=%d err=%v", len(msg.ToolCalls), err)
			}
			if msg.Usage.Input != 5 || msg.Usage.Output != 18 {
				t.Errorf("usage = %+v", msg.Usage)
			}
			// Persist and restore a session before sending the tool results.
			data, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			var restored Message
			if err = json.Unmarshal(data, &restored); err != nil {
				t.Fatal(err)
			}
			req := Request{Messages: []Message{restored, {Role: RoleTool, ToolName: "lookup", Text: "one"}, {Role: RoleTool, ToolName: "lookup", Text: "two"}}}
			body := p.(*googleProvider).buildBody(req)
			parts := body["contents"].([]geminiContent)[0].Parts
			for i, part := range parts {
				raw, _ := json.Marshal(part)
				if strings.Contains(string(raw), `"thoughtSignature":"opaque+/="`) != (i == 1) {
					t.Errorf("signature lost or moved at part %d", i)
				}
			}
		})
	}
}

func TestProviderInBandErrors(t *testing.T) {
	t.Setenv("COOLCODE_API_KEY", "fixture")
	for _, name := range ProviderNames() {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				const body = `{"type":"error","error":{"code":429,"message":"quota exhausted"}}`
				if r.Header.Get("Accept") == "text/event-stream" {
					fmt.Fprintf(w, "event: error\ndata: %s\n\n", body)
				} else {
					io.WriteString(w, body)
				}
			}))
			defer srv.Close()
			p, err := New(config.LLM{Provider: name, Model: "test", BaseURL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Complete(context.Background(), Request{}); err == nil {
				t.Error("JSON error reported as success")
			}
			if _, err := p.(Streamer).Stream(t.Context(), Request{}, func(string) {}); err == nil {
				t.Error("stream error reported as success")
			}
		})
	}
}

func TestAnthropicTotalInputIncludesCache(t *testing.T) {
	const usage = `{"input_tokens":11,"output_tokens":5,"cache_read_input_tokens":23,"cache_creation_input_tokens":7}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "text/event-stream" {
			fmt.Fprintf(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":%s}}\n\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":8}}\n\n", usage)
		} else {
			fmt.Fprintf(w, `{"usage":%s,"content":[{"text":"ok","type":"text"}]}`, usage)
		}
	}))
	defer srv.Close()
	p := &anthropicProvider{baseProvider{model: "fixture", apiKey: "fixture", baseURL: srv.URL}}
	m, err := p.Complete(t.Context(), Request{})
	if err != nil || m.Usage.Input != 41 || m.Usage.Output != 5 {
		t.Errorf("complete = %+v, %v", m.Usage, err)
	}
	m, err = p.Stream(t.Context(), Request{}, func(string) {})
	if err != nil || m.Usage.Input != 41 || m.Usage.Output != 8 {
		t.Errorf("stream = %+v, %v", m.Usage, err)
	}
}
