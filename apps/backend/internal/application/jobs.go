package application

import (
	"context"
	"io"
	"io/fs"
	"log"
	"sync"
)

type AudioFile interface {
	io.ReadSeekCloser
	Stat() (fs.FileInfo, error)
}

type JobRepository interface {
	ListJobs() ([]map[string]any, error)
	CreateJob(id string, values map[string]any) error
	LoadJob(id string) (map[string]any, error)
	DeleteFinishedJob(id string) (bool, error)
	AudioExists(id string) bool
	OpenAudio(id string) (AudioFile, error)
	DeleteAudio(id string) error
}

type Transcriber interface {
	TranscribeJob(id, source, work, key, provider, model, language, prompt string)
}

type Submission struct {
	ID, Source, Work                  string
	APIKey, Provider, Model, Language string
	Prompt, Filename, Name            string
	FileSize                          int64
}

// Jobs coordinates persistence and asynchronous transcription work.
type Jobs struct {
	repository  JobRepository
	transcriber Transcriber
	workers     sync.WaitGroup
}

func NewJobs(repository JobRepository, transcriber Transcriber) *Jobs {
	return &Jobs{repository: repository, transcriber: transcriber}
}

func (j *Jobs) List() ([]map[string]any, error) { return j.repository.ListJobs() }

func (j *Jobs) Get(id string) (map[string]any, error) { return j.repository.LoadJob(id) }

func (j *Jobs) AudioExists(id string) bool { return j.repository.AudioExists(id) }

func (j *Jobs) OpenAudio(id string) (AudioFile, error) { return j.repository.OpenAudio(id) }

func (j *Jobs) DeleteFinished(id string) (bool, error) {
	deleted, err := j.repository.DeleteFinishedJob(id)
	if err != nil || !deleted {
		return deleted, err
	}
	if err := j.repository.DeleteAudio(id); err != nil {
		log.Printf("remove audio for deleted transcription %s: %v", id, err)
	}
	return true, nil
}

func (j *Jobs) Submit(submission Submission) error {
	job := map[string]any{
		"filename":  submission.Filename,
		"name":      submission.Name,
		"file_size": submission.FileSize,
		"model":     submission.Model,
		"language":  submission.Language,
	}
	if err := j.repository.CreateJob(submission.ID, job); err != nil {
		return err
	}
	j.workers.Add(1)
	go func() {
		defer j.workers.Done()
		j.transcriber.TranscribeJob(submission.ID, submission.Source, submission.Work, submission.APIKey, submission.Provider, submission.Model, submission.Language, submission.Prompt)
	}()
	return nil
}

func (j *Jobs) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		j.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
