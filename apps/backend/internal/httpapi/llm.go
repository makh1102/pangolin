package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
)

const maxChatBody = 2 << 20

func (s *Server) chatHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	defer r.Body.Close()
	var request application.ChatRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxChatBody)).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid chat request.")
		return
	}
	result, err := s.llm.Chat(r.Context(), request)
	if err != nil {
		writeLLMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) llmModelsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	models, err := s.llm.Models()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not read saved settings.")
		return
	}
	writeJSON(w, http.StatusOK, models)
}

// chatgptStatusHandler reports (GET) or clears (DELETE) the ChatGPT sign-in.
func (s *Server) chatgptStatusHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status, err := s.chatgpt.Status()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not read the ChatGPT sign-in.")
			return
		}
		writeJSON(w, http.StatusOK, status)
	case http.MethodDelete:
		if err := s.chatgpt.Logout(); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not sign out of ChatGPT.")
			return
		}
		writeJSON(w, http.StatusOK, chatgpt.Status{})
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

// chatgptLoginHandler starts a browser sign-in and returns the URL to open.
func (s *Server) chatgptLoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	loginURL, err := s.chatgpt.StartLogin()
	if err != nil {
		if errors.Is(err, chatgpt.ErrLoginBusy) {
			writeError(w, http.StatusConflict, "Could not start the local sign-in listener. Try again.")
			return
		}
		writeError(w, http.StatusBadGateway, "Could not start the ChatGPT sign-in. Check your connection and try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": loginURL})
}

// writeLLMError maps LLM failures to HTTP responses; it reports whether err was one.
func writeLLMError(w http.ResponseWriter, err error) {
	var providerErr *application.LLMError
	switch {
	case errors.Is(err, application.ErrLLMInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, application.ErrLLMKeyMissing):
		writeError(w, http.StatusBadRequest, "Sign in with ChatGPT or add an OpenAI API key in Settings before using LLM features.")
	case errors.Is(err, application.ErrLLMUnavailable):
		writeError(w, http.StatusBadGateway, "Could not reach OpenAI. Check your connection and try again.")
	case errors.As(err, &providerErr):
		status := providerErr.Status
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		// A rejected key is reported as 401 so callers can prompt for a new one;
		// other upstream failures are surfaced as gateway errors.
		if status >= 500 {
			status = http.StatusBadGateway
		}
		writeError(w, status, providerErr.Message)
	default:
		writeError(w, http.StatusInternalServerError, "Could not complete the chat request.")
	}
}
