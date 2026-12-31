// Package llm provides a provider-agnostic chat interface with native
// tool-calling over Anthropic, OpenAI, OpenRouter, and Google (Gemini) REST APIs.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/creds"
)

// Role identifies the author of a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ToolCall is a model request to invoke a tool.
type ToolCall struct {
	// Gemini requires this opaque value on the same part when replaying a call.
	GeminiSignature string          `json:"geminiSignature,omitempty"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments"`
}

// Usage reports token counts from the provider for one completion.
type Usage struct {
	Input       int  `json:"input,omitempty"`
	Output      int  `json:"output,omitempty"`
	Reported    bool `json:"reported,omitempty"`
	CachedInput *int `json:"cached_input,omitempty"`
	Reasoning   *int `json:"reasoning,omitempty"`
}

// Message is one turn in the conversation. Assistant turns may carry ToolCalls;
// tool turns carry a result addressed to a prior ToolCall via ToolCallID.
type Message struct {
	Image      *InlineImage `json:"-"`
	Failed     bool         `json:"failed,omitempty"`
	Role       Role         `json:"role"`
	Text       string       `json:"text,omitempty"`
	Reasoning  string       `json:"reasoning,omitempty"`
	ToolCalls  []ToolCall   `json:"toolCalls,omitempty"`
	ToolCallID string       `json:"toolCallId,omitempty"`
	ToolName   string       `json:"toolName,omitempty"`
	Usage      Usage        `json:"usage,omitzero"`
}

// Assemble fragments without copying the entire response on every delta.
// Keep the builder local to one reply and return only the finished message.
type messageBuilder struct {
	Message
	text      strings.Builder
	reasoning strings.Builder
}

func (b *messageBuilder) finish() Message {
	b.Text = b.text.String()
	b.Reasoning = b.reasoning.String()
	return b.Message
}

// ToolDef describes a tool for the provider (JSON-schema parameters).
type ToolDef struct {
	Name        string
	Description string
	Parameters  map[string]any
	jsonSize    int
}

// WithCachedSize is for immutable built-in definitions. Budgeting can then
// sum a filtered menu without re-encoding its nested parameter maps.
func (d ToolDef) WithCachedSize() ToolDef {
	d.jsonSize = d.JSONSize()
	return d
}

func (d ToolDef) JSONSize() int {
	if d.jsonSize != 0 {
		return d.jsonSize
	}
	raw, _ := json.Marshal(d)
	return len(raw)
}

// Request is a single completion request.
type Request struct {
	System      string
	Messages    []Message
	Tools       []ToolDef
	Temperature *float64
	MaxTokens   int
}

// Provider performs completions for one backend.
type Provider interface {
	Name() string
	Model() string
	Complete(ctx context.Context, req Request) (Message, error)
}

// Streamer is an optional Provider capability: stream the completion, calling
// onDelta with each assistant-text fragment, and return the fully assembled
// message (identical to what Complete would have returned).
type Streamer interface {
	Stream(ctx context.Context, req Request, onDelta func(text string)) (Message, error)
}

// providerInfo maps a provider to its API-key env var and signup URL.
type providerInfo struct {
	kind   string
	envKey string
	keyURL string
}

var providers = map[string]providerInfo{
	"cliproxy":   {"cliproxy", "CLIPROXY_API_KEY", "http://127.0.0.1:8317"},
	"openrouter": {"openrouter", "OPENROUTER_API_KEY", "https://openrouter.ai/settings/keys"},
	"google":     {"google", "GOOGLE_GENERATIVE_AI_API_KEY", "https://aistudio.google.com/app/apikey"},
	"openai":     {"openai", "OPENAI_API_KEY", "https://platform.openai.com/api-keys"},
	"anthropic":  {"anthropic", "ANTHROPIC_API_KEY", "https://console.anthropic.com/settings/keys"},
}

// InferProvider guesses the provider from a model id.
func InferProvider(model string) string {
	m := strings.ToLower(model)
	if strings.Contains(m, "/") {
		return "openrouter"
	}
	if strings.Contains(m, "gpt") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") {
		return "openai"
	}
	if strings.Contains(m, "claude") {
		return "anthropic"
	}
	return "google"
}

// ResolveProvider returns the configured provider or the inferred one.
func ResolveProvider(cfg config.LLM) string {
	if cfg.Provider == "openai-subscription" {
		return "cliproxy"
	}
	if cfg.Provider != "" {
		return cfg.Provider
	}
	return InferProvider(cfg.Model)
}

// UnsupportedProviderError identifies a saved provider this build cannot use.
// Interactive callers can still open /connect to replace it.
type UnsupportedProviderError struct{ Provider string }

func (e *UnsupportedProviderError) Error() string {
	if strings.HasSuffix(e.Provider, "-subscription") {
		return fmt.Sprintf("provider %q is unsupported: subscription sign-in is not available; run /connect and choose an API-key provider", e.Provider)
	}
	return fmt.Sprintf("unknown provider: %s (choose google, openai, anthropic, openrouter, or cliproxy with /connect)", e.Provider)
}

// MissingKeyError signals that the required API key env var is unset.
type MissingKeyError struct {
	Provider string
	EnvKey   string
	KeyURL   string
}

func (e *MissingKeyError) Error() string {
	return fmt.Sprintf("missing API key for %s (set %s)", e.Provider, e.EnvKey)
}

// New builds a Provider for the given config, returning *MissingKeyError when
// the required API key is absent. Keys come from the /connect credentials
// store first, then the provider's env var.
func New(cfg config.LLM) (Provider, error) {
	name := ResolveProvider(cfg)
	info, ok := providers[name]
	if !ok {
		return nil, &UnsupportedProviderError{Provider: name}
	}
	baseURL := resolveBaseURL(cfg, name)
	allowInsecureHTTP := cfg.AllowInsecureHTTP != nil && *cfg.AllowInsecureHTTP
	if err := validateBaseURL(baseURL, allowInsecureHTTP); err != nil {
		return nil, err
	}
	key, keyEnv := resolveAPIKey(cfg, name, info.envKey, baseURL != "")
	if key == "" {
		return nil, &MissingKeyError{Provider: name, EnvKey: keyEnv, KeyURL: info.keyURL}
	}
	base := baseProvider{
		kind:            info.kind,
		model:           cfg.Model,
		apiKey:          key,
		baseURL:         baseURL,
		reasoningEffort: cfg.ReasoningEffort,
		serviceTier:     cfg.ServiceTier,
		temperature:     cfg.Temperature,
		maxTokens:       4096,
	}
	if cfg.MaxTokens != nil && *cfg.MaxTokens > 0 {
		base.maxTokens = *cfg.MaxTokens
	}
	switch name {
	case "anthropic":
		return &anthropicProvider{base}, nil
	case "openai", "openrouter", "cliproxy":
		return &openaiProvider{base}, nil
	default:
		return &googleProvider{base}, nil
	}
}

// resolveAPIKey supports proxy credentials without persisting the secret in
// .coolcode.json. apiKeyEnv stores only the name of the environment variable.
func resolveAPIKey(cfg config.LLM, provider, providerEnv string, customEndpoint bool) (key, envName string) {
	if cfg.APIKeyEnv != "" {
		return os.Getenv(cfg.APIKeyEnv), cfg.APIKeyEnv
	}
	if key = os.Getenv("COOLCODE_API_KEY"); key != "" {
		return key, "COOLCODE_API_KEY"
	}
	// Never forward a first-party provider credential to a custom host. Proxy
	// credentials must be supplied explicitly via COOLCODE_API_KEY or the
	// trusted global apiKeyEnv setting.
	if customEndpoint {
		return "", "COOLCODE_API_KEY"
	}
	if key = creds.APIKey(provider); key != "" {
		return key, providerEnv
	}
	return os.Getenv(providerEnv), providerEnv
}

func validateBaseURL(raw string, allowInsecureHTTP bool) error {
	if raw == "" {
		return nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("invalid provider base URL")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("provider base URL must not contain credentials, a query, or a fragment")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	loopback := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		loopback = ip.IsLoopback()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (loopback || allowInsecureHTTP)) {
		return errors.New("provider base URL must use HTTPS (HTTP is allowed only for loopback)")
	}
	return nil
}

// resolveBaseURL returns an optional provider endpoint override. The generic
// COOLCODE variable is useful for OpenAI-compatible gateways and CLI proxies;
// provider-specific variables preserve common ecosystem conventions.
func resolveBaseURL(cfg config.LLM, provider string) string {
	if cfg.BaseURL != "" {
		return cfg.BaseURL
	}
	if base := os.Getenv("COOLCODE_API_BASE_URL"); base != "" {
		return base
	}
	var env string
	switch provider {
	case "cliproxy":
		env = "CLIPROXY_BASE_URL"
	case "openrouter":
		env = "OPENROUTER_BASE_URL"
	case "openai":
		env = "OPENAI_BASE_URL"
	case "anthropic":
		env = "ANTHROPIC_BASE_URL"
	case "google":
		env = "GOOGLE_GENERATIVE_AI_BASE_URL"
	}
	return os.Getenv(env)
}

type baseProvider struct {
	kind            string
	model           string
	apiKey          string
	baseURL         string
	reasoningEffort string
	serviceTier     string
	temperature     *float64
	maxTokens       int
}

func (b baseProvider) Model() string { return b.model }

// outputLimit allows a bounded task such as compaction to request less than
// the configured maximum without ever raising the user's limit.
func (b baseProvider) outputLimit(req Request) int {
	if req.MaxTokens > 0 && (b.maxTokens <= 0 || req.MaxTokens < b.maxTokens) {
		return req.MaxTokens
	}
	return b.maxTokens
}

// InlineImage is transient. Message JSON deliberately excludes its bytes.
type InlineImage struct{ MIME, Data string }

func SupportsImages(provider, model string) bool {
	model = strings.ToLower(model)
	for _, unsupported := range []string{"text-only", "tts", "transcribe", "embedding", "audio", "realtime", "image-generation"} {
		if strings.Contains(model, unsupported) {
			return false
		}
	}
	// The proxy catalog does not describe input modalities. Only send
	// user-selected images to routes verified with an image request.
	if provider == "cliproxy" {
		switch model {
		case "gpt-6-astra", "gpt-6.2-astra", "gpt-6.3-astra",
			"gpt-6-sol", "gpt-6.1-sol", "gpt-6.2-sol",
			"gpt-6-luna", "gpt-5.6-luna", "gpt-6.1-terra", "codex-auto-review":
			return true
		}
		return false
	}
	if provider == "openrouter" {
		provider, model, _ = strings.Cut(model, "/")
	}
	switch provider {
	case "openai":
		return strings.HasPrefix(model, "gpt-4o") || strings.HasPrefix(model, "gpt-4.1") || strings.HasPrefix(model, "gpt-5")
	case "google":
		return strings.HasPrefix(model, "gemini-2") || strings.HasPrefix(model, "gemini-3")
	case "anthropic":
		return strings.HasPrefix(model, "claude-3") || strings.HasPrefix(model, "claude-sonnet-4") || strings.HasPrefix(model, "claude-opus-4") || strings.HasPrefix(model, "claude-haiku-4")
	}
	return false
}
