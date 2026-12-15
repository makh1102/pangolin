package application

import (
	"context"
	"strings"

	"clearword/internal/domain"
)

type SettingsRepository interface {
	LoadSettings() (domain.Settings, error)
	SaveSettings(domain.Settings) (domain.Settings, error)
}

type KeyCheckStatus int

const (
	KeyAccepted KeyCheckStatus = iota
	KeyMissing
	KeyUnauthorized
	KeyForbidden
	KeyRateLimited
	KeyUnavailable
	KeyUnexpected
	KeyLocal
)

type KeyCheck struct {
	Provider   string
	Status     KeyCheckStatus
	HTTPStatus int
}

type KeyValidator interface {
	Check(context.Context, string, string) KeyCheck
}

type Settings struct {
	repository SettingsRepository
	validator  KeyValidator
}

func NewSettings(repository SettingsRepository, validator KeyValidator) *Settings {
	return &Settings{repository: repository, validator: validator}
}

func (s *Settings) Get() (domain.Settings, error) {
	return s.repository.LoadSettings()
}

func (s *Settings) Save(settings domain.Settings) (domain.Settings, error) {
	settings, err := domain.NormalizeSettings(settings)
	if err != nil {
		return settings, err
	}
	return s.repository.SaveSettings(settings)
}

func (s *Settings) ValidateAPIKey(ctx context.Context) (KeyCheck, error) {
	settings, err := s.repository.LoadSettings()
	if err != nil {
		return KeyCheck{}, err
	}
	check := KeyCheck{Provider: settings.Provider}
	if settings.Provider == domain.ProviderLocal {
		check.Status = KeyLocal
		return check, nil
	}
	key := strings.TrimSpace(settings.APIKey)
	if settings.Provider == domain.ProviderAssemblyAI {
		key = strings.TrimSpace(settings.AssemblyAIKey)
	}
	if key == "" {
		check.Status = KeyMissing
		return check, nil
	}
	check = s.validator.Check(ctx, settings.Provider, key)
	check.Provider = settings.Provider
	return check, nil
}
