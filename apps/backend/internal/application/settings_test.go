package application

import (
	"context"
	"errors"
	"testing"

	"clearword/internal/domain"
)

type settingsMemory struct{ value domain.Settings }

func (s *settingsMemory) LoadSettings() (domain.Settings, error) { return s.value, nil }
func (s *settingsMemory) SaveSettings(value domain.Settings) (domain.Settings, error) {
	s.value = value
	return value, nil
}

type keyValidatorFunc func(context.Context, string, string) KeyCheck

func (f keyValidatorFunc) Check(ctx context.Context, provider, key string) KeyCheck {
	return f(ctx, provider, key)
}

func TestSettingsSaveNormalizesAndValidates(t *testing.T) {
	repository := &settingsMemory{}
	settings := NewSettings(repository, nil)
	input := domain.Settings{
		Provider: domain.ProviderOpenAI, Model: "gpt-4o-transcribe", APIKey: "  secret  ", Language: " en ", Prompt: "  names  ",
	}
	got, err := settings.Save(input)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Settings{Provider: domain.ProviderOpenAI, Model: "gpt-4o-transcribe", APIKey: "secret", Language: "en", Prompt: "names"}
	if got != want || repository.value != want {
		t.Fatalf("saved settings = %#v, repository has %#v; want %#v", got, repository.value, want)
	}
	if _, err := settings.Save(domain.Settings{Provider: "unknown", Model: "model"}); !errors.Is(err, domain.ErrUnsupportedProvider) {
		t.Fatalf("unsupported provider error = %v", err)
	}
	if _, err := settings.Save(domain.Settings{Provider: domain.ProviderOpenAI, Model: "unknown"}); !errors.Is(err, domain.ErrUnsupportedModel) {
		t.Fatalf("unsupported model error = %v", err)
	}
}

func TestValidateAPIKeyUsesProviderSpecificKey(t *testing.T) {
	repository := &settingsMemory{value: domain.Settings{
		Provider:      domain.ProviderAssemblyAI,
		APIKey:        "openai-key",
		AssemblyAIKey: " assembly-key ",
	}}
	called := false
	settings := NewSettings(repository, keyValidatorFunc(func(_ context.Context, provider, key string) KeyCheck {
		called = true
		if provider != domain.ProviderAssemblyAI || key != "assembly-key" {
			t.Fatalf("validator received provider=%q key=%q", provider, key)
		}
		return KeyCheck{Status: KeyAccepted, HTTPStatus: 200}
	}))
	check, err := settings.ValidateAPIKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !called || check.Provider != domain.ProviderAssemblyAI || check.Status != KeyAccepted {
		t.Fatalf("validation result = %#v, validator called=%t", check, called)
	}
}
