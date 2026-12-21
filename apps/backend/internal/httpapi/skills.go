package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"pangolin/internal/application"
)

const maxSkillBody = 64 << 10

func (s *Server) skillsHandler(w http.ResponseWriter, r *http.Request) {
	if s.skills == nil {
		writeError(w, http.StatusNotFound, "Not found.")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/skills"), "/")
	switch {
	case id == "" && r.Method == http.MethodGet:
		skills, err := s.skills.List()
		if err != nil {
			writeSkillError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"skills": skills})
	case id == "" && r.Method == http.MethodPost:
		var input application.SkillInput
		if !decodeBody(w, r, maxSkillBody, &input) {
			return
		}
		skill, err := s.skills.Create(input)
		if err != nil {
			writeSkillError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, skill)
	case id == "":
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
	case strings.Contains(id, "/"):
		writeError(w, http.StatusNotFound, "Not found.")
	case r.Method == http.MethodPut:
		var input application.SkillInput
		if !decodeBody(w, r, maxSkillBody, &input) {
			return
		}
		skill, err := s.skills.Update(id, input)
		if err != nil {
			writeSkillError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, skill)
	case r.Method == http.MethodDelete:
		if err := s.skills.Delete(id); err != nil {
			writeSkillError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "PUT, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

func writeSkillError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrSkillNotFound):
		writeError(w, http.StatusNotFound, "That skill no longer exists.")
	case errors.Is(err, application.ErrInvalidSkill):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "Could not read or save skills.")
	}
}
