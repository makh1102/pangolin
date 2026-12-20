package httpapi

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
	"pangolin/internal/domain"
)

type SettingsUseCases interface {
	Get() (domain.Settings, error)
	Save(domain.Settings) (domain.Settings, error)
	ValidateAPIKey(context.Context) (application.KeyCheck, error)
}

type JobUseCases interface {
	List() ([]map[string]any, error)
	Get(string) (map[string]any, error)
	Submit(application.Submission) error
	DeleteFinished(string) (bool, error)
	AudioExists(string) bool
	OpenAudio(string) (application.AudioFile, error)
}

type LLMUseCases interface {
	Chat(context.Context, application.ChatRequest) (application.ChatResult, error)
	Models() (application.LLMModels, error)
}

// ChatGPTAuth manages the optional ChatGPT subscription sign-in.
type ChatGPTAuth interface {
	Status() (chatgpt.Status, error)
	StartLogin() (string, error)
	Logout() error
}

type Server struct {
	settings SettingsUseCases
	jobs     JobUseCases
	llm      LLMUseCases
	chatgpt  ChatGPTAuth
	webDir   string
}

func New(settings SettingsUseCases, jobs JobUseCases, llm LLMUseCases, chatgptAuth ChatGPTAuth, webDir string) (http.Handler, error) {
	return (&Server{settings: settings, jobs: jobs, llm: llm, chatgpt: chatgptAuth, webDir: webDir}).Handler()
}

func (s *Server) Handler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", s.configHandler)
	mux.HandleFunc("/api/config/validate", s.validateAPIKeyHandler)
	mux.HandleFunc("/api/jobs", s.jobsHandler)
	mux.HandleFunc("/api/jobs/", s.jobHandler)
	mux.HandleFunc("/api/v1/llm/chat", s.chatHandler)
	mux.HandleFunc("/api/v1/llm/models", s.llmModelsHandler)
	mux.HandleFunc("/api/v1/auth/chatgpt", s.chatgptStatusHandler)
	mux.HandleFunc("/api/v1/auth/chatgpt/login", s.chatgptLoginHandler)
	mux.HandleFunc("/api/v1/transcriptions", s.v1CollectionHandler)
	mux.HandleFunc("/api/v1/transcriptions/", s.v1JobHandler)
	webDir := s.webDir
	if webDir == "" {
		webDir = "web"
	}
	webDir, err := filepath.Abs(webDir)
	if err != nil {
		return nil, err
	}
	files := http.FileServer(http.Dir(webDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/" {
			http.ServeFile(w, r, filepath.Join(webDir, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})
	return requestLogger(mux), nil
}

type loggedResponseWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *loggedResponseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *loggedResponseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(body)
	w.bytes += int64(n)
	return n, err
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		logged := &loggedResponseWriter{ResponseWriter: w}
		next.ServeHTTP(logged, r)
		status := logged.status
		if status == 0 {
			status = http.StatusOK
		}
		// Job polling is frequent, so log successful GETs only when they fail.
		if r.Method != http.MethodGet || status >= http.StatusBadRequest {
			log.Printf("http method=%s path=%q status=%d bytes=%d duration=%s", r.Method, r.URL.Path, status, logged.bytes, time.Since(started).Round(time.Millisecond))
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	if status >= http.StatusInternalServerError {
		log.Printf("backend error status=%d message=%q", status, message)
	}
	writeJSON(w, status, map[string]string{"error": message})
}
