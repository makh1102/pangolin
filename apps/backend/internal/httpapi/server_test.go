package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
	"pangolin/internal/storage/sqlite"
	"pangolin/internal/transcription"
)

type noOpTranscriber struct{}

func (noOpTranscriber) TranscribeJob(string, string, string, string, string, string, string, string) {
}

func TestConfigEndpointUsesSettingsRepository(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	settings := application.NewSettings(store, transcription.NewAPIKeyValidator(nil))
	handler, err := New(settings, application.NewJobs(store, noOpTranscriber{}), nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/config status = %d, body %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"provider":"openai"`) || !strings.Contains(response.Body.String(), `"model":"gpt-4o-transcribe-diarize"`) {
		t.Fatalf("GET /api/config body = %s", response.Body.String())
	}
	request := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{"provider":"openai","model":"gpt-4o-transcribe","language":" en "}`))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"language":"en"`) {
		t.Fatalf("POST /api/config status=%d body=%s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/config/validate", nil))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Add an API key") {
		t.Fatalf("POST /api/config/validate status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestAudioEndpointSupportsByteRanges(t *testing.T) {
	dataDir := t.TempDir()
	store, err := sqlite.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const id = "00112233445566778899aabbccddeeff"
	if err := store.CreateJob(id, map[string]any{
		"status": "complete", "filename": "voice.mp3", "name": "Voice", "file_size": int64(6), "model": "gpt-4o-transcribe", "language": "",
	}); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "voice.mp3")
	if err := os.WriteFile(source, []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.PersistAudio(id, source); err != nil {
		t.Fatal(err)
	}
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/jobs/"+id+"/audio", nil)
	request.Header.Set("Range", "bytes=1-3")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent {
		t.Fatalf("range request status = %d, body %s", response.Code, response.Body.String())
	}
	if got := response.Body.String(); got != "bcd" {
		t.Fatalf("range response body = %q, want %q", got, "bcd")
	}
	if got := response.Header().Get("Content-Range"); got != "bytes 1-3/6" {
		t.Fatalf("Content-Range = %q", got)
	}
}

type fakeLLM struct{ err error }

func (f fakeLLM) Models() (application.LLMModels, error) {
	return application.LLMModels{Source: "api_key", Default: "gpt-4o-mini", Models: []string{"gpt-4o-mini", "gpt-4.1-nano"}}, nil
}

func (f fakeLLM) Chat(context.Context, application.ChatRequest) (application.ChatResult, error) {
	return application.ChatResult{Model: "m", Content: "answer"}, f.err
}

func TestChatEndpointMapsResultsAndErrors(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	post := func(llm LLMUseCases, body string) *httptest.ResponseRecorder {
		handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), llm, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/llm/chat", strings.NewReader(body)))
		return response
	}
	if r := post(fakeLLM{}, `{"messages":[{"role":"user","content":"hi"}]}`); r.Code != 200 || !strings.Contains(r.Body.String(), `"content":"answer"`) {
		t.Fatalf("ok: %d %s", r.Code, r.Body.String())
	}
	if r := post(fakeLLM{}, `not json`); r.Code != 400 {
		t.Fatalf("bad json: %d", r.Code)
	}
	if r := post(fakeLLM{application.ErrLLMKeyMissing}, `{}`); r.Code != 400 || !strings.Contains(r.Body.String(), "Add an OpenAI API key") {
		t.Fatalf("missing key: %d %s", r.Code, r.Body.String())
	}
	if r := post(fakeLLM{&application.LLMError{Status: 401, Message: "bad key"}}, `{}`); r.Code != 401 || !strings.Contains(r.Body.String(), "bad key") {
		t.Fatalf("401: %d %s", r.Code, r.Body.String())
	}
	if r := post(fakeLLM{&application.LLMError{Status: 503, Message: "down"}}, `{}`); r.Code != 502 {
		t.Fatalf("503: %d", r.Code)
	}
}

func TestLLMModelsEndpointListsAllowlist(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), fakeLLM{}, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/llm/models", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"default":"gpt-4o-mini"`) || !strings.Contains(response.Body.String(), "gpt-4.1-nano") {
		t.Fatalf("models: %d %s", response.Code, response.Body.String())
	}
}

type fakeChatGPTAuth struct{ status chatgpt.Status }

func (f *fakeChatGPTAuth) Status() (chatgpt.Status, error) { return f.status, nil }
func (f *fakeChatGPTAuth) StartLogin() (string, error) {
	return "https://auth.example/authorize?x=1", nil
}
func (f *fakeChatGPTAuth) Logout() error { f.status = chatgpt.Status{}; return nil }

func TestChatGPTAuthEndpoints(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	auth := &fakeChatGPTAuth{status: chatgpt.Status{Connected: true, Email: "a@b.c"}}
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), fakeLLM{}, auth, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, path, nil))
		return response
	}
	if r := do(http.MethodGet, "/api/v1/auth/chatgpt"); r.Code != 200 || !strings.Contains(r.Body.String(), `"connected":true`) {
		t.Fatalf("status: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodPost, "/api/v1/auth/chatgpt/login"); r.Code != 200 || !strings.Contains(r.Body.String(), "auth.example") {
		t.Fatalf("login: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodGet, "/api/v1/auth/chatgpt/login"); r.Code != 405 {
		t.Fatalf("login GET: %d", r.Code)
	}
	if r := do(http.MethodDelete, "/api/v1/auth/chatgpt"); r.Code != 200 || !strings.Contains(r.Body.String(), `"connected":false`) {
		t.Fatalf("logout: %d %s", r.Code, r.Body.String())
	}
}
