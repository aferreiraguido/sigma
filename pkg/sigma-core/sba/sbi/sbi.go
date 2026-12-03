package sbi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/sba/http2"
	"github.com/org/sigma/pkg/sigma-core/sba/oauth2"
	"github.com/rs/zerolog/log"
)

// SBIClient handles Service Based Interface calls
type SBIClient struct {
	client      *http.Client
	baseURL     string
	httpClient  *http2.ClientConfig
	token       string
	tokenExpiry time.Time
	mu          sync.RWMutex
}

// SBIConfig holds SBI client configuration
type SBIConfig struct {
	BaseURL      string
	TLSConfig    *tls.Config
	OAuth2Config *oauth2.ClientCredentialsConfig
	HTTP2Config  *http2.ClientConfig
}

// DefaultSBIConfig returns default SBI configuration
func DefaultSBIConfig() *SBIConfig {
	return &SBIConfig{
		HTTP2Config: http2.DefaultClientConfig(),
	}
}

// NewSBIClient creates a new SBI client
func NewSBIClient(config *SBIConfig) (*SBIClient, error) {
	if config == nil {
		config = DefaultSBIConfig()
	}

	httpCfg := config.HTTP2Config
	if httpCfg == nil {
		httpCfg = http2.DefaultClientConfig()
	}
	if config.TLSConfig != nil {
		httpCfg.TLSConfig = config.TLSConfig
	}
	if config.OAuth2Config != nil {
		httpCfg.OAuth2Config = config.OAuth2Config
	}

	httpClient := http2.NewClient(httpCfg)

	return &SBIClient{
		client:     httpClient,
		baseURL:    strings.TrimSuffix(config.BaseURL, "/"),
		httpClient: httpCfg,
	}, nil
}

// Do executes an HTTP request with proper headers and authentication
func (c *SBIClient) Do(req *http.Request) (*http.Response, error) {
	// Add default headers
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	// Add auth if configured
	if err := c.addAuthHeader(req); err != nil {
		return nil, fmt.Errorf("add auth: %w", err)
	}

	return c.client.Do(req)
}

// Get performs a GET request
func (c *SBIClient) Get(ctx context.Context, path string, query map[string]string) (*http.Response, error) {
	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	if query != nil {
		q := req.URL.Query()
		for k, v := range query {
			q.Add(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}

	return c.Do(req)
}

// Post performs a POST request with JSON body
func (c *SBIClient) Post(ctx context.Context, path string, body interface{}) (*http.Response, error) {
	url := c.baseURL + path

	var reqBody string
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		reqBody = string(data)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	return c.Do(req)
}

// Put performs a PUT request with JSON body
func (c *SBIClient) Put(ctx context.Context, path string, body interface{}) (*http.Response, error) {
	url := c.baseURL + path

	var reqBody string
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		reqBody = string(data)
	}

	req, err := http.NewRequestWithContext(ctx, "PUT", url, strings.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	return c.Do(req)
}

// Patch performs a PATCH request with JSON body
func (c *SBIClient) Patch(ctx context.Context, path string, body interface{}) (*http.Response, error) {
	url := c.baseURL + path

	var reqBody string
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		reqBody = string(data)
	}

	req, err := http.NewRequestWithContext(ctx, "PATCH", url, strings.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	return c.Do(req)
}

// Delete performs a DELETE request
func (c *SBIClient) Delete(ctx context.Context, path string) (*http.Response, error) {
	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, "DELETE", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	return c.Do(req)
}

// addAuthHeader adds OAuth2 bearer token to request
func (c *SBIClient) addAuthHeader(req *http.Request) error {
	if c.httpClient == nil || c.httpClient.OAuth2Config == nil {
		return nil
	}

	token, err := c.getValidToken()
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+token)
	return nil
}

// getValidToken returns a valid access token
func (c *SBIClient) getValidToken() (string, error) {
	c.mu.RLock()
	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		token := c.token
		c.mu.RUnlock()
		return token, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		return c.token, nil
	}

	return c.fetchNewToken()
}

// fetchNewToken fetches a new OAuth2 access token
func (c *SBIClient) fetchNewToken() (string, error) {
	config := c.httpClient.OAuth2Config
	if config == nil {
		return "", fmt.Errorf("no OAuth2 config")
	}

	scopeStr := ""
	if len(config.Scopes) > 0 {
		scopeStr = "&scope=" + strings.Join(config.Scopes, " ")
	}
	data := strings.NewReader(fmt.Sprintf(
		"grant_type=client_credentials&client_id=%s&client_secret=%s%s",
		config.ClientID, config.ClientSecret, scopeStr,
	))

	req, err := http.NewRequest("POST", config.TokenURL, data)
	if err != nil {
		return "", fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("token request failed: %d %s", resp.StatusCode, resp.Status)
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
		Scope       string `json:"scope,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("decode token response: %w", err)
	}

	c.token = tokenResp.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)

	log.Debug().Msg("OAuth2 token refreshed")
	return c.token, nil
}

// GetNFService discovers and returns an SBI client for a specific NF service via NRF
func (c *SBIClient) GetNFService(ctx context.Context, nrfClient NRFClient, nfType, serviceName string) (*SBIClient, error) {
	url, err := nrfClient.GetNFServiceURL(ctx, nfType, serviceName)
	if err != nil {
		return nil, err
	}

	return NewSBIClient(&SBIConfig{
		BaseURL:      url,
		TLSConfig:    c.httpClient.TLSConfig,
		OAuth2Config: c.httpClient.OAuth2Config,
		HTTP2Config:  c.httpClient,
	})
}

// NRFClient is a reference to the NRF client for service discovery
type NRFClient interface {
	GetNFServiceURL(ctx context.Context, nfType, serviceName string) (string, error)
}
