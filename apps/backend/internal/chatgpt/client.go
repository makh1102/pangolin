package chatgpt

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

const responsesURL = resource + "/responses"

// Client runs chat requests on a signed-in ChatGPT subscription through the
// public Responses API, using the shared subscription token as the bearer.
type Client struct {
	auth     *Auth
	client   *http.Client
	endpoint string
}

func NewClient(auth *Auth, client *http.Client) *Client {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{auth: auth, client: client, endpoint: responsesURL}
}

func (c *Client) Connected() bool { return c.auth.Connected() }

func (c *Client) Chat(ctx context.Context, request application.ChatRequest) (application.ChatResult, error) {
	token, err := c.auth.Token(ctx)
	if err != nil {
		return application.ChatResult{}, &application.LLMError{Status: http.StatusUnauthorized, Message: err.Error()}
	}
	var instructions []string
	input := []map[string]string{}
	for _, message := range request.Messages {
		if message.Role == "system" {
			instructions = append(instructions, message.Content)
			continue
		}
		input = append(input, map[string]string{"role": message.Role, "content": message.Content})
	}
	payload := map[string]any{"model": request.Model, "input": input, "store": false}
	if len(instructions) > 0 {
		payload["instructions"] = strings.Join(instructions, "\n\n")
	}
	// temperature is not sent: the subscription models are reasoning models, which reject it.
	if request.MaxTokens > 0 {
		payload["max_output_tokens"] = request.MaxTokens
	}
	if request.Reasoning != "" {
		payload["reasoning"] = map[string]string{"effort": request.Reasoning, "summary": "auto"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return application.ChatResult{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return application.ChatResult{}, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+token)
	httpRequest.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(httpRequest)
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
		Model             string `json:"model"`
		Status            string `json:"status"`
		IncompleteDetails struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
			Total  int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return application.ChatResult{}, &application.LLMError{Status: http.StatusBadGateway, Message: "OpenAI returned an unreadable response."}
	}
	var text strings.Builder
	for _, item := range parsed.Output {
		for _, part := range item.Content {
			if part.Type == "output_text" {
				text.WriteString(part.Text)
			}
		}
	}
	finish := "stop"
	if parsed.Status == "incomplete" {
		finish = "length"
		if parsed.IncompleteDetails.Reason != "" && parsed.IncompleteDetails.Reason != "max_output_tokens" {
			finish = parsed.IncompleteDetails.Reason
		}
	}
	return application.ChatResult{
		Model: parsed.Model, Content: text.String(), FinishReason: finish,
		Usage: application.ChatUsage{PromptTokens: parsed.Usage.Input, CompletionTokens: parsed.Usage.Output, TotalTokens: parsed.Usage.Total},
	}, nil
}

func (c *Client) Stream(ctx context.Context, request application.ChatRequest, delta func(string)) (application.ChatResult, error) {
	token, err := c.auth.Token(ctx)
	if err != nil {
		return application.ChatResult{}, &application.LLMError{Status: http.StatusUnauthorized, Message: err.Error()}
	}
	var instructions []string
	input := []map[string]string{}
	for _, m := range request.Messages {
		if m.Role == "system" {
			instructions = append(instructions, m.Content)
		} else {
			input = append(input, map[string]string{"role": m.Role, "content": m.Content})
		}
	}
	payload := map[string]any{"model": request.Model, "input": input, "store": false, "stream": true}
	if len(instructions) > 0 {
		payload["instructions"] = strings.Join(instructions, "\n\n")
	}
	if request.MaxTokens > 0 {
		payload["max_output_tokens"] = request.MaxTokens
	}
	if request.Reasoning != "" {
		payload["reasoning"] = map[string]string{"effort": request.Reasoning, "summary": "auto"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return application.ChatResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return application.ChatResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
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
	var output strings.Builder
	scan := bufio.NewScanner(resp.Body)
	scan.Buffer(make([]byte, 4096), 4<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var ev struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Response struct {
				ID     string `json:"id"`
				Model  string `json:"model"`
				Status string `json:"status"`
				Output []struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"output"`
				Usage struct {
					Input  int `json:"input_tokens"`
					Output int `json:"output_tokens"`
					Total  int `json:"total_tokens"`
				} `json:"usage"`
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"response"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta":
			output.WriteString(ev.Delta)
			delta(ev.Delta)
		case "response.reasoning_summary_text.delta":
			if request.OnReasoning != nil && ev.Delta != "" {
				request.OnReasoning(ev.Delta)
			}
		case "response.reasoning_summary_part.done":
			if request.OnReasoning != nil {
				request.OnReasoning("\n\n")
			}
		case "response.completed":
			result.Model = ev.Response.Model
			result.Usage = application.ChatUsage{PromptTokens: ev.Response.Usage.Input, CompletionTokens: ev.Response.Usage.Output, TotalTokens: ev.Response.Usage.Total}
			result.FinishReason = "stop"
		case "response.failed":
			msg := ev.Response.Error.Message
			if msg == "" {
				msg = ev.Error.Message
			}
			if msg == "" {
				msg = "ChatGPT returned an unsuccessful response."
			}
			return application.ChatResult{}, &application.LLMError{Status: http.StatusBadGateway, Message: msg}
		}
	}
	if err := scan.Err(); err != nil {
		return application.ChatResult{}, fmt.Errorf("%w: %v", application.ErrLLMUnavailable, err)
	}
	result.Content = output.String()
	if result.Model == "" {
		return application.ChatResult{}, &application.LLMError{Status: http.StatusBadGateway, Message: "ChatGPT stream ended before completion."}
	}
	return result, nil
}
