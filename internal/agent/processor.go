package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/project"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// Reporter receives live updates during a turn. All methods may be called from
// the processor goroutine or, for Subagents, from subagent worker goroutines.
type Reporter interface {
	Status(text string)                     // spinner / progress text
	AssistantDelta(text string)             // a streamed fragment of the current reply
	Assistant(markdown string)              // final or intermediate model text
	Tool(name, display string, failed bool) // a tool finished with this display line
	AssistantDiscard()                      // drop streamed text that turned out to be scratch
	Compacted(note string)                  // the conversation was summarized and trimmed
	Tasks(list *types.TaskList)             // the task list changed
	Subagents(lines []string)               // live subagent status lines; nil clears them
}

// Live events are optional and can arrive from parallel workers. The usual
// Tool callbacks still report final results in the model's original order.
type liveReporter interface {
	ToolStarted(index, total int, label string)
	ToolFinished(index int, failed bool)
}

// A transcript UI can update a running row in place with the same redacted
// result it would get on resume. Other reporters keep the compact Tool event.
type toolResultReporter interface {
	ToolResult(index int, name, display, output string, failed bool)
}

// SubagentProgress carries one child's activity independently of its siblings.
// Index identifies the slot in this batch. Stop belongs only to this run.
type SubagentProgress struct {
	Index                   int
	ID, Task, State, Report string
	Stop                    context.CancelFunc
}

type subagentReporter interface {
	SubagentProgress(SubagentProgress)
	SubagentResult(index int, task, report string, failed bool)
}

// Report blocked requests separately so they never count as executed tools.
type blockedReporter interface {
	ToolBlocked(reason string)
}

// Options configure a Processor.
type Options struct {
	Quiet          bool
	AllowDangerous bool
	// YOLO skips action and edit approvals for this process only.
	YOLO bool
	// AllowMissingKey builds the Processor without a provider when no API key
	// is configured or the saved provider is unsupported; ProcessQuery then
	// directs the user to /connect. Endpoint validation errors still abort startup.
	AllowMissingKey bool
	// Confirm is called for dangerous actions; returns true to proceed.
	Confirm func(message string) bool
	// ConfirmEdit is called for edits when confirmEdits is enabled.
	ConfirmEdit func(message, preview string) bool
}

// Processor drives the agentic loop.
type Processor struct {
	meter            usageMeter
	readSlots        chan struct{}
	inheritedDenials []string
	agentSlots       chan struct{}
	rules            map[string]string
	checks           checkOptions
	edits            *tools.EditBatch
	rootDir          string
	cfg              config.Config
	provider         llm.Provider
	setupError       error
	ctxMgr           *contextManager
	toolDefs         []llm.ToolDef
	discovered       []string // nil advertises all, otherwise discovery order
	toolCtx          tools.Context
	allowDangerous   bool
	confirmEdits     bool

	mu         sync.Mutex
	yolo       bool
	taskList   *types.TaskList
	queue      []string
	inputScale int // observed provider input relative to our estimate, in percent
	lastUsage  llm.Usage
	totalUsage llm.Usage // cumulative across the session, for cost

	testGrants  map[testGrant]bool
	confirmTest func(string) (bool, bool)
	confirm     func(string) bool
	confirmEdit func(string, string) bool
}

var structuralTools = map[string]bool{"apply_patch": true, "new_file": true, "rename_file": true, "new_module": true}

const updateTaskListTool = "update_task_list"

// New constructs a Processor, returning an error (e.g. *llm.MissingKeyError)
// when the provider can't be initialised.
func New(rootDir string, cfg config.Config, opts Options) (*Processor, error) {
	llm.ApplyCompatibleEffort(&cfg.LLM)
	provider, err := llm.New(cfg.LLM)
	if err != nil {
		var mk *llm.MissingKeyError
		var unsupported *llm.UnsupportedProviderError
		if !(opts.AllowMissingKey && (errors.As(err, &mk) || errors.As(err, &unsupported))) {
			return nil, err
		}
		provider = nil
	}
	checker := project.NewGitIgnoreChecker(rootDir)
	cm := newContextManager(rootDir, cfg, checker)

	p := &Processor{
		rootDir:        rootDir,
		cfg:            cfg,
		provider:       provider,
		setupError:     err,
		ctxMgr:         cm,
		toolCtx:        tools.Context{RootDir: rootDir, Config: cfg, GitIgnore: checker, Browser: &tools.Browser{}, Processes: &tools.BackgroundProcesses{}},
		allowDangerous: opts.AllowDangerous || cfg.AllowDangerous(),
		confirmEdits:   cfg.ConfirmEdits(),
		yolo:           opts.YOLO,
		confirm:        opts.Confirm,
		confirmEdit:    opts.ConfirmEdit,
	}
	p.buildToolDefs()
	return p, nil
}

func (p *Processor) buildToolDefs() {
	p.toolCtx.Outputs = &tools.OutputStore{}
	p.readSlots = make(chan struct{}, 4)
	p.agentSlots = make(chan struct{}, 2)
	p.toolDefs = builtInTools
}

// The catalog and cached schema lengths are immutable. Only the permitted
// subset and discovery order vary across sessions.
var builtInTools = func() []llm.ToolDef {
	defs := make([]llm.ToolDef, 0, len(tools.All)+2)
	for _, t := range tools.All {
		defs = append(defs, llm.ToolDef{Name: t.Name, Description: t.Description, Parameters: t.Schema})
	}
	defs = append(defs, spawnAgentDef)
	defs = append(defs, llm.ToolDef{
		Name:        updateTaskListTool,
		Description: "Records or updates the task list shown to the user. Use it to track multi-step work and mark progress.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"goal":          map[string]any{"type": "string", "description": "The overall goal."},
				"finishSummary": map[string]any{"type": "string", "description": "Optional final answer when all tasks are done, tests passed after edits and an independent check is configured. No extra test call needed."},
				"items": map[string]any{
					"type":        "array",
					"description": "Ordered task items.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":     map[string]any{"type": "string"},
							"title":  map[string]any{"type": "string"},
							"status": map[string]any{"type": "string", "enum": []string{"todo", "in-progress", "done", "failed"}},
							"detail": map[string]any{"type": "string"},
						},
						"required": []string{"id", "title", "status"},
					},
				},
			},
			"required": []string{"goal", "items"},
		},
	})
	for i := range defs {
		defs[i] = defs[i].WithCachedSize()
	}
	return defs
}()

// Keep denied tools out of provider requests. Dispatch still checks
// each call because a provider can return tools outside the advertised set.
func (p *Processor) permittedTools() []llm.ToolDef {
	defs := make([]llm.ToolDef, 0, len(p.toolDefs))
	for _, d := range p.toolDefs {
		if p.Rule(d.Name) == "deny" {
			continue
		}
		if d.Name == "browser" && !p.BrowserActive() {
			d = openBrowserDef
		}
		defs = append(defs, d)
	}
	return defs
}

// ApprovalChecks reports the effective gates for actions.
func (p *Processor) ApprovalChecks() (actions, edits bool) {
	if p.YOLO() {
		return false, false
	}
	return !p.allowDangerous, p.confirmEdits
}

// ProcessQuery runs one user query to completion, returning the final assistant
// text. Reporter may be nil.
func (p *Processor) ProcessQuery(ctx context.Context, query string, reporter Reporter) (string, error) {
	return p.processQuery(ctx, query, reporter, nil)
}
func (p *Processor) processQuery(ctx context.Context, query string, reporter Reporter, image *llm.InlineImage) (string, error) {
	return p.processPrompt(ctx, query, reporter, image, "")
}
func (p *Processor) processPrompt(ctx context.Context, query string, reporter Reporter, image *llm.InlineImage, extra string) (string, error) {
	p.TraceInput("main", query)
	if p.provider == nil {
		if p.setupError != nil {
			return "", fmt.Errorf("provider is not connected: %w", p.setupError)
		}
		return "", errors.New("no API key configured - run /connect to set one up")
	}
	p.ctxMgr.addUser(query)
	live, _ := reporter.(liveReporter)
	// Whatever way this turn ends, never leave a tool call without a result:
	// providers reject histories with dangling tool_use blocks.
	defer p.ctxMgr.closeOpenToolCalls("[Turn interrupted before this tool ran]")

	var finalText string
	var checks turnChecks
	recovering := false
	var rejected int
	for {
		if err := ctx.Err(); err != nil {
			return finalText, err
		}
		p.deliverQueued(reporter)
		if reporter != nil {
			reporter.Status(waitingLabel())
		}
		req, err := p.nextRequest(ctx, reporter, recovering)
		if err != nil {
			return finalText, err
		}
		if image != nil || extra != "" {
			req.Messages = append([]llm.Message(nil), req.Messages...)
			attached := false
			prompt := security.Redact(query)
			for i := len(req.Messages) - 1; i >= 0; i-- {
				if req.Messages[i].Role == llm.RoleUser && req.Messages[i].Text == prompt {
					attached = true
					req.Messages[i].Image = image
					req.Messages[i].Text += extra
					break
				}
			}
			if !attached {
				return "", errors.New("the attachment prompt was omitted from context. Ask again with a shorter prompt")
			}
		}
		if recovering && requestSize(req) >= rejected {
			return finalText, errors.New("provider context limit reached and no smaller safe request is available. Unpin large files or shorten the turn")
		}
		var resp llm.Message
		var requestID string
		streamed := false
		if _, ok := p.provider.(llm.Streamer); ok && reporter != nil && !checks.edited {
			sink := newStreamSink(reporter)
			resp, requestID, err = p.completeMetered(ctx, "main", p.provider, req, sink.write)
			streamed = sink.flush()
		} else {
			resp, requestID, err = p.completeMetered(ctx, "main", p.provider, req, nil)
		}
		if err != nil {
			if errors.Is(err, llm.ErrContextLimit) && !streamed && !recovering && len(resp.ToolCalls) == 0 && resp.Text == "" && p.cfg.CompactAfter() > 0 {
				recovering = true
				rejected = requestSize(req)
				if reporter != nil {
					reporter.Status("Provider context limit reached. Shrinking once…")
				}
				continue
			}
			return finalText, err
		}
		image = nil
		extra = ""
		recovering = false
		p.calibrate(req, resp.Usage.Input)
		if len(resp.ToolCalls) == 0 {
			resp.Text, err = p.checkedAnswer(ctx, checks, resp.Text, reporter)
			if err != nil {
				return "", err
			}
		}
		p.ctxMgr.addAssistant(redactMessage(resp))

		if len(resp.ToolCalls) == 0 {
			finalText = security.Redact(resp.Text)
			if finalText != "" && reporter != nil {
				// Replaces the streamed text with its markdown rendering.
				reporter.Assistant(finalText)
			} else if streamed && reporter != nil {
				reporter.AssistantDiscard()
			}
			if ctx.Err() == nil && p.deliverQueued(reporter) {
				continue
			}
			break
		}

		// The turn continues. Whatever the model said before reaching for a
		// tool is still part of the conversation, and with streaming on the
		// user has already watched it arrive, so keep it rather than having it
		// vanish. Assistant replaces the streamed text with its rendering.
		if reporter != nil {
			if text := security.Redact(resp.Text); text != "" {
				reporter.Assistant(text)
			} else if streamed {
				reporter.AssistantDiscard()
			}
		}

		toolCtx := p.toolCtx
		toolCtx.Gopls = p.trustedGopls()
		toolCtx.Ctx = ctx
		batch := &tools.EditBatch{}
		toolCtx.Edits = batch
		treeDirty := false

		// Sequential pre-pass in call order: resolve the task list and
		// confirmation prompts (only one overlay can exist), and
		// partition the surviving calls into read-only and mutating sets.
		n := len(resp.ToolCalls)
		results := make([]*types.ToolResult, n)
		executed := make([]bool, n) // true when a real tool ran (fires reporter.Tool)
		var readIdx, mutIdx, spawnIdx []int
		for i, call := range resp.ToolCalls {
			p.traceToolStart("main", requestID, i, call)
			switch {
			case call.Name == discoveryDef.Name:
				if p.discovered == nil {
					results[i] = &types.ToolResult{Failed: true, LLMResult: "Discovery is off."}
					continue
				}
				if denied, msg := p.gate(call); denied {
					results[i] = &types.ToolResult{Failed: true, LLMResult: msg}
					continue
				}
				start := time.Now()
				result := p.discover(call.Arguments)
				result.Display = "Tool search"
				p.recordTool("main", requestID, i, call, &result, start, meterToolStatus(ctx, result))
				results[i] = &result
				executed[i] = true
			case call.Name == updateTaskListTool:
				results[i] = &types.ToolResult{LLMResult: p.handleTaskList(call, reporter)}
			case call.Name == spawnAgentTool:
				if declined, msg := p.gate(call); declined {
					results[i] = &types.ToolResult{Failed: true, LLMResult: msg}
					continue
				}
				spawnIdx = append(spawnIdx, i)
			default:
				prepared, err := tools.PrepareCommand(toolCtx, call.Name, call.Arguments)
				if err != nil {
					if report, ok := reporter.(blockedReporter); ok {
						report.ToolBlocked("Command blocked · " + security.Redact(err.Error()))
					}
					results[i] = &types.ToolResult{Failed: true, LLMResult: err.Error()}
					continue
				}
				call.Arguments = prepared
				resp.ToolCalls[i] = call
				if declined, msg := p.gate(call); declined {
					if report, ok := reporter.(blockedReporter); ok && ctx.Err() == nil {
						report.ToolBlocked(msg)
					}
					results[i] = &types.ToolResult{Failed: true, LLMResult: msg}
				} else if tools.IsReadOnly(call.Name) && call.Name != "check_format" && !(call.Name == "find_symbol" && toolCtx.Gopls != "") {
					readIdx = append(readIdx, i)
				} else {
					mutIdx = append(mutIdx, i)
				}
			}
		}

		// Count only approved calls. Subagents have their own live display.
		startTool := func(i int) {
			if live != nil {
				live.ToolStarted(i, len(readIdx)+len(mutIdx), ToolActivityLabel(p.rootDir, resp.ToolCalls[i]))
			}
		}
		finishTool := func(i int, result types.ToolResult) {
			results[i] = &result
			executed[i] = true
			if live != nil {
				live.ToolFinished(i, result.Failed)
			}
		}

		// Read-only calls and subagents run concurrently under one WaitGroup;
		// each worker writes only results[i].
		if len(readIdx)+len(spawnIdx) > 0 {
			if reporter != nil {
				switch {
				case len(spawnIdx) > 0:
					if len(spawnIdx) == 1 {
						reporter.Status("Running 1 agent…")
					} else {
						reporter.Status("Running " + strconv.Itoa(len(spawnIdx)) + " agents…")
					}
				case len(readIdx) == 1:
					reporter.Status(toolStatus(resp.ToolCalls[readIdx[0]].Name))
				default:
					reporter.Status("Running " + strconv.Itoa(len(readIdx)) + " tools in parallel…")
				}
			}
			var wg sync.WaitGroup
			for _, i := range readIdx {
				if !acquire(ctx, p.readSlots) {
					break
				}
				startTool(i)
				wg.Add(1)
				go func(i int, call llm.ToolCall) {
					defer wg.Done()
					defer func() { <-p.readSlots }()
					finishTool(i, p.runMeteredTool(toolCtx, "main", requestID, i, call, true))
				}(i, resp.ToolCalls[i])
			}
			if len(spawnIdx) > 0 {
				lines := make([]string, len(spawnIdx))
				var linesMu sync.Mutex
				detailed, _ := reporter.(subagentReporter)
				for k, i := range spawnIdx {
					task, ok := parseSpawnTask(resp.ToolCalls[i].Arguments)
					if !ok {
						results[i] = &types.ToolResult{Failed: true, Display: "Subagent failed", LLMResult: "Invalid arguments: spawn_agent requires a non-empty task."}
						p.recordTool("main", requestID, i, resp.ToolCalls[i], results[i], time.Now(), "failed")
						continue
					}
					label := "agent " + strconv.Itoa(k+1) + ": " + truncateTask(task)
					id := resp.ToolCalls[i].ID
					safeTask := security.Redact(task)
					// Publish each transition with its own identity. A fast child
					// can finish and be inspected before a slower sibling returns.
					publish := func(state, report string, cancel context.CancelFunc) {
						if reporter == nil {
							return
						}
						linesMu.Lock()
						defer linesMu.Unlock()
						if detailed != nil {
							detailed.SubagentProgress(SubagentProgress{Index: i, ID: id, Task: safeTask, State: state, Report: report, Stop: cancel})
							return
						}
						lines[k] = label + " - " + state
						reporter.Subagents(append([]string(nil), lines...))
					}
					publish("queued", "", nil)
					if !acquire(ctx, p.agentSlots) {
						publish("cancelled", "", nil)
						break
					}
					child, stop := context.WithCancel(ctx)
					publish("starting", "", stop)
					wg.Add(1)
					go func() {
						defer wg.Done()
						defer func() { <-p.agentSlots }()
						start := time.Now()
						defer stop()
						text, err := p.runSubagent(child, task, func(state string) { publish(state, "", nil) })
						status := "completed"
						if err != nil {
							status = "failed"
							if child.Err() != nil {
								status = "cancelled"
							}
							text = strings.TrimSpace("[subagent " + status + "] " + security.Redact(err.Error()) + "\n" + text)
						}
						results[i] = &types.ToolResult{Display: "Subagent: " + truncateTask(task), LLMResult: text, Failed: err != nil}
						p.recordTool("main", requestID, i, resp.ToolCalls[i], results[i], start, status)
						publish(status, text, nil)
					}()
				}
			}
			wg.Wait()
			if len(spawnIdx) > 0 && reporter != nil {
				reporter.Subagents(nil)
			}
			for _, i := range spawnIdx {
				executed[i] = true
			}
		}

		// Mutating calls run sequentially, in original order.
		var cancelErr error
		for _, i := range mutIdx {
			if err := ctx.Err(); err != nil {
				cancelErr = err
				break
			}
			call := resp.ToolCalls[i]
			if reporter != nil {
				reporter.Status(toolStatus(call.Name))
			}
			startTool(i)
			if call.Name == "diagnostics" || call.Name == "find_symbol" {
				toolCtx.Gopls = p.trustedGopls()
			}
			finishTool(i, p.runMeteredTool(toolCtx, "main", requestID, i, call, false))
			// Record evidence in execution order, before automatic checks can
			// attach a failure to the edit that triggered them.
			checks.record(call, *results[i], batch.Changed())
			if structuralTools[call.Name] {
				treeDirty = true
			}
		}

		if batch.Changed() {
			p.edits = batch
			if cancelErr == nil && ctx.Err() == nil {
				p.runChecks(toolCtx, resp.ToolCalls, results, reporter, &checks)
			}
		}
		browserUpdated := false
		// Append results in original call order so tool_call/result pairing
		// stays deterministic. Calls skipped by cancellation stay nil and are
		// closed by the deferred closeOpenToolCalls.
		for i, call := range resp.ToolCalls {
			if results[i] == nil {
				p.recordTool("main", requestID, i, call, nil, time.Now(), "cancelled")
				continue
			}
			if !executed[i] {
				status := "blocked"
				if call.Name == updateTaskListTool {
					status = "handled"
				}
				p.recordTool("main", requestID, i, call, results[i], time.Now(), status)
			}
			results[i].LLMResult = security.Redact(results[i].LLMResult)
			p.ctxMgr.addToolResult(call, results[i].LLMResult, results[i].Failed || !executed[i])
			if detailed, ok := reporter.(subagentReporter); ok && call.Name == spawnAgentTool {
				task, _ := parseSpawnTask(call.Arguments)
				detailed.SubagentResult(i, security.Redact(task), results[i].LLMResult, results[i].Failed || !executed[i])
			} else if executed[i] && reporter != nil {
				if call.Name == "browser" && !results[i].Failed {
					browserUpdated = true
				}
				display := security.Redact(results[i].Display)
				if detailed, ok := reporter.(toolResultReporter); ok {
					detailed.ToolResult(i, call.Name, display, results[i].LLMResult, results[i].Failed)
				} else {
					reporter.Tool(call.Name, display, results[i].Failed)
				}
			}
		}

		// The view can only show the final frame of a completed batch.
		if observer, ok := reporter.(interface{ BrowserUpdated(*Processor) }); ok && browserUpdated {
			observer.BrowserUpdated(p)
		}
		if treeDirty {
			p.ctxMgr.refreshTree()
		}
		if cancelErr == nil {
			cancelErr = ctx.Err()
		}
		if cancelErr != nil {
			return finalText, cancelErr
		}
		if summary := p.finishSummary(checks, resp.ToolCalls, results, executed); summary != "" {
			finalText, err = p.checkedAnswer(ctx, checks, summary, reporter)
			if err != nil {
				return "", err
			}
			p.ctxMgr.addAssistant(llm.Message{Role: llm.RoleAssistant, Text: finalText})
			if reporter != nil {
				reporter.Assistant(finalText)
			}
			if p.deliverQueued(reporter) {
				continue
			}
			break
		}
	}

	// Compaction is destructive and used to happen with no signal at all, so
	// a session silently lost most of its history. Say so when it runs.

	if note := p.summarize(ctx); note != "" && reporter != nil {
		reporter.Status("")
		reporter.Compacted(note)
	}
	return finalText, nil
}

// gate applies danger + edit confirmation. Returns (declined, message).
func (p *Processor) gate(call llm.ToolCall) (bool, string) {
	reason := tools.DangerReason(call.Name, call.Arguments)
	checkAction, checkEdit := p.ApprovalChecks()
	rule := p.Rule(call.Name)
	if rule == "deny" {
		return true, "User denied " + call.Name + " for this session."
	}
	if rule == "ask" {
		checkAction, checkEdit = true, true
		if reason == "" && tools.EditPreview(call.Name, call.Arguments) == "" {
			reason = call.Name + " " + strconv.Quote(security.Redact(string(call.Arguments)))
		}
	}
	if reason != "" && checkAction {
		if handled, allowed := p.testApproval(call, reason); handled {
			if !allowed {
				return true, "User declined to run tests."
			}
			return false, ""
		}
		if p.confirm == nil {
			return true, "Action requires approval, but no approval handler is available. No user decision was received."
		}
		if !p.confirm(reason + "\nOne action · " + call.Name + " · " + strconv.Quote(security.Redact(p.rootDir))) {
			return true, "User declined to run a potentially dangerous tool."
		}
	}
	if checkEdit {
		preview := tools.EditPreview(call.Name, call.Arguments)
		if preview == "" {
			return false, ""
		}
		if p.confirmEdit == nil {
			return true, "Edit requires approval, but no approval handler is available. No user decision was received."
		}
		if !p.confirmEdit("Apply this edit once? "+strconv.Quote(security.Redact(p.rootDir)), preview) {
			return true, "User declined to apply edits."
		}
	}
	return false, ""
}

// handleTaskList records the model's task list and returns the tool result.
func (p *Processor) handleTaskList(call llm.ToolCall, reporter Reporter) string {
	var list types.TaskList
	if err := json.Unmarshal([]byte(security.Redact(string(call.Arguments))), &list); err == nil {
		p.mu.Lock()
		p.taskList = &list
		p.mu.Unlock()
		if reporter != nil {
			reporter.Tasks(&list)
		}
	}
	return "Task list updated."
}

// summarize condenses the conversation once it grows past the configured
// threshold, then trims the history it summarized.
//
// The request used to concatenate every message with no budget at all, so on a
// long conversation the compaction call could itself exceed the context window,
// and it ran on every turn past the threshold rather than only when the history
// had grown since the last one.
func (p *Processor) summarize(ctx context.Context) string {
	threshold := p.cfg.CompactAfter()
	if threshold <= 0 {
		return ""
	}
	limit, _ := p.limits(0)
	count, n := p.ctxMgr.stats()
	// Charge only the history that will actually reach the model.
	// Folding works on a copy so manual compaction and undo retain all reads.
	if count < threshold || n <= limit/2 || foldReads(p.ctxMgr.snapshotMessages(), n) <= limit/2 {
		return ""
	}
	return p.compact(ctx, false)
}

// Compact runs compaction on demand, for the /compact command.
func (p *Processor) Compact(ctx context.Context) string {
	return p.compact(ctx, true)
}

func redactMessage(message llm.Message) llm.Message {
	message.Text = security.Redact(message.Text)
	message.Reasoning = security.Redact(message.Reasoning)
	message.ToolCalls = append([]llm.ToolCall(nil), message.ToolCalls...)
	for i := range message.ToolCalls {
		message.ToolCalls[i].Arguments = json.RawMessage(security.Redact(string(message.ToolCalls[i].Arguments)))
	}
	return message
}

// --- accessors used by the TUI/CLI ---

// Status is a snapshot for the footer.
type Status struct {
	Model        string
	Effort       string
	MessageCount int
	// TotalTokens is the context size: the last request's real input tokens
	// when the provider reported usage, otherwise a len/4 estimate.
	TotalTokens int
	// Estimated is true when TotalTokens is the fallback estimate.
	Estimated bool
	// MaxTokens is the model's context window, so callers can report how full
	// it is rather than an absolute token count that means little on its own.
	// Zero when the model is unrecognised and none was declared, in which case
	// callers show the raw count instead of an invented percentage.
	MaxTokens int
	// SessionCost is the running spend in US dollars, summed across every
	// request this session. Zero when the model's rate is not known.
	SessionCost float64
	// CostKnown is false for a model with no published rate, including any
	// custom endpoint, so the UI can stay silent rather than show $0.00.
	CostKnown bool
}

// GetStatus returns a footer snapshot.
func (p *Processor) GetStatus() Status {
	count, tokens := p.ctxMgr.stats()
	p.mu.Lock()
	usage := p.lastUsage
	total := p.totalUsage
	p.mu.Unlock()
	model := p.cfg.LLM.Model + " (not connected)"
	if p.provider != nil {
		model = p.provider.Model()
	}
	s := Status{
		Model:        model,
		Effort:       p.cfg.LLM.ReasoningEffort,
		MessageCount: count,
		TotalTokens:  tokens,
		MaxTokens:    p.contextWindow(),
		Estimated:    true,
	}
	if usage.Input > 0 {
		s.TotalTokens = usage.Input
		s.Estimated = false
	}
	if (total.Input > 0 || total.Output > 0) && llm.ResolveProvider(p.cfg.LLM) != "cliproxy" {
		if cost, ok := llm.Cost(model, total.Input, total.Output); ok {
			s.SessionCost = cost
			s.CostKnown = true
		}
	}
	return s
}

// contextWindow is the model's context window: the explicitly declared one if
// there is one, otherwise whatever is known for the model id.
//
// features.maxContextTokens is deliberately not used here. That is the budget
// for selecting which messages to send, not the model's window, and a request
// can legitimately exceed it, because the system prompt sits outside it and the
// message budget is floored. Measuring against it produced figures like 250%.
func (p *Processor) contextWindow() int {
	if declared := p.cfg.ContextWindow(); declared > 0 {
		return declared
	}
	model := p.cfg.LLM.Model
	if p.provider != nil {
		model = p.provider.Model()
	}
	if llm.ResolveProvider(p.cfg.LLM) == "cliproxy" {
		return 0
	}
	if window, ok := llm.ContextWindow(model); ok {
		return window
	}
	return 0
}

// ConfigureLLM rebuilds the provider from new LLM settings (after /connect).
// Only callable between turns: slash commands never run while processing.
func (p *Processor) ConfigureLLM(llmCfg config.LLM) error {
	llm.ApplyCompatibleEffort(&llmCfg)
	provider, err := llm.New(llmCfg)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inputScale = 0
	p.cfg.LLM = llmCfg
	p.provider = provider
	p.setupError = nil
	return nil
}

// LLMConfig returns the current provider settings, so callers can adjust one
// field and hand the whole thing back to ConfigureLLM.
func (p *Processor) LLMConfig() config.LLM {
	return p.cfg.LLM
}

// SetConfirmHandlers wires interactive confirmation callbacks.
func (p *Processor) SetConfirmHandlers(confirm func(string) bool, confirmEdit func(string, string) bool) {
	p.confirm = confirm
	p.confirmEdit = confirmEdit
}

// EnqueueMessage queues a message to interrupt the running turn.
func (p *Processor) EnqueueMessage(msg string) {
	p.TraceInput("queued", msg)
	p.mu.Lock()
	p.queue = append(p.queue, security.Redact(msg))
	p.mu.Unlock()
}

// TakeQueuedMessages atomically transfers pending follow-ups to the caller.
// The UI uses this before cancellation so send-now cannot race queue delivery.
func (p *Processor) TakeQueuedMessages() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	messages := p.queue
	p.queue = nil
	return messages
}
func (p *Processor) PendingMessageCount() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.queue) }
func (p *Processor) deliverQueued(reporter Reporter) bool {
	messages := p.TakeQueuedMessages()
	if len(messages) == 0 {
		return false
	}
	p.ctxMgr.addUser("[SYSTEM: USER INTERRUPTED WITH NEW MESSAGE]\n" + strings.Join(messages, "\n"))
	if r, ok := reporter.(interface{ QueueDelivered([]string) }); ok {
		r.QueueDelivered(messages)
	}
	return true
}

// TaskList returns the current task list (may be nil).
func (p *Processor) TaskList() *types.TaskList {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.taskList
}

// PinFile pins an allowed absolute file path into context.
func (p *Processor) PinFile(path string) error {
	p.mu.Lock()
	toolCtx := p.toolCtx
	p.mu.Unlock()
	if reason := tools.ValidateReadPath(path, toolCtx); reason != "" {
		return errors.New(reason)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("path is not a file")
	}
	p.ctxMgr.pin(path)
	return nil
}

// UnpinFile removes a pinned file.
func (p *Processor) UnpinFile(path string) { p.ctxMgr.unpin(path) }

// PinnedFiles returns the pinned file paths.
func (p *Processor) PinnedFiles() []string { return p.ctxMgr.pinnedFiles() }

// ReloadSkills rebuilds the skills catalog after an install.
func (p *Processor) ReloadSkills() { p.ctxMgr.reloadSkills() }

// RootDir returns the project root.
func (p *Processor) RootDir() string { return p.rootDir }

// AddDir grants the session access to an additional directory (/add-dir). It
// resolves ~ and relative paths against the project root, validates the target,
// and returns the resolved absolute path.
func (p *Processor) AddDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("usage: /add-dir <path>")
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.rootDir, path)
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errors.New("directory not found: " + abs)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", errors.New("directory not found: " + abs)
	}
	if !info.IsDir() {
		return "", errors.New("not a directory: " + abs)
	}

	p.mu.Lock()
	roots := p.toolCtx.Roots()
	p.mu.Unlock()
	for _, root := range roots {
		if tools.EnsureAbsoluteWithinRoot(abs, root) == "" {
			return "", errors.New(abs + " is already accessible (inside " + root + ")")
		}
	}

	p.mu.Lock()
	p.testGrants = nil
	p.checks = checkOptions{}
	p.toolCtx.ExtraDirs = append(append([]string(nil), p.toolCtx.ExtraDirs...), abs)
	p.mu.Unlock()
	p.ctxMgr.addExtraDir(abs)
	return abs, nil
}

// ExtraDirs returns the directories added via AddDir.
func (p *Processor) ExtraDirs() []string { return p.ctxMgr.extraDirList() }

// Connected reports whether a provider is configured.
func (p *Processor) Connected() bool { return p.provider != nil }

// Snapshot returns copies of the serializable session state.
func (p *Processor) Snapshot() (messages []llm.Message, summary string, pinned []string, count int) {
	messages, summary, pinned = p.ctxMgr.sessionState()
	return messages, summary, pinned, len(messages)
}

// Restore loads persisted session state.
func (p *Processor) Restore(messages []llm.Message, summary string, pinned []string) {
	p.stopDetailedTrace()
	p.toolCtx.Outputs.Clear()
	p.mu.Lock()
	p.discovered = nil
	p.rules = nil
	p.inheritedDenials = nil
	p.testGrants = nil
	p.checks = checkOptions{}
	p.edits = nil
	p.toolCtx.ExtraDirs = nil
	p.taskList = nil
	p.queue = nil
	p.inputScale = 0
	p.lastUsage = llm.Usage{}
	p.totalUsage = llm.Usage{}
	p.mu.Unlock()
	p.ctxMgr.restore(messages, summary, pinned)
	// Guard against sessions persisted mid-turn with unanswered tool calls.
	p.ctxMgr.closeOpenToolCalls("[Session restored before this tool ran]")
}

// streamSink turns provider deltas into whole redacted lines.
//
// Redaction cannot run on a raw fragment, because a provider splits wherever
// it likes and a credential can straddle two of them. Buffering to the last
// newline keeps every emitted line complete, so security.Redact sees the same
// text it would have seen in a non-streamed response. The cost is that output
// appears a line at a time rather than a token at a time.
type streamSink struct {
	reporter Reporter
	buf      strings.Builder
	emitted  bool
}

func newStreamSink(reporter Reporter) *streamSink {
	return &streamSink{reporter: reporter}
}

func (s *streamSink) write(chunk string) {
	// The buffer contains no newline. Only scan newly arrived bytes.
	cut := strings.LastIndexByte(chunk, '\n')
	if cut < 0 {
		s.buf.WriteString(chunk)
		return
	}
	s.buf.WriteString(chunk[:cut+1])
	complete := s.buf.String()
	s.buf.Reset()
	s.buf.WriteString(chunk[cut+1:])
	if out := security.Redact(complete); out != "" {
		s.emitted = true
		s.reporter.AssistantDelta(out)
	}
}

// flush emits any trailing partial line and reports whether anything was shown.
func (s *streamSink) flush() bool {
	if rest := s.buf.String(); rest != "" {
		s.buf.Reset()
		if out := security.Redact(rest); out != "" {
			s.emitted = true
			s.reporter.AssistantDelta(out)
		}
	}
	return s.emitted
}

// SetupError reports why a disconnected processor needs /connect.
func (p *Processor) SetupError() error { return p.setupError }

// HasRunningJobs reports whether Close would stop agent-started commands.
func (p *Processor) HasRunningJobs() bool { return p.toolCtx.Processes.Running() }

func (p *Processor) JobMonitor() tools.JobMonitor { return p.toolCtx.Processes.Monitor() }

// Close releases optional resources owned by this processor.
func (p *Processor) Close() error {
	p.toolCtx.Outputs.Clear()
	p.toolCtx.Processes.Close()
	return p.CloseBrowser()
}

// SetQuestionHandler connects interactive user input before a turn starts.
func (p *Processor) SetQuestionHandler(handler tools.QuestionHandler) {
	p.toolCtx.AskQuestion = handler
}

// SetYOLO changes approval bypass for this process only. Turning it off restores
// the original approval policy; tool rules and path guardrails still apply.
func (p *Processor) SetYOLO(enabled bool) {
	p.mu.Lock()
	if p.yolo != enabled {
		p.testGrants = nil
	}
	p.yolo = enabled
	p.mu.Unlock()
}
func (p *Processor) YOLO() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.yolo }
