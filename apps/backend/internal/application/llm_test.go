package application

import (
	"context"
	"errors"
	"testing"

	"pangolin/internal/domain"
)

type fakeSettingsRepo struct{ settings domain.Settings }

func (f fakeSettingsRepo) LoadSettings() (domain.Settings, error) { return f.settings, nil }
func (f fakeSettingsRepo) SaveSettings(s domain.Settings) (domain.Settings, error) {
	return s, nil
}

type fakeLLMClient struct {
	key     string
	request ChatRequest
}

func (f *fakeLLMClient) Chat(_ context.Context, key string, request ChatRequest) (ChatResult, error) {
	f.key, f.request = key, request
	return ChatResult{Content: "ok"}, nil
}
func (f *fakeLLMClient) Stream(_ context.Context, key string, request ChatRequest, delta func(string)) (ChatResult, error) {
	f.key, f.request = key, request
	delta("ok")
	return ChatResult{Content: "ok"}, nil
}

func TestLLMChatUsesSavedKeyAndDefaultModel(t *testing.T) {
	client := &fakeLLMClient{}
	llm := NewLLM(fakeSettingsRepo{domain.Settings{APIKey: " sk-saved "}}, client, nil)
	_, err := llm.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if client.key != "sk-saved" || client.request.Model != domain.DefaultLLMModel {
		t.Fatalf("key=%q model=%q", client.key, client.request.Model)
	}
}

func TestLLMChatRejectsMissingKeyAndBadInput(t *testing.T) {
	client := &fakeLLMClient{}
	valid := ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}
	if _, err := NewLLM(fakeSettingsRepo{}, client, nil).Chat(context.Background(), valid); !errors.Is(err, ErrLLMKeyMissing) {
		t.Fatalf("missing key err = %v", err)
	}
	llm := NewLLM(fakeSettingsRepo{domain.Settings{APIKey: "k"}}, client, nil)
	bad := []ChatRequest{
		{},
		{Messages: []ChatMessage{{Role: "tool", Content: "x"}}},
		{Messages: []ChatMessage{{Role: "user", Content: "  "}}},
		{Model: "bad model!", Messages: valid.Messages},
		{Model: "gpt-unknown", Messages: valid.Messages},
	}
	for i, request := range bad {
		if _, err := llm.Chat(context.Background(), request); !errors.Is(err, ErrLLMInvalidInput) {
			t.Errorf("case %d err = %v", i, err)
		}
	}
	if client.key != "" {
		t.Fatal("client must not be called for invalid requests")
	}
}

type fakeSubscription struct {
	connected bool
	request   ChatRequest
}

func (f *fakeSubscription) Connected() bool { return f.connected }
func (f *fakeSubscription) Chat(_ context.Context, request ChatRequest) (ChatResult, error) {
	f.request = request
	return ChatResult{Content: "sub"}, nil
}
func (f *fakeSubscription) Stream(_ context.Context, request ChatRequest, delta func(string)) (ChatResult, error) {
	f.request = request
	delta("sub")
	return ChatResult{Content: "sub"}, nil
}

func TestLLMChatPrefersChatGPTSubscription(t *testing.T) {
	client := &fakeLLMClient{}
	sub := &fakeSubscription{connected: true}
	llm := NewLLM(fakeSettingsRepo{domain.Settings{APIKey: "sk"}}, client, sub)
	result, err := llm.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil || result.Content != "sub" || client.key != "" {
		t.Fatalf("result=%#v err=%v apiKeyUsed=%q", result, err, client.key)
	}
	if sub.request.Model != domain.DefaultChatGPTModel {
		t.Fatalf("model = %q", sub.request.Model)
	}
	if _, err := llm.Chat(context.Background(), ChatRequest{Model: "gpt-4o", Messages: sub.request.Messages}); !errors.Is(err, ErrLLMInvalidInput) {
		t.Fatalf("API-key model must be rejected on a subscription, err = %v", err)
	}
	models, _ := llm.Models()
	if models.Source != "chatgpt" || models.Default != domain.DefaultChatGPTModel {
		t.Fatalf("models = %#v", models)
	}
	sub.connected = false
	if models, _ = llm.Models(); models.Source != "api_key" {
		t.Fatalf("models = %#v", models)
	}
}
