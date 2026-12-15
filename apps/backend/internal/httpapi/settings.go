package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"clearword/internal/application"
	"clearword/internal/domain"
)

const maxSettingsBody = 16 << 10

func (s *Server) configHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		c, err := s.settings.Get()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, c)
	case http.MethodPost:
		if r.ContentLength <= 0 || r.ContentLength > maxSettingsBody {
			writeError(w, 413, "Invalid settings payload.")
			return
		}
		defer r.Body.Close()
		var values map[string]any
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody))
		if err := dec.Decode(&values); err != nil || values == nil {
			writeError(w, 400, "Invalid settings.")
			return
		}
		c := domain.DefaultSettings()
		if v, ok := values["provider"]; ok {
			c.Provider, _ = v.(string)
		}
		if v, ok := values["api_key"]; ok {
			c.APIKey = fmt.Sprint(v)
		}
		if v, ok := values["assemblyai_api_key"]; ok {
			c.AssemblyAIKey = fmt.Sprint(v)
		}
		if v, ok := values["model"]; ok {
			c.Model, _ = v.(string)
		}
		if v, ok := values["language"]; ok {
			c.Language = fmt.Sprint(v)
		}
		if v, ok := values["prompt"]; ok {
			c.Prompt = fmt.Sprint(v)
		}
		saved, err := s.settings.Save(c)
		if err != nil {
			if errors.Is(err, domain.ErrUnsupportedProvider) {
				writeError(w, 400, "Unsupported transcription provider.")
				return
			}
			if errors.Is(err, domain.ErrUnsupportedModel) {
				writeError(w, 400, "Unsupported transcription model.")
				return
			}
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, saved)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, 405, "Method not allowed.")
	}
}

func (s *Server) validateAPIKeyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	check, err := s.settings.ValidateAPIKey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not read saved settings.")
		return
	}
	providerName := domain.ProviderLabel(check.Provider)
	switch check.Status {
	case application.KeyLocal:
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "message": "Local Whisper does not require an API key."})
	case application.KeyMissing:
		writeError(w, http.StatusBadRequest, "Add an API key in Settings before validating it.")
	case application.KeyAccepted:
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "message": providerName + " accepted the API key."})
	case application.KeyUnauthorized:
		writeError(w, http.StatusUnauthorized, providerName+" rejected this API key. Check the key saved in Settings.")
	case application.KeyForbidden:
		writeError(w, http.StatusForbidden, providerName+" denied access. The key may be valid but restricted; check its permissions.")
	case application.KeyRateLimited:
		writeError(w, http.StatusTooManyRequests, providerName+" rate-limited the key check. Wait a moment and try again.")
	case application.KeyUnavailable:
		writeError(w, http.StatusBadGateway, "Could not reach "+providerName+" to verify the key. Check your connection and try again.")
	default:
		writeError(w, http.StatusBadGateway, fmt.Sprintf("%s could not verify the key right now (HTTP %d). Try again.", providerName, check.HTTPStatus))
	}
}
