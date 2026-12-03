package sbi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
)

// BaseURL returns the configured base URL.
func (c *SBIClient) BaseURL() string { return c.baseURL }

// CloseIdleConnections closes pooled connections.
func (c *SBIClient) CloseIdleConnections() { c.client.CloseIdleConnections() }

// Request performs a JSON SBI request and decodes a successful response into
// out. Non-2xx responses are returned as a *sbaJSON.ProblemDetails.
func (c *SBIClient) Request(ctx context.Context, method, path string, query map[string]string, body, out interface{}) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("sbi: marshal request body: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("sbi: create request: %w", err)
	}
	if query != nil {
		q := req.URL.Query()
		for k, v := range query {
			q.Set(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}

	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("sbi: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return decodeProblem(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("sbi: decode response: %w", err)
	}
	return nil
}

// GetJSON performs a GET request and decodes the response.
func (c *SBIClient) GetJSON(ctx context.Context, path string, query map[string]string, out interface{}) error {
	return c.Request(ctx, http.MethodGet, path, query, nil, out)
}

// PostJSON performs a POST request and decodes the response.
func (c *SBIClient) PostJSON(ctx context.Context, path string, body, out interface{}) error {
	return c.Request(ctx, http.MethodPost, path, nil, body, out)
}

// PutJSON performs a PUT request and decodes the response.
func (c *SBIClient) PutJSON(ctx context.Context, path string, body, out interface{}) error {
	return c.Request(ctx, http.MethodPut, path, nil, body, out)
}

// PatchJSON performs a PATCH request and decodes the response.
func (c *SBIClient) PatchJSON(ctx context.Context, path string, body, out interface{}) error {
	return c.Request(ctx, http.MethodPatch, path, nil, body, out)
}

// DeleteJSON performs a DELETE request.
func (c *SBIClient) DeleteJSON(ctx context.Context, path string) error {
	return c.Request(ctx, http.MethodDelete, path, nil, nil, nil)
}

func decodeProblem(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var problem sbaJSON.ProblemDetails
	if err := json.Unmarshal(data, &problem); err != nil || problem.Status == 0 && problem.Cause == "" && problem.Detail == "" {
		return fmt.Errorf("sbi: HTTP %d %s: %s", resp.StatusCode, resp.Status, string(data))
	}
	if problem.Status == 0 {
		problem.Status = resp.StatusCode
	}
	return &problem
}

type cacheEntry struct {
	client    *SBIClient
	expiresAt time.Time
}

// ServiceResolver discovers NF service URLs through the NRF and caches the
// resulting SBI clients.
type ServiceResolver struct {
	base  *SBIClient
	nrf   NRFClient
	ttl   time.Duration
	mu    sync.RWMutex
	cache map[string]cacheEntry
	now   func() time.Time
}

// NewServiceResolver creates a resolver using the supplied NRF client.
func NewServiceResolver(base *SBIClient, nrf NRFClient, ttl time.Duration) *ServiceResolver {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &ServiceResolver{
		base:  base,
		nrf:   nrf,
		ttl:   ttl,
		cache: make(map[string]cacheEntry),
		now:   time.Now,
	}
}

func (r *ServiceResolver) key(nfType, serviceName string) string {
	return nfType + "|" + serviceName
}

// Resolve returns a cached or freshly discovered SBI client.
func (r *ServiceResolver) Resolve(ctx context.Context, nfType, serviceName string) (*SBIClient, error) {
	key := r.key(nfType, serviceName)
	r.mu.RLock()
	entry, ok := r.cache[key]
	r.mu.RUnlock()
	if ok && r.now().Before(entry.expiresAt) {
		return entry.client, nil
	}

	client, err := r.base.GetNFService(ctx, r.nrf, nfType, serviceName)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.cache[key] = cacheEntry{client: client, expiresAt: r.now().Add(r.ttl)}
	r.mu.Unlock()
	return client, nil
}

// Invalidate removes a cached service endpoint.
func (r *ServiceResolver) Invalidate(nfType, serviceName string) {
	r.mu.Lock()
	delete(r.cache, r.key(nfType, serviceName))
	r.mu.Unlock()
}

// InvalidateAll clears the discovery cache.
func (r *ServiceResolver) InvalidateAll() {
	r.mu.Lock()
	r.cache = make(map[string]cacheEntry)
	r.mu.Unlock()
}
