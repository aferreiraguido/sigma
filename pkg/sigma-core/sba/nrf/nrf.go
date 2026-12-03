package nrf

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/sba/http2"
	"github.com/rs/zerolog/log"
)

// NRFClient handles NRF service discovery and registration
type NRFClient struct {
	client      *http.Client
	baseURL     string
	nfProfile   *NFProfile
	httpClient  *http2.ClientConfig
	token       string
	tokenExpiry time.Time
	mu          sync.RWMutex
}

// NFProfile represents a Network Function profile (TS 29.510)
type NFProfile struct {
	NFInstanceID   string            `json:"nfInstanceId"`
	NFType         string            `json:"nfType"`
	NFStatus       string            `json:"nfStatus"`
	FQDN           string            `json:"fqdn,omitempty"`
	IPv4Addresses  []string          `json:"ipv4Addresses,omitempty"`
	IPv6Addresses  []string          `json:"ipv6Addresses,omitempty"`
	Capacity       int               `json:"capacity,omitempty"`
	HeartbeatTimer int               `json:"heartbeatTimer,omitempty"`
	SNssais        []SNssai          `json:"snssais,omitempty"`
	NFServiceList  []NFService       `json:"nfServiceList,omitempty"`
	CustomData     map[string]string `json:"customData,omitempty"`
}

// SNssai represents a Single Network Slice Selection Assistance Information
type SNssai struct {
	SST int    `json:"sst"`
	SD  string `json:"sd,omitempty"`
}

// NFService represents an NF Service (TS 29.510)
type NFService struct {
	ServiceInstanceID                string                     `json:"serviceInstanceId"`
	ServiceName                      string                     `json:"serviceName"`
	Versions                         []NFServiceVersion         `json:"versions"`
	Scheme                           string                     `json:"scheme"` // http/https
	NFServiceStatus                  string                     `json:"nfServiceStatus"`
	FQDN                             string                     `json:"fqdn,omitempty"`
	IPEndPoints                      []IPEndPoint               `json:"ipEndPoints,omitempty"`
	APIPrefix                        string                     `json:"apiPrefix,omitempty"`
	DefaultNotificationSubscriptions []NotificationSubscription `json:"defaultNotificationSubscriptions,omitempty"`
}

// NFServiceVersion represents an NF Service version
type NFServiceVersion struct {
	APIVersionInURI string `json:"apiVersionInUri"`
	APIFullVersion  string `json:"apiFullVersion"`
}

// IPEndPoint represents an IP end point
type IPEndPoint struct {
	IPv4Address string `json:"ipv4Address,omitempty"`
	IPv6Address string `json:"ipv6Address,omitempty"`
	Port        int    `json:"port,omitempty"`
}

// NotificationSubscription represents a notification subscription
type NotificationSubscription struct {
	NotificationType   string   `json:"notificationType"`
	CallbackURI        string   `json:"callbackUri"`
	NotificationEvents []string `json:"notificationEvents,omitempty"`
}

// NRFConfig holds NRF client configuration
type NRFConfig struct {
	NRFURL       string
	NFProfile    *NFProfile
	TLSConfig    *tls.Config
	OAuth2Config *OAuth2Config
	HTTP2Config  *http2.ClientConfig
}

// OAuth2Config holds OAuth2 client credentials configuration
type OAuth2Config struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scope        string
}

// DefaultNRFConfig returns default NRF configuration
func DefaultNRFConfig() *NRFConfig {
	return &NRFConfig{
		HTTP2Config: http2.DefaultClientConfig(),
	}
}

// NewNRFClient creates a new NRF client
func NewNRFClient(config *NRFConfig) (*NRFClient, error) {
	if config == nil {
		config = DefaultNRFConfig()
	}

	httpClient := http2.NewClient(config.HTTP2Config)

	client := &NRFClient{
		client:     httpClient,
		baseURL:    strings.TrimSuffix(config.NRFURL, "/"),
		nfProfile:  config.NFProfile,
		httpClient: config.HTTP2Config,
	}

	return client, nil
}

// RegisterNF registers the NF with NRF (Nnrf_NFManagement)
func (c *NRFClient) RegisterNF(ctx context.Context, profile *NFProfile) error {
	if profile == nil {
		profile = c.nfProfile
	}
	if profile == nil {
		return fmt.Errorf("no NF profile provided")
	}

	url := c.baseURL + "/nnrf-nfm/v1/nf-instances/" + profile.NFInstanceID

	reqBody, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("marshal profile: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "PUT", url, strings.NewReader(string(reqBody)))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	if err := c.addAuthHeader(req); err != nil {
		return fmt.Errorf("add auth: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("registration failed: %d %s", resp.StatusCode, resp.Status)
	}

	log.Info().
		Str("nf_instance_id", profile.NFInstanceID).
		Str("nf_type", profile.NFType).
		Msg("NF registered with NRF")

	return nil
}

// DeregisterNF deregisters the NF from NRF
func (c *NRFClient) DeregisterNF(ctx context.Context, nfInstanceID string) error {
	url := c.baseURL + "/nnrf-nfm/v1/nf-instances/" + nfInstanceID

	req, err := http.NewRequestWithContext(ctx, "DELETE", url, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	if err := c.addAuthHeader(req); err != nil {
		return fmt.Errorf("add auth: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode != 404 {
		return fmt.Errorf("deregistration failed: %d %s", resp.StatusCode, resp.Status)
	}

	log.Info().Str("nf_instance_id", nfInstanceID).Msg("NF deregistered from NRF")
	return nil
}

// DiscoverNF discovers NF instances (Nnrf_NFDiscovery)
func (c *NRFClient) DiscoverNF(ctx context.Context, targetNFType, requestNFType string, params map[string]string) ([]*NFProfile, error) {
	url := c.baseURL + "/nnrf-disc/v1/nf-instances"

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	q := req.URL.Query()
	if targetNFType != "" {
		q.Add("target-nf-type", targetNFType)
	}
	if requestNFType != "" {
		q.Add("request-nf-type", requestNFType)
	}
	for k, v := range params {
		q.Add(k, v)
	}
	req.URL.RawQuery = q.Encode()

	req.Header.Set("Accept", "application/json")

	if err := c.addAuthHeader(req); err != nil {
		return nil, fmt.Errorf("add auth: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("discovery failed: %d %s", resp.StatusCode, resp.Status)
	}

	var result NFDiscoveryResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	log.Info().
		Int("count", len(result.NFInstances)).
		Str("target_nf_type", targetNFType).
		Msg("NF discovery completed")

	return result.NFInstances, nil
}

// NFDiscoveryResponse represents the discovery response
type NFDiscoveryResponse struct {
	NFInstances []*NFProfile `json:"nfInstances"`
	SearchID    string       `json:"searchId,omitempty"`
}

// SubscribeNotifications subscribes to NRF notifications
func (c *NRFClient) SubscribeNotifications(ctx context.Context, subscription *Subscription) error {
	url := c.baseURL + "/nnrf-nfm/v1/subscriptions"

	reqBody, err := json.Marshal(subscription)
	if err != nil {
		return fmt.Errorf("marshal subscription: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(string(reqBody)))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	if err := c.addAuthHeader(req); err != nil {
		return fmt.Errorf("add auth: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("subscription failed: %d %s", resp.StatusCode, resp.Status)
	}

	var subResp SubscriptionResponse
	if err := json.NewDecoder(resp.Body).Decode(&subResp); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}

	log.Info().Str("subscription_id", subResp.SubscriptionID).Msg("NF subscription created")
	return nil
}

// Subscription represents an NRF subscription
type Subscription struct {
	SubscriptionID  string            `json:"subscriptionId,omitempty"`
	NFType          string            `json:"nfType,omitempty"`
	NFStatus        []string          `json:"nfStatus,omitempty"`
	ServiceNames    []string          `json:"serviceNames,omitempty"`
	NotificationURI string            `json:"notificationUri"`
	ReqNotifEvents  []string          `json:"reqNotifEvents,omitempty"`
	PlmnID          *PlmnID           `json:"plmnId,omitempty"`
	NfInstanceID    string            `json:"nfInstanceId,omitempty"`
	SNssais         []SNssai          `json:"snssais,omitempty"`
	NsiList         []string          `json:"nsiList,omitempty"`
	CustomData      map[string]string `json:"customData,omitempty"`
}

// SubscriptionResponse represents subscription response
type SubscriptionResponse struct {
	SubscriptionID string `json:"subscriptionId"`
}

// PlmnID represents PLMN identity
type PlmnID struct {
	MCC string `json:"mcc"`
	MNC string `json:"mnc"`
}

// GetNFServiceURL discovers and returns the URL for a specific NF service
func (c *NRFClient) GetNFServiceURL(ctx context.Context, nfType, serviceName string) (string, error) {
	instances, err := c.DiscoverNF(ctx, nfType, "", map[string]string{
		"service-names": serviceName,
	})
	if err != nil {
		return "", err
	}

	for _, instance := range instances {
		for _, svc := range instance.NFServiceList {
			if svc.ServiceName == serviceName && svc.NFServiceStatus == "REGISTERED" {
				if len(svc.IPEndPoints) > 0 {
					ep := svc.IPEndPoints[0]
					scheme := svc.Scheme
					if scheme == "" {
						scheme = "https"
					}
					host := ep.IPv4Address
					if host == "" {
						host = ep.IPv6Address
					}
					if host == "" {
						host = instance.FQDN
					}
					if host == "" {
						continue
					}
					prefix := svc.APIPrefix
					if prefix == "" {
						prefix = "/" + serviceName
					}
					return fmt.Sprintf("%s://%s:%d%s", scheme, host, ep.Port, prefix), nil
				}
				if instance.FQDN != "" {
					scheme := svc.Scheme
					if scheme == "" {
						scheme = "https"
					}
					prefix := svc.APIPrefix
					if prefix == "" {
						prefix = "/" + serviceName
					}
					return fmt.Sprintf("%s://%s%s", scheme, instance.FQDN, prefix), nil
				}
			}
		}
	}

	return "", fmt.Errorf("no available service %s for NF type %s", serviceName, nfType)
}

// addAuthHeader adds OAuth2 bearer token to request
func (c *NRFClient) addAuthHeader(req *http.Request) error {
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

// getValidToken returns a valid access token, fetching new one if needed
func (c *NRFClient) getValidToken() (string, error) {
	c.mu.RLock()
	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		token := c.token
		c.mu.RUnlock()
		return token, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	// Double-check after acquiring lock
	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		return c.token, nil
	}

	return c.fetchNewToken()
}

// fetchNewToken fetches a new OAuth2 access token
func (c *NRFClient) fetchNewToken() (string, error) {
	config := c.httpClient.OAuth2Config
	if config == nil {
		return "", fmt.Errorf("no OAuth2 config")
	}

	data := url.Values{}
	data.Set("grant_type", "client_credentials")
	data.Set("client_id", config.ClientID)
	data.Set("client_secret", config.ClientSecret)
	if len(config.Scopes) > 0 {
		data.Set("scope", strings.Join(config.Scopes, " "))
	}

	req, err := http.NewRequest("POST", config.TokenURL, strings.NewReader(data.Encode()))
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

	var tokenResp TokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("decode token response: %w", err)
	}

	c.token = tokenResp.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)

	log.Debug().Msg("OAuth2 token refreshed")
	return c.token, nil
}

// TokenResponse represents OAuth2 token response
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope,omitempty"`
}

// Heartbeat sends periodic heartbeat to NRF
func (c *NRFClient) Heartbeat(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.nfProfile != nil {
				if err := c.RegisterNF(ctx, c.nfProfile); err != nil {
					log.Error().Err(err).Msg("NRF heartbeat failed")
				}
			}
		}
	}
}
