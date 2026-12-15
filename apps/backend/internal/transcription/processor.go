package transcription

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clearword/internal/domain"
)

type JobUpdater interface {
	UpdateJob(id string, values map[string]any) error
}

type AudioPersister interface {
	PersistAudio(id, source string) error
}

type Processor struct {
	jobs       JobUpdater
	audio      AudioPersister
	whisperURL string
}

func NewProcessor(jobs JobUpdater, audio AudioPersister, whisperURL string) *Processor {
	if strings.TrimSpace(whisperURL) == "" {
		whisperURL = "http://127.0.0.1:5052"
	}
	return &Processor{jobs: jobs, audio: audio, whisperURL: strings.TrimRight(strings.TrimSpace(whisperURL), "/")}
}

func (p *Processor) TranscribeJob(id, source, work, key, provider, model, language, prompt string) {
	defer os.RemoveAll(work)
	started := time.Now()
	log.Printf("transcription started id=%s provider=%s model=%s language=%q", id, provider, model, language)
	fail := func(err error) {
		log.Printf("transcription failed id=%s elapsed=%s error=%q", id, time.Since(started).Round(time.Millisecond), err.Error())
		_ = p.jobs.UpdateJob(id, map[string]any{"status": "error", "message": err.Error(), "progress": 0})
	}
	_ = p.jobs.UpdateJob(id, map[string]any{"status": "processing", "message": "Reading media information…", "progress": 3})
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", source).Output()
	if err != nil {
		fail(errors.New("Could not read this media file. Make sure ffmpeg and ffprobe are installed and the file is supported."))
		return
	}
	duration, e := strconv.ParseFloat(strings.TrimSpace(string(probe)), 64)
	if e != nil {
		duration = 0
	}
	if duration < 1 && e == nil {
		duration = 1
	}
	_ = p.jobs.UpdateJob(id, map[string]any{"duration": duration})
	_ = p.jobs.UpdateJob(id, map[string]any{"message": "Extracting clear speech audio…", "progress": 7})
	audio := filepath.Join(work, "audio.mp3")
	if err := runCommand([]string{"ffmpeg", "-y", "-i", source, "-vn", "-ac", "1", "-ar", "44100", "-b:a", "128k", "-map_metadata", "-1", audio}); err != nil {
		fail(err)
		return
	}
	if err := p.audio.PersistAudio(id, audio); err != nil {
		fail(err)
		return
	}
	log.Printf("transcription audio ready id=%s duration_seconds=%.1f", id, duration)
	chunks, err := createChunks(audio, work, duration)
	if err != nil {
		fail(err)
		return
	}
	total := len(chunks)
	log.Printf("transcription chunks ready id=%s count=%d", id, total)
	responses := []map[string]any{}
	previous := ""
	for i, chunk := range chunks {
		_ = p.jobs.UpdateJob(id, map[string]any{"message": fmt.Sprintf("Transcribing audio part %d of %d…", i+1, total), "progress": 12 + int(83*float64(i)/float64(total)), "current_part": i + 1, "total_parts": total})
		chunkStarted := time.Now()
		if info, statErr := os.Stat(chunk.Path); statErr == nil {
			log.Printf("transcription chunk started id=%s part=%d/%d bytes=%d", id, i+1, total, info.Size())
		} else {
			log.Printf("transcription chunk started id=%s part=%d/%d", id, i+1, total)
		}
		var response map[string]any
		var err error
		if provider == domain.ProviderAssemblyAI {
			response, err = assemblyAITranscribe(chunk.Path, key, model, language)
		} else if provider == domain.ProviderLocal {
			response, err = p.localWhisperTranscribe(chunk.Path, language, prompt)
		} else {
			response, err = apiTranscribe(chunk.Path, fmt.Sprintf("part-%03d.mp3", i+1), key, model, language, prompt)
		}
		if err != nil {
			fail(fmt.Errorf("Transcription part %d of %d failed: %w", i+1, total, err))
			return
		}
		log.Printf("transcription chunk completed id=%s part=%d/%d elapsed=%s", id, i+1, total, time.Since(chunkStarted).Round(time.Millisecond))
		partial := ""
		isDiarizedModel := model == domain.DefaultModel || domain.IsAssemblyDiarizationModel(model)
		if isDiarizedModel {
			responses = append(responses, response)
			partial = diarizedTranscript(chunks[:i+1], responses)
		} else {
			text, _ := response["text"].(string)
			text = strings.TrimSpace(text)
			if previous != "" {
				previous = mergeOverlap(previous, text)
			} else {
				previous = text
			}
			partial = previous
		}
		_ = p.jobs.UpdateJob(id, map[string]any{"progress": 12 + int(83*float64(i+1)/float64(total)), "transcript": partial})
	}
	transcript := previous
	if model == domain.DefaultModel || domain.IsAssemblyDiarizationModel(model) {
		hasSegments := false
		for _, response := range responses {
			if segs, ok := response["segments"].([]any); ok && len(segs) > 0 {
				hasSegments = true
			}
		}
		if !hasSegments {
			fail(errors.New("The diarization response did not include speaker segments. Try the regular transcription model or another recording format."))
			return
		}
		transcript = diarizedTranscript(chunks, responses)
	}
	partWord := "parts"
	if total == 1 {
		partWord = "part"
	}
	if err := p.jobs.UpdateJob(id, map[string]any{"status": "complete", "progress": 100, "message": fmt.Sprintf("Transcript ready · %d %s", total, partWord), "transcript": transcript, "duration": duration}); err != nil {
		log.Printf("save completed job %s: %v", id, err)
		return
	}
	log.Printf("transcription completed id=%s parts=%d duration_seconds=%.1f elapsed=%s", id, total, duration, time.Since(started).Round(time.Millisecond))
}
