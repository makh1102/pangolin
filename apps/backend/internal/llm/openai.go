// Package llm talks to OpenAI's chat completions API using the key saved in Settings.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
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
	if request.Reasoning != "" {
		payload["reasoning_effort"] = request.Reasoning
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

func (o *OpenAI) Stream(ctx context.Context, apiKey string, request application.ChatRequest, delta func(string)) (application.ChatResult, error) {
	payload := map[string]any{"model": request.Model, "messages": request.Messages, "stream": true, "stream_options": map[string]any{"include_usage": true}}
	if request.Temperature != nil {
		payload["temperature"] = *request.Temperature
	}
	if request.MaxTokens > 0 {
		payload["max_completion_tokens"] = request.MaxTokens
	}
	if request.Reasoning != "" {
		payload["reasoning_effort"] = request.Reasoning
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return application.ChatResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(body))
	if err != nil {
		return application.ChatResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return application.ChatResult{}, fmt.Errorf("%w: %v", application.ErrLLMUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var d struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &d)
		if d.Error.Message == "" {
			d.Error.Message = fmt.Sprintf("OpenAI returned HTTP %d.", resp.StatusCode)
		}
		return application.ChatResult{}, &application.LLMError{Status: resp.StatusCode, Message: d.Error.Message}
	}
	var result application.ChatResult
	var text strings.Builder
	scan := bufio.NewScanner(resp.Body)
	scan.Buffer(make([]byte, 4096), 4<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				Finish string `json:"finish_reason"`
			} `json:"choices"`
			Usage application.ChatUsage `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if ev.Error.Message != "" {
			return application.ChatResult{}, &application.LLMError{Status: http.StatusBadGateway, Message: ev.Error.Message}
		}
		result.Model = ev.Model
		result.Usage = ev.Usage
		if len(ev.Choices) > 0 {
			result.FinishReason = ev.Choices[0].Finish
			piece := ev.Choices[0].Delta.Content
			if piece != "" {
				text.WriteString(piece)
				delta(piece)
			}
		}
	}
	if err := scan.Err(); err != nil {
		return application.ChatResult{}, fmt.Errorf("%w: %v", application.ErrLLMUnavailable, err)
	}
	result.Content = text.String()
	return result, nil
}
