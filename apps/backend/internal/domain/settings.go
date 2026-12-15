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
		return model == "gpt-4o-transcribe" || model == "whisper-1" || model == DefaultModel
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
