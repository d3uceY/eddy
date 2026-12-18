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

type NameCode struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type SpeechModelOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size string `json:"size"`
	Note string `json:"note"`
}

type OptionList struct {
	Providers         []ProviderOption    `json:"providers"`
	Modes             []string            `json:"modes"`
	CursorSpeeds      []string            `json:"cursor_speeds"`
	PointerTolerances []string            `json:"pointer_tolerances"`
	VoiceLanguages    []NameCode          `json:"voice_languages"`
	VoiceEngines      []string            `json:"voice_engines"`
	CloudVoices       []string            `json:"cloud_voices"`
	SpeechModels      []SpeechModelOption `json:"speech_models"`
	KeyAccounts       []string            `json:"key_accounts"`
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
		VoiceLanguages:    []NameCode{{"", "Detect automatically"}, {"en", "English"}, {"es", "Spanish"}, {"fr", "French"}, {"de", "German"}, {"pt", "Portuguese (Brazil)"}, {"ar", "Arabic"}, {"hi", "Hindi"}, {"zh", "Chinese"}, {"ja", "Japanese"}, {"ko", "Korean"}, {"ru", "Russian"}},
		VoiceEngines:      []string{"system", "openai"},
		CloudVoices:       []string{"alloy", "ash", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer"},
		SpeechModels: []SpeechModelOption{
			{ID: "parakeet:v3", Name: "Parakeet v3", Size: "670 MB", Note: "Recommended. Accurate and quick, 25 European languages."},
			{ID: "canary:180m-flash", Name: "Canary 180M Flash", Size: "580 MB", Note: "Fastest, but misses more words. English, French, German or Spanish."},
			{ID: "whisper:small", Name: "Whisper Small", Size: "250 MB", Note: "Smallest, 99 languages. Weak on single words."},
			{ID: "whisper:turbo", Name: "Whisper Turbo", Size: "1.1 GB", Note: "Accurate, 99 languages. Uses more memory."},
		},
		KeyAccounts: append(accounts, "TYPESAFE_API_KEY"),
	}
}
