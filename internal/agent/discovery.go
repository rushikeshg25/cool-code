package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/types"
)

var discoveryDef = llm.ToolDef{
	Name:        "tool_search",
	Description: "Find tools by name or keyword. Combine with commas, e.g. history, dependency, web. Up to six matches available next request.",
	Parameters:  map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}, "required": []string{"query"}},
}.WithCachedSize()

func (p *Processor) ToolMenu(arg string) string {
	switch arg {
	case "compact":
		p.discovered = []string{}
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
	// Keep the original menu as a stable prefix. Resolve every name against
	// current permissions and browser state, even after it was discovered.
	defs := []llm.ToolDef{discoveryDef}
	for _, d := range all {
		if coreTool(d.Name) {
			defs = append(defs, d)
		}
	}
	for _, name := range p.discovered {
		for _, d := range all {
			if d.Name == name {
				defs = append(defs, d)
				break
			}
		}
	}
	return defs
}

func coreTool(name string) bool {
	switch name {
	case "read_file", "grep", "glob", "edit_file", "apply_patch", "run_tests", "check_format", "shell_command", "read_tool_output", updateTaskListTool:
		return true
	}
	return false
}

func (p *Processor) discover(args json.RawMessage) types.ToolResult {
	var a struct{ Query string }
	if json.Unmarshal(args, &a) != nil || strings.TrimSpace(a.Query) == "" {
		return types.ToolResult{Failed: true, LLMResult: "Supply a keyword."}
	}
	defs := p.permittedTools()
	p.mu.Lock()
	defer p.mu.Unlock()
	// Give each term a match before filling spare slots. A broad first
	// term must not crowd out an explicit tool requested alongside it.
	var names, extra []string
	for i, part := range strings.SplitN(strings.ToLower(a.Query), ",", 7) {
		if i == 6 {
			break
		}
		query := strings.TrimSpace(part)
		if query == "" {
			continue
		}
		found := false
		for _, d := range defs {
			if !strings.Contains(strings.ToLower(d.Name+" "+d.Description), query) {
				continue
			}
			if !found && !slices.Contains(names, d.Name) {
				names = append(names, d.Name)
				found = true
			} else {
				extra = append(extra, d.Name)
			}
		}
	}
	for _, name := range extra {
		if len(names) == 6 {
			break
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if !coreTool(name) && !slices.Contains(p.discovered, name) {
			p.discovered = append(p.discovered, name)
		}
	}
	if len(names) == 0 {
		return types.ToolResult{LLMResult: "No permitted matching tools."}
	}
	return types.ToolResult{LLMResult: "Available on next request: " + strings.Join(names, ", ")}
}
