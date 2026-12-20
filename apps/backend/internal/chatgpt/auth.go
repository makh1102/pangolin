// Package chatgpt signs in with a ChatGPT subscription and runs LLM calls on it.
//
// It follows the "token sharing" flow T3 Code uses: an OAuth 2.0 + PKCE sign-in
// at auth.openai.com where this app registers dynamically as a third-party
// agent and asks for the chatgpt.tokens.use.direct scope on the public OpenAI
// API resource. The resulting token is used as a bearer token against
// https://api.openai.com/v1.
package chatgpt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultDiscoveryURL = "https://auth.openai.com/.well-known/openid-configuration"
	issuer              = "https://auth.openai.com"
	resource            = "https://api.openai.com/v1"
	requiredScope       = "chatgpt.tokens.use.direct"
	scope               = "openid profile email offline_access resource.invoke " + requiredScope
	// Before registration the authorize endpoint expects this placeholder; it
	// answers with the real client_id on the redirect.
	dynamicClientID = "dynamic_agent_client"
	agentName       = "Pangolin"
	loginTimeout    = 5 * time.Minute
)

var (
	ErrNotConnected = errors.New("not signed in with ChatGPT")
	ErrLoginBusy    = errors.New("could not start the sign-in callback server")
)

type Credentials struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ClientID     string    `json:"client_id"`
	Subject      string    `json:"subject"`
	Email        string    `json:"email"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type Store interface {
	LoadChatGPTAuth() (Credentials, bool, error)
	SaveChatGPTAuth(Credentials) error
	DeleteChatGPTAuth() error
	// ChatGPTHostID returns a stable random id for this installation.
	ChatGPTHostID() (string, error)
}

type Status struct {
	Connected bool   `json:"connected"`
	Email     string `json:"email,omitempty"`
	Plan      string `json:"plan,omitempty"`
	Pending   bool   `json:"pending"`
}

type endpoints struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
}

type Auth struct {
	store  Store
	client *http.Client

	discoveryURL string
	listenAddr   string

	mu      sync.Mutex
	pending *login
}

type login struct {
	server      *http.Server
	verifier    string
	state       string
	nonce       string
	redirectURI string
	tokenURL    string
	done        chan struct{}
}

func NewAuth(store Store, client *http.Client) *Auth {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &Auth{store: store, client: client, discoveryURL: defaultDiscoveryURL, listenAddr: "127.0.0.1:0"}
}

func (a *Auth) Status() (Status, error) {
	creds, ok, err := a.store.LoadChatGPTAuth()
	if err != nil {
		return Status{}, err
	}
	a.mu.Lock()
	pending := a.pending != nil
	a.mu.Unlock()
	return Status{Connected: ok, Email: creds.Email, Pending: pending}, nil
}

func (a *Auth) Connected() bool {
	_, ok, err := a.store.LoadChatGPTAuth()
	return err == nil && ok
}

func (a *Auth) Logout() error {
	a.cancelPending()
	return a.store.DeleteChatGPTAuth()
}

func (a *Auth) discover(ctx context.Context) (endpoints, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, a.discoveryURL, nil)
	if err != nil {
		return endpoints{}, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return endpoints{}, fmt.Errorf("could not reach ChatGPT sign-in: %w", err)
	}
	defer response.Body.Close()
	var found endpoints
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&found) != nil {
		return endpoints{}, errors.New("could not read the ChatGPT sign-in configuration")
	}
	if a.discoveryURL == defaultDiscoveryURL {
		valid := found.Issuer == issuer
		for _, endpoint := range []string{found.AuthorizationEndpoint, found.TokenEndpoint} {
			if u, err := url.Parse(endpoint); err != nil || u.Scheme+"://"+u.Host != issuer {
				valid = false
			}
		}
		if !valid {
			return endpoints{}, errors.New("ChatGPT sign-in configuration could not be verified")
		}
	}
	return found, nil
}

// StartLogin begins a browser sign-in and returns the URL to open. The sign-in
// completes in the background when the browser is redirected back.
func (a *Auth) StartLogin() (string, error) {
	a.cancelPending()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	found, err := a.discover(ctx)
	if err != nil {
		return "", err
	}
	hostID, err := a.store.ChatGPTHostID()
	if err != nil {
		return "", err
	}
	verifier, err := randomString(64)
	if err != nil {
		return "", err
	}
	state, err := randomString(32)
	if err != nil {
		return "", err
	}
	nonce, err := randomString(32)
	if err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp", a.listenAddr)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrLoginBusy, err)
	}
	pending := &login{
		verifier: verifier, state: state, nonce: nonce, tokenURL: found.TokenEndpoint, done: make(chan struct{}),
		redirectURI: fmt.Sprintf("http://127.0.0.1:%d/auth/callback", listener.Addr().(*net.TCPAddr).Port),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/callback", func(w http.ResponseWriter, r *http.Request) { a.callback(pending, w, r) })
	pending.server = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	a.mu.Lock()
	a.pending = pending
	a.mu.Unlock()
	go func() { _ = pending.server.Serve(listener) }()
	go func() {
		select {
		case <-pending.done:
		case <-time.After(loginTimeout):
			a.finish(pending)
		}
	}()

	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id":             {dynamicClientID},
		"agent_name_hint":       {agentName},
		"ext_agent_host_id":     {"urn:uuid:" + hostID},
		"response_type":         {"code"},
		"redirect_uri":          {pending.redirectURI},
		"scope":                 {scope},
		"resource":              {resource},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	return found.AuthorizationEndpoint + "?" + query.Encode(), nil
}

func (a *Auth) callback(pending *login, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	query := r.URL.Query()
	if query.Get("state") != pending.state {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, page("Sign-in failed", "The sign-in request did not match. Go back to Pangolin and try again."))
		return
	}
	if e := query.Get("error"); e != "" {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, page("Sign-in failed", html.EscapeString(e)))
		go a.finish(pending)
		return
	}
	clientID := query.Get("client_id")
	if clientID == "" || query.Get("code") == "" {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, page("Sign-in failed", "ChatGPT sign-in was incomplete. Go back to Pangolin and try again."))
		go a.finish(pending)
		return
	}
	creds, err := a.exchange(r.Context(), pending.tokenURL, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {query.Get("code")},
		"code_verifier": {pending.verifier}, "redirect_uri": {pending.redirectURI}, "resource": {resource},
	}, Credentials{ClientID: clientID}, pending.nonce)
	if err == nil {
		err = a.store.SaveChatGPTAuth(creds)
	}
	if err != nil {
		log.Printf("chatgpt sign-in failed error=%q", err.Error())
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, page("Sign-in failed", "Could not complete sign-in. Go back to Pangolin and try again."))
	} else {
		fmt.Fprint(w, page("Signed in", "You can close this tab and return to Pangolin."))
	}
	go a.finish(pending)
}

func (a *Auth) finish(pending *login) {
	a.mu.Lock()
	if a.pending == pending {
		a.pending = nil
	}
	a.mu.Unlock()
	select {
	case <-pending.done:
		return
	default:
		close(pending.done)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = pending.server.Shutdown(ctx)
}

func (a *Auth) cancelPending() {
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		a.finish(pending)
	}
}

// Token returns a valid access token, refreshing it when it is about to expire.
func (a *Auth) Token(ctx context.Context) (string, error) {
	creds, ok, err := a.store.LoadChatGPTAuth()
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotConnected
	}
	if time.Until(creds.ExpiresAt) > time.Minute {
		return creds.AccessToken, nil
	}
	found, err := a.discover(ctx)
	if err != nil {
		return "", err
	}
	refreshed, err := a.exchange(ctx, found.TokenEndpoint, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {creds.ClientID},
		"refresh_token": {creds.RefreshToken}, "resource": {resource},
	}, creds, "")
	if err != nil {
		return "", fmt.Errorf("could not renew the ChatGPT sign-in; sign in again: %w", err)
	}
	if err := a.store.SaveChatGPTAuth(refreshed); err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

// exchange calls the token endpoint; previous supplies fields the response may omit.
func (a *Auth) exchange(ctx context.Context, tokenURL string, form url.Values, previous Credentials, nonce string) (Credentials, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Credentials{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := a.client.Do(request)
	if err != nil {
		return Credentials{}, errors.New("ChatGPT sign-in is temporarily unavailable")
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Credentials{}, fmt.Errorf("token endpoint returned HTTP %d", response.StatusCode)
	}
	var tokens struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &tokens); err != nil || tokens.AccessToken == "" || tokens.ExpiresIn <= 0 {
		return Credentials{}, errors.New("token endpoint returned an unreadable response")
	}
	if !strings.EqualFold(tokens.TokenType, "bearer") || tokens.RefreshToken == "" {
		return Credentials{}, errors.New("token endpoint returned an invalid token")
	}
	if !contains(strings.Fields(tokens.Scope), requiredScope) {
		return Credentials{}, errors.New("ChatGPT did not allow Pangolin to use this subscription; sharing was declined")
	}
	creds := previous
	creds.AccessToken, creds.RefreshToken = tokens.AccessToken, tokens.RefreshToken
	creds.ExpiresAt = time.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second)
	// The ID token arrives straight from OpenAI over TLS, so its claims are
	// checked (issuer, audience, nonce) but its signature is not.
	if tokens.IDToken != "" {
		claims := jwtClaims(tokens.IDToken)
		if claims == nil {
			return Credentials{}, errors.New("ChatGPT returned an unreadable identity")
		}
		if nonce != "" {
			if claims["nonce"] != nonce || claims["iss"] != issuer || !audienceHas(claims["aud"], creds.ClientID) {
				return Credentials{}, errors.New("ChatGPT returned a mismatched identity")
			}
		}
		if sub, _ := claims["sub"].(string); sub != "" {
			creds.Subject = sub
		}
		if email, _ := claims["email"].(string); email != "" {
			creds.Email = email
		}
	} else if nonce != "" {
		return Credentials{}, errors.New("ChatGPT did not return an identity")
	}
	return creds, nil
}

func audienceHas(aud any, clientID string) bool {
	switch v := aud.(type) {
	case string:
		return v == clientID
	case []any:
		for _, item := range v {
			if s, _ := item.(string); s == clientID {
				return true
			}
		}
	}
	return false
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	if json.Unmarshal(payload, &claims) != nil {
		return nil
	}
	return claims
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func page(title, message string) string {
	return fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>%s</title><body style="font:16px system-ui;max-width:28rem;margin:4rem auto;padding:0 1rem"><h1>%s</h1><p>%s</p>`, title, title, message)
}
