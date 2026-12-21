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

type ChatUseCases interface {
	List() ([]application.Conversation, error)
	Create(title, jobID string) (application.Conversation, error)
	Get(id string) (application.Conversation, []application.ConversationMessage, error)
	Rename(id, title string) error
	Delete(id string) error
	Send(ctx context.Context, id, content, model string) (application.Reply, error)
	SendStream(ctx context.Context, id, content, model string, delta func(string)) (application.Reply, error)
	CreateWithFirstMessage(ctx context.Context, content, jobID, model string) (application.Conversation, application.Reply, error)
	CreateWithFirstMessageStream(ctx context.Context, content, jobID, model string, delta func(string)) (application.Conversation, application.Reply, error)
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
	chats    ChatUseCases
	skills   SkillUseCases
	webDir   string
}

// Option configures optional parts of the Server.
type Option func(*Server)

// WithSkills enables the /api/v1/skills routes.
func WithSkills(skills SkillUseCases) Option { return func(s *Server) { s.skills = skills } }

type SkillUseCases interface {
	List() ([]application.Skill, error)
	Create(application.SkillInput) (application.Skill, error)
	Update(id string, input application.SkillInput) (application.Skill, error)
	Delete(id string) error
}

func New(settings SettingsUseCases, jobs JobUseCases, llm LLMUseCases, chatgptAuth ChatGPTAuth, chats ChatUseCases, webDir string, options ...Option) (http.Handler, error) {
	server := &Server{settings: settings, jobs: jobs, llm: llm, chatgpt: chatgptAuth, chats: chats, webDir: webDir}
	for _, option := range options {
		option(server)
	}
	return server.Handler()
}

func (s *Server) Handler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", s.configHandler)
	mux.HandleFunc("/api/config/validate", s.validateAPIKeyHandler)
	mux.HandleFunc("/api/jobs", s.jobsHandler)
	mux.HandleFunc("/api/jobs/", s.jobHandler)
	mux.HandleFunc("/api/v1/chats", s.chatsHandler)
	mux.HandleFunc("/api/v1/chats/", s.chatsHandler)
	mux.HandleFunc("/api/v1/skills", s.skillsHandler)
	mux.HandleFunc("/api/v1/skills/", s.skillsHandler)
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

func (w *loggedResponseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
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
