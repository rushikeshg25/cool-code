package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/security"
	"github.com/rushikeshg25/cool-code/internal/tools"
	"github.com/rushikeshg25/cool-code/internal/types"
)

// usageEvent is a redacted dev trace of normalized requests, responses, and tools.
// A request spans the provider call, including any transport retries. Its usage
// is only what the provider reported, not an estimate of invisible retry costs.
type usageEvent struct {
	Payload    json.RawMessage `json:"payload,omitempty"`
	Error      string          `json:"error,omitempty"`
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	RequestID  string          `json:"request_id,omitempty"`
	Kind       string          `json:"kind"`
	Provider   string          `json:"provider,omitempty"`
	Model      string          `json:"model,omitempty"`
	Started    time.Time       `json:"started_at"`
	Finished   time.Time       `json:"finished_at"`
	DurationMS int64           `json:"duration_ms"`
	Status     string          `json:"status"`
	Usage      *llm.Usage      `json:"usage,omitempty"`
	UsageKnown bool            `json:"usage_known"`
	Tools      []string        `json:"requested_tools,omitempty"`
	InputTools []string        `json:"input_tool_results,omitempty"`
	Tool       string          `json:"tool,omitempty"`
	ToolIndex  *int            `json:"tool_index,omitempty"`
}

type usageTotal struct{ requests, unknown, input, output int }
type usageMeter struct {
	mode      string
	bytes     int
	remaining int
	mu        sync.Mutex
	filename  string
	created   bool
	writeErr  error
	recent    []usageEvent
	totals    map[string]usageTotal
}

// SetTraceMode changes future events only. The operator must explicitly
// request payloads. Project configuration cannot enable detailed logging.
func (p *Processor) SetTraceMode(mode string) string {
	m := &p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	switch mode {
	case "off", "metadata", "full":
		m.mode = mode
		m.remaining = 0
		if mode == "full" {
			m.remaining = 100
			return "Full trace enabled for up to 100 events. Logs may contain private data. Use /usage metadata to stop detailed tracing."
		}
		return "Trace mode · " + mode
	default:
		return "Usage: /usage [metadata|full|off]"
	}
}

func (p *Processor) stopDetailedTrace() {
	m := &p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == "full" {
		m.mode, m.remaining = "metadata", 0
	}
}

func (p *Processor) payload(value any) json.RawMessage {
	m := &p.meter
	m.mu.Lock()
	enabled := m.mode == "full" && m.writeErr == nil && m.remaining > 0
	m.mu.Unlock()
	if !enabled {
		return nil
	}
	return traceJSON(value)
}

func meterToolName(name string) string {
	if _, ok := tools.Lookup(name); ok || name == discoveryDef.Name || name == spawnAgentTool || name == updateTaskListTool {
		return name
	}
	return "unknown_tool"
}

func (p *Processor) recordUsage(e usageEvent) {
	m := &p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode != "full" || m.remaining <= 0 {
		e.Payload = nil
		e.Error = ""
	} else {
		m.remaining--
		if m.remaining == 0 {
			m.mode = "metadata"
		}
	}
	if m.mode != "off" && m.filename == "" {
		m.filename = "token-usage-dev-" + uuid.NewString() + ".jsonl"
	}
	if e.Type == "request" {
		if m.totals == nil {
			m.totals = make(map[string]usageTotal)
		}
		t := m.totals[e.Kind]
		t.requests++
		if e.UsageKnown {
			t.input += e.Usage.Input
			t.output += e.Usage.Output
		} else {
			t.unknown++
		}
		m.totals[e.Kind] = t
	}
	// Only retain metadata in memory; detailed payloads remain in the private log.
	metadata := e
	metadata.Payload = nil
	metadata.Error = ""
	if e.Type == "request" || e.Type == "tool" {
		m.recent = append(m.recent, metadata)
	}
	if len(m.recent) > 20 {
		m.recent = append([]usageEvent(nil), m.recent[len(m.recent)-20:]...)
	}
	// Fail visibly but do not fail a model/tool action if logging is unavailable.
	if m.mode != "off" && m.writeErr == nil {
		m.writeErr = m.append(p.rootDir, e)
	}
}

func (m *usageMeter) append(rootDir string, e usageEvent) error {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.Mkdir("logs", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	// OpenRoot prevents a logs symlink from redirecting the ledger outside the project.
	flags := os.O_WRONLY | os.O_APPEND
	if !m.created {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := root.OpenFile(filepath.Join("logs", m.filename), flags, 0o600)
	if err != nil {
		return err
	}
	m.created = true
	raw, err := json.Marshal(e)
	if err == nil && len(raw)+1 > 4*1024*1024-m.bytes {
		err = errors.New("4 MiB trace limit reached")
	}
	if err == nil {
		var n int
		n, err = f.Write(append(raw, '\n'))
		m.bytes += n
	}
	return errors.Join(err, f.Close())
}

func (p *Processor) completeMetered(ctx context.Context, kind string, provider llm.Provider, req llm.Request, onDelta func(string)) (llm.Message, string, error) {
	start := time.Now()
	id := uuid.NewString()
	p.recordUsage(usageEvent{Type: "request_start", ID: id, Kind: kind, Provider: security.Redact(provider.Name()), Model: security.Redact(provider.Model()), Started: start.UTC(), Status: "started", Payload: p.payload(req)})
	var resp llm.Message
	var err error
	if streamer, ok := provider.(llm.Streamer); ok && onDelta != nil {
		resp, err = streamer.Stream(ctx, req, onDelta)
	} else {
		resp, err = provider.Complete(ctx, req)
	}
	end := time.Now()
	status := "completed"
	if err != nil {
		status = "failed"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = "cancelled"
		}
	}
	known := resp.Usage.Reported || resp.Usage.Input > 0 || resp.Usage.Output > 0
	e := usageEvent{Type: "request", ID: id, Kind: kind, Provider: security.Redact(provider.Name()), Model: security.Redact(provider.Model()), Started: start.UTC(), Finished: end.UTC(), DurationMS: end.Sub(start).Milliseconds(), Status: status, UsageKnown: known}
	e.Payload = p.payload(resp)
	if err != nil {
		e.Error = security.Redact(err.Error())
	}
	if known {
		u := resp.Usage
		e.Usage = &u
	}
	for _, call := range resp.ToolCalls {
		e.Tools = append(e.Tools, meterToolName(call.Name))
	}
	for _, msg := range req.Messages {
		if msg.Role == llm.RoleTool {
			e.InputTools = append(e.InputTools, meterToolName(msg.ToolName))
		}
	}
	p.recordUsage(e)
	if known {
		p.mu.Lock()
		if kind == "main" {
			p.lastUsage = resp.Usage
		}
		p.totalUsage.Input += resp.Usage.Input
		p.totalUsage.Output += resp.Usage.Output
		p.mu.Unlock()
	}
	return resp, id, err
}

func (p *Processor) runMeteredTool(toolCtx tools.Context, kind, requestID string, index int, call llm.ToolCall, readOnly bool) types.ToolResult {
	start := time.Now()
	var result types.ToolResult
	if readOnly {
		result = tools.RunReadOnly(toolCtx, call.Name, call.Arguments)
	} else {
		result = tools.Run(toolCtx, call.Name, call.Arguments)
	}
	p.recordTool(kind, requestID, index, call, &result, start, meterToolStatus(toolCtx.Ctx, result))
	return result
}

func meterToolStatus(ctx context.Context, result types.ToolResult) string {
	if ctx != nil && ctx.Err() != nil {
		return "cancelled"
	}
	if result.Failed {
		return "failed"
	}
	return "completed"
}

func (p *Processor) recordTool(kind, requestID string, index int, call llm.ToolCall, result *types.ToolResult, start time.Time, status string) {
	end := time.Now()
	p.recordUsage(usageEvent{Type: "tool", ID: uuid.NewString(), RequestID: requestID, Kind: kind, Started: start.UTC(), Finished: end.UTC(), DurationMS: end.Sub(start).Milliseconds(), Status: status, Tool: meterToolName(call.Name), ToolIndex: &index, Payload: p.payload(map[string]any{"call": call, "result": result})})
}

// UsageReport covers this processor's lifetime, including /fork and restored chats.
func (p *Processor) UsageReport() string {
	m := &p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	b.WriteString("Dev token usage for this running instance (all chats)\n")
	mode := m.mode
	if mode == "" {
		mode = "metadata"
	}
	fmt.Fprintf(&b, "Logging · %s · %d bytes / 4 MiB · /usage metadata|full|off\n", mode, m.bytes)
	for _, kind := range []string{"main", "subagent", "btw", "compaction"} {
		if t, ok := m.totals[kind]; ok {
			fmt.Fprintf(&b, "\n%s: %d requests · %d input · %d output · %d usage unavailable", kind, t.requests, t.input, t.output, t.unknown)
		}
	}
	b.WriteString("\n\nRecent events (UTC):")
	for _, e := range m.recent {
		fmt.Fprintf(&b, "\n%s %s %s · %d ms · %s", e.Started.Format(time.RFC3339Nano), e.Kind, e.Type, e.DurationMS, e.Status)
		if e.Type == "tool" {
			fmt.Fprintf(&b, " · %s", e.Tool)
			continue
		}
		fmt.Fprintf(&b, " · %s/%s", e.Provider, e.Model)
		if e.UsageKnown {
			fmt.Fprintf(&b, " · input %d / output %d", e.Usage.Input, e.Usage.Output)
			if e.Usage.CachedInput != nil {
				fmt.Fprintf(&b, " · cached input %d", *e.Usage.CachedInput)
			}
			if e.Usage.Reasoning != nil {
				fmt.Fprintf(&b, " · reasoning %d", *e.Usage.Reasoning)
			}
		} else {
			b.WriteString(" · usage unavailable")
		}
		if len(e.Tools) > 0 {
			fmt.Fprintf(&b, " · tools: %s", strings.Join(e.Tools, ", "))
		}
	}
	if m.mode == "off" {
		b.WriteString("\nDisk logging off.")
	} else if m.filename != "" {
		fmt.Fprintf(&b, "\n\nLog: %s", filepath.Join(p.rootDir, "logs", m.filename))
	} else {
		b.WriteString("\nNo requests recorded yet.")
	}
	if m.writeErr != nil {
		fmt.Fprintf(&b, "\nLog write failed; subsequent records are only kept in memory (latest 20): %s", security.Redact(m.writeErr.Error()))
	}
	b.WriteString("\n\nCounts are provider-reported per request. Cached input and reasoning are subsets, not extra tokens. Exact per-tool tokens, hidden retries, billing, and remaining subscription quota are unavailable.")
	return security.SanitizeTerminal(b.String())
}

// traceJSON redacts values after decoding JSON, so escaped secrets and nested
// arguments are handled without corrupting JSON. Invalid JSON stays traceable.
func traceJSON(value any) json.RawMessage {
	raw, err := json.Marshal(traceValue(value))
	if err != nil {
		raw, _ = json.Marshal(map[string]string{"serialization_error": security.Redact(err.Error())})
		return raw
	}
	var data any
	if err = json.Unmarshal(raw, &data); err != nil {
		return nil
	}
	cleanTrace(data)
	raw, _ = json.Marshal(data)
	return raw
}
func cleanTrace(value any) {
	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			if text, ok := item.(string); ok {
				lower := strings.ToLower(strings.ReplaceAll(k, "_", ""))
				sensitive := false
				for _, marker := range []string{"apikey", "accesstoken", "authtoken", "authorization", "password", "passwd", "privatekey", "clientsecret", "credential", "cookie"} {
					if strings.Contains(lower, marker) {
						sensitive = true
						break
					}
				}
				if lower == "secret" {
					sensitive = true
				}
				if sensitive {
					v[k] = security.Replacement
				} else {
					v[k] = security.Redact(text)
				}
			} else {
				cleanTrace(item)
			}
		}
	case []any:
		for i, item := range v {
			if text, ok := item.(string); ok {
				v[i] = security.Redact(text)
			} else {
				cleanTrace(item)
			}
		}
	}
}

func (p *Processor) TraceInput(kind, text string) {
	now := time.Now().UTC()
	p.recordUsage(usageEvent{Type: "user_input", ID: uuid.NewString(), Kind: kind, Started: now, Finished: now, Status: "received", Payload: p.payload(map[string]string{"text": text})})
}
func (p *Processor) traceToolStart(kind, requestID string, index int, call llm.ToolCall) {
	p.recordUsage(usageEvent{Type: "tool_start", ID: uuid.NewString(), RequestID: requestID, Kind: kind, Started: time.Now().UTC(), Status: "requested", Tool: meterToolName(call.Name), ToolIndex: &index, Payload: p.payload(call)})
}

// Tool fragments can be incomplete when streaming is cancelled. Keep those
// arguments as text instead of losing the entire response to a JSON error.
func traceValue(value any) any {
	switch v := value.(type) {
	case llm.ToolCall:
		var args any
		if json.Unmarshal(v.Arguments, &args) != nil {
			args = string(v.Arguments)
		}
		return map[string]any{"id": v.ID, "name": v.Name, "arguments": args}
	case llm.Message:
		calls := make([]any, 0, len(v.ToolCalls))
		for _, call := range v.ToolCalls {
			calls = append(calls, traceValue(call))
		}
		return map[string]any{"role": v.Role, "text": v.Text, "reasoning": v.Reasoning, "tool_calls": calls, "tool_call_id": v.ToolCallID, "tool_name": v.ToolName, "usage": v.Usage}
	case llm.Request:
		messages := make([]any, 0, len(v.Messages))
		for _, message := range v.Messages {
			messages = append(messages, traceValue(message))
		}
		return map[string]any{"System": v.System, "Messages": messages, "Tools": v.Tools, "Temperature": v.Temperature, "MaxTokens": v.MaxTokens}
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = traceValue(item)
		}
		return out
	default:
		return value
	}
}
