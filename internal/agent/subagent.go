package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

const spawnAgentTool = "spawn_agent"

const subagentMaxIterations = 15

var spawnAgentDef = llm.ToolDef{
	Name: spawnAgentTool,
	Description: "Spawns a read-only explore subagent that investigates the codebase and reports back. " +
		"Use when the user asks for a subagent or delegated investigation. Issue several spawn_agent calls in one turn " +
		"to explore independent areas in parallel. The subagent cannot edit files or run shell commands.",
	Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"task": map[string]any{
				"type":        "string",
				"description": "The exploration goal: what to investigate and what to report back.",
			},
		},
		"required": []string{"task"},
	},
}

// subagentToolDefs is the read-only tool surface exposed to subagents. Built
// from tools.All at init, so spawn_agent itself is structurally excluded and
// subagents can never nest.
var subagentToolDefs = func() []llm.ToolDef {
	var defs []llm.ToolDef
	for _, t := range tools.ReadOnlyTools() {
		defs = append(defs, llm.ToolDef{Name: t.Name, Description: t.Description, Parameters: t.Schema}.WithCachedSize())
	}
	return defs
}()

// runSubagent runs one explore-only mini agent loop to completion and returns
// its report separately from the outcome. An incomplete report can still
// contain useful findings, but must not be counted as a successful tool.
func (p *Processor) runSubagent(ctx context.Context, task string, report func(state string)) (string, error) {
	return p.runExplorer(ctx, task, report, false)
}

func (p *Processor) runExplorer(ctx context.Context, task string, report func(string), localReview bool) (string, error) {
	permitted := func(name string) bool {
		if localReview && (name == "web_fetch" || name == "web_search" || name == "read_tool_output") {
			return false
		}
		return p.Rule(name) == ""
	}
	system := subagentPrompt + "\n\n--- Project State ---\nCWD: " + p.rootDir + "\nFile Tree:\n" + p.ctxMgr.tree()
	if extras := p.ctxMgr.extraDirList(); len(extras) > 0 {
		system += "\nAdditional directories (use absolute paths): " + strings.Join(extras, ", ")
	}
	messages := []llm.Message{{Role: llm.RoleUser, Text: security.Redact(task)}}
	toolCtx := p.toolCtx
	toolCtx.Ctx = ctx

	defs := make([]llm.ToolDef, 0, len(subagentToolDefs))
	for _, d := range subagentToolDefs {
		if permitted(d.Name) {
			defs = append(defs, d)
		}
	}
	toolsRun := 0
	lastText := ""
	for iter := 0; iter < subagentMaxIterations; iter++ {
		if err := ctx.Err(); err != nil {
			return lastText, err
		}
		req := llm.Request{
			System:   system,
			Messages: messages,
			Tools:    defs,
		}
		req.Messages = append([]llm.Message(nil), messages...)
		limit, _ := p.limits(0)
		if trimReads(&req, limit*85/100) > limit {
			return lastText, errors.New("subagent reached the input budget")
		}
		resp, requestID, err := p.completeMetered(ctx, "subagent", p.provider, req, nil)
		if err != nil {
			return lastText, fmt.Errorf("subagent request failed: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return lastText, err
		}
		messages = append(messages, redactMessage(resp))
		if resp.Text != "" {
			lastText = security.Redact(resp.Text)
		}
		if len(resp.ToolCalls) == 0 {
			if strings.TrimSpace(resp.Text) == "" {
				return lastText, errors.New("subagent returned no report")
			}
			return lastText, nil
		}
		// All explorers and the parent share the same read limit. Report
		// starts serially and deliver results in the provider's call order.
		results := make([]llm.Message, len(resp.ToolCalls))
		var wg sync.WaitGroup
		for i, call := range resp.ToolCalls {
			if !acquire(ctx, p.readSlots) {
				break
			}
			report("checking " + truncateTask(call.Name))
			wg.Go(func() {
				defer func() { <-p.readSlots }()
				result := types.ToolResult{Failed: true, LLMResult: "Tool unavailable under session permissions."}
				if permitted(call.Name) {
					p.traceToolStart("subagent", requestID, i, call)
					result = p.runMeteredTool(toolCtx, "subagent", requestID, i, call, true)
				}
				results[i] = llm.Message{
					Role: llm.RoleTool, Text: security.Redact(result.LLMResult),
					ToolCallID: call.ID, ToolName: call.Name, Failed: result.Failed,
				}
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return lastText, err
		}
		messages = append(messages, results...)
		toolsRun += len(results)
		report("exploring (" + strconv.Itoa(toolsRun) + " tools)")
	}
	return lastText, errors.New("subagent reached its iteration limit")
}

// parseSpawnTask extracts the task argument of a spawn_agent call.
func parseSpawnTask(args json.RawMessage) (string, bool) {
	var a struct {
		Task string `json:"task"`
	}
	if err := json.Unmarshal(args, &a); err != nil || strings.TrimSpace(a.Task) == "" {
		return "", false
	}
	return strings.TrimSpace(a.Task), true
}

// truncateTask shortens a task description for status lines.
func truncateTask(task string) string {
	task = security.SanitizeLine(security.Redact(task))
	n := 0
	for i := range task {
		if n == 40 {
			return task[:i] + "…"
		}
		n++
	}
	return task
}

// Explore runs an operator-requested task between turns. It shares the
// parent provider, read limits and permission checks, never the chat history.
func (p *Processor) Explore(ctx context.Context, task string, reporter Reporter) (string, error) {
	task = strings.TrimSpace(task)
	if task == "" {
		return "", errors.New("enter a task to investigate")
	}
	if p.provider == nil {
		return "", errors.New("connect a provider before starting a subagent")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args, _ := json.Marshal(map[string]string{"task": task})
	if denied, reason := p.gate(llm.ToolCall{Name: spawnAgentTool, Arguments: args}); denied {
		return "", errors.New(reason)
	}
	if !acquire(ctx, p.agentSlots) {
		return "", ctx.Err()
	}
	defer func() { <-p.agentSlots }()
	report := func(state string) {
		if detailed, ok := reporter.(subagentReporter); ok {
			detailed.SubagentProgress(SubagentProgress{Index: -1, Task: security.Redact(task), State: state})
		} else if reporter != nil {
			reporter.Subagents([]string{truncateTask(task) + " · " + state})
		}
	}
	if reporter != nil {
		defer reporter.Subagents(nil)
	}
	report("starting")
	return p.runSubagent(ctx, task, report)
}
