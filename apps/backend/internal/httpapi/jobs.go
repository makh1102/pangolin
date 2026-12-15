package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"clearword/internal/application"
	"clearword/internal/domain"
)

const maxUpload = int64(20 << 30)

var jobIDRE = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (s *Server) jobsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/jobs" {
		writeError(w, 404, "Not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		jobs, err := s.jobs.List()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"jobs": jobs})
	case http.MethodPost:
		s.createJob(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, 405, "Method not allowed.")
	}
}

func (s *Server) v1CollectionHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/v1/transcriptions" {
		writeError(w, 404, "Not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.jobsHandler(w, cloneRequestPath(r, "/api/jobs"))
	case http.MethodPost:
		s.createJob(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, 405, "Method not allowed.")
	}
}

func cloneRequestPath(r *http.Request, path string) *http.Request {
	c := r.Clone(r.Context())
	u := *r.URL
	u.Path = path
	c.URL = &u
	return c
}

func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "Method not allowed.")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > maxUpload {
		writeError(w, 413, "Choose a media file smaller than 20 GB.")
		return
	}
	c, err := s.settings.Get()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	key := c.APIKey
	if c.Provider == domain.ProviderAssemblyAI {
		key = c.AssemblyAIKey
	} else if c.Provider == domain.ProviderLocal {
		key = ""
	}
	if key == "" && c.Provider != domain.ProviderLocal {
		writeError(w, 400, "Add your "+domain.ProviderLabel(c.Provider)+" API key first.")
		return
	}
	model := r.Header.Get("X-Model")
	if model == "" {
		model = c.Model
	}
	if !domain.ValidProviderModel(c.Provider, model) {
		writeError(w, 400, "Unsupported transcription model.")
		return
	}
	language := r.Header.Get("X-Language")
	if language == "" {
		language = c.Language
	}
	prompt := r.Header.Get("X-Prompt")
	if prompt == "" {
		prompt = c.Prompt
	}
	prompt = clip(strings.TrimSpace(prompt), 4000)
	filename := r.Header.Get("X-Filename")
	if filename == "" {
		filename = "media-file"
	}
	filename = clip(decodeHeader(filename), 255)
	name := clip(strings.TrimSpace(decodeHeader(r.Header.Get("X-Name"))), 200)
	if name == "" {
		name = clip(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)), 200)
	}
	if name == "" {
		name = "Untitled transcription"
	}
	suffix := filepath.Ext(filename)
	if suffix == "" || len([]rune(suffix)) > 12 {
		suffix = ".media"
	}
	id, err := randomID()
	if err != nil {
		writeError(w, 500, "Could not create transcription ID.")
		return
	}
	work, err := os.MkdirTemp("", "transcription-")
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	_ = os.Chmod(work, 0700)
	source := filepath.Join(work, "source"+suffix)
	out, err := os.OpenFile(source, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err == nil {
		var written int64
		written, err = io.Copy(out, http.MaxBytesReader(w, r.Body, maxUpload))
		if err == nil && written != r.ContentLength {
			err = errors.New("incomplete upload")
		}
		closeErr := out.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		_ = os.RemoveAll(work)
		writeError(w, 400, "Upload ended before the whole file was received.")
		return
	}
	if err = s.jobs.Submit(application.Submission{
		ID: id, Source: source, Work: work, APIKey: key, Provider: c.Provider,
		Model: model, Language: strings.TrimSpace(language), Prompt: prompt,
		Filename: filename, Name: name, FileSize: r.ContentLength,
	}); err != nil {
		_ = os.RemoveAll(work)
		writeError(w, 500, "Could not save this transcription to SQLite: "+err.Error())
		return
	}
	log.Printf("transcription accepted id=%s model=%s language=%q upload_bytes=%d", id, model, language, r.ContentLength)
	writeJSON(w, 202, map[string]string{"id": id, "name": name})
}

func (s *Server) jobHandler(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/v1/transcriptions/") {
		path = "/api/jobs/" + strings.TrimPrefix(path, "/api/v1/transcriptions/")
	}
	if strings.HasSuffix(path, "/audio") {
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/jobs/"), "/audio")
		if !jobIDRE.MatchString(id) {
			writeError(w, 404, "Not found")
			return
		}
		s.serveAudio(w, r, id)
		return
	}
	if strings.HasSuffix(path, "/transcript") {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			writeError(w, 405, "Method not allowed.")
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/jobs/"), "/transcript")
		s.serveTranscript(w, id)
		return
	}
	id := strings.TrimPrefix(path, "/api/jobs/")
	if strings.Contains(id, "/") || !jobIDRE.MatchString(id) {
		writeError(w, 404, "Not found")
		return
	}
	if r.Method == http.MethodDelete {
		s.deleteJob(w, id)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, DELETE")
		writeError(w, 405, "Method not allowed.")
		return
	}
	cached, err := s.jobs.Get(id)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if cached == nil {
		writeError(w, 404, "This transcription is no longer available.")
		return
	}
	cached["id"] = id
	cached["audio_available"] = s.jobs.AudioExists(id)
	if r.URL.Query().Get("detail") != "1" {
		delete(cached, "transcript")
	}
	delete(cached, "created")
	delete(cached, "updated")
	writeJSON(w, 200, cached)
}

func (s *Server) deleteJob(w http.ResponseWriter, id string) {
	// Do not remove active jobs: their processing cannot currently be cancelled.
	deleted, err := s.jobs.DeleteFinished(id)
	if err != nil {
		writeError(w, 500, "Could not delete the transcription.")
		return
	}
	if !deleted {
		job, loadErr := s.jobs.Get(id)
		if loadErr != nil {
			writeError(w, 500, "Could not check the transcription status.")
		} else if job == nil {
			writeError(w, 404, "This transcription is no longer available.")
		} else {
			writeError(w, 409, "A transcription can be deleted after processing finishes.")
		}
		return
	}
	log.Printf("transcription deleted id=%s", id)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) v1JobHandler(w http.ResponseWriter, r *http.Request) {
	if strings.TrimPrefix(r.URL.Path, "/api/v1/transcriptions/") == r.URL.Path {
		writeError(w, 404, "Not found")
		return
	}
	s.jobHandler(w, r)
}

func (s *Server) serveTranscript(w http.ResponseWriter, id string) {
	if !jobIDRE.MatchString(id) {
		writeError(w, 404, "This transcription is no longer available.")
		return
	}
	job, err := s.jobs.Get(id)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if job == nil {
		writeError(w, 404, "This transcription is no longer available.")
		return
	}
	name, _ := job["name"].(string)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Transcription-ID", id)
	w.Header().Set("X-Transcription-Name", url.QueryEscape(name))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="transcript-%s.txt"`, id))
	_, _ = io.WriteString(w, fmt.Sprint(job["transcript"]))
}

func (s *Server) serveAudio(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, 405, "Method not allowed.")
		return
	}
	f, err := s.jobs.OpenAudio(id)
	if err != nil {
		if r.Method == http.MethodHead {
			w.WriteHeader(404)
		} else {
			writeError(w, 404, "Audio is not available yet.")
		}
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	size := stat.Size()
	start, end, status := int64(0), size-1, http.StatusOK
	if requested := r.Header.Get("Range"); requested != "" {
		var first, last string
		if !strings.HasPrefix(requested, "bytes=") || strings.Contains(strings.TrimPrefix(requested, "bytes="), ",") {
			audioRangeError(w, size)
			return
		}
		parts := strings.SplitN(strings.TrimPrefix(requested, "bytes="), "-", 2)
		if len(parts) != 2 {
			audioRangeError(w, size)
			return
		}
		first, last = parts[0], parts[1]
		if first == "" {
			n, e := strconv.ParseInt(last, 10, 64)
			if e != nil || n <= 0 {
				audioRangeError(w, size)
				return
			}
			start = max64(0, size-n)
		} else {
			n, e := strconv.ParseInt(first, 10, 64)
			if e != nil || n < 0 {
				audioRangeError(w, size)
				return
			}
			start = n
			if last != "" {
				epos, e := strconv.ParseInt(last, 10, 64)
				if e != nil || epos < start {
					audioRangeError(w, size)
					return
				}
				end = min64(epos, size-1)
			}
		}
		if start >= size || start > end {
			audioRangeError(w, size)
			return
		}
		status = http.StatusPartialContent
	}
	length := end - start + 1
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=transcription-%s.mp3", id))
	if status == http.StatusPartialContent {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = f.Seek(start, io.SeekStart)
	_, _ = io.CopyN(w, f, length)
}

func audioRangeError(w http.ResponseWriter, size int64) {
	w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
}
