package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type googleProvider struct{ baseProvider }

func (p *googleProvider) Name() string { return "google" }

type geminiPart struct {
	ThoughtSignature string            `json:"thoughtSignature,omitempty"`
	InlineData       map[string]string `json:"inlineData,omitempty"`
	Thought          bool              `json:"thought,omitempty"`
	Text             string            `json:"text,omitempty"`
	FunctionCall     *geminiFuncCall   `json:"functionCall,omitempty"`
	FunctionResp     *geminiFuncResp   `json:"functionResponse,omitempty"`
}

type geminiFuncCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFuncResp struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

// buildBody converts a Request into the generateContent body.
func (p *googleProvider) buildBody(req Request) map[string]any {
	var contents []geminiContent
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			parts := []geminiPart{{Text: m.Text}}
			if im := m.Image; im != nil {
				parts = append(parts, geminiPart{InlineData: map[string]string{"mimeType": im.MIME, "data": im.Data}})
			}
			contents = append(contents, geminiContent{Role: "user", Parts: parts})
		case RoleAssistant:
			var parts []geminiPart
			if m.Text != "" {
				parts = append(parts, geminiPart{Text: m.Text})
			}
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if len(args) == 0 {
					args = json.RawMessage("{}")
				}
				parts = append(parts, geminiPart{ThoughtSignature: tc.GeminiSignature, FunctionCall: &geminiFuncCall{Name: tc.Name, Args: args}})
			}
			contents = append(contents, geminiContent{Role: "model", Parts: parts})
		case RoleTool:
			part := geminiPart{FunctionResp: &geminiFuncResp{
				Name:     m.ToolName,
				Response: map[string]any{"result": m.Text},
			}}
			// Merge consecutive tool results into one user turn.
			if n := len(contents); n > 0 && contents[n-1].Role == "user" && isFuncRespTurn(contents[n-1]) {
				contents[n-1].Parts = append(contents[n-1].Parts, part)
			} else {
				contents = append(contents, geminiContent{Role: "user", Parts: []geminiPart{part}})
			}
		}
	}

	body := map[string]any{"contents": contents}
	if req.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": req.System}}}
	}
	if len(req.Tools) > 0 {
		var decls []map[string]any
		for _, t := range req.Tools {
			decl := map[string]any{"name": t.Name, "description": t.Description}
			if params := convertSchemaForGemini(t.Parameters); hasProperties(params) {
				decl["parameters"] = params
			}
			decls = append(decls, decl)
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	genConfig := map[string]any{}
	if req.Temperature != nil {
		genConfig["temperature"] = *req.Temperature
	}
	limit := p.outputLimit(req)
	if limit > 0 {
		genConfig["maxOutputTokens"] = limit
	}
	if len(genConfig) > 0 {
		body["generationConfig"] = genConfig
	}
	return body
}

type geminiResponse struct {
	Error      json.RawMessage `json:"error"`
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
	UsageMetadata *struct {
		PromptTokenCount     int
		CandidatesTokenCount int
		ThoughtsTokenCount   int
	}
}

func (r geminiResponse) appendTo(out *messageBuilder, onDelta func(string)) error {
	if err := completionError(r.Error); err != nil {
		return err
	}
	if u := r.UsageMetadata; u != nil {
		out.Usage = Usage{Input: u.PromptTokenCount, Output: u.CandidatesTokenCount + u.ThoughtsTokenCount, Reported: true, Reasoning: &u.ThoughtsTokenCount}
	}
	if len(r.Candidates) == 0 {
		return nil
	}
	for _, part := range r.Candidates[0].Content.Parts {
		if part.Thought {
			out.reasoning.WriteString(part.Text)
			continue
		}
		if part.Text != "" {
			out.text.WriteString(part.Text)
			if onDelta != nil {
				onDelta(part.Text)
			}
		}
		if call := part.FunctionCall; call != nil {
			args := call.Args
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: call.Name, Name: call.Name, Arguments: args, GeminiSignature: part.ThoughtSignature})
		}
	}
	return nil
}

func (p *googleProvider) Complete(ctx context.Context, req Request) (Message, error) {
	url := providerEndpoint("google", p.baseURL) + p.model + ":generateContent"
	var resp geminiResponse
	if err := postJSON(ctx, url, p.authHeaders(), p.buildBody(req), &resp); err != nil {
		return Message{}, err
	}
	out := messageBuilder{Message: Message{Role: RoleAssistant}}
	err := resp.appendTo(&out, nil)
	return out.finish(), err
}

func (p *googleProvider) Stream(ctx context.Context, req Request, onDelta func(string)) (Message, error) {
	url := providerEndpoint("google", p.baseURL) + p.model + ":streamGenerateContent?alt=sse"
	out := messageBuilder{Message: Message{Role: RoleAssistant}}
	var providerErr error
	err := streamSSE(ctx, url, p.authHeaders(), p.buildBody(req), func(_ string, data []byte) {
		if providerErr != nil {
			return
		}
		var chunk geminiResponse
		if err := json.Unmarshal(data, &chunk); err != nil {
			providerErr = errors.New("invalid Gemini stream event")
			return
		}
		providerErr = chunk.appendTo(&out, onDelta)
	})
	if err != nil {
		return out.finish(), err
	}
	return out.finish(), providerErr
}

func (p *googleProvider) authHeaders() map[string]string {
	if p.baseURL != "" {
		return map[string]string{"Authorization": "Bearer " + p.apiKey}
	}
	return map[string]string{"x-goog-api-key": p.apiKey}
}

func isFuncRespTurn(c geminiContent) bool {
	for _, p := range c.Parts {
		if p.FunctionResp == nil {
			return false
		}
	}
	return len(c.Parts) > 0
}

func hasProperties(schema map[string]any) bool {
	props, ok := schema["properties"].(map[string]any)
	return ok && len(props) > 0
}

// convertSchemaForGemini uppercases JSON-schema "type" values (Gemini expects
// the OpenAPI Type enum, e.g. STRING/OBJECT) recursively.
func convertSchemaForGemini(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	out := make(map[string]any, len(schema))
	for k, v := range schema {
		switch k {
		case "type":
			if s, ok := v.(string); ok {
				out[k] = strings.ToUpper(s)
			} else {
				out[k] = v
			}
		case "properties":
			if props, ok := v.(map[string]any); ok {
				conv := make(map[string]any, len(props))
				for name, p := range props {
					if pm, ok := p.(map[string]any); ok {
						conv[name] = convertSchemaForGemini(pm)
					} else {
						conv[name] = p
					}
				}
				out[k] = conv
			}
		case "items":
			if im, ok := v.(map[string]any); ok {
				out[k] = convertSchemaForGemini(im)
			} else {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}
