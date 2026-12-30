package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/creds"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func testWorkspace(t testing.TB) (*workspace, *bridge) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COOLCODE_API_KEY", "fixture")
	// Never connect to a real provider, including on a laptop with saved keys.
	t.Setenv("COOLCODE_API_BASE_URL", "http://127.0.0.1:1/v1")
	if err := config.SetGlobalLLM(config.LLM{Provider: fixtureProvider, Model: "gpt-5"}); err != nil {
		t.Fatal(err)
	}
	w := &workspace{root: t.TempDir()}
	t.Cleanup(w.close)
	b := &bridge{ctx: t.Context(), emit: func(event) {}}
	if err := w.run(t.Context(), request{action: "start"}, b); err != nil {
		t.Fatal(err)
	}
	return w, b
}

func TestProviderCatalog(t *testing.T) {
	if got := llm.ProviderNames(); !slices.Equal(got, expectedProviders) {
		t.Fatalf("unexpected provider list %v", got)
	}
	w, b := testWorkspace(t)
	err := w.run(t.Context(), request{action: "model", provider: fixtureProvider, value: "gpt-5", key: "new-key"}, b)
	if err == nil || creds.APIKey(fixtureProvider) != "" {
		t.Fatal("custom endpoint must not replace the saved provider key")
	}
	if err := w.run(t.Context(), request{action: "model", provider: "unknown", value: "gpt-5"}, b); err == nil {
		t.Fatal("accepted an unregistered provider")
	}
	if err := w.run(t.Context(), request{action: "effort", value: "maximum"}, b); err == nil {
		t.Fatal("accepted unsupported effort")
	}
}

func TestStreamAndResume(t *testing.T) {
	w, b := testWorkspace(t)
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var body struct {
			Effort string `json:"reasoning_effort"`
			Stream bool
			Model  string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/chat/completions" || !body.Stream || body.Model != "gpt-5" || body.Effort != "high" {
			t.Errorf("unexpected request at %s with %+v, %v", r.URL.Path, body, err)
		}
		out.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(out, "data: {\"choices\":[{\"delta\":{\"content\":\"A sample reply.\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("COOLCODE_API_BASE_URL", srv.URL+"/v1")
	var view screen
	var delta bool
	b.emit = func(e event) {
		if e.kind == "delta" {
			delta = true
		}
		view.receive(e)
	}
	for _, r := range []request{{action: "mode", value: "plan"}, {action: "effort", value: "high"}, {action: "query", value: "Explain this file."}} {
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	if w.info().provider != fixtureProvider || !delta || len(view.messages) != 2 || view.messages[1].body != "A sample reply." {
		t.Fatalf("unexpected transcript: %+v", view.messages)
	}
	id := w.active.id
	d, err := session.Resolve(w.root, id)
	if err != nil || d.MessageCount != 2 || d.Mode != "plan" || w.active.title != "Explain this file." {
		t.Fatalf("unexpected saved chat %+v: %v", d, err)
	}
	fresh := &workspace{root: w.root}
	defer fresh.close()
	if err := fresh.run(t.Context(), request{action: "start", value: id[:8]}, b); err != nil {
		t.Fatal(err)
	}
	if fresh.active.proc.Mode() != types.ModePlan || len(view.messages) != 2 || view.messages[1].body != "A sample reply." {
		t.Fatal("did not restore the saved transcript and mode")
	}
	if _, err := session.Resolve(t.TempDir(), id); err == nil {
		t.Fatal("opened thread in a different project")
	}
}

func TestReadOnlyPersistsIndependentlyOfMode(t *testing.T) {
	w, b := testWorkspace(t)
	if s := w.info().status; s.Mode != types.ModeAgent || s.ReadOnly {
		t.Fatalf("unexpected new thread: %+v", s)
	}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	id := w.active.id
	for _, r := range []request{{action: "mode", value: "plan"}, {action: "permissions", value: "read-only on"}} {
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	other := &workspace{root: w.root}
	defer other.close()
	if err := other.open(id); err != nil {
		t.Fatal(err)
	}
	if s := other.info().status; s.Mode != types.ModePlan || !s.ReadOnly {
		t.Fatal("locked Plan was not restored")
	}
	if err := other.run(t.Context(), request{action: "mode", value: "agent"}, b); err != nil {
		t.Fatal(err)
	}
	if s := other.info().status; s.Mode != types.ModeAgent || !s.ReadOnly {
		t.Fatal("workflow change silently unlocked the thread")
	}
	d, err := session.Resolve(w.root, id)
	if err != nil || d.Mode != "ask" || !d.ReadOnly {
		t.Fatalf("older clients must also resume read-only: %+v, %v", d, err)
	}
	if err := other.run(t.Context(), request{action: "permissions", value: "read-only off"}, b); err != nil {
		t.Fatal(err)
	}
	if err := w.open(id); err != nil || w.active.proc.Mode() != types.ModeAgent || w.active.proc.ReadOnly() {
		t.Fatalf("explicit unlock was not saved: %v", err)
	}
}

func TestSwitchForkAndExternalUpdate(t *testing.T) {
	w, b := testWorkspace(t)
	original := w.active
	original.proc.Permissions([]string{"deny", "shell_command"})
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	if err := w.run(t.Context(), request{action: "fork"}, b); err != nil {
		t.Fatal(err)
	}
	if w.active.id == original.id || w.active.proc.Rule("shell_command") != "" {
		t.Fatal("fork reused the source thread or its permission state")
	}
	if err := w.open(original.id); err != nil || w.active != original || w.active.proc.Rule("shell_command") != "deny" {
		t.Fatalf("cached thread lost its rules: %v", err)
	}
	d := session.Load(original.id)
	d.UpdatedAt = "2030-01-01T00:00:00Z"
	d.Mode = "plan"
	if err := session.Save(*d); err != nil {
		t.Fatal(err)
	}
	if err := w.save(); err == nil {
		t.Fatal("overwrote a thread updated by another client")
	}
	if err := w.open(original.id); err != nil || w.active == original || w.active.proc.Mode() != types.ModePlan {
		t.Fatalf("stale session cache: %v", err)
	}
	valid := w.active
	d.ID = session.NewID()
	d.Messages = json.RawMessage(`{"invalid":"messages"}`)
	if err := session.Save(*d); err != nil {
		t.Fatal(err)
	}
	if err := w.open(d.ID); err == nil || w.active != valid {
		t.Fatal("invalid session replaced current thread")
	}
}

func TestInspectRespectsGuards(t *testing.T) {
	w, _ := testWorkspace(t)
	for _, name := range []string{".env", "sample.go"} {
		if err := os.WriteFile(w.path(name), []byte("package demo"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if body, err := w.inspect(t.Context(), "read_file", "sample.go"); err != nil || !strings.Contains(body, "package demo") {
		t.Fatalf("file preview %q %v", body, err)
	}
	if body, err := w.inspect(t.Context(), "glob", ""); err != nil || !strings.Contains(body, filepath.Join(w.root, "sample.go")) || strings.Contains(body, ".env") {
		t.Fatalf("file list %q %v", body, err)
	}
	for _, r := range []request{{action: "read_file", value: ".env"}, {action: "read_file", value: "../outside"}, {action: "shell_command", value: "pwd"}} {
		if _, err := w.inspect(t.Context(), r.action, r.value); err == nil {
			t.Fatalf("allowed %+v", r)
		}
	}
	w.active.proc.Permissions([]string{"ask", "open_file_at"})
	if _, err := w.inspect(t.Context(), "read_file", "sample.go"); err == nil {
		t.Fatal("bypassed file permission")
	}
}

func TestPromptCancellationAndLateReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	prompts := make(chan *prompt, 2)
	b := &bridge{ctx: ctx, emit: func(e event) { prompts <- e.prompt }}
	replies := make(chan decision, 2)
	ask := func(c context.Context) *prompt {
		go func() { replies <- b.ask(c, &prompt{}) }()
		select {
		case p := <-prompts:
			return p
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}
	first, stop := context.WithCancel(ctx)
	old := ask(first)
	stop()
	if (<-replies).allow {
		t.Fatal("canceled request approved")
	}
	next := ask(ctx)
	old.reply <- decision{allow: true, remember: true}
	next.reply <- decision{answer: "declined"}
	if got := <-replies; got.allow || got.answer != "declined" {
		t.Fatalf("late click affected next request: %+v", got)
	}
}

func TestInterleavedStreamAndTool(t *testing.T) {
	for _, kind := range []string{"discard", "Cool-Code"} {
		var s screen
		for _, e := range []event{{kind: "delta", text: "draft"}, {kind: "tool", name: "read_file", text: "kept"}, {kind: "delta", text: " delta"}, {kind: kind, text: "final"}} {
			s.receive(e)
		}
		if s.messages[len(s.messages)-1].body != "kept" || kind == "discard" && len(s.messages) != 1 || kind == "Cool-Code" && (len(s.messages) != 2 || s.messages[0].body != "final") {
			t.Fatalf("bad transcript: %+v", s.messages)
		}
	}
}

func TestCommandResultOnResume(t *testing.T) {
	const text = `{"command":"go test","exit_code":1,"stdout":"FAIL","stderr":"unexpected value","output_truncated":true}`
	if got := commandResult(text); got != "go test  ·  exit 1, output truncated\nFAIL\nunexpected value" {
		t.Fatal(got)
	}
	const denied = "User declined to run tests."
	if commandResult(denied) != denied {
		t.Fatal("denial lost")
	}
}

// The model's final prose cannot prove a tool actually ran. Check the
// persisted tool results and the project files after each UI decision.
func TestAgentApprovalFlow(t *testing.T) {
	w, b := testWorkspace(t)
	file := w.path("sample.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		name string
		args map[string]string
	}{
		{"edit_file", map[string]string{"filePath": file, "oldString": "before", "newString": "after"}},
		{"run_tests", map[string]string{"directory": w.root, "command": "go version"}},
		{"shell_command", map[string]string{"directory": w.root, "command": "echo unexpected > proof"}},
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var body struct{ Stream bool }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		index := int(calls.Add(1)) - 1
		msg := map[string]any{"content": "Finished."}
		if index < len(steps) {
			step := steps[index]
			args, _ := json.Marshal(step.args)
			msg = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": fmt.Sprintf("call%d", index),
				"function": map[string]string{"name": step.name, "arguments": string(args)},
			}}}
		}
		reply, _ := json.Marshal(msg)
		if body.Stream {
			out.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(out, "data: {\"choices\":[{\"delta\":%s}]}\n\ndata: [DONE]\n\n", reply)
		} else {
			out.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(out, "{\"choices\":[{\"message\":%s}]}", reply)
		}
	}))
	defer srv.Close()
	t.Setenv("COOLCODE_API_BASE_URL", srv.URL+"/v1")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	b.ctx = ctx
	var view screen
	var questions int
	b.emit = func(e event) {
		if e.kind != "prompt" {
			return
		}
		view.receive(e)
		questions++
		switch questions {
		case 1:
			if view.pending.test || !strings.Contains(view.pending.detail, "after") {
				t.Error("missing edit preview")
			}
			view.respond(decision{allow: true})
		case 2:
			if !view.pending.test || !strings.Contains(view.pending.title, "go version") {
				t.Error("missing test confirmation")
			}
			view.respond(decision{allow: true, remember: true})
		default:
			if view.pending.test {
				t.Error("regular command offered a test grant")
			}
			view.respond(decision{})
		}
	}
	for _, r := range []request{{action: "model", provider: fixtureProvider, value: "gpt-5"}, {action: "mode", value: "agent"}, {action: "permissions", value: "ask edit_file"}, {action: "query", value: "Update the example."}} {
		if err := w.run(ctx, r, b); err != nil {
			t.Fatal(err)
		}
	}
	if questions != 3 || calls.Load() != 4 || w.active.proc.TestGrantCount() != 1 {
		t.Fatalf("got %d prompts, %d calls and %d grants", questions, calls.Load(), w.active.proc.TestGrantCount())
	}
	if body, err := os.ReadFile(file); err != nil || string(body) != "after\n" {
		t.Fatalf("edit failed: %q, %v", body, err)
	}
	if _, err := os.Stat(w.path("proof")); !os.IsNotExist(err) {
		t.Fatal("declined command ran")
	}
	d, err := session.Resolve(w.root, w.active.id)
	if err != nil {
		t.Fatal(err)
	}
	var messages []llm.Message
	if err := json.Unmarshal(d.Messages, &messages); err != nil {
		t.Fatal(err)
	}
	results := map[string]llm.Message{}
	for _, m := range messages {
		if m.Role == llm.RoleTool {
			results[m.ToolName] = m
		}
	}
	var result struct {
		Success bool
		Exit    *int `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(results["run_tests"].Text), &result); err != nil || !result.Success || result.Exit == nil || *result.Exit != 0 {
		t.Fatalf("missing successful test result: %+v", results["run_tests"])
	}
	if m := results["shell_command"]; !m.Failed || !strings.Contains(m.Text, "declined") {
		t.Fatalf("missing command denial: %+v", m)
	}
	if err := w.run(ctx, request{action: "mode", value: "ask"}, b); err != nil || w.active.proc.TestGrantCount() != 0 {
		t.Fatalf("mode change retained a test approval: %v", err)
	}
}
