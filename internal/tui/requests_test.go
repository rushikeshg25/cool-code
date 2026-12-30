package tui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPermissionsAndEffortRequests(t *testing.T) {
	testPermissionsAndEffortRequests(t, "openai")
	testPermissionsAndEffortRequests(t, "openrouter")
}

// Exercise slash commands through the real provider adapter without using an account.
func testPermissionsAndEffortRequests(t *testing.T, provider string) {
	t.Helper()
	type request struct {
		Effort    *string `json:"reasoning_effort"`
		Reasoning *struct{ Effort string }
		Messages  []struct{ Role, Content string }
		Tools     []struct{ Function struct{ Name string } }
	}
	captures := make(chan request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		captures <- body
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	}))
	defer server.Close()
	m := newTestModel(t)
	defer m.proc.Close()
	cfg := m.proc.LLMConfig()
	cfg.Provider, cfg.Model = provider, "gpt-test"
	cfg.BaseURL, cfg.APIKeyEnv = server.URL+"/v1", "TEST_PROVIDER_KEY"
	t.Setenv(cfg.APIKeyEnv, "test-only")
	if err := m.proc.ConfigureLLM(cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd, level  string
		edit, shell bool
	}{
		{"/permissions", "high", true, true},
		{"/permissions deny edit_file", "low", false, true},
		{"/permissions deny shell_command", "minimal", false, false},
		{"/permissions reset edit_file", "medium", true, false},
		{"/permissions ask shell_command", "xhigh", true, true},
		{"/permissions reset shell_command", "default", true, true},
	} {
		m = typeLine(t, m, tc.cmd)
		m = typeLine(t, m, "/effort "+tc.level)
		if _, err := m.proc.ProcessQuery(context.Background(), "hello", nil); err != nil {
			t.Fatal(err)
		}
		body := <-captures
		got := ""
		if body.Effort != nil {
			got = *body.Effort
		}
		if provider == "openrouter" && body.Reasoning != nil {
			got = body.Reasoning.Effort
		}
		if tc.level == "default" {
			if body.Effort != nil || body.Reasoning != nil {
				t.Fatal("default did not clear effort")
			}
		} else if got != tc.level || (provider == "openrouter") != (body.Effort == nil) {
			t.Fatalf("%s effort %q, want %q", provider, got, tc.level)
		}
		if len(body.Messages) == 0 || body.Messages[0].Role != "system" || strings.Contains(body.Messages[0].Content, " MODE]") || !strings.Contains(body.Messages[0].Content, "Follow the user's intent") {
			t.Fatalf("%s did not update system message", tc.cmd)
		}
		names := map[string]bool{}
		for _, tool := range body.Tools {
			names[tool.Function.Name] = true
		}
		if !names["read_file"] || names["edit_file"] != tc.edit || names["shell_command"] != tc.shell {
			t.Fatalf("wrong tools after %s", tc.cmd)
		}
	}
}
