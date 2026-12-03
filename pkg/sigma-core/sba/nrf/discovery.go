package nrf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// DiscoveryParams carries the Nnrf_NFDiscovery query parameters defined in
// TS 29.510 section 6.2.3.2.
type DiscoveryParams struct {
	TargetNFType         string
	RequestNFType        string
	ServiceNames         []string
	SNssais              []SNssai
	PreferredLocality    string
	PreferredAPIVersions map[string]string
	PLMNID               *PlmnID
	NsiList              []string
	NFStatus             string
	Limit                int
	RequesterFeatures    string
}

// Query converts the parameters into the NRF query string.
func (p *DiscoveryParams) Query() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.TargetNFType != "" {
		q.Set("target-nf-type", p.TargetNFType)
	}
	if p.RequestNFType != "" {
		q.Set("request-nf-type", p.RequestNFType)
	}
	if len(p.ServiceNames) > 0 {
		q.Set("service-names", strings.Join(p.ServiceNames, ","))
	}
	for _, s := range p.SNssais {
		value := fmt.Sprintf("%d", s.SST)
		if s.SD != "" {
			value += "-" + s.SD
		}
		q.Add("snssai", value)
	}
	if p.PreferredLocality != "" {
		q.Set("preferred-locality", p.PreferredLocality)
	}
	if len(p.PreferredAPIVersions) > 0 {
		keys := make([]string, 0, len(p.PreferredAPIVersions))
		for k := range p.PreferredAPIVersions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		values := make([]string, 0, len(keys))
		for _, k := range keys {
			values = append(values, k+"="+p.PreferredAPIVersions[k])
		}
		q.Set("preferred-api-versions", strings.Join(values, ","))
	}
	if p.PLMNID != nil {
		q.Set("plmn-id", p.PLMNID.MCC+p.PLMNID.MNC)
	}
	if len(p.NsiList) > 0 {
		q.Set("nsi-list", strings.Join(p.NsiList, ","))
	}
	if p.NFStatus != "" {
		q.Set("nf-status", p.NFStatus)
	}
	if p.Limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", p.Limit))
	}
	if p.RequesterFeatures != "" {
		q.Set("requester-features", p.RequesterFeatures)
	}
	return q
}

// DiscoverNFWithParams performs a discovery request with the full parameter
// set from TS 29.510.
func (c *NRFClient) DiscoverNFWithParams(ctx context.Context, params *DiscoveryParams) ([]*NFProfile, error) {
	endpoint := c.baseURL + "/nnrf-disc/v1/nf-instances?" + params.Query().Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if err := c.addAuthHeader(req); err != nil {
		return nil, fmt.Errorf("add auth: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("discovery request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("discovery failed: %d %s", resp.StatusCode, resp.Status)
	}

	var result NFDiscoveryResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode discovery response: %w", err)
	}
	return result.NFInstances, nil
}

// GetNFService returns the first registered NF service matching the requested
// NF type and service name.
func (c *NRFClient) GetNFService(ctx context.Context, nfType, serviceName string) (*NFService, *NFProfile, error) {
	instances, err := c.DiscoverNFWithParams(ctx, &DiscoveryParams{
		TargetNFType: nfType,
		ServiceNames: []string{serviceName},
	})
	if err != nil {
		return nil, nil, err
	}
	for _, instance := range instances {
		for i := range instance.NFServiceList {
			svc := &instance.NFServiceList[i]
			if svc.ServiceName != serviceName {
				continue
			}
			if svc.NFServiceStatus != "" && svc.NFServiceStatus != "REGISTERED" {
				continue
			}
			return svc, instance, nil
		}
	}
	return nil, nil, fmt.Errorf("no registered service %s for NF type %s", serviceName, nfType)
}

// BuildServiceURL builds the base URL of an NF service endpoint.
func BuildServiceURL(profile *NFProfile, service *NFService) (string, error) {
	if service == nil {
		return "", fmt.Errorf("nil NF service")
	}
	scheme := service.Scheme
	if scheme == "" {
		scheme = "https"
	}
	prefix := service.APIPrefix
	if prefix == "" {
		prefix = "/" + service.ServiceName
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	if len(service.IPEndPoints) > 0 {
		ep := service.IPEndPoints[0]
		host := ep.IPv4Address
		if host == "" {
			host = ep.IPv6Address
		}
		if host == "" && profile != nil {
			host = profile.FQDN
		}
		if host == "" {
			return "", fmt.Errorf("service %s has no reachable endpoint", service.ServiceName)
		}
		if ep.Port > 0 {
			return fmt.Sprintf("%s://%s:%d%s", scheme, host, ep.Port, prefix), nil
		}
		return fmt.Sprintf("%s://%s%s", scheme, host, prefix), nil
	}
	if service.FQDN != "" {
		return fmt.Sprintf("%s://%s%s", scheme, service.FQDN, prefix), nil
	}
	if profile != nil && profile.FQDN != "" {
		return fmt.Sprintf("%s://%s%s", scheme, profile.FQDN, prefix), nil
	}
	return "", fmt.Errorf("service %s has no endpoint", service.ServiceName)
}

// CreateSubscription creates an NRF status subscription and returns the
// generated subscription id.
func (c *NRFClient) CreateSubscription(ctx context.Context, sub *Subscription) (*SubscriptionResponse, error) {
	body, err := json.Marshal(sub)
	if err != nil {
		return nil, fmt.Errorf("marshal subscription: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/nnrf-nfm/v1/subscriptions", strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("create subscription request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if err := c.addAuthHeader(req); err != nil {
		return nil, fmt.Errorf("add auth: %w", err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("subscription request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("subscription failed: %d %s", resp.StatusCode, resp.Status)
	}
	var out SubscriptionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode subscription response: %w", err)
	}
	return &out, nil
}

// UpdateSubscription updates an existing NRF subscription.
func (c *NRFClient) UpdateSubscription(ctx context.Context, subscriptionID string, sub *Subscription) error {
	body, err := json.Marshal(sub)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch,
		c.baseURL+"/nnrf-nfm/v1/subscriptions/"+url.PathEscape(subscriptionID), strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if err := c.addAuthHeader(req); err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("subscription update failed: %d %s", resp.StatusCode, resp.Status)
	}
	return nil
}

// DeleteSubscription removes an NRF subscription.
func (c *NRFClient) DeleteSubscription(ctx context.Context, subscriptionID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete,
		c.baseURL+"/nnrf-nfm/v1/subscriptions/"+url.PathEscape(subscriptionID), nil)
	if err != nil {
		return err
	}
	if err := c.addAuthHeader(req); err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("subscription delete failed: %d %s", resp.StatusCode, resp.Status)
	}
	return nil
}

// Validate checks the mandatory fields of an NF profile.
func (p *NFProfile) Validate() error {
	if p == nil {
		return fmt.Errorf("nil NF profile")
	}
	if p.NFInstanceID == "" {
		return fmt.Errorf("nfInstanceId is required")
	}
	if p.NFType == "" {
		return fmt.Errorf("nfType is required")
	}
	for _, svc := range p.NFServiceList {
		if svc.ServiceInstanceID == "" {
			return fmt.Errorf("serviceInstanceId is required")
		}
		if svc.ServiceName == "" {
			return fmt.Errorf("serviceName is required")
		}
	}
	return nil
}

// HeartbeatOnce sends a single heartbeat (PUT on the NF instance).
func (c *NRFClient) HeartbeatOnce(ctx context.Context) error {
	if c.nfProfile == nil {
		return fmt.Errorf("no NF profile configured")
	}
	return c.RegisterNF(ctx, c.nfProfile)
}

// StartHeartbeat runs Heartbeat in a goroutine and returns a stop function.
func (c *NRFClient) StartHeartbeat(ctx context.Context, interval time.Duration) context.CancelFunc {
	child, cancel := context.WithCancel(ctx)
	go c.Heartbeat(child, interval)
	return cancel
}
