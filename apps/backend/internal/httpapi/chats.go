package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"pangolin/internal/application"
)

const maxChatsBody = 64 << 10

// chatsHandler serves /api/v1/chats and /api/v1/chats/{id}[/messages].
func (s *Server) chatsHandler(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/chats"), "/")
	parts := strings.Split(rest, "/")
	switch {
	case rest == "stream":
		s.chatCreateStream(w, r)
	case rest == "":
		s.chatCollection(w, r)
	case len(parts) == 1:
		s.chatItem(w, r, parts[0])
	case len(parts) == 2 && parts[1] == "messages":
		s.chatMessages(w, r, parts[0])
	case len(parts) == 3 && parts[1] == "messages" && parts[2] == "stream":
		s.chatMessageStream(w, r, parts[0])
	default:
		writeError(w, http.StatusNotFound, "Not found.")
	}
}

func (s *Server) chatCreateStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var body struct {
		Content   string   `json:"content"`
		JobID     string   `json:"job_id"`
		Model     string   `json:"model"`
		Reasoning string   `json:"reasoning"`
		Skills    []string `json:"skills"`
	}
	if !decodeBody(w, r, maxChatsBody+(application.MaxMessageRunes*4), &body) {
		return
	}
	stream, ok := newChatEventWriter(w)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming is unavailable.")
		return
	}
	ctx := application.WithSkills(application.WithReasoning(r.Context(), application.ReasoningOptions{Effort: body.Reasoning, OnSummary: func(text string) { _ = stream.write("reasoning", map[string]string{"text": text}) }}), body.Skills)
	chat, reply, err := s.chats.CreateWithFirstMessageStream(ctx, body.Content, body.JobID, body.Model, func(text string) { _ = stream.write("delta", map[string]string{"text": text}) })
	if err != nil {
		if !stream.started {
			writeChatLLMError(w, err)
			return
		}
		stream.writeStreamError(err)
		return
	}
	_ = stream.write("done", map[string]any{"chat": chat, "user": reply.User, "assistant": reply.Assistant, "model": reply.Model, "usage": reply.Usage, "title": reply.Title, "dropped_messages": reply.DroppedMessages})
}

func (s *Server) chatMessageStream(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var body struct {
		Content   string   `json:"content"`
		Model     string   `json:"model"`
		Reasoning string   `json:"reasoning"`
		Skills    []string `json:"skills"`
	}
	if !decodeBody(w, r, maxChatsBody+(application.MaxMessageRunes*4), &body) {
		return
	}
	stream, ok := newChatEventWriter(w)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming is unavailable.")
		return
	}
	ctx := application.WithSkills(application.WithReasoning(r.Context(), application.ReasoningOptions{Effort: body.Reasoning, OnSummary: func(text string) { _ = stream.write("reasoning", map[string]string{"text": text}) }}), body.Skills)
	reply, err := s.chats.SendStream(ctx, id, body.Content, body.Model, func(text string) { _ = stream.write("delta", map[string]string{"text": text}) })
	if err != nil {
		if !stream.started {
			writeChatLLMError(w, err)
			return
		}
		stream.writeStreamError(err)
		return
	}
	_ = stream.write("done", reply)
}

type chatEventWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
	started bool
}

func newChatEventWriter(w http.ResponseWriter) (*chatEventWriter, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	return &chatEventWriter{w: w, flusher: f}, true
}
func (s *chatEventWriter) write(name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if !s.started {
		s.w.Header().Set("Content-Type", "text/event-stream")
		s.w.Header().Set("Cache-Control", "no-cache, no-transform")
		s.w.Header().Set("X-Accel-Buffering", "no")
		s.w.WriteHeader(http.StatusOK)
		s.started = true
	}
	_, err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, raw)
	s.flusher.Flush()
	return err
}
func (s *chatEventWriter) writeStreamError(err error) {
	status := http.StatusBadGateway
	var providerErr *application.LLMError
	if errors.As(err, &providerErr) && providerErr.Status > 0 {
		status = providerErr.Status
	}
	_ = s.write("error", map[string]any{"error": err.Error(), "status": status})
}

func writeChatLLMError(w http.ResponseWriter, err error) {
	var providerErr *application.LLMError
	if errors.Is(err, application.ErrLLMInvalidInput) || errors.Is(err, application.ErrLLMKeyMissing) || errors.Is(err, application.ErrLLMUnavailable) || errors.As(err, &providerErr) {
		writeLLMError(w, err)
		return
	}
	writeChatError(w, err)
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request.")
		return false
	}
	return true
}

func writeChatError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrConversationNotFound):
		writeError(w, http.StatusNotFound, "This chat is no longer available.")
	case errors.Is(err, application.ErrTranscriptNotFound):
		writeError(w, http.StatusBadRequest, "That transcription is no longer available.")
	case errors.Is(err, application.ErrInvalidConversation):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "Could not complete the chat request.")
	}
}

func (s *Server) chatCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		chats, err := s.chats.List()
		if err != nil {
			writeChatError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
	case http.MethodPost:
		var body struct {
			Title   string `json:"title"`
			JobID   string `json:"job_id"`
			Content string `json:"content"`
			Model   string `json:"model"`
		}
		if r.ContentLength != 0 && !decodeBody(w, r, maxChatsBody+(application.MaxMessageRunes*4), &body) {
			return
		}
		if strings.TrimSpace(body.Content) != "" {
			chat, reply, err := s.chats.CreateWithFirstMessage(r.Context(), body.Content, body.JobID, body.Model)
			if err != nil {
				var providerErr *application.LLMError
				if errors.Is(err, application.ErrLLMInvalidInput) || errors.Is(err, application.ErrLLMKeyMissing) ||
					errors.Is(err, application.ErrLLMUnavailable) || errors.As(err, &providerErr) {
					writeLLMError(w, err)
					return
				}
				writeChatError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"chat": chat, "user": reply.User, "assistant": reply.Assistant, "model": reply.Model, "usage": reply.Usage})
			return
		}
		chat, err := s.chats.Create(body.Title, body.JobID)
		if err != nil {
			writeChatError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, chat)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

func (s *Server) chatItem(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodGet:
		chat, messages, err := s.chats.Get(id)
		if err != nil {
			writeChatError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chat": chat, "messages": messages})
	case http.MethodPatch:
		var body struct {
			Title string `json:"title"`
		}
		if !decodeBody(w, r, maxChatsBody, &body) {
			return
		}
		if err := s.chats.Rename(id, body.Title); err != nil {
			writeChatError(w, err)
			return
		}
		chat, _, err := s.chats.Get(id)
		if err != nil {
			writeChatError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, chat)
	case http.MethodDelete:
		if err := s.chats.Delete(id); err != nil {
			writeChatError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, PATCH, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

func (s *Server) chatMessages(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var body struct {
		Content string `json:"content"`
		Model   string `json:"model"`
	}
	if !decodeBody(w, r, maxChatsBody+(application.MaxMessageRunes*4), &body) {
		return
	}
	reply, err := s.chats.Send(r.Context(), id, body.Content, body.Model)
	if err != nil {
		var providerErr *application.LLMError
		if errors.Is(err, application.ErrLLMInvalidInput) || errors.Is(err, application.ErrLLMKeyMissing) ||
			errors.Is(err, application.ErrLLMUnavailable) || errors.As(err, &providerErr) {
			writeLLMError(w, err)
			return
		}
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reply)
}
