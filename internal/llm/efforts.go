package llm

import (
	"slices"
	"strings"

	"github.com/rushikeshg25/cool-code/internal/config"
)

// Efforts returns explicit levels. The provider default always omits the field.
// The proxy's /models response has no effort metadata. Limit overrides to
// routes with verified validation responses, leaving custom IDs unchanged.
func Efforts(provider, model string) []string {
	if provider == "cliproxy" {
		switch strings.ToLower(model) {
		case "gpt-6-astra", "gpt-6.2-astra", "gpt-6.3-astra",
			"gpt-6-sol", "gpt-6.1-sol", "gpt-6.2-sol",
			"gpt-6-luna", "gpt-5.6-luna", "gpt-6.1-terra":
			return []string{"low", "medium", "high", "xhigh", "max"}
		case "codex-auto-review":
			return []string{"low", "medium", "high", "xhigh"}
		}
	}
	return []string{"minimal", "low", "medium", "high", "xhigh"}
}

func AllowsEffort(cfg config.LLM, level string) bool {
	return level == "" || slices.Contains(Efforts(ResolveProvider(cfg), cfg.Model), level)
}

// Ignore an incompatible inherited preference without changing the saved
// setting. Explicit picker and CLI choices are validated before this point.
func ApplyCompatibleEffort(cfg *config.LLM) {
	if !AllowsEffort(*cfg, cfg.ReasoningEffort) {
		cfg.ReasoningEffort = ""
	}
}
