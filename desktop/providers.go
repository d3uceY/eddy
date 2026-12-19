package main

import "strings"

const AppVersion = "0.3.0"

// ProviderOption mirrors the Settings > Models picker in BrainLaunch.providers.
type ProviderOption struct {
	Name         string `json:"name"`
	Vendor       string `json:"vendor"`
	KeyAccount   string `json:"key_account,omitempty"`
	DefaultModel string `json:"default_model"`
	KeyHint      string `json:"key_hint"`
	Scripted     bool   `json:"scripted,omitempty"`
}

type OptionList struct {
	Providers         []ProviderOption `json:"providers"`
	Modes             []string         `json:"modes"`
	CursorSpeeds      []string         `json:"cursor_speeds"`
	PointerTolerances []string         `json:"pointer_tolerances"`
	KeyAccounts       []string         `json:"key_accounts"`
}

var providerOptions = []ProviderOption{
	{Name: "OpenRouter", Vendor: "openrouter", KeyAccount: "OPENROUTER_API_KEY", DefaultModel: "anthropic/claude-haiku-5.5", KeyHint: "One key for many models: openrouter.ai/keys"},
	{Name: "OpenAI", Vendor: "openai", KeyAccount: "OPENAI_API_KEY", DefaultModel: "gpt-6-luna", KeyHint: "platform.openai.com/api-keys"},
	{Name: "Anthropic", Vendor: "anthropic", KeyAccount: "ANTHROPIC_API_KEY", DefaultModel: "claude-haiku-5-5", KeyHint: "console.anthropic.com/settings/keys"},
	{Name: "Gemini", Vendor: "gemini", KeyAccount: "GEMINI_API_KEY", DefaultModel: "gemini-3.1-flash-lite", KeyHint: "aistudio.google.com/apikey"},
	{Name: "DeepSeek", Vendor: "deepseek", KeyAccount: "DEEPSEEK_API_KEY", DefaultModel: "deepseek-flash", KeyHint: "platform.deepseek.com/api_keys"},
	{Name: "Local", Vendor: "ollama", DefaultModel: "qwen3-vl:4b-instruct", KeyHint: "Runs on this PC with Ollama, no key needed"},
	{Name: "ChatGPT plan", Vendor: "chatgpt", DefaultModel: "default", KeyHint: "Uses your own Codex CLI (codex login), no API key"},
	{Name: "Demo", Vendor: "fake", DefaultModel: "demo", KeyHint: "A scripted model for a first look: no key, no network", Scripted: true},
}

func providerByName(name string) (ProviderOption, bool) {
	for _, p := range providerOptions {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return ProviderOption{}, false
}

func providerSpec(provider, model string) string {
	p, ok := providerByName(provider)
	if !ok {
		return ""
	}
	m := strings.TrimSpace(model)
	if m == "" {
		m = p.DefaultModel
	}
	return p.Vendor + ":" + m
}

func optionList() OptionList {
	providers := append([]ProviderOption(nil), providerOptions...)
	var accounts []string
	for _, p := range providerOptions {
		if p.KeyAccount != "" {
			accounts = append(accounts, p.KeyAccount)
		}
	}
	return OptionList{
		Providers:         providers,
		Modes:             []string{"dry-run", "background", "drive", "guide"},
		CursorSpeeds:      []string{"slow", "normal", "fast"},
		PointerTolerances: []string{"sensitive", "standard", "assistive"},
		KeyAccounts:       append(accounts, "TYPESAFE_API_KEY"),
	}
}
