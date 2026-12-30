package agent

import (
	"strings"
	"testing"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

func TestTestGrantScope(t *testing.T) {
	p := newTestProcessor(t, t.TempDir(), nil, types.ModeAgent)
	p.allowDangerous = false
	prompts := 0
	p.SetTestConfirmHandler(func(message string) (bool, bool) {
		prompts++
		if !strings.Contains(message, "Timeout") {
			t.Fatal("hidden scope")
		}
		return prompts == 1, true
	})
	test := func(command string, timeout int) llm.ToolCall {
		return toolCall("x", "run_tests", map[string]any{"command": command, "directory": p.rootDir, "timeout": timeout})
	}
	original := test("go test ./...", 60)
	for _, call := range []llm.ToolCall{original, original} {
		if declined, _ := p.gate(call); declined {
			t.Fatal("lost exact approval")
		}
	}
	if prompts != 1 || p.TestGrantCount() != 1 || !strings.Contains(p.Permissions(nil), "go test ./...") {
		t.Fatal("wrong grant scope")
	}
	for _, call := range []llm.ToolCall{test("go test ./...", 61), test("go test ./... && go clean", 60), test("go test ./...", 61), toolCall("x", "shell_command", map[string]any{"command": "go test ./...", "directory": p.rootDir}), toolCall("x", "run_tests", map[string]any{"command": "go test ./...", "directory": "/", "timeout": 60})} {
		if declined, _ := p.gate(call); !declined {
			t.Fatal("approval escaped its scope")
		}
	}
	if prompts != 4 {
		t.Fatal("remembered a declined test")
	}
	p.Permissions([]string{"clear-tests"})
	if declined, _ := p.gate(original); !declined {
		t.Fatal("grant survived revocation")
	}
}

func TestGrantInvalidation(t *testing.T) {
	for _, name := range []string{"mode", "read-only", "fork", "resume", "rules", "scope", "yolo"} {
		t.Run(name, func(t *testing.T) {
			p := newTestProcessor(t, t.TempDir(), nil, types.ModeAgent)
			p.allowDangerous = false
			p.SetTestConfirmHandler(func(string) (bool, bool) { return true, true })
			call := toolCall("x", "run_tests", map[string]any{"command": "go test .", "directory": p.rootDir})
			p.gate(call)
			if p.TestGrantCount() != 1 {
				t.Fatal("no grant")
			}
			switch name {
			case "mode":
				p.SetMode(types.ModeAsk)
			case "read-only":
				p.Permissions([]string{"read-only", "on"})
			case "fork":
				p.ResetSessionControls()
			case "resume":
				p.Restore(nil, "", nil, types.ModeAgent)
			case "rules":
				p.Permissions([]string{"ask", "run_tests"})
				if blocked, _ := p.gate(call); !blocked {
					t.Fatal("ask allowed session approval")
				}
			case "scope":
				if _, err := p.AddDir(t.TempDir()); err != nil {
					t.Fatal(err)
				}
			case "yolo":
				p.SetYOLO(true)
			}
			if p.TestGrantCount() != 0 {
				t.Fatal("stale approval")
			}
		})
	}
}
