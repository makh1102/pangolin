package config

import "os"

type Runtime struct {
	Host       string
	Port       string
	DataDir    string
	WebDir     string
	WhisperURL string
}

func Load() Runtime {
	return Runtime{
		Host:       envOr("HOST", "127.0.0.1"),
		Port:       envOr("PORT", "8766"),
		DataDir:    envOr("DATA_DIR", "data"),
		WebDir:     envOr("WEB_DIR", "web"),
		WhisperURL: envOr("WHISPER_URL", "http://127.0.0.1:5052"),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
