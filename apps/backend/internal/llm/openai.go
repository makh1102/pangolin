// Package llm talks to OpenAI's chat completions API using the key saved in Settings.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"pangolin/internal/application"
)

const chatCompletionsURL = "https://api.openai.com/v1/chat/completions"

type OpenAI struct {
	client   *http.Client
	endpoint string
}

func NewOpenAI(client *http.Client) *OpenAI {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &OpenAI{client: client, endpoint: chatCompletionsURL}
}

func (o *OpenAI) Chat(ctx context.Context, apiKey string, request application.ChatRequest) (application.ChatResult, error) {
	payload := map[string]any{"model": request.Model, "messages": request.Messages}
	if request.Temperature != nil {
		payload["temperature"] = *request.Temperature
	}
	if request.MaxTokens > 0 {
		payload["max_completion_tokens"] = request.MaxTokens
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return application.ChatResult{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(body))
	if err != nil {
		return application.ChatResult{}, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+apiKey)
	httpRequest.Header.Set("Content-Type", "application/json")
	response, err := o.client.Do(httpRequest)
	if err != nil {
		return application.ChatResult{}, fmt.Errorf("%w: %v", application.ErrLLMUnavailable, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return application.ChatResult{}, fmt.Errorf("%w: %v", application.ErrLLMUnavailable, err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var detail struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &detail)
		message := detail.Error.Message
		if message == "" {
			message = fmt.Sprintf("OpenAI returned HTTP %d.", response.StatusCode)
		}
		return application.ChatResult{}, &application.LLMError{Status: response.StatusCode, Message: message}
	}
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage application.ChatUsage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return application.ChatResult{}, &application.LLMError{Status: http.StatusBadGateway, Message: "OpenAI returned an unreadable response."}
	}
	return application.ChatResult{
		Model:        parsed.Model,
		Content:      parsed.Choices[0].Message.Content,
		FinishReason: parsed.Choices[0].FinishReason,
		Usage:        parsed.Usage,
	}, nil
}
