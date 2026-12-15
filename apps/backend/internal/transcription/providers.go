package transcription

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"clearword/internal/domain"
)

const (
	openAIEndpoint = "https://api.openai.com/v1/audio/transcriptions"
	assemblyUpload = "https://api.assemblyai.com/v2/upload"
	assemblyAPI    = "https://api.assemblyai.com/v2/transcript"
)

func apiTranscribe(path, filename, key, model, language, prompt string) (map[string]any, error) {
	// Audio is split into bounded chunks (under 24 MB) before reaching this
	// function, so build the multipart body synchronously in memory. Streaming it
	// through io.Pipe lets an early HTTP/API response close the reader while the
	// multipart writer is still writing, surfacing the unhelpful
	// "io: read/write on closed pipe" error instead of the real response.
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{"model": model, "response_format": "json"}
	if model == domain.DefaultModel {
		fields["response_format"] = "diarized_json"
		fields["chunking_strategy"] = "auto"
	}
	if language != "" {
		fields["language"] = language
	}
	if prompt != "" && model != domain.DefaultModel {
		fields["prompt"] = prompt
	}
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return nil, fmt.Errorf("Could not prepare the audio upload: %w", err)
		}
	}
	safe := regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(filename, "_")
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, safe))
	header.Set("Content-Type", "audio/mpeg")
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, fmt.Errorf("Could not prepare the audio upload: %w", err)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Could not open the audio chunk: %w", err)
	}
	_, copyErr := io.Copy(part, f)
	closeErr := f.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("Could not prepare the audio upload: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("Could not close the audio chunk: %w", closeErr)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("Could not finish the audio upload: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, openAIEndpoint, &body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	client := &http.Client{Timeout: 15 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Could not reach the OpenAI API: %v", err)
	}
	defer response.Body.Close()
	payload, readErr := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if readErr != nil {
		return nil, fmt.Errorf("Could not read the OpenAI response: %w", readErr)
	}
	var result map[string]any
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var detail struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(payload, &detail)
		if detail.Error.Message != "" {
			return nil, errors.New(detail.Error.Message)
		}
		return nil, fmt.Errorf("OpenAI returned HTTP %d.", response.StatusCode)
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (p *Processor) localWhisperTranscribe(path, language, prompt string) (map[string]any, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if language == "" {
		language = "auto"
	}
	for name, value := range map[string]string{"response_format": "json", "language": language, "prompt": prompt} {
		if value != "" {
			if err := writer.WriteField(name, value); err != nil {
				return nil, fmt.Errorf("Could not prepare local transcription: %w", err)
			}
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Could not open the audio chunk: %w", err)
	}
	part, err := writer.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("Could not prepare local transcription: %w", err)
	}
	_, copyErr := io.Copy(part, file)
	closeErr := file.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("Could not read the audio chunk: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("Could not close the audio chunk: %w", closeErr)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("Could not finish local transcription request: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, p.whisperURL+"/inference", &body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := (&http.Client{Timeout: 30 * time.Minute}).Do(request)
	if err != nil {
		return nil, fmt.Errorf("Could not reach local Whisper. Restart Clearword and try again: %v", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("Could not read local Whisper's response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var detail struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(payload, &detail)
		if detail.Error != "" {
			return nil, fmt.Errorf("Local Whisper failed: %s", detail.Error)
		}
		return nil, fmt.Errorf("Local Whisper returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(payload)))
	}
	var result map[string]any
	if err := json.Unmarshal(payload, &result); err != nil {
		return nil, fmt.Errorf("Could not parse local Whisper's response: %w", err)
	}
	if text, _ := result["text"].(string); strings.TrimSpace(text) == "" {
		return nil, errors.New("Local Whisper did not detect any speech in this audio chunk.")
	}
	return result, nil
}

func assemblyAITranscribe(path, key, model, language string) (map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Could not open the audio chunk: %w", err)
	}
	defer f.Close()
	uploadReq, err := http.NewRequest(http.MethodPost, assemblyUpload, f)
	if err != nil {
		f.Close()
		return nil, err
	}
	uploadReq.Header.Set("Authorization", key)
	client := &http.Client{Timeout: 15 * time.Minute}
	uploadResp, err := client.Do(uploadReq)
	if err != nil {
		return nil, fmt.Errorf("Could not reach AssemblyAI to upload audio: %v", err)
	}
	var uploaded struct {
		UploadURL string `json:"upload_url"`
		Error     string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(uploadResp.Body, 1<<20)).Decode(&uploaded)
	uploadResp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("Could not read the AssemblyAI upload response: %w", err)
	}
	if uploadResp.StatusCode < 200 || uploadResp.StatusCode >= 300 || uploaded.UploadURL == "" {
		if uploaded.Error == "" {
			uploaded.Error = fmt.Sprintf("HTTP %d", uploadResp.StatusCode)
		}
		return nil, fmt.Errorf("AssemblyAI audio upload failed: %s", uploaded.Error)
	}
	speechModel := "universal-2"
	if model == domain.AssemblyModelUniversal35Pro || model == domain.AssemblyModelUniversal35ProDiarized {
		speechModel = "universal-3-5-pro"
	}
	requestData := map[string]any{"audio_url": uploaded.UploadURL, "speech_models": []string{speechModel}}
	if domain.IsAssemblyDiarizationModel(model) {
		requestData["speaker_labels"] = true
	}
	if code := assemblyLanguageCode(language); code != "" {
		requestData["language_code"] = code
	}
	body, _ := json.Marshal(requestData)
	transcriptReq, err := http.NewRequest(http.MethodPost, assemblyAPI, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	transcriptReq.Header.Set("Authorization", key)
	transcriptReq.Header.Set("Content-Type", "application/json")
	transcriptResp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(transcriptReq)
	if err != nil {
		return nil, fmt.Errorf("Could not submit audio to AssemblyAI: %v", err)
	}
	var job struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(transcriptResp.Body, 1<<20)).Decode(&job)
	transcriptResp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("Could not read the AssemblyAI transcription response: %w", err)
	}
	if transcriptResp.StatusCode < 200 || transcriptResp.StatusCode >= 300 || job.ID == "" {
		if job.Error == "" {
			job.Error = fmt.Sprintf("HTTP %d", transcriptResp.StatusCode)
		}
		return nil, fmt.Errorf("AssemblyAI could not start transcription: %s", job.Error)
	}
	pollClient := &http.Client{Timeout: 30 * time.Second}
	deadline := time.Now().Add(30 * time.Minute)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		pollReq, err := http.NewRequest(http.MethodGet, assemblyAPI+"/"+url.PathEscape(job.ID), nil)
		if err != nil {
			return nil, err
		}
		pollReq.Header.Set("Authorization", key)
		pollResp, err := pollClient.Do(pollReq)
		if err != nil {
			return nil, fmt.Errorf("Could not check AssemblyAI transcription status: %v", err)
		}
		var result struct {
			Status     string `json:"status"`
			Text       string `json:"text"`
			Error      string `json:"error"`
			Utterances []struct {
				Start   float64 `json:"start"`
				End     float64 `json:"end"`
				Text    string  `json:"text"`
				Speaker string  `json:"speaker"`
			} `json:"utterances"`
		}
		err = json.NewDecoder(io.LimitReader(pollResp.Body, 4<<20)).Decode(&result)
		pollResp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("Could not read AssemblyAI transcription status: %w", err)
		}
		if pollResp.StatusCode < 200 || pollResp.StatusCode >= 300 {
			return nil, fmt.Errorf("AssemblyAI status check returned HTTP %d", pollResp.StatusCode)
		}
		switch result.Status {
		case "completed":
			response := map[string]any{"text": result.Text}
			if domain.IsAssemblyDiarizationModel(model) {
				segments := make([]any, 0, len(result.Utterances))
				for _, utterance := range result.Utterances {
					segments = append(segments, map[string]any{
						"start":   utterance.Start / 1000,
						"end":     utterance.End / 1000,
						"text":    utterance.Text,
						"speaker": utterance.Speaker,
					})
				}
				response["segments"] = segments
			}
			return response, nil
		case "error":
			return nil, fmt.Errorf("AssemblyAI transcription failed: %s", result.Error)
		}
	}
	return nil, errors.New("AssemblyAI transcription timed out after 30 minutes.")
}

func assemblyLanguageCode(language string) string {
	switch language {
	case "en":
		return "en_us"
	case "fr", "es", "de", "it", "pt", "ja", "zh", "ko", "nl":
		return language
	default:
		return ""
	}
}
