package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

var discoveryDef = llm.ToolDef{Name: "tool_search", Description: "Find additional tools by name or keyword (e.g. history, symbol, dependency, web or background). Matches become available next request.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}, "required": []string{"query"}}}

func (p *Processor) ToolMenu(arg string) string {
	switch arg {
	case "compact":
		p.discovered = map[string]bool{}
	case "all":
		p.discovered = nil
	case "":
	default:
		return "Usage: /tools [compact|all]"
	}
	defs := p.availableTools()
	b, _ := json.Marshal(defs)
	names := make([]string, len(defs))
	for i, d := range defs {
		names[i] = d.Name
	}
	return fmt.Sprintf("%d advertised tools · %d JSON bytes · ~%d schema tokens · /tools compact or /tools all\n%s", len(defs), len(b), estimateTokens(string(b)), strings.Join(names, ", "))
}
func (p *Processor) availableTools() []llm.ToolDef {
	all := p.permittedTools()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.discovered == nil || p.Rule(discoveryDef.Name) == "deny" {
		return all
	}
	defs := []llm.ToolDef{discoveryDef}
	for _, d := range all {
		switch d.Name {
		case "read_file", "grep", "glob", "edit_file", "apply_patch", "run_tests", "check_format", "shell_command", "read_tool_output", updateTaskListTool:
		default:
			if !p.discovered[d.Name] {
				continue
			}
		}
		defs = append(defs, d)
	}
	return defs
}
func (p *Processor) discover(args json.RawMessage) types.ToolResult {
	var a struct{ Query string }
	if json.Unmarshal(args, &a) != nil || strings.TrimSpace(a.Query) == "" {
		return types.ToolResult{Failed: true, LLMResult: "Supply a keyword."}
	}
	query := strings.ToLower(strings.TrimSpace(a.Query))
	var names []string
	defs := p.permittedTools()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, d := range defs {
		if strings.Contains(strings.ToLower(d.Name+" "+d.Description), query) {
			p.discovered[d.Name] = true
			names = append(names, d.Name)
			if len(names) >= 6 {
				break
			}
		}
	}
	if len(names) == 0 {
		return types.ToolResult{LLMResult: "No permitted matching tools."}
	}
	return types.ToolResult{LLMResult: "Available on next request: " + strings.Join(names, ", ")}
}
