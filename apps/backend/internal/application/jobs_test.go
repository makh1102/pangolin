package application_test

import (
	"context"
	"testing"
	"time"

	"clearword/internal/application"
	"clearword/internal/storage/sqlite"
)

type recordedTranscription struct {
	started chan application.Submission
}

func (r recordedTranscription) TranscribeJob(id, source, work, key, provider, model, language, prompt string) {
	r.started <- application.Submission{ID: id, Source: source, Work: work, APIKey: key, Provider: provider, Model: model, Language: language, Prompt: prompt}
}

func TestSubmitPersistsAndDispatchesJob(t *testing.T) {
	store, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	started := make(chan application.Submission, 1)
	jobs := application.NewJobs(store, recordedTranscription{started: started})
	submission := application.Submission{
		ID: "00112233445566778899aabbccddeeff", Source: "/tmp/source", Work: "/tmp/work",
		APIKey: "secret", Provider: "openai", Model: "gpt-4o-transcribe", Language: "en", Prompt: "names",
		Filename: "voice.mp3", Name: "Voice", FileSize: 100,
	}
	if err := jobs.Submit(submission); err != nil {
		t.Fatal(err)
	}
	job, err := store.LoadJob(submission.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job["status"] != "processing" || job["name"] != "Voice" || job["model"] != "gpt-4o-transcribe" {
		t.Fatalf("persisted job = %#v", job)
	}
	select {
	case got := <-started:
		if got.ID != submission.ID || got.Source != submission.Source || got.Work != submission.Work || got.APIKey != submission.APIKey || got.Provider != submission.Provider || got.Model != submission.Model || got.Language != submission.Language || got.Prompt != submission.Prompt {
			t.Fatalf("transcription request = %#v, want processing fields from %#v", got, submission)
		}
	case <-time.After(time.Second):
		t.Fatal("transcription worker was not started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := jobs.Wait(ctx); err != nil {
		t.Fatalf("wait for transcription worker: %v", err)
	}
}
