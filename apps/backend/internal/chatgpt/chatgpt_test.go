package chatgpt

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pangolin/internal/application"
)

type memStore struct {
	creds Credentials
	ok    bool
}

func (m *memStore) LoadChatGPTAuth() (Credentials, bool, error) { return m.creds, m.ok, nil }
func (m *memStore) SaveChatGPTAuth(c Credentials) error         { m.creds, m.ok = c, true; return nil }
func (m *memStore) DeleteChatGPTAuth() error                    { m.creds, m.ok = Credentials{}, false; return nil }
func (m *memStore) ChatGPTHostID() (string, error)              { return "host-1", nil }

func jwt(claims map[string]any) string {
	raw, _ := json.Marshal(claims)
	return "h." + base64.RawURLEncoding.EncodeToString(raw) + ".s"
}

// authServer fakes discovery and the token endpoint.
func authServer(t *testing.T, onToken func(url.Values) map[string]any) *httptest.Server {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]string{"issuer": issuer, "authorization_endpoint": server.URL + "/authorize", "token_endpoint": server.URL + "/token"})
		case "/token":
			_ = r.ParseForm()
			json.NewEncoder(w).Encode(onToken(r.PostForm))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func newAuth(store Store, server *httptest.Server) *Auth {
	auth := NewAuth(store, nil)
	auth.discoveryURL = server.URL + "/.well-known/openid-configuration"
	return auth
}

func TestLoginFlowStoresCredentials(t *testing.T) {
	var form url.Values
	var nonce string
	server := authServer(t, func(f url.Values) map[string]any {
		form = f
		return map[string]any{
			"access_token": "at", "refresh_token": "rt", "token_type": "Bearer", "expires_in": 3600,
			"scope":    "openid " + requiredScope,
			"id_token": jwt(map[string]any{"sub": "user-1", "email": "me@example.com", "iss": issuer, "aud": []string{"oaiapp_1"}, "nonce": nonce}),
		}
	})
	store := &memStore{}
	auth := newAuth(store, server)

	loginURL, err := auth.StartLogin()
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(loginURL)
	q := parsed.Query()
	nonce = q.Get("nonce")
	if q.Get("client_id") != dynamicClientID || q.Get("agent_name_hint") != agentName || q.Get("ext_agent_host_id") != "urn:uuid:host-1" ||
		q.Get("resource") != resource || q.Get("scope") != scope || q.Get("code_challenge_method") != "S256" ||
		!strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		t.Fatalf("login URL = %s", loginURL)
	}
	redirect := q.Get("redirect_uri")
	if status, _ := auth.Status(); !status.Pending || status.Connected {
		t.Fatalf("status = %#v", status)
	}
	if bad, _ := http.Get(redirect + "?code=x&client_id=oaiapp_1&state=wrong"); bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("state mismatch status = %d", bad.StatusCode)
	}
	good, err := http.Get(redirect + "?code=abc&client_id=oaiapp_1&state=" + url.QueryEscape(q.Get("state")))
	if err != nil || good.StatusCode != 200 {
		t.Fatalf("callback err=%v resp=%v", err, good)
	}
	if form.Get("code") != "abc" || form.Get("client_id") != "oaiapp_1" || form.Get("resource") != resource ||
		form.Get("code_verifier") == "" || form.Get("redirect_uri") != redirect || form.Get("grant_type") != "authorization_code" {
		t.Fatalf("token form = %v", form)
	}
	if status, _ := auth.Status(); !status.Connected || status.Email != "me@example.com" {
		t.Fatalf("status = %#v", status)
	}
	if store.creds.ClientID != "oaiapp_1" || store.creds.Subject != "user-1" || store.creds.RefreshToken != "rt" {
		t.Fatalf("creds = %#v", store.creds)
	}
	if err := auth.Logout(); err != nil || auth.Connected() {
		t.Fatalf("logout err=%v connected=%v", err, auth.Connected())
	}
}

func TestLoginRejectsDeclinedSharing(t *testing.T) {
	var nonce string
	server := authServer(t, func(url.Values) map[string]any {
		return map[string]any{
			"access_token": "at", "refresh_token": "rt", "token_type": "Bearer", "expires_in": 3600, "scope": "openid",
			"id_token": jwt(map[string]any{"iss": issuer, "aud": "oaiapp_1", "nonce": nonce}),
		}
	})
	store := &memStore{}
	auth := newAuth(store, server)
	loginURL, _ := auth.StartLogin()
	parsed, _ := url.Parse(loginURL)
	q := parsed.Query()
	nonce = q.Get("nonce")
	resp, _ := http.Get(q.Get("redirect_uri") + "?code=abc&client_id=oaiapp_1&state=" + url.QueryEscape(q.Get("state")))
	if resp.StatusCode != http.StatusBadGateway || store.ok {
		t.Fatalf("status=%d stored=%v", resp.StatusCode, store.ok)
	}
}

func TestTokenRefreshesWhenExpired(t *testing.T) {
	var form url.Values
	server := authServer(t, func(f url.Values) map[string]any {
		form = f
		return map[string]any{"access_token": "new-at", "refresh_token": "new-rt", "token_type": "bearer", "expires_in": 3600, "scope": requiredScope}
	})
	store := &memStore{ok: true, creds: Credentials{AccessToken: "old", RefreshToken: "rt", ClientID: "oaiapp_1", Email: "me@example.com", ExpiresAt: time.Now().Add(-time.Hour)}}
	token, err := newAuth(store, server).Token(context.Background())
	if err != nil || token != "new-at" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if form.Get("grant_type") != "refresh_token" || form.Get("client_id") != "oaiapp_1" || form.Get("refresh_token") != "rt" || form.Get("resource") != resource {
		t.Fatalf("form = %v", form)
	}
	if store.creds.RefreshToken != "new-rt" || store.creds.Email != "me@example.com" {
		t.Fatalf("creds = %#v", store.creds)
	}
	if _, err := NewAuth(&memStore{}, nil).Token(context.Background()); err != ErrNotConnected {
		t.Fatalf("err = %v", err)
	}
}

func signedIn() *Auth {
	return NewAuth(&memStore{ok: true, creds: Credentials{AccessToken: "at", RefreshToken: "rt", ClientID: "c", ExpiresAt: time.Now().Add(time.Hour)}}, nil)
}

func TestChatCallsResponsesAPIWithBearerToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		var sent map[string]any
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &sent)
		input, _ := sent["input"].([]any)
		if sent["instructions"] != "be brief" || sent["store"] != false || sent["max_output_tokens"] != float64(20) || len(input) != 2 || sent["temperature"] != nil {
			t.Errorf("body = %s", raw)
		}
		io.WriteString(w, `{"model":"gpt-6-luna","status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"Hel"},{"type":"output_text","text":"lo"}]}],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3}}`)
	}))
	defer server.Close()
	temperature := 0.5
	client := NewClient(signedIn(), nil)
	client.endpoint = server.URL
	result, err := client.Chat(context.Background(), application.ChatRequest{Model: "gpt-6-luna", MaxTokens: 20, Temperature: &temperature, Messages: []application.ChatMessage{
		{Role: "system", Content: "be brief"}, {Role: "user", Content: "hi"}, {Role: "assistant", Content: "yo"},
	}})
	if err != nil || result.Content != "Hello" || result.Usage.TotalTokens != 3 || result.Model != "gpt-6-luna" || result.FinishReason != "stop" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestChatMapsAPIErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"message":"model not available"}}`)
	}))
	defer server.Close()
	client := NewClient(signedIn(), nil)
	client.endpoint = server.URL
	_, err := client.Chat(context.Background(), application.ChatRequest{Model: "gpt-6-luna", Messages: []application.ChatMessage{{Role: "user", Content: "hi"}}})
	llmErr, ok := err.(*application.LLMError)
	if !ok || llmErr.Status != 403 || llmErr.Message != "model not available" {
		t.Fatalf("err = %#v", err)
	}
}

func TestStreamParsesResponsesEventsAndFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fail") == "1" {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"slow down"}}`)
			return
		}
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"Hi\"}\n\ndata: malformed\n\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-6-luna\",\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"total_tokens\":5}}}\n\n")
	}))
	defer server.Close()
	client := NewClient(signedIn(), nil)
	client.endpoint = server.URL
	var got []string
	result, err := client.Stream(context.Background(), application.ChatRequest{Model: "gpt-6-luna"}, func(s string) { got = append(got, s) })
	if err != nil || strings.Join(got, "") != "Hi" || result.Content != "Hi" || result.Usage.TotalTokens != 5 {
		t.Fatalf("result=%#v deltas=%v err=%v", result, got, err)
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = client.Stream(context.Background(), application.ChatRequest{}, func(string) {})
	var le *application.LLMError
	if !errors.As(err, &le) || le.Status != 429 {
		t.Fatalf("err=%#v", err)
	}
}
