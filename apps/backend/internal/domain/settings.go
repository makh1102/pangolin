package domain

import (
	"errors"
	"strings"
)

var (
	ErrUnsupportedProvider = errors.New("unsupported transcription provider")
	ErrUnsupportedModel    = errors.New("unsupported transcription model")
)

const (
	ProviderOpenAI     = "openai"
	ProviderAssemblyAI = "assemblyai"

	DefaultModel = "gpt-4o-transcribe-diarize"

	// DefaultLLMModel is used for chat requests that do not name a model.
	DefaultLLMModel = "gpt-4o-mini"

	AssemblyModelUniversal2             = "assemblyai-universal-2"
	AssemblyModelUniversal35Pro         = "assemblyai-universal-3-5-pro"
	AssemblyModelUniversal2Diarized     = "assemblyai-universal-2-diarize"
	AssemblyModelUniversal35ProDiarized = "assemblyai-universal-3-5-pro-diarize"
)

type Settings struct {
	Provider      string `json:"provider"`
	APIKey        string `json:"api_key"`
	AssemblyAIKey string `json:"assemblyai_api_key"`
	Model         string `json:"model"`
	Language      string `json:"language"`
	Prompt        string `json:"prompt"`
}

func DefaultSettings() Settings {
	return Settings{Provider: ProviderOpenAI, Model: DefaultModel}
}

// LLMModels is the fixed allowlist of chat models, default first. All accept
// the temperature parameter, unlike OpenAI's reasoning models.
var LLMModels = []string{DefaultLLMModel, "gpt-4o", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-5", "gpt-5-mini", "gpt-5-nano", "gpt-5-chat-latest", "o3", "o4-mini"}

// ChatGPTModels is the allowlist used when calls run on a ChatGPT subscription
// instead of an API key. Default first.
var ChatGPTModels = []string{DefaultChatGPTModel, "gpt-6-sol", "gpt-5.5", "gpt-5.4", "gpt-5.4-mini"}

// ReasoningEfforts returns the effort levels a model accepts, lowest first,
// or nil when it does not reason. Subscription (gpt-6) models take more levels
// than API models, per the Codex model catalog.
func ReasoningEfforts(model string, subscription bool) []string {
	if !ReasoningModel(model) {
		return nil
	}
	if !subscription {
		return []string{"low", "medium", "high"}
	}
	if model == "gpt-6-sol" {
		return []string{"low", "medium", "high", "xhigh", "max", "ultra"}
	}
	return []string{"low", "medium", "high", "xhigh", "max"}
}

// ReasoningModel reports whether a model can think before answering and so
// accepts a reasoning effort. The older gpt-4 family does not.
func ReasoningModel(model string) bool {
	if strings.Contains(model, "-chat") || strings.Contains(model, "instant") {
		return false // instant models answer immediately
	}
	for _, prefix := range []string{"gpt-5", "gpt-6", "o3", "o4"} {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

func ValidReasoningEffort(model string, subscription bool, effort string) bool {
	return contains(ReasoningEfforts(model, subscription), effort)
}

const DefaultChatGPTModel = "gpt-6-luna"

func ValidLLMModel(model string) bool { return contains(LLMModels, model) }

func ValidChatGPTModel(model string) bool { return contains(ChatGPTModels, model) }

func contains(list []string, value string) bool {
	for _, item := range list {
		if value == item {
			return true
		}
	}
	return false
}

func ValidProvider(provider string) bool {
	return provider == ProviderOpenAI || provider == ProviderAssemblyAI
}

func ProviderLabel(provider string) string {
	switch provider {
	case ProviderAssemblyAI:
		return "AssemblyAI"
	default:
		return "OpenAI"
	}
}

func IsAssemblyModel(model string) bool {
	switch model {
	case AssemblyModelUniversal2, AssemblyModelUniversal35Pro, AssemblyModelUniversal2Diarized, AssemblyModelUniversal35ProDiarized:
		return true
	default:
		return false
	}
}

func IsAssemblyDiarizationModel(model string) bool {
	return model == AssemblyModelUniversal2Diarized || model == AssemblyModelUniversal35ProDiarized
}

func ValidProviderModel(provider, model string) bool {
	switch provider {
	case ProviderOpenAI:
		return model == "gpt-4o-transcribe" || model == DefaultModel
	case ProviderAssemblyAI:
		return IsAssemblyModel(model)
	default:
		return false
	}
}

func NormalizeSettings(settings Settings) (Settings, error) {
	settings.APIKey = clip(strings.TrimSpace(settings.APIKey), 500)
	settings.AssemblyAIKey = clip(strings.TrimSpace(settings.AssemblyAIKey), 500)
	settings.Language = clip(strings.TrimSpace(settings.Language), 20)
	settings.Prompt = clip(strings.TrimSpace(settings.Prompt), 4000)
	if !ValidProvider(settings.Provider) {
		return settings, ErrUnsupportedProvider
	}
	if !ValidProviderModel(settings.Provider, settings.Model) {
		return settings, ErrUnsupportedModel
	}
	return settings, nil
}

func clip(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
