package llm

import (
	"context"
	"encoding/json"
)

type openaiProvider struct{ baseProvider }

func (p *openaiProvider) Name() string {
	if p.kind == "openrouter" || p.kind == "cliproxy" {
		return p.kind
	}
	return "openai"
}

// Optional counts distinguish absent usage from a reported zero.
type openaiUsage struct {
	PromptTokens     *int `json:"prompt_tokens"`
	CompletionTokens *int `json:"completion_tokens"`
	PromptDetails    struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *openaiUsage) usage() Usage {
	if u == nil || u.PromptTokens == nil || u.CompletionTokens == nil {
		return Usage{}
	}
	return Usage{Input: *u.PromptTokens, Output: *u.CompletionTokens, Reported: true, CachedInput: u.PromptDetails.CachedTokens, Reasoning: u.CompletionDetails.ReasoningTokens}
}

type openaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openaiMessage struct {
	Image      *InlineImage     `json:"-"`
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []openaiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

// buildBody converts a Request into the chat-completions body + headers.
func (p *openaiProvider) buildBody(req Request) (map[string]any, map[string]string) {
	var messages []openaiMessage
	if req.System != "" {
		messages = append(messages, openaiMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			messages = append(messages, openaiMessage{Role: "user", Content: m.Text, Image: m.Image})
		case RoleAssistant:
			om := openaiMessage{Role: "assistant", Content: m.Text}
			for _, tc := range m.ToolCalls {
				args := string(tc.Arguments)
				if args == "" {
					args = "{}"
				}
				var otc openaiToolCall
				otc.ID = tc.ID
				otc.Type = "function"
				otc.Function.Name = tc.Name
				otc.Function.Arguments = args
				om.ToolCalls = append(om.ToolCalls, otc)
			}
			messages = append(messages, om)
		case RoleTool:
			messages = append(messages, openaiMessage{Role: "tool", ToolCallID: m.ToolCallID, Content: m.Text})
		}
	}

	var tools []map[string]any
	for _, t := range req.Tools {
		fn := map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		}
		tools = append(tools, map[string]any{"type": "function", "function": fn})
	}

	body := map[string]any{
		"model":    p.model,
		"messages": messages,
	}
	if p.Name() != "openrouter" && (p.serviceTier == "fast" || p.serviceTier == "priority") {
		body["service_tier"] = p.serviceTier
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	limit := p.outputLimit(req)
	if limit > 0 {
		body["max_completion_tokens"] = limit
	}
	if p.reasoningEffort != "" {
		body["reasoning_effort"] = p.reasoningEffort
	}

	if p.Name() == "openrouter" {
		delete(body, "max_completion_tokens")
		delete(body, "reasoning_effort")
		if limit > 0 {
			body["max_tokens"] = limit
		}
		if p.reasoningEffort != "" {
			body["reasoning"] = map[string]any{"effort": p.reasoningEffort}
		}
	}

	headers := map[string]string{"Authorization": "Bearer " + p.apiKey}
	return body, headers
}

func (p *openaiProvider) Complete(ctx context.Context, req Request) (Message, error) {
	body, headers := p.buildBody(req)

	var resp struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message struct {
				Content          string           `json:"content"`
				Reasoning        string           `json:"reasoning"`
				ReasoningContent string           `json:"reasoning_content"`
				ToolCalls        []openaiToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage *openaiUsage `json:"usage"`
	}
	if err := postJSON(ctx, providerEndpoint(p.Name(), p.baseURL), headers, body, &resp); err != nil {
		return Message{}, err
	}
	if err := completionError(resp.Error); err != nil {
		return Message{}, err
	}
	usage := resp.Usage.usage()
	if len(resp.Choices) == 0 {
		return Message{Role: RoleAssistant, Usage: usage}, nil
	}
	msg := resp.Choices[0].Message
	out := Message{Role: RoleAssistant, Text: msg.Content, Usage: usage, Reasoning: msg.ReasoningContent}
	if out.Reasoning == "" {
		out.Reasoning = msg.Reasoning
	}
	for _, tc := range msg.ToolCalls {
		args := tc.Function.Arguments
		if args == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: json.RawMessage(args),
		})
	}
	return out, nil
}

// Stream implements Streamer over chat-completions SSE chunks. Tool-call
// fragments arrive keyed by index (id/name once, arguments concatenated).
func (p *openaiProvider) Stream(ctx context.Context, req Request, onDelta func(string)) (Message, error) {
	body, headers := p.buildBody(req)
	body["stream"] = true
	body["stream_options"] = map[string]any{"include_usage": true}

	out := messageBuilder{Message: Message{Role: RoleAssistant}}
	type callState struct {
		id   string
		name string
		args []byte
	}
	calls := map[int]*callState{}
	var order []int

	var providerErr error
	err := streamSSE(ctx, providerEndpoint(p.Name(), p.baseURL), headers, body, func(_ string, data []byte) {
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					Reasoning        string `json:"reasoning"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *openaiUsage `json:"usage"`
		}
		if json.Unmarshal(data, &chunk) != nil {
			return
		}
		if err := completionError(chunk.Error); err != nil {
			providerErr = err
			return
		}
		if providerErr != nil {
			return
		}
		if chunk.Usage != nil {
			out.Usage = chunk.Usage.usage()
		}
		if len(chunk.Choices) == 0 {
			return
		}
		delta := chunk.Choices[0].Delta
		if delta.ReasoningContent != "" {
			out.reasoning.WriteString(delta.ReasoningContent)
		} else {
			out.reasoning.WriteString(delta.Reasoning)
		}
		if delta.Content != "" {
			out.text.WriteString(delta.Content)
			onDelta(delta.Content)
		}
		for _, tc := range delta.ToolCalls {
			c := calls[tc.Index]
			if c == nil {
				c = &callState{}
				calls[tc.Index] = c
				order = append(order, tc.Index)
			}
			if tc.ID != "" {
				c.id = tc.ID
			}
			if tc.Function.Name != "" {
				c.name = tc.Function.Name
			}
			c.args = append(c.args, tc.Function.Arguments...)
		}
	})
	for _, idx := range order {
		c := calls[idx]
		args := c.args
		if len(args) == 0 {
			args = []byte("{}")
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: c.id, Name: c.name, Arguments: json.RawMessage(args)})
	}
	if err != nil {
		return out.finish(), err
	}
	if providerErr != nil {
		return out.finish(), providerErr
	}
	return out.finish(), nil
}

// OpenRouter may report an upstream failure inside an HTTP 200 response or SSE
// event. Treat it as a failure instead of accepting an empty/partial answer.
func completionError(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var detail struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(raw, &detail)
	return httpStatusError(detail.Code, append(append([]byte(`{"error":`), raw...), '}'))
}

func (m openaiMessage) MarshalJSON() ([]byte, error) {
	type textOnly openaiMessage
	if m.Image == nil {
		return json.Marshal(textOnly(m))
	}
	return json.Marshal(map[string]any{"role": m.Role, "content": []any{
		map[string]string{"type": "text", "text": m.Content},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + m.Image.MIME + ";base64," + m.Image.Data}},
	}})
}
