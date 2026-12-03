package oauth2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// ClientCredentialsConfig holds OAuth2 client credentials configuration
type ClientCredentialsConfig struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
	HTTPClient   *http.Client
}

// TokenManager manages OAuth2 access tokens with automatic refresh
type TokenManager struct {
	config      *ClientCredentialsConfig
	token       *oauth2.Token
	mu          sync.RWMutex
	refreshing  bool
	refreshChan chan struct{}
}

// NewTokenManager creates a new token manager
func NewTokenManager(config *ClientCredentialsConfig) *TokenManager {
	if config.HTTPClient == nil {
		config.HTTPClient = http.DefaultClient
	}

	return &TokenManager{
		config:      config,
		refreshChan: make(chan struct{}, 1),
	}
}

// GetToken returns a valid access token, fetching/refreshing if needed
func (tm *TokenManager) GetToken(ctx context.Context) (string, error) {
	tm.mu.RLock()
	if tm.token != nil && tm.token.Valid() && tm.token.Expiry.After(time.Now().Add(30*time.Second)) {
		token := tm.token.AccessToken
		tm.mu.RUnlock()
		return token, nil
	}
	tm.mu.RUnlock()

	// Need to refresh
	return tm.refreshToken(ctx)
}

// refreshToken fetches a new access token
func (tm *TokenManager) refreshToken(ctx context.Context) (string, error) {
	tm.mu.Lock()

	// Check if another goroutine is already refreshing
	if tm.refreshing {
		// Wait for the other goroutine to finish
		ch := tm.refreshChan
		tm.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return "", ctx.Err()
		}

		// Check if token is now valid
		tm.mu.RLock()
		if tm.token != nil && tm.token.Valid() {
			token := tm.token.AccessToken
			tm.mu.RUnlock()
			return token, nil
		}
		tm.mu.RUnlock()

		// Retry refresh
		return tm.refreshToken(ctx)
	}

	tm.refreshing = true
	tm.mu.Unlock()

	// Do the actual token fetch
	defer func() {
		tm.mu.Lock()
		tm.refreshing = false
		select {
		case tm.refreshChan <- struct{}{}:
		default:
		}
		tm.mu.Unlock()
	}()

	oauth2Config := &clientcredentials.Config{
		ClientID:     tm.config.ClientID,
		ClientSecret: tm.config.ClientSecret,
		TokenURL:     tm.config.TokenURL,
		Scopes:       tm.config.Scopes,
	}

	token, err := oauth2Config.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch token: %w", err)
	}

	tm.mu.Lock()
	tm.token = token
	tm.mu.Unlock()

	log.Debug().
		Time("expiry", token.Expiry).
		Msg("OAuth2 token refreshed")

	return token.AccessToken, nil
}

// GetTokenInfo returns current token info
func (tm *TokenManager) GetTokenInfo() *TokenInfo {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	if tm.token == nil {
		return nil
	}

	return &TokenInfo{
		AccessToken: tm.token.AccessToken[:min(20, len(tm.token.AccessToken))] + "...",
		TokenType:   tm.token.TokenType,
		Expiry:      tm.token.Expiry,
		Valid:       tm.token.Valid(),
		Scopes:      tm.config.Scopes,
	}
}

// TokenInfo represents token information (without exposing full token)
type TokenInfo struct {
	AccessToken string
	TokenType   string
	Expiry      time.Time
	Valid       bool
	Scopes      []string
}

// ForceRefresh forces a token refresh
func (tm *TokenManager) ForceRefresh(ctx context.Context) (string, error) {
	tm.mu.Lock()
	tm.token = nil // Invalidate current token
	tm.mu.Unlock()
	return tm.GetToken(ctx)
}

// AutoRefresh starts automatic token refresh in background
func (tm *TokenManager) AutoRefresh(ctx context.Context, refreshInterval time.Duration) {
	if refreshInterval == 0 {
		refreshInterval = 5 * time.Minute
	}

	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tm.mu.RLock()
			needsRefresh := tm.token == nil || !tm.token.Valid() || tm.token.Expiry.Before(time.Now().Add(refreshInterval))
			tm.mu.RUnlock()

			if needsRefresh {
				if _, err := tm.GetToken(ctx); err != nil {
					log.Error().Err(err).Msg("Auto token refresh failed")
				}
			}
		}
	}
}

// AddAuthHeader adds Authorization header to request
func (tm *TokenManager) AddAuthHeader(req *http.Request) error {
	token, err := tm.GetToken(req.Context())
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return nil
}

// NewHTTPClient creates an HTTP client that automatically adds auth headers
func (tm *TokenManager) NewHTTPClient(baseClient *http.Client) *http.Client {
	if baseClient == nil {
		baseClient = http.DefaultClient
	}

	return &http.Client{
		Transport: &authTransport{
			base:     baseClient.Transport,
			tokenMgr: tm,
		},
		Timeout:       baseClient.Timeout,
		CheckRedirect: baseClient.CheckRedirect,
		Jar:           baseClient.Jar,
	}
}

// authTransport adds auth headers to requests
type authTransport struct {
	base     http.RoundTripper
	tokenMgr *TokenManager
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone request to avoid modifying original
	req2 := req.Clone(req.Context())

	if err := t.tokenMgr.AddAuthHeader(req2); err != nil {
		return nil, err
	}

	transport := t.base
	if transport == nil {
		transport = http.DefaultTransport
	}

	return transport.RoundTrip(req2)
}

// min returns the minimum of two ints
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TokenResponse represents OAuth2 token response
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// ParseTokenResponse parses OAuth2 token response
func ParseTokenResponse(body []byte) (*TokenResponse, error) {
	var resp TokenResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse token response: %w", err)
	}
	return &resp, nil
}

// TokenToOAuth2Token converts TokenResponse to oauth2.Token
func TokenToOAuth2Token(resp *TokenResponse) *oauth2.Token {
	return &oauth2.Token{
		AccessToken:  resp.AccessToken,
		TokenType:    resp.TokenType,
		RefreshToken: resp.RefreshToken,
		Expiry:       time.Now().Add(time.Duration(resp.ExpiresIn) * time.Second),
	}
}

// OAuth2TokenToResponse converts oauth2.Token to TokenResponse
func OAuth2TokenToResponse(token *oauth2.Token) *TokenResponse {
	return &TokenResponse{
		AccessToken:  token.AccessToken,
		TokenType:    token.TokenType,
		RefreshToken: token.RefreshToken,
		ExpiresIn:    int(time.Until(token.Expiry).Seconds()),
	}
}
