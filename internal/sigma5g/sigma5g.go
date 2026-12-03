// Package sigma5g implements the SIGMA 5G Service Based Architecture gateway:
// NRF registration and discovery, N11/N16/N20/N26 client calls and event
// publication on the internal bus.
package sigma5g

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/pkg/sigma-core/sba"
	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/n11"
	"github.com/org/sigma/pkg/sigma-core/sba/n16"
	"github.com/org/sigma/pkg/sigma-core/sba/n20"
	"github.com/org/sigma/pkg/sigma-core/sba/n26"
	"github.com/org/sigma/pkg/sigma-core/sba/nrf"
	"github.com/org/sigma/pkg/sigma-core/sba/oauth2"
)

// Config configures the 5G SBA gateway.
type Config struct {
	NRFURL            string
	Profile           *nrf.NFProfile
	OAuth2            *oauth2.ClientCredentialsConfig
	HeartbeatInterval time.Duration
	DiscoveryTTL      time.Duration
}

// Service is the 5G SBA gateway.
type Service struct {
	cfg      *Config
	client   *sba.Client
	bus      *bus.Bus
	recorder *cdr.Recorder
	metrics  *observability.Registry

	mu         sync.RWMutex
	registered bool
	lastError  string
}

// NewService creates a 5G gateway. An empty NRF URL disables the network
// client and leaves the REST API available for local inspection.
func NewService(cfg *Config, b *bus.Bus, recorder *cdr.Recorder, metrics *observability.Registry) (*Service, error) {
	if cfg == nil {
		return nil, errors.New("sigma5g: nil config")
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 30 * time.Second
	}
	svc := &Service{cfg: cfg, bus: b, recorder: recorder, metrics: metrics}
	if cfg.NRFURL == "" {
		return svc, nil
	}
	client, err := sba.New(&sba.Config{
		NRFURL:       cfg.NRFURL,
		NRFProfile:   cfg.Profile,
		OAuth2:       cfg.OAuth2,
		DiscoveryTTL: cfg.DiscoveryTTL,
	})
	if err != nil {
		return nil, err
	}
	svc.client = client
	return svc, nil
}

// Client exposes the underlying SBA client (may be nil).
func (s *Service) Client() *sba.Client { return s.client }

// Profile returns the configured NF profile.
func (s *Service) Profile() *nrf.NFProfile {
	if s.cfg.Profile != nil {
		return s.cfg.Profile
	}
	if s.client != nil {
		return s.client.Profile()
	}
	return nil
}

// Register registers the NF profile with the NRF.
func (s *Service) Register(ctx context.Context) error {
	if s.client == nil {
		return errors.New("sigma5g: NRF client is not configured")
	}
	err := s.client.Register(ctx)
	s.recordResult("register", err)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.registered = true
	s.lastError = ""
	s.mu.Unlock()
	if s.metrics != nil {
		s.metrics.SetGauge("sigma_5g_registered", nil, 1)
	}
	s.publish(ctx, "nf.registered", map[string]string{
		"nf_type":     profileType(s.Profile()),
		"nf_instance": profileID(s.Profile()),
	})
	return nil
}

// Deregister removes the NF from the NRF.
func (s *Service) Deregister(ctx context.Context) error {
	if s.client == nil {
		return errors.New("sigma5g: NRF client is not configured")
	}
	err := s.client.Deregister(ctx)
	s.mu.Lock()
	s.registered = false
	s.mu.Unlock()
	if s.metrics != nil {
		s.metrics.SetGauge("sigma_5g_registered", nil, 0)
	}
	s.recordResult("deregister", err)
	return err
}

// Start registers and starts the heartbeat loop.
func (s *Service) Start(ctx context.Context) error {
	if err := s.Register(ctx); err != nil {
		return err
	}
	if s.client != nil {
		s.client.StartHeartbeat(ctx, s.cfg.HeartbeatInterval)
	}
	return nil
}

// Discover performs Nnrf_NFDiscovery.
func (s *Service) Discover(ctx context.Context, params *nrf.DiscoveryParams) ([]*nrf.NFProfile, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	instances, err := s.client.NRF.DiscoverNFWithParams(ctx, params)
	s.recordResult("discover", err)
	if err == nil {
		s.publish(ctx, "nf.discovered", map[string]interface{}{
			"target_nf_type": params.TargetNFType,
			"count":          len(instances),
		})
	}
	return instances, err
}

// CreatePDUSession calls Nsmf_PDUSession on a discovered SMF.
func (s *Service) CreatePDUSession(ctx context.Context, req *n11.CreatePDUSessionRequest) (*n11.CreatePDUSessionResponse, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N11(ctx)
	if err != nil {
		s.recordResult("n11_create", err)
		return nil, err
	}
	response, err := client.CreatePDUSession(ctx, req)
	s.recordResult("n11_create", err)
	if err == nil {
		s.publish(ctx, "n11.pdu_session.created", response)
	}
	return response, err
}

// ReleasePDUSession releases an N11 SM context.
func (s *Service) ReleasePDUSession(ctx context.Context, id int, req *n11.ReleasePDUSessionRequest) (*n11.ReleasePDUSessionResponse, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N11(ctx)
	if err != nil {
		s.recordResult("n11_release", err)
		return nil, err
	}
	response, err := client.ReleasePDUSession(ctx, id, req)
	s.recordResult("n11_release", err)
	if err == nil {
		s.publish(ctx, "n11.pdu_session.released", response)
	}
	return response, err
}

// GetSubscriptionData calls Nudm_SDM (N16).
func (s *Service) GetSubscriptionData(ctx context.Context, supi string, dataSets []sbaJSON.DataSetName) (*n16.SubscriptionDataSets, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N16(ctx)
	if err != nil {
		s.recordResult("n16_subscription", err)
		return nil, err
	}
	data, err := client.GetSubscriptionData(ctx, supi, dataSets)
	s.recordResult("n16_subscription", err)
	return data, err
}

// GenerateAuthData calls Nudm_UEAU (N20).
func (s *Service) GenerateAuthData(ctx context.Context, supi string, req *n16.GenerateAuthDataRequest) (*n16.GenerateAuthDataResponse, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N16UEAU(ctx)
	if err != nil {
		s.recordResult("n20_auth", err)
		return nil, err
	}
	data, err := client.GenerateAuthData(ctx, supi, req)
	s.recordResult("n20_auth", err)
	return data, err
}

// GetUDRSubscriptionData calls Nudr_DataRepository (N20/N26).
func (s *Service) GetUDRSubscriptionData(ctx context.Context, ueID string) (*n20.SubscriptionData, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N20(ctx)
	if err != nil {
		s.recordResult("n20_udr", err)
		return nil, err
	}
	data, err := client.GetSubscriptionData(ctx, ueID)
	s.recordResult("n20_udr", err)
	return data, err
}

// CreateAppSession calls Npcf_PolicyAuthorization (N26).
func (s *Service) CreateAppSession(ctx context.Context, req *n26.AppSessionCreateRequest) (*n26.AppSessionCreateResponse, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N26PCF(ctx)
	if err != nil {
		s.recordResult("n26_pcf", err)
		return nil, err
	}
	response, err := client.CreateAppSession(ctx, req)
	s.recordResult("n26_pcf", err)
	return response, err
}

// SelectSlice calls Nnssf_NSSelection (N26).
func (s *Service) SelectSlice(ctx context.Context, req *n26.SliceSelectionRequest) (*n26.SliceSelectionResponse, error) {
	if s.client == nil {
		return nil, errors.New("sigma5g: NRF client is not configured")
	}
	client, err := s.client.N26NSSF(ctx)
	if err != nil {
		s.recordResult("n26_nssf", err)
		return nil, err
	}
	response, err := client.SelectNetworkSlicePost(ctx, req)
	s.recordResult("n26_nssf", err)
	return response, err
}

// Status reports registration state.
func (s *Service) Status() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return map[string]interface{}{
		"registered":  s.registered,
		"last_error":  s.lastError,
		"nrf_url":     s.cfg.NRFURL,
		"nf_instance": profileID(s.Profile()),
		"nf_type":     profileType(s.Profile()),
	}
}

func (s *Service) recordResult(operation string, err error) {
	if s.metrics != nil {
		result := "success"
		if err != nil {
			result = "failure"
		}
		s.metrics.Inc("sigma_5g_operations_total", map[string]string{"operation": operation, "result": result})
	}
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
	}
	if s.recorder == nil {
		return
	}
	record := cdr.New(cdr.TypeSBA, operation)
	record.Result = "success"
	if err != nil {
		record.Result = "failure"
		record.Metadata["error"] = err.Error()
	}
	_ = s.recorder.Record(context.Background(), record)
}

func (s *Service) publish(ctx context.Context, eventType string, payload interface{}) {
	if s.bus == nil {
		return
	}
	_ = s.bus.PublishEnvelope(proto.SubjectFiveGEvents, eventType, "sigma-5g", payload)
}

func profileID(profile *nrf.NFProfile) string {
	if profile == nil {
		return ""
	}
	return profile.NFInstanceID
}

func profileType(profile *nrf.NFProfile) string {
	if profile == nil {
		return ""
	}
	return profile.NFType
}
