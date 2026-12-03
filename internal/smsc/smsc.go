// Package smsc implements the SIGMA Short Message Service Center: SMPP and
// HTTP submission, HLR routing lookup, MT forwarding, delivery reports and the
// SMS message journal.
package smsc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// RouteLookup resolves the serving MSC for a destination MSISDN.
type RouteLookup interface {
	Lookup(ctx context.Context, msisdn string) (*proto.SRISMResponse, error)
}

// MTForwarder sends an MT-ForwardSM towards the SS7 network.
type MTForwarder interface {
	ForwardMT(ctx context.Context, req *proto.MTForwardSM) error
}

// BusRouteLookup performs SRI-SM lookups over the internal NATS bus.
type BusRouteLookup struct {
	Bus     *bus.Bus
	Subject string
	Timeout time.Duration
}

// Lookup implements RouteLookup.
func (l *BusRouteLookup) Lookup(ctx context.Context, msisdn string) (*proto.SRISMResponse, error) {
	if l == nil || l.Bus == nil {
		return nil, errors.New("smsc: nil bus")
	}
	subject := l.Subject
	if subject == "" {
		subject = proto.SubjectHLRSRISM
	}
	var response proto.SRISMResponse
	if err := l.Bus.RequestJSON(ctx, subject, &proto.SRISMRequest{MSISDN: msisdn}, &response, l.Timeout); err != nil {
		return nil, err
	}
	return &response, nil
}

// BusMTForwarder publishes MT-ForwardSM requests on the internal bus.
type BusMTForwarder struct {
	Bus     *bus.Bus
	Subject string
}

// ForwardMT implements MTForwarder.
func (f *BusMTForwarder) ForwardMT(_ context.Context, req *proto.MTForwardSM) error {
	if f == nil || f.Bus == nil {
		return errors.New("smsc: nil bus")
	}
	subject := f.Subject
	if subject == "" {
		subject = proto.SubjectSMSCMTFSM
	}
	source := req.IMSI
	if source == "" {
		source = req.MSCGT
	}
	return f.Bus.PublishEnvelope(subject, "sms.mt_forward", source, req)
}

// Service is the SMSC business logic shared by SMPP, HTTP and NATS.
type Service struct {
	journal  storage.MessageStore
	lookup   RouteLookup
	forward  MTForwarder
	bus      *bus.Bus
	recorder *cdr.Recorder
	metrics  *observability.Registry
	now      func() time.Time

	delivered sync.Map // message id -> *proto.SMSDeliveryReport
}

// NewService creates an SMSC service. lookup, forward, recorder and metrics
// may be nil for standalone operation.
func NewService(journal storage.MessageStore, lookup RouteLookup, forward MTForwarder, recorder *cdr.Recorder, metrics *observability.Registry) *Service {
	return &Service{
		journal:  journal,
		lookup:   lookup,
		forward:  forward,
		recorder: recorder,
		metrics:  metrics,
		now:      time.Now,
	}
}

// SetClock overrides the service clock (used by tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// SetBus attaches the internal bus for MO forwarding and report publishing.
func (s *Service) SetBus(b *bus.Bus) { s.bus = b }

// Journal exposes the message store.
func (s *Service) Journal() storage.MessageStore { return s.journal }

// Submit accepts an SMS submission and performs the MT routing lookup.
func (s *Service) Submit(ctx context.Context, req *proto.SMSSubmit) (*proto.SMSSubmitResponse, error) {
	if req == nil {
		return nil, storage.ErrInvalid
	}
	destination := storage.NormalizeMSISDN(req.Destination)
	if destination == "" {
		return nil, fmt.Errorf("%w: empty destination", storage.ErrInvalid)
	}
	messageID := req.MessageID
	if messageID == "" {
		messageID = uuid.NewString()
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "SIGMA"
	}
	now := s.now().UTC()

	record := &storage.SMSRecord{
		MessageID:   messageID,
		Direction:   "MT",
		Source:      source,
		Destination: destination,
		IMSI:        req.IMSI,
		MSCGT:       req.MSCGT,
		Text:        req.Text,
		DCS:         req.DataCoding,
		Status:      storage.SMSStatusAccepted,
		SubmittedAt: now,
	}

	response := &proto.SMSSubmitResponse{MessageID: messageID, Status: storage.SMSStatusAccepted}

	if s.lookup != nil {
		routing, err := s.lookup.Lookup(ctx, destination)
		switch {
		case err != nil:
			record.Status = storage.SMSStatusFailed
			record.ErrorCode = "HLR_UNAVAILABLE"
			response.Status = storage.SMSStatusFailed
			response.Error = err.Error()
			s.persist(ctx, record)
			return response, fmt.Errorf("smsc: sri-sm lookup: %w", err)
		case routing == nil || routing.ErrorCode != 0:
			record.Status = storage.SMSStatusFailed
			record.ErrorCode = fmt.Sprintf("SRI_SM_%d", routingErrorCode(routing))
			response.Status = storage.SMSStatusFailed
			response.Error = routingError(routing)
			s.persist(ctx, record)
			return response, fmt.Errorf("smsc: sri-sm: %s", response.Error)
		default:
			record.IMSI = routing.IMSI
			record.MSCGT = routing.MSCGT
			response.IMSI = routing.IMSI
			response.MSCGT = routing.MSCGT
		}
	}

	if err := s.persist(ctx, record); err != nil {
		return response, err
	}

	if s.forward != nil {
		forward := &proto.MTForwardSM{
			MessageID:          messageID,
			IMSI:               record.IMSI,
			MSISDN:             destination,
			MSCGT:              record.MSCGT,
			Source:             source,
			Destination:        destination,
			Text:               req.Text,
			DataCoding:         req.DataCoding,
			RegisteredDelivery: req.RegisteredDelivery,
			Network:            "MT",
		}
		if err := s.forward.ForwardMT(ctx, forward); err != nil {
			record.Status = storage.SMSStatusFailed
			record.ErrorCode = "MT_FORWARD_FAILED"
			_ = s.journal.Update(ctx, record)
			response.Status = storage.SMSStatusFailed
			response.Error = err.Error()
			s.recordCDR(ctx, record, "failure")
			return response, fmt.Errorf("smsc: forward mt: %w", err)
		}
	}

	s.recordCDR(ctx, record, "success")
	return response, nil
}

// HandleMO accepts an MO-ForwardSM from the SS7 network and forwards it to the
// application layer.
func (s *Service) HandleMO(ctx context.Context, req *proto.SMSSubmit) (*proto.SMSSubmitResponse, error) {
	if req == nil {
		return nil, storage.ErrInvalid
	}
	messageID := req.MessageID
	if messageID == "" {
		messageID = uuid.NewString()
	}
	record := &storage.SMSRecord{
		MessageID:   messageID,
		Direction:   "MO",
		Source:      storage.NormalizeMSISDN(req.Source),
		Destination: storage.NormalizeMSISDN(req.Destination),
		IMSI:        req.IMSI,
		MSCGT:       req.MSCGT,
		Text:        req.Text,
		DCS:         req.DataCoding,
		Status:      storage.SMSStatusAccepted,
		SubmittedAt: s.now().UTC(),
	}
	if record.Source == "" || record.Destination == "" {
		return nil, fmt.Errorf("%w: source and destination are required", storage.ErrInvalid)
	}
	if err := s.persist(ctx, record); err != nil {
		return nil, err
	}
	if s.bus != nil {
		payload := *req
		payload.MessageID = messageID
		payload.Source = record.Source
		payload.Destination = record.Destination
		if payload.ReceivedAt.IsZero() {
			payload.ReceivedAt = record.SubmittedAt
		}
		if err := s.bus.PublishEnvelope(proto.SubjectSMSCMOForward, "sms.mo_forward", record.IMSI, &payload); err != nil {
			record.Status = storage.SMSStatusFailed
			record.ErrorCode = "MO_FORWARD_FAILED"
			_ = s.journal.Update(ctx, record)
			return &proto.SMSSubmitResponse{MessageID: messageID, Status: storage.SMSStatusFailed, Error: err.Error()},
				fmt.Errorf("smsc: forward mo: %w", err)
		}
	}
	s.recordCDR(ctx, record, "success")
	return &proto.SMSSubmitResponse{MessageID: messageID, Status: storage.SMSStatusAccepted, IMSI: record.IMSI}, nil
}

// DeliveryReport applies a delivery report to the journal and records a CDR.
func (s *Service) DeliveryReport(ctx context.Context, report *proto.SMSDeliveryReport) error {
	if report == nil || report.MessageID == "" {
		return storage.ErrInvalid
	}
	record, err := s.journal.Get(ctx, report.MessageID)
	if err != nil {
		return err
	}
	status := strings.ToLower(strings.TrimSpace(report.Status))
	switch status {
	case storage.SMSStatusDelivered, "delivery_success", "ack", "delivrd", "success":
		status = storage.SMSStatusDelivered
	case storage.SMSStatusExpired:
	case storage.SMSStatusRejected:
	default:
		status = storage.SMSStatusFailed
	}
	record.Status = status
	record.ErrorCode = report.ErrorCode
	now := report.Timestamp
	if now.IsZero() {
		now = s.now().UTC()
	}
	delivered := now
	record.DeliveredAt = &delivered
	if report.IMSI != "" {
		record.IMSI = report.IMSI
	}
	if err := s.journal.Update(ctx, record); err != nil {
		return err
	}
	s.delivered.Store(report.MessageID, report)
	s.recordCDR(ctx, record, status)
	if s.bus != nil {
		payload := *report
		payload.Status = status
		if payload.Timestamp.IsZero() {
			payload.Timestamp = now
		}
		_ = s.bus.PublishEnvelope(proto.SubjectSMSCReport, "sms.delivery_report", record.IMSI, &payload)
	}
	return nil
}

// Get returns a journal entry.
func (s *Service) Get(ctx context.Context, messageID string) (*storage.SMSRecord, error) {
	return s.journal.Get(ctx, messageID)
}

// List returns recent journal entries.
func (s *Service) List(ctx context.Context, limit int) ([]*storage.SMSRecord, error) {
	return s.journal.List(ctx, limit)
}

// Count returns the journal size.
func (s *Service) Count(ctx context.Context) (int, error) {
	return s.journal.Count(ctx)
}

func (s *Service) persist(ctx context.Context, record *storage.SMSRecord) error {
	if err := s.journal.Save(ctx, record); err != nil {
		return err
	}
	if s.metrics != nil {
		s.metrics.Inc("sigma_smsc_messages_total", map[string]string{
			"direction": record.Direction,
			"status":    record.Status,
		})
		if count, err := s.journal.Count(ctx); err == nil {
			s.metrics.SetGauge("sigma_smsc_journal", nil, float64(count))
		}
	}
	return nil
}

func (s *Service) recordCDR(ctx context.Context, record *storage.SMSRecord, result string) {
	if s.recorder == nil {
		return
	}
	entry := cdr.SMS(record.Direction, record.Direction, record.Destination, record.IMSI, result)
	entry.Metadata["message_id"] = record.MessageID
	entry.Metadata["msc_gt"] = record.MSCGT
	if record.ErrorCode != "" {
		entry.Metadata["error_code"] = record.ErrorCode
	}
	_ = s.recorder.Record(ctx, entry)
}

func routingErrorCode(response *proto.SRISMResponse) int {
	if response == nil {
		return -1
	}
	return response.ErrorCode
}

func routingError(response *proto.SRISMResponse) string {
	if response == nil {
		return "empty SRI-SM response"
	}
	if response.Error != "" {
		return response.Error
	}
	return fmt.Sprintf("SRI-SM error code %d", response.ErrorCode)
}
