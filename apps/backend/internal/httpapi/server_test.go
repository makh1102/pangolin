package httpapi

import (
	"context"
	"encoding/json"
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
	handler, err := New(settings, application.NewJobs(store, noOpTranscriber{}), nil, nil, nil, t.TempDir())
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
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), nil, nil, nil, t.TempDir())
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
func (f fakeLLM) Stream(_ context.Context, req application.ChatRequest, delta func(string)) (application.ChatResult, error) {
	if f.err != nil {
		return application.ChatResult{}, f.err
	}
	delta("ans")
	return application.ChatResult{Model: req.Model, Content: "answer"}, nil
}

func TestChatStreamRouteSuccessAndPreStreamError(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run := func(llm fakeLLM, path, body string) *httptest.ResponseRecorder {
		chats := application.NewConversations(store, store, llm)
		handler, e := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), llm, nil, chats, t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return w
	}
	created := run(fakeLLM{}, "/api/v1/chats", `{}`)
	var chat application.Conversation
	if err := json.Unmarshal(created.Body.Bytes(), &chat); err != nil {
		t.Fatal(err)
	}
	w := run(fakeLLM{}, "/api/v1/chats/"+chat.ID+"/messages/stream", `{"content":"first question","model":"test-model"}`)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(w.Body.String(), "event: delta") || !strings.Contains(w.Body.String(), "event: done") || !strings.Contains(w.Body.String(), `"title":"first question"`) || !strings.Contains(w.Body.String(), `"model":"test-model"`) {
		t.Fatalf("stream status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	failed := run(fakeLLM{err: application.ErrLLMKeyMissing}, "/api/v1/chats/"+chat.ID+"/messages/stream", `{"content":"will fail"}`)
	if failed.Code != http.StatusBadRequest || strings.Contains(failed.Body.String(), "event:") {
		t.Fatalf("pre-stream error status=%d body=%s", failed.Code, failed.Body.String())
	}
}

func TestChatEndpointMapsResultsAndErrors(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	post := func(llm LLMUseCases, body string) *httptest.ResponseRecorder {
		handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), llm, nil, nil, t.TempDir())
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
	if r := post(fakeLLM{application.ErrLLMKeyMissing}, `{}`); r.Code != 400 || !strings.Contains(r.Body.String(), "add an OpenAI API key") {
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
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), fakeLLM{}, nil, nil, t.TempDir())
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
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), fakeLLM{}, auth, nil, t.TempDir())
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

func TestChatsEndpointsEndToEnd(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	chats := application.NewConversations(store, store, fakeLLM{})
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), fakeLLM{}, nil, chats, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		return response
	}
	created := do(http.MethodPost, "/api/v1/chats", `{}`)
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var chat application.Conversation
	if err := json.Unmarshal(created.Body.Bytes(), &chat); err != nil || chat.ID == "" {
		t.Fatalf("chat = %#v err=%v", chat, err)
	}
	first := do(http.MethodPost, "/api/v1/chats", `{"content":"atomic first message","model":"test-model"}`)
	if first.Code != http.StatusCreated || !strings.Contains(first.Body.String(), `"chat"`) || !strings.Contains(first.Body.String(), `"assistant"`) {
		t.Fatalf("atomic create: %d %s", first.Code, first.Body.String())
	}
	if r := do(http.MethodPost, "/api/v1/chats", `{"job_id":"missing"}`); r.Code != 400 {
		t.Fatalf("bad job: %d", r.Code)
	}
	sent := do(http.MethodPost, "/api/v1/chats/"+chat.ID+"/messages", `{"content":"hello there"}`)
	if sent.Code != 200 || !strings.Contains(sent.Body.String(), `"content":"answer"`) || !strings.Contains(sent.Body.String(), `"title":"hello there"`) {
		t.Fatalf("send: %d %s", sent.Code, sent.Body.String())
	}
	if r := do(http.MethodPost, "/api/v1/chats/"+chat.ID+"/messages", `{"content":""}`); r.Code != 400 {
		t.Fatalf("empty: %d", r.Code)
	}
	got := do(http.MethodGet, "/api/v1/chats/"+chat.ID, "")
	if got.Code != 200 || strings.Count(got.Body.String(), `"role"`) != 2 {
		t.Fatalf("get: %d %s", got.Code, got.Body.String())
	}
	if r := do(http.MethodPatch, "/api/v1/chats/"+chat.ID, `{"title":"Cell biology"}`); r.Code != 200 || !strings.Contains(r.Body.String(), "Cell biology") {
		t.Fatalf("rename: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodGet, "/api/v1/chats", ""); r.Code != 200 || !strings.Contains(r.Body.String(), "Cell biology") {
		t.Fatalf("list: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodDelete, "/api/v1/chats/"+chat.ID, ""); r.Code != 204 {
		t.Fatalf("delete: %d", r.Code)
	}
	if r := do(http.MethodGet, "/api/v1/chats/"+chat.ID, ""); r.Code != 404 {
		t.Fatalf("after delete: %d", r.Code)
	}
}

func TestSkillsRoutes(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), nil, nil, nil, t.TempDir(), WithSkills(application.NewSkills(store)))
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	if rec := do("GET", "/api/v1/skills", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "builtin:quiz") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	rec := do("POST", "/api/v1/skills", `{"name":"Pirate","instructions":"Arr."}`)
	var created application.Skill
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &created) != nil || created.ID == "" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do("PUT", "/api/v1/skills/"+created.ID, `{"name":"Captain","instructions":"Arr."}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Captain") {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if rec := do("DELETE", "/api/v1/skills/builtin:quiz", ""); rec.Code != 400 {
		t.Fatalf("delete builtin: %d", rec.Code)
	}
	if rec := do("DELETE", "/api/v1/skills/"+created.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do("DELETE", "/api/v1/skills/"+created.ID, ""); rec.Code != 404 {
		t.Fatalf("delete twice: %d", rec.Code)
	}
}
