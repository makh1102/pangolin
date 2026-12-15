package transcription

import (
	"context"
	"io"
	"log"
	"net/http"
	"time"

	"clearword/internal/application"
	"clearword/internal/domain"
)

const openAIModelsURL = "https://api.openai.com/v1/models"

type APIKeyValidator struct {
	client *http.Client
}

func NewAPIKeyValidator(client *http.Client) *APIKeyValidator {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &APIKeyValidator{client: client}
}

func (v *APIKeyValidator) Check(ctx context.Context, provider, key string) application.KeyCheck {
	endpoint, providerName := openAIModelsURL, "OpenAI"
	if provider == domain.ProviderAssemblyAI {
		endpoint, providerName = assemblyAPI+"?limit=1", "AssemblyAI"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return application.KeyCheck{Provider: provider, Status: application.KeyUnavailable}
	}
	if provider == domain.ProviderAssemblyAI {
		request.Header.Set("Authorization", key)
	} else {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	started := time.Now()
	response, err := v.client.Do(request)
	if err != nil {
		log.Printf("%s API key validation failed elapsed=%s error=%q", providerName, time.Since(started).Round(time.Millisecond), err.Error())
		return application.KeyCheck{Provider: provider, Status: application.KeyUnavailable}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	log.Printf("%s API key validation response status=%d elapsed=%s", providerName, response.StatusCode, time.Since(started).Round(time.Millisecond))
	check := application.KeyCheck{Provider: provider, HTTPStatus: response.StatusCode}
	switch response.StatusCode {
	case http.StatusOK:
		check.Status = application.KeyAccepted
	case http.StatusUnauthorized:
		check.Status = application.KeyUnauthorized
	case http.StatusForbidden:
		check.Status = application.KeyForbidden
	case http.StatusTooManyRequests:
		check.Status = application.KeyRateLimited
	default:
		check.Status = application.KeyUnexpected
	}
	return check
}
