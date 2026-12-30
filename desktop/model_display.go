package main

import (
	"embed"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/exp/shiny/materialdesign/icons"
)

//go:embed logos/*.ivg
var logoFiles embed.FS

// Keep one stable slice per logo for screen.icon's glyph cache.
var modelLogos = func() map[string][]byte {
	files, err := logoFiles.ReadDir("logos")
	if err != nil {
		panic(err)
	}
	logos := make(map[string][]byte, len(files))
	for _, file := range files {
		data, err := logoFiles.ReadFile("logos/" + file.Name())
		if err != nil {
			panic(err)
		}
		logos[strings.TrimSuffix(file.Name(), ".ivg")] = data
	}
	return logos
}()

var modelPublishers = map[string]string{
	"gpt": "openai", "chatgpt": "openai", "codex": "openai",
	"o1": "openai", "o3": "openai", "o4": "openai",
	"claude": "anthropic", "gemini": "google", "gemma": "google",
	"mistralai": "mistral", "mixtral": "mistral", "codestral": "mistral", "devstral": "mistral",
	"grok": "xai", "x-ai": "xai", "qwen": "alibaba",
	"llama": "meta", "meta-llama": "meta", "moonshotai": "moonshot", "kimi": "moonshot",
	"glm": "zai", "z-ai": "zai", "command": "cohere", "phi": "microsoft",
	"nemotron": "nvidia", "sonar": "perplexity",
}

// Prefer a routed ID's publisher over its model family. This keeps
// private namespaces unbranded even when the name resembles a public ID.
func modelBrand(id string) string {
	name, _, routed := strings.Cut(strings.ToLower(id), "/")
	if !routed {
		name, _, _ = strings.Cut(name, "-")
		if modelPublishers[name] == "" {
			name = strings.TrimRight(name, "0123456789.")
		}
	}
	if publisher := modelPublishers[name]; publisher != "" {
		return publisher
	}
	return name
}

func modelLogo(id string) []byte {
	if logo := modelLogos[modelBrand(id)]; logo != nil {
		return logo
	}
	return icons.HardwareMemory
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if upper := unicode.ToUpper(r); upper != r {
		return string(upper) + s[n:]
	}
	return s
}

// Format labels only. Keep route prefixes and version numbers visible, and
// leave custom IDs intact apart from the initial capital.
func modelLabel(id string) string {
	prefix := ""
	if owner, model, ok := strings.Cut(id, "/"); ok {
		switch owner {
		case "openai", "openrouter":
			owner = providerLabel(owner)
		case "deepseek":
			owner = "DeepSeek"
		}
		prefix, id = upperFirst(owner)+"/", model
	}
	words := strings.Split(id, "-")
	switch strings.ToLower(words[0]) {
	case "gpt", "glm":
		words[0] = strings.ToUpper(words[0])
	case "chatgpt":
		words[0] = "ChatGPT"
	case "deepseek":
		words[0] = "DeepSeek"
	case "minimax":
		words[0] = "MiniMax"
	default:
		if modelLogos[modelBrand(id)] == nil {
			return prefix + upperFirst(id)
		}
		words[0] = upperFirst(words[0])
	}
	var label strings.Builder
	label.WriteString(prefix)
	label.WriteString(words[0])
	for i := 1; i < len(words); i++ {
		prev, word := words[i-1], words[i]
		switch {
		case words[0] == "Claude" && len(prev) == 1 && len(word) == 1 && startsWithDigit(prev) && startsWithDigit(word):
			label.WriteByte('.')
		case startsWithDigit(word) && (prev == "GPT" || prev == "GLM" || startsWithDigit(prev)):
			label.WriteByte('-')
		default:
			label.WriteByte(' ')
		}
		label.WriteString(upperFirst(word))
	}
	return label.String()
}

func startsWithDigit(word string) bool {
	return word != "" && word[0] >= '0' && word[0] <= '9'
}
