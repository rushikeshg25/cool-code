package main

func providerLabel(name string) string {
	switch name {
	case "google":
		return "Google Gemini"
	case "anthropic":
		return "Anthropic"
	case "openai":
		return "OpenAI"
	case "openrouter":
		return "OpenRouter"
	}
	return name
}
