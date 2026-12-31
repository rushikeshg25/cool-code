package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
)

// Exercise the actual print loop and file tool without external credentials.
// The fixture will only answer after the app sends back the local file value.
func TestPrintProviderToolRoundTrip(t *testing.T) {
	for _, name := range llm.ProviderNames() {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("COOLCODE_API_KEY", "fixture")
			t.Setenv("COOLCODE_API_BASE_URL", "")
			root := t.TempDir()
			t.Chdir(root)
			file := filepath.Join(root, "sample.txt")
			if err := os.WriteFile(file, []byte("fixture-value-47"), 0600); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				var req struct {
					Stream bool
					Tools  []struct {
						Name                 string
						Function             struct{ Name string }
						FunctionDeclarations []struct{ Name string }
					}
				}
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				if name == "google" {
					if !strings.HasSuffix(r.URL.Path, "/models/fixture:streamGenerateContent") || r.URL.Query().Get("alt") != "sse" {
						t.Error("invalid Gemini streaming route")
					}
				} else if !req.Stream {
					t.Error("expected a streaming request")
				}
				tools := map[string]bool{}
				for _, tool := range req.Tools {
					tools[tool.Name] = true
					tools[tool.Function.Name] = true
					for _, fn := range tool.FunctionDeclarations {
						tools[fn.Name] = true
					}
				}
				if !tools["tool_search"] || !tools["read_file"] || tools["git_history"] {
					t.Error("unexpected compact tool set")
				}
				index := calls.Add(1)
				if index > 2 {
					w.WriteHeader(400)
					return
				}
				if index == 2 && !strings.Contains(string(raw), "fixture-value-47") {
					t.Error("missing tool result")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				send := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b) }
				args := map[string]string{"absolutePath": file}
				argJSON, _ := json.Marshal(args)
				switch name {
				case "google":
					part := map[string]any{"text": "verified"}
					if index == 1 {
						part = map[string]any{"functionCall": map[string]any{"name": "read_file", "args": args}, "thoughtSignature": "signed-47"}
					} else if !strings.Contains(string(raw), "signed-47") {
						t.Error("lost the Gemini signature")
					}
					send(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{part}}}}})
				case "anthropic":
					if index == 1 {
						send(map[string]any{"type": "content_block_start", "content_block": map[string]string{"type": "tool_use", "name": "read_file", "id": "ref"}})
						send(map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "input_json_delta", "partial_json": string(argJSON)}})
					} else {
						if !strings.Contains(string(raw), `"tool_use_id":"ref"`) {
							t.Error("lost tool ID")
						}
						send(map[string]any{"type": "content_block_start", "content_block": map[string]string{"type": "text"}})
						send(map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": "verified"}})
					}
					send(map[string]string{"type": "content_block_stop"})
				default:
					delta := map[string]any{"content": "verified"}
					if index == 1 {
						delta = map[string]any{"tool_calls": []any{map[string]any{"id": "ref", "function": map[string]string{"name": "read_file", "arguments": string(argJSON)}}}}
					} else if !strings.Contains(string(raw), `"tool_call_id":"ref"`) {
						t.Error("lost tool ID")
					}
					send(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
				}
			}))
			defer srv.Close()
			if err := config.SetGlobalModel(config.LLM{Provider: name, Model: "fixture", BaseURL: srv.URL}); err != nil {
				t.Fatal(err)
			}
			out, err := os.CreateTemp(t.TempDir(), "output")
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			original := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = original }()
			if err := runPrint(rootFlags{printJSON: true, compactTools: true}, []string{"Read sample.txt."}); err != nil {
				t.Fatal(err)
			}
			if _, err = out.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			var result struct {
				Result string
				Tools  []string
			}
			if err = json.NewDecoder(out).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Result != "verified" || len(result.Tools) != 1 || result.Tools[0] != "read_file" || calls.Load() != 2 {
				t.Fatalf("unexpected turn: %+v, calls=%d", result, calls.Load())
			}
		})
	}
}
