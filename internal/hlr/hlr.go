// Package hlr implements the SIGMA Home Location Register service: subscriber
// provisioning, authentication vectors, location management and the Diameter
// Cx/Sh adapters.
package hlr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/internal/auth"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// DefaultSecret is the lab secret used to derive Ki/OPc when a subscriber is
// provisioned without explicit authentication material.
var DefaultSecret = []byte("sigma-hlr-lab-secret")

// Service is the HLR business logic shared by the REST API, the NATS handlers
// and the Diameter Cx/Sh adapters.
type Service struct {
	store    storage.SubscriberStore
	gen      *auth.Generator
	secret   []byte
	recorder *cdr.Recorder
	metrics  *observability.Registry
	now      func() time.Time
}

// NewService creates an HLR service. recorder and metrics may be nil.
func NewService(store storage.SubscriberStore, secret []byte, recorder *cdr.Recorder, metrics *observability.Registry) *Service {
	if len(secret) == 0 {
		secret = DefaultSecret
	}
	return &Service{
		store:    store,
		gen:      auth.NewGenerator(),
		secret:   secret,
		recorder: recorder,
		metrics:  metrics,
		now:      time.Now,
	}
}

// SetClock overrides the service clock (used by tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Store exposes the underlying subscriber repository.
func (s *Service) Store() storage.SubscriberStore { return s.store }

// Create provisions a subscriber.
func (s *Service) Create(ctx context.Context, sub *proto.Subscriber) error {
	if sub == nil {
		return storage.ErrInvalid
	}
	if err := s.store.Create(ctx, sub); err != nil {
		return err
	}
	s.count("create")
	return nil
}

// Get loads a subscriber by IMSI.
func (s *Service) Get(ctx context.Context, imsi string) (*proto.Subscriber, error) {
	return s.store.Get(ctx, imsi)
}

// GetByMSISDN loads a subscriber by MSISDN.
func (s *Service) GetByMSISDN(ctx context.Context, msisdn string) (*proto.Subscriber, error) {
	return s.store.GetByMSISDN(ctx, msisdn)
}

// Update replaces a subscriber.
func (s *Service) Update(ctx context.Context, sub *proto.Subscriber) error {
	if sub == nil {
		return storage.ErrInvalid
	}
	if err := s.store.Update(ctx, sub); err != nil {
		return err
	}
	s.count("update")
	return nil
}

// Delete removes a subscriber.
func (s *Service) Delete(ctx context.Context, imsi string) error {
	if err := s.store.Delete(ctx, imsi); err != nil {
		return err
	}
	s.count("delete")
	return nil
}

// List returns every subscriber.
func (s *Service) List(ctx context.Context) ([]*proto.Subscriber, error) {
	return s.store.List(ctx)
}

// Count returns the number of provisioned subscribers.
func (s *Service) Count(ctx context.Context) (int, error) {
	return s.store.Count(ctx)
}

// Location returns the location information for a subscriber.
func (s *Service) Location(ctx context.Context, imsi string) (*proto.LocationInfo, error) {
	sub, err := s.store.Get(ctx, imsi)
	if err != nil {
		return nil, err
	}
	info := &proto.LocationInfo{
		IMSI:           sub.IMSI,
		MSISDN:         sub.MSISDN,
		VLRGT:          sub.CurrentVLRGT,
		MSCGT:          sub.CurrentMSCGT,
		LocationAreaID: sub.LocationAreaID,
		CellID:         sub.CellID,
	}
	if sub.LastLocationUpdate != nil {
		info.UpdatedAt = *sub.LastLocationUpdate
	}
	return info, nil
}

// UpdateLocation applies a MAP UpdateLocation notification.
func (s *Service) UpdateLocation(ctx context.Context, req *proto.UpdateLocationRequest) (*proto.Subscriber, error) {
	if req == nil || req.IMSI == "" {
		return nil, storage.ErrInvalid
	}
	sub, err := storage.SetLocation(ctx, s.store, req)
	if err != nil {
		return nil, err
	}
	s.count("update_location")
	record := cdr.New("location", "update_location")
	record.IMSI = sub.IMSI
	record.MSISDN = sub.MSISDN
	record.Result = "success"
	s.record(ctx, record)
	return sub, nil
}

// Vectors generates authentication vectors for a subscriber.
func (s *Service) Vectors(ctx context.Context, imsi string, count int, vectorType string) ([]proto.AuthVector, error) {
	sub, err := s.store.Get(ctx, imsi)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(sub.Status, "active") {
		return nil, fmt.Errorf("hlr: subscriber %s is %s", imsi, sub.Status)
	}
	vectorType = strings.ToUpper(strings.TrimSpace(vectorType))
	if vectorType == "" {
		vectorType = "EUTRAN"
	}
	switch vectorType {
	case "EUTRAN", "UTRAN", "GERAN":
	default:
		return nil, fmt.Errorf("hlr: unsupported vector type %q", vectorType)
	}
	if count <= 0 {
		count = 1
	}
	if count > 16 {
		count = 16
	}
	key := auth.DeriveKeys(sub.IMSI, s.secret)
	vectors, err := s.gen.Vectors(key, sub.IMSI, count, vectorType)
	if err != nil {
		return nil, err
	}
	s.count("auth_vectors")
	return vectors, nil
}

// AuthInfo handles a MAP SendAuthenticationInfo request.
func (s *Service) AuthInfo(ctx context.Context, req *proto.AuthInfoRequest) (*proto.AuthInfoResponse, error) {
	if req == nil || req.IMSI == "" {
		return nil, storage.ErrInvalid
	}
	vectors, err := s.Vectors(ctx, req.IMSI, req.Count, req.VectorType)
	if err != nil {
		return &proto.AuthInfoResponse{IMSI: req.IMSI, Error: err.Error()}, err
	}
	return &proto.AuthInfoResponse{IMSI: req.IMSI, Vectors: vectors}, nil
}

// SRIForSM handles MAP SendRoutingInfoForSM. Routing information is derived
// from the last UpdateLocation recorded for the subscriber.
func (s *Service) SRIForSM(ctx context.Context, req *proto.SRISMRequest) (*proto.SRISMResponse, error) {
	if req == nil || req.MSISDN == "" {
		return nil, storage.ErrInvalid
	}
	sub, err := s.store.GetByMSISDN(ctx, req.MSISDN)
	if err != nil {
		return &proto.SRISMResponse{ErrorCode: 1, Error: "unknown subscriber"}, err
	}
	if sub.CurrentMSCGT == "" {
		return &proto.SRISMResponse{
			IMSI: sub.IMSI, ErrorCode: 4,
			Error: "subscriber not registered in a VLR",
		}, nil
	}
	s.count("sri_sm")
	return &proto.SRISMResponse{
		IMSI:  sub.IMSI,
		MSCGT: sub.CurrentMSCGT,
		Network: func() string {
			if sub.RoamingRestricted {
				return "restricted"
			}
			return "allowed"
		}(),
	}, nil
}

// UserData returns the transparent subscriber document used by Sh.
func (s *Service) UserData(sub *proto.Subscriber) []byte {
	if sub == nil {
		return nil
	}
	data, _ := json.Marshal(sub)
	return data
}

// ApplyUserData merges a Sh profile update into a subscriber.
func (s *Service) ApplyUserData(ctx context.Context, sub *proto.Subscriber, data []byte) error {
	if sub == nil || len(data) == 0 {
		return storage.ErrInvalid
	}
	var patch proto.Subscriber
	if err := json.Unmarshal(data, &patch); err != nil {
		return fmt.Errorf("hlr: invalid user data: %w", err)
	}
	if patch.ServiceProfile != "" {
		sub.ServiceProfile = patch.ServiceProfile
	}
	if patch.Status != "" {
		sub.Status = patch.Status
	}
	if len(patch.TeleserviceList) > 0 {
		sub.TeleserviceList = patch.TeleserviceList
	}
	if len(patch.BearerServiceList) > 0 {
		sub.BearerServiceList = patch.BearerServiceList
	}
	if len(patch.SSList) > 0 {
		sub.SSList = patch.SSList
	}
	if patch.ODBData != "" {
		sub.ODBData = patch.ODBData
	}
	sub.RoamingAllowed = patch.RoamingAllowed
	sub.RoamingRestricted = patch.RoamingRestricted
	return s.store.Update(ctx, sub)
}

// BulkResult summarises a bulk provisioning run.
type BulkResult struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors,omitempty"`
}

// Bulk provisions a list of subscribers, updating existing records.
func (s *Service) Bulk(ctx context.Context, subscribers []*proto.Subscriber) *BulkResult {
	result := &BulkResult{}
	for _, sub := range subscribers {
		if sub == nil {
			result.Failed++
			result.Errors = append(result.Errors, "nil subscriber")
			continue
		}
		_, err := s.store.Get(ctx, sub.IMSI)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			if err := s.store.Create(ctx, sub); err != nil {
				result.Failed++
				result.Errors = append(result.Errors, sub.IMSI+": "+err.Error())
				continue
			}
			result.Created++
		case err == nil:
			if err := s.store.Update(ctx, sub); err != nil {
				result.Failed++
				result.Errors = append(result.Errors, sub.IMSI+": "+err.Error())
				continue
			}
			result.Updated++
		default:
			result.Failed++
			result.Errors = append(result.Errors, sub.IMSI+": "+err.Error())
		}
	}
	s.count("bulk")
	return result
}

// SubscriptionID returns a new notification subscription id.
func (s *Service) SubscriptionID() string { return "sh-" + uuid.NewString() }

func (s *Service) count(operation string) {
	if s.metrics != nil {
		s.metrics.Inc("sigma_hlr_operations_total", map[string]string{"operation": operation})
	}
	if s.metrics != nil {
		if n, err := s.store.Count(context.Background()); err == nil {
			s.metrics.SetGauge("sigma_hlr_subscribers", nil, float64(n))
		}
	}
}

func (s *Service) record(ctx context.Context, record *proto.CDR) {
	if s.recorder == nil || record == nil {
		return
	}
	_ = s.recorder.Record(ctx, record)
}
