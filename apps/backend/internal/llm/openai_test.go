package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"pangolin/internal/application"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestChatSendsBearerKeyAndParsesReply(t *testing.T) {
	temperature := 0.2
	client := NewOpenAI(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != chatCompletionsURL {
			t.Errorf("URL = %q", r.URL)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("Authorization = %q", got)
		}
		var sent map[string]any
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Fatal(err)
		}
		if sent["model"] != "gpt-4o-mini" || sent["temperature"] != 0.2 || sent["max_completion_tokens"] != float64(50) {
			t.Errorf("payload = %#v", sent)
		}
		return reply(200, `{"model":"gpt-4o-mini-2024","choices":[{"message":{"content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`), nil
	})})
	result, err := client.Chat(context.Background(), "sk-test", application.ChatRequest{
		Model: "gpt-4o-mini", Temperature: &temperature, MaxTokens: 50,
		Messages: []application.ChatMessage{{Role: "user", Content: "hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "hi" || result.FinishReason != "stop" || result.Usage.TotalTokens != 4 || result.Model != "gpt-4o-mini-2024" {
		t.Fatalf("result = %#v", result)
	}
}

func TestChatReportsProviderAndNetworkErrors(t *testing.T) {
	client := NewOpenAI(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(401, `{"error":{"message":"Incorrect API key provided"}}`), nil
	})})
	_, err := client.Chat(context.Background(), "bad", application.ChatRequest{})
	var providerErr *application.LLMError
	if !errors.As(err, &providerErr) || providerErr.Status != 401 || providerErr.Message != "Incorrect API key provided" {
		t.Fatalf("err = %v", err)
	}

	client = NewOpenAI(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial failed")
	})})
	if _, err := client.Chat(context.Background(), "k", application.ChatRequest{}); !errors.Is(err, application.ErrLLMUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamParsesDeltasAndUsage(t *testing.T) {
	client := NewOpenAI(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["stream"] != true {
			t.Fatalf("stream not enabled: %#v", payload)
		}
		return reply(200, "data: {\"model\":\"gpt-test\",\"choices\":[{\"delta\":{\"content\":\"Hi\"},\"finish_reason\":null}]}\n\ndata: {\"model\":\"gpt-test\",\"choices\":[],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1,\"total_tokens\":3}}\n\ndata: [DONE]\n\n"), nil
	})})
	var deltas []string
	result, err := client.Stream(context.Background(), "k", application.ChatRequest{Model: "gpt-test", Messages: []application.ChatMessage{{Role: "user", Content: "hello"}}}, func(s string) { deltas = append(deltas, s) })
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "Hi" || result.Usage.TotalTokens != 3 || strings.Join(deltas, "") != "Hi" {
		t.Fatalf("result=%#v deltas=%v", result, deltas)
	}
}

func TestStreamMapsHTTPAndMidstreamErrors(t *testing.T) {
	client := NewOpenAI(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return reply(401, `{"error":{"message":"bad key"}}`), nil })})
	_, err := client.Stream(context.Background(), "k", application.ChatRequest{}, func(string) {})
	var providerErr *application.LLMError
	if !errors.As(err, &providerErr) || providerErr.Status != 401 {
		t.Fatalf("err=%v", err)
	}
	client = NewOpenAI(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(200, "data: {\"error\":{\"message\":\"stream failed\"}}\n\n"), nil
	})})
	_, err = client.Stream(context.Background(), "k", application.ChatRequest{}, func(string) {})
	if !errors.As(err, &providerErr) || providerErr.Status != http.StatusBadGateway {
		t.Fatalf("err=%v", err)
	}
}
