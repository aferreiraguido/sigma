// Package sba provides a unified 5G Service Based Architecture client that
// combines NRF registration/discovery with the N11, N16, N20 and N26
// interface clients.
package sba

import (
	"context"
	"crypto/tls"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/pkg/sigma-core/sba/http2"
	"github.com/org/sigma/pkg/sigma-core/sba/n11"
	"github.com/org/sigma/pkg/sigma-core/sba/n16"
	"github.com/org/sigma/pkg/sigma-core/sba/n20"
	"github.com/org/sigma/pkg/sigma-core/sba/n26"
	"github.com/org/sigma/pkg/sigma-core/sba/nrf"
	"github.com/org/sigma/pkg/sigma-core/sba/oauth2"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

// Config configures the unified SBA client.
type Config struct {
	NRFURL       string
	NRFProfile   *nrf.NFProfile
	OAuth2       *oauth2.ClientCredentialsConfig
	TLS          *tls.Config
	HTTP2        *http2.ClientConfig
	DiscoveryTTL time.Duration
}

// Client bundles the NRF and SBI clients.
type Client struct {
	NRF      *nrf.NRFClient
	SBI      *sbi.SBIClient
	Resolver *sbi.ServiceResolver
	config   *Config
}

// New creates a unified SBA client. The NF instance id is generated when the
// supplied profile does not carry one.
func New(config *Config) (*Client, error) {
	if config == nil {
		return nil, fmt.Errorf("sba: nil config")
	}
	if config.NRFURL == "" {
		return nil, fmt.Errorf("sba: NRF URL is required")
	}
	if config.NRFProfile != nil && config.NRFProfile.NFInstanceID == "" {
		config.NRFProfile.NFInstanceID = uuid.NewString()
	}
	if config.DiscoveryTTL <= 0 {
		config.DiscoveryTTL = 5 * time.Minute
	}

	httpCfg := config.HTTP2
	if httpCfg == nil {
		httpCfg = http2.DefaultClientConfig()
	}
	if config.TLS != nil {
		httpCfg.TLSConfig = config.TLS
	}
	if config.OAuth2 != nil {
		httpCfg.OAuth2Config = config.OAuth2
	}

	nrfClient, err := nrf.NewNRFClient(&nrf.NRFConfig{
		NRFURL:      config.NRFURL,
		NFProfile:   config.NRFProfile,
		TLSConfig:   httpCfg.TLSConfig,
		HTTP2Config: httpCfg,
	})
	if err != nil {
		return nil, err
	}

	sbiClient, err := sbi.NewSBIClient(&sbi.SBIConfig{
		BaseURL:      config.NRFURL,
		TLSConfig:    httpCfg.TLSConfig,
		OAuth2Config: httpCfg.OAuth2Config,
		HTTP2Config:  httpCfg,
	})
	if err != nil {
		return nil, err
	}

	return &Client{
		NRF:      nrfClient,
		SBI:      sbiClient,
		Resolver: sbi.NewServiceResolver(sbiClient, nrfClient, config.DiscoveryTTL),
		config:   config,
	}, nil
}

// Profile returns the configured NF profile.
func (c *Client) Profile() *nrf.NFProfile { return c.config.NRFProfile }

// Register registers the configured NF profile with the NRF.
func (c *Client) Register(ctx context.Context) error {
	if c.config.NRFProfile == nil {
		return fmt.Errorf("sba: no NF profile configured")
	}
	return c.NRF.RegisterNF(ctx, c.config.NRFProfile)
}

// Deregister removes the NF from the NRF.
func (c *Client) Deregister(ctx context.Context) error {
	if c.config.NRFProfile == nil {
		return fmt.Errorf("sba: no NF profile configured")
	}
	return c.NRF.DeregisterNF(ctx, c.config.NRFProfile.NFInstanceID)
}

// StartHeartbeat starts the NRF heartbeat loop.
func (c *Client) StartHeartbeat(ctx context.Context, interval time.Duration) context.CancelFunc {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return c.NRF.StartHeartbeat(ctx, interval)
}

// Resolve returns a generic SBI client for a discovered NF service.
func (c *Client) Resolve(ctx context.Context, nfType, serviceName string) (*sbi.SBIClient, error) {
	return c.Resolver.Resolve(ctx, nfType, serviceName)
}

// N11 returns an Nsmf_PDUSession client for an SMF.
func (c *Client) N11(ctx context.Context) (*n11.N11Client, error) {
	client, err := c.Resolve(ctx, "SMF", "nsmf-pdusession")
	if err != nil {
		return nil, err
	}
	return n11.NewN11Client(client), nil
}

// Namf returns a Namf_Communication client for an AMF.
func (c *Client) Namf(ctx context.Context) (*n11.NamfClient, error) {
	client, err := c.Resolve(ctx, "AMF", "namf-comm")
	if err != nil {
		return nil, err
	}
	return n11.NewNamfClient(client), nil
}

// N16 returns a Nudm_SDM client for a UDM.
func (c *Client) N16(ctx context.Context) (*n16.NudmClient, error) {
	client, err := c.Resolve(ctx, "UDM", "nudm-sdm")
	if err != nil {
		return nil, err
	}
	return n16.NewNudmClient(client), nil
}

// N16UEAU returns a Nudm_UEAU client for a UDM.
func (c *Client) N16UEAU(ctx context.Context) (*n16.UEAUClient, error) {
	client, err := c.Resolve(ctx, "UDM", "nudm-ueau")
	if err != nil {
		return nil, err
	}
	return n16.NewUEAUClient(client), nil
}

// N20 returns a Nudr_DataRepository client for a UDR.
func (c *Client) N20(ctx context.Context) (*n20.NudrClient, error) {
	client, err := c.Resolve(ctx, "UDR", "nudr-dr")
	if err != nil {
		return nil, err
	}
	return n20.NewNudrClient(client), nil
}

// N26PCF returns a Npcf_PolicyAuthorization client for a PCF.
func (c *Client) N26PCF(ctx context.Context) (*n26.NpcfClient, error) {
	client, err := c.Resolve(ctx, "PCF", "npcf-policyauthorization")
	if err != nil {
		return nil, err
	}
	return n26.NewNpcfClient(client), nil
}

// N26NSSF returns a Nnssf_NSSelection client for an NSSF.
func (c *Client) N26NSSF(ctx context.Context) (*n26.NnssfClient, error) {
	client, err := c.Resolve(ctx, "NSSF", "nnssf-nsselection")
	if err != nil {
		return nil, err
	}
	return n26.NewNnssfClient(client), nil
}
