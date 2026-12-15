package transcription

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"clearword/internal/application"
	"clearword/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestAPIKeyValidatorUsesProviderAuthorization(t *testing.T) {
	tests := []struct {
		name              string
		provider          string
		wantURL           string
		wantAuthorization string
		status            int
		wantCheck         application.KeyCheckStatus
	}{
		{
			name: "openai bearer key", provider: domain.ProviderOpenAI,
			wantURL: openAIModelsURL, wantAuthorization: "Bearer secret", status: http.StatusUnauthorized,
			wantCheck: application.KeyUnauthorized,
		},
		{
			name: "assembly key", provider: domain.ProviderAssemblyAI,
			wantURL: assemblyAPI + "?limit=1", wantAuthorization: "secret", status: http.StatusOK,
			wantCheck: application.KeyAccepted,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != test.wantURL {
					t.Errorf("request URL = %q, want %q", request.URL, test.wantURL)
				}
				if got := request.Header.Get("Authorization"); got != test.wantAuthorization {
					t.Errorf("Authorization = %q, want %q", got, test.wantAuthorization)
				}
				return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
			})}
			check := NewAPIKeyValidator(client).Check(context.Background(), test.provider, "secret")
			if check.Status != test.wantCheck || check.HTTPStatus != test.status {
				t.Fatalf("Check() = %#v", check)
			}
		})
	}
}

func TestAPIKeyValidatorReportsUnavailableProvider(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})}
	check := NewAPIKeyValidator(client).Check(context.Background(), domain.ProviderOpenAI, "secret")
	if check.Status != application.KeyUnavailable {
		t.Fatalf("Check().Status = %v, want KeyUnavailable", check.Status)
	}
}
