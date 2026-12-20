package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clearword/internal/application"
	"clearword/internal/storage/sqlite"
	"clearword/internal/transcription"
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
	handler, err := New(settings, application.NewJobs(store, noOpTranscriber{}), t.TempDir())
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
	handler, err := New(application.NewSettings(store, transcription.NewAPIKeyValidator(nil)), application.NewJobs(store, noOpTranscriber{}), t.TempDir())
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
