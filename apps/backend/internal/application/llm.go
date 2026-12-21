package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"pangolin/internal/domain"
)

const (
	maxChatMessages     = 100
	maxChatContentRunes = 400_000
)

var (
	ErrLLMKeyMissing   = errors.New("no OpenAI API key is saved and ChatGPT is not signed in")
	ErrLLMUnavailable  = errors.New("could not reach OpenAI")
	ErrLLMInvalidInput = errors.New("invalid chat request")
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model       string        `json:"model,omitempty"`
	Messages    []ChatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	// Reasoning is the effort level for reasoning models ("" = model default).
	Reasoning string `json:"reasoning,omitempty"`
	// OnReasoning receives streamed reasoning summaries when the provider offers them.
	OnReasoning func(string) `json:"-"`
}

type reasoningKey struct{}

// ReasoningOptions carries per-request reasoning settings through the chat
// service layers down to the model client.
type ReasoningOptions struct {
	Effort    string
	OnSummary func(string)
}

func WithReasoning(ctx context.Context, options ReasoningOptions) context.Context {
	return context.WithValue(ctx, reasoningKey{}, options)
}

func withReasoning(ctx context.Context, request ChatRequest) ChatRequest {
	if options, ok := ctx.Value(reasoningKey{}).(ReasoningOptions); ok {
		request.Reasoning = options.Effort
		request.OnReasoning = options.OnSummary
	}
	return request
}

type ChatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type ChatResult struct {
	Model        string    `json:"model"`
	Content      string    `json:"content"`
	FinishReason string    `json:"finish_reason"`
	Usage        ChatUsage `json:"usage"`
}

// LLMError is returned by an LLMClient when the provider answers with an error.
type LLMError struct {
	Status  int
	Message string
}

func (e *LLMError) Error() string { return e.Message }

type LLMClient interface {
	Chat(ctx context.Context, apiKey string, request ChatRequest) (ChatResult, error)
	Stream(ctx context.Context, apiKey string, request ChatRequest, delta func(string)) (ChatResult, error)
}

// SubscriptionClient runs chat requests on a signed-in ChatGPT subscription.
type SubscriptionClient interface {
	Connected() bool
	Chat(ctx context.Context, request ChatRequest) (ChatResult, error)
	Stream(ctx context.Context, request ChatRequest, delta func(string)) (ChatResult, error)
}

type LLMModels struct {
	Source  string   `json:"source"` // "chatgpt", "api_key" or "none"
	Default string   `json:"default"`
	Models  []string `json:"models"`
	// ReasoningEfforts maps each model that can reason to the efforts it accepts.
	ReasoningEfforts map[string][]string `json:"reasoning_efforts"`
}

func reasoningEfforts(models []string, subscription bool) map[string][]string {
	out := map[string][]string{}
	for _, model := range models {
		if efforts := domain.ReasoningEfforts(model, subscription); efforts != nil {
			out[model] = efforts
		}
	}
	return out
}

// LLM runs language-model calls. A signed-in ChatGPT subscription takes
// priority; otherwise the OpenAI key saved in Settings is used. Both are read
// on every call so changes apply immediately.
type LLM struct {
	repository   SettingsRepository
	client       LLMClient
	subscription SubscriptionClient
	skills       *Skills
}

// UseSkills lets requests carry skills chosen with WithSkills.
func (l *LLM) UseSkills(skills *Skills) { l.skills = skills }

func NewLLM(repository SettingsRepository, client LLMClient, subscription SubscriptionClient) *LLM {
	return &LLM{repository: repository, client: client, subscription: subscription}
}

func (l *LLM) subscribed() bool { return l.subscription != nil && l.subscription.Connected() }

func (l *LLM) Models() (LLMModels, error) {
	if l.subscribed() {
		return LLMModels{Source: "chatgpt", Default: domain.DefaultChatGPTModel, Models: domain.ChatGPTModels, ReasoningEfforts: reasoningEfforts(domain.ChatGPTModels, true)}, nil
	}
	settings, err := l.repository.LoadSettings()
	if err != nil {
		return LLMModels{}, err
	}
	source := "none"
	if strings.TrimSpace(settings.APIKey) != "" {
		source = "api_key"
	}
	return LLMModels{Source: source, Default: domain.DefaultLLMModel, Models: domain.LLMModels, ReasoningEfforts: reasoningEfforts(domain.LLMModels, false)}, nil
}

func (l *LLM) Chat(ctx context.Context, request ChatRequest) (ChatResult, error) {
	request, err := l.withSkillInstructions(ctx, request)
	if err != nil {
		return ChatResult{}, err
	}
	if l.subscribed() {
		request, err := normalizeChatRequest(ctx, request, domain.DefaultChatGPTModel, domain.ValidChatGPTModel, domain.ChatGPTModels, true)
		if err != nil {
			return ChatResult{}, err
		}
		return l.subscription.Chat(ctx, request)
	}
	request, err = normalizeChatRequest(ctx, request, domain.DefaultLLMModel, domain.ValidLLMModel, domain.LLMModels, false)
	if err != nil {
		return ChatResult{}, err
	}
	settings, err := l.repository.LoadSettings()
	if err != nil {
		return ChatResult{}, err
	}
	key := strings.TrimSpace(settings.APIKey)
	if key == "" {
		return ChatResult{}, ErrLLMKeyMissing
	}
	return l.client.Chat(ctx, key, request)
}

func (l *LLM) Stream(ctx context.Context, request ChatRequest, delta func(string)) (ChatResult, error) {
	request, err := l.withSkillInstructions(ctx, request)
	if err != nil {
		return ChatResult{}, err
	}
	if l.subscribed() {
		request, err := normalizeChatRequest(ctx, request, domain.DefaultChatGPTModel, domain.ValidChatGPTModel, domain.ChatGPTModels, true)
		if err != nil {
			return ChatResult{}, err
		}
		return l.subscription.Stream(ctx, request, delta)
	}
	request, err = normalizeChatRequest(ctx, request, domain.DefaultLLMModel, domain.ValidLLMModel, domain.LLMModels, false)
	if err != nil {
		return ChatResult{}, err
	}
	settings, err := l.repository.LoadSettings()
	if err != nil {
		return ChatResult{}, err
	}
	key := strings.TrimSpace(settings.APIKey)
	if key == "" {
		return ChatResult{}, ErrLLMKeyMissing
	}
	return l.client.Stream(ctx, key, request, delta)
}

func normalizeChatRequest(ctx context.Context, request ChatRequest, defaultModel string, valid func(string) bool, allowed []string, subscription bool) (ChatRequest, error) {
	request = withReasoning(ctx, request)
	request.Model = strings.TrimSpace(request.Model)
	if request.Model == "" {
		request.Model = defaultModel
	}
	if !valid(request.Model) {
		return request, fmt.Errorf("%w: unsupported model (use one of %s)", ErrLLMInvalidInput, strings.Join(allowed, ", "))
	}
	if efforts := domain.ReasoningEfforts(request.Model, subscription); efforts == nil {
		request.Reasoning = ""
		request.OnReasoning = nil
	} else if request.Reasoning != "" && !domain.ValidReasoningEffort(request.Model, subscription, request.Reasoning) {
		return request, fmt.Errorf("%w: unsupported reasoning effort for %s (use one of %s)", ErrLLMInvalidInput, request.Model, strings.Join(efforts, ", "))
	}
	if len(request.Messages) == 0 || len(request.Messages) > maxChatMessages {
		return request, fmt.Errorf("%w: provide between 1 and %d messages", ErrLLMInvalidInput, maxChatMessages)
	}
	total := 0
	for i, message := range request.Messages {
		switch message.Role {
		case "system", "user", "assistant":
		default:
			return request, fmt.Errorf("%w: message %d has an unsupported role", ErrLLMInvalidInput, i)
		}
		if strings.TrimSpace(message.Content) == "" {
			return request, fmt.Errorf("%w: message %d is empty", ErrLLMInvalidInput, i)
		}
		total += len([]rune(message.Content))
	}
	if total > maxChatContentRunes {
		return request, fmt.Errorf("%w: messages are too long", ErrLLMInvalidInput)
	}
	if request.Temperature != nil && (*request.Temperature < 0 || *request.Temperature > 2) {
		return request, fmt.Errorf("%w: temperature must be between 0 and 2", ErrLLMInvalidInput)
	}
	if request.MaxTokens < 0 {
		return request, fmt.Errorf("%w: max_tokens must not be negative", ErrLLMInvalidInput)
	}
	return request, nil
}
