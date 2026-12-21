package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
	"pangolin/internal/config"
	"pangolin/internal/httpapi"
	"pangolin/internal/llm"
	"pangolin/internal/storage/sqlite"
	"pangolin/internal/transcription"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	runtime := config.Load()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("missing required media tool: %s. Install ffmpeg and try again", tool)
		}
	}

	store, err := sqlite.Open(runtime.DataDir)
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	defer store.Close()

	processor := transcription.NewProcessor(store, store)
	jobs := application.NewJobs(store, processor)
	settings := application.NewSettings(store, transcription.NewAPIKeyValidator(nil))
	chatgptAuth := chatgpt.NewAuth(store, nil)
	chat := application.NewLLM(store, llm.NewOpenAI(nil), chatgpt.NewClient(chatgptAuth, nil))
	skills := application.NewSkills(store)
	chat.UseSkills(skills)
	handler, err := httpapi.New(settings, jobs, chat, chatgptAuth, application.NewConversations(store, store, chat), runtime.WebDir, httpapi.WithSkills(skills))
	if err != nil {
		return fmt.Errorf("configure HTTP server: %w", err)
	}
	server := &http.Server{
		Addr:              net.JoinHostPort(runtime.Host, runtime.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("server listening address=http://%s", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()
	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("server stopped: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return jobs.Wait(shutdownCtx)
	}
}
