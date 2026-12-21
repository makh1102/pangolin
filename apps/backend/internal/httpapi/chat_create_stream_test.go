package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pangolin/internal/application"
	"pangolin/internal/storage/sqlite"
	"pangolin/internal/transcription"
)

type createStreamLLM struct {
	failAfterDelta  bool
	failBeforeDelta bool
}

func (f createStreamLLM) Chat(context.Context, application.ChatRequest) (application.ChatResult, error) {
	return application.ChatResult{}, errors.New("unexpected Chat call")
}
func (f createStreamLLM) Models() (application.LLMModels, error) { return application.LLMModels{}, nil }
func (f createStreamLLM) Stream(_ context.Context, _ application.ChatRequest, delta func(string)) (application.ChatResult, error) {
	if f.failBeforeDelta {
		return application.ChatResult{}, &application.LLMError{Message: "provider failed", Status: 502}
	}
	delta("part")
	if f.failAfterDelta {
		return application.ChatResult{}, &application.LLMError{Message: "provider failed", Status: 502}
	}
	return application.ChatResult{Model: "test-model", Content: "answer"}, nil
}

func streamCreateHandler(t *testing.T, llm createStreamLLM) (http.Handler, *sqlite.Store) {
	t.Helper()
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	chats := application.NewConversations(store, store, llm)
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), llm, nil, chats, t.TempDir())
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	return handler, store
}

func TestCreateChatStreamSuccess(t *testing.T) {
	handler, store := streamCreateHandler(t, createStreamLLM{})
	defer store.Close()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/chats/stream", strings.NewReader(`{"content":"question","model":"test-model"}`)))
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "event: delta") || !strings.Contains(body, "event: done") || !strings.Contains(body, `"chat"`) {
		t.Fatalf("response = %d %s", response.Code, body)
	}
	var chats []application.Conversation
	if strings.Count(body, "event: ") != 2 {
		t.Fatalf("events = %s", body)
	}
	chats, err := application.NewConversations(store, store, createStreamLLM{}).List()
	if err != nil || len(chats) != 1 {
		t.Fatalf("chats=%v err=%v", chats, err)
	}
	var done struct {
		Chat application.Conversation `json:"chat"`
	}
	frame := strings.Split(body, "event: done\ndata: ")[1]
	if err := json.Unmarshal([]byte(strings.Split(frame, "\n\n")[0]), &done); err != nil || done.Chat.ID == "" {
		t.Fatalf("done=%#v err=%v", done, err)
	}
}

func TestCreateChatStreamPreStreamErrorIsJSON(t *testing.T) {
	handler, store := streamCreateHandler(t, createStreamLLM{failBeforeDelta: true})
	defer store.Close()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/chats/stream", strings.NewReader(`{"content":"question"}`)))
	if response.Code != http.StatusBadGateway || !strings.Contains(response.Header().Get("Content-Type"), "application/json") || strings.Contains(response.Body.String(), "event:") {
		t.Fatalf("response = %d %s %s", response.Code, response.Header(), response.Body.String())
	}
}

func TestCreateChatStreamMidStreamErrorDoesNotPersist(t *testing.T) {
	handler, store := streamCreateHandler(t, createStreamLLM{failAfterDelta: true})
	defer store.Close()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/chats/stream", strings.NewReader(`{"content":"question"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "event: delta") || !strings.Contains(response.Body.String(), "event: error") {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	chats, err := application.NewConversations(store, store, createStreamLLM{}).List()
	if err != nil || len(chats) != 0 {
		t.Fatalf("chats=%v err=%v", chats, err)
	}
}
