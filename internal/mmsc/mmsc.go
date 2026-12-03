// Package mmsc implements the SIGMA Multimedia Messaging Service Center: MM1
// submission, MM7 SOAP submission, media storage, SMS fallback and delivery
// reporting.
package mmsc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// Submission errors.
var (
	ErrTooLarge    = errors.New("mmsc: message exceeds the maximum size")
	ErrUnsupported = errors.New("mmsc: unsupported media type")
)

// SMSSender delivers the SMS fallback message.
type SMSSender interface {
	SendSMS(ctx context.Context, to, text string) error
}

// BusSMSSender submits fallback SMS messages to the SMSC over NATS.
type BusSMSSender struct {
	Bus     *bus.Bus
	Subject string
}

// SendSMS implements SMSSender.
func (s *BusSMSSender) SendSMS(ctx context.Context, to, text string) error {
	if s == nil || s.Bus == nil {
		return errors.New("mmsc: nil bus")
	}
	subject := s.Subject
	if subject == "" {
		subject = proto.SubjectSMSCSubmit
	}
	payload := &proto.SMSSubmit{
		MessageID:   uuid.NewString(),
		Source:      "MMSC",
		Destination: to,
		Text:        text,
		ReceivedAt:  time.Now().UTC(),
	}
	return s.Bus.PublishEnvelope(subject, "sms.submit", "sigma-mmsc", payload)
}

// Config configures the MMSC service.
type Config struct {
	MaxMessageSize  int
	PreviewBaseURL  string
	FallbackEnabled bool
	VASPID          string
	VASPPassword    string
	SupportedTypes  []string
	MessageTTL      time.Duration
}

// DefaultConfig returns lab-friendly defaults.
func DefaultConfig() *Config {
	return &Config{
		MaxMessageSize:  300 * 1024,
		PreviewBaseURL:  "http://localhost:8081/mm1/messages/",
		FallbackEnabled: true,
		MessageTTL:      24 * time.Hour,
	}
}

// Service is the MMSC business logic.
type Service struct {
	cfg      *Config
	store    MediaStore
	sender   SMSSender
	recorder *cdr.Recorder
	metrics  *observability.Registry
	now      func() time.Time
	messages *storage.TTLStore
}

// NewService creates an MMSC service. sender, recorder and metrics may be nil.
func NewService(cfg *Config, store MediaStore, sender SMSSender, recorder *cdr.Recorder, metrics *observability.Registry) *Service {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	if cfg.MaxMessageSize <= 0 {
		cfg.MaxMessageSize = DefaultConfig().MaxMessageSize
	}
	if cfg.MessageTTL <= 0 {
		cfg.MessageTTL = 24 * time.Hour
	}
	return &Service{
		cfg:      cfg,
		store:    store,
		sender:   sender,
		recorder: recorder,
		metrics:  metrics,
		now:      time.Now,
		messages: storage.NewTTLStore(100000),
	}
}

// SetClock overrides the service clock (used by tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Config exposes the effective configuration.
func (s *Service) Config() *Config { return s.cfg }

// Submit accepts an MMS submission and stores its media.
func (s *Service) Submit(ctx context.Context, req *proto.MMSSubmit) (*proto.MMSResponse, error) {
	if req == nil || strings.TrimSpace(req.From) == "" || len(req.To) == 0 {
		return nil, storage.ErrInvalid
	}
	for i := range req.To {
		req.To[i] = storage.NormalizeMSISDN(req.To[i])
		if req.To[i] == "" {
			return nil, storage.ErrInvalid
		}
	}
	if req.MessageID == "" {
		req.MessageID = uuid.NewString()
	}
	if req.ContentType == "" {
		req.ContentType = "application/octet-stream"
	}

	response := &proto.MMSResponse{MessageID: req.MessageID, Status: "stored"}
	tooLarge := len(req.Content) > s.cfg.MaxMessageSize
	unsupported := !s.supported(req.ContentType)

	if (tooLarge || unsupported) && s.cfg.FallbackEnabled {
		return s.fallback(ctx, req, response, tooLarge, unsupported)
	}
	if tooLarge {
		return rejected(response, ErrTooLarge), ErrTooLarge
	}
	if unsupported {
		return rejected(response, ErrUnsupported), ErrUnsupported
	}
	if s.store == nil {
		return rejected(response, errors.New("mmsc: no media store")), errors.New("mmsc: no media store")
	}
	if _, err := s.store.Put(ctx, req.MessageID, req.ContentType, req.Content); err != nil {
		return rejected(response, err), err
	}
	req.ExpiryHours = int(s.cfg.MessageTTL / time.Hour)
	s.messages.Set(req.MessageID, req, s.cfg.MessageTTL)
	response.PreviewURL = s.PreviewURL(req.MessageID)
	s.count("stored", len(req.Content))
	s.recordCDR(ctx, req, "stored", "")
	return response, nil
}

func (s *Service) fallback(ctx context.Context, req *proto.MMSSubmit, response *proto.MMSResponse, tooLarge, unsupported bool) (*proto.MMSResponse, error) {
	if s.store != nil {
		if _, err := s.store.Put(ctx, req.MessageID, req.ContentType, req.Content); err != nil {
			return rejected(response, err), err
		}
	}
	req.ExpiryHours = int(s.cfg.MessageTTL / time.Hour)
	s.messages.Set(req.MessageID, req, s.cfg.MessageTTL)
	response.PreviewURL = s.PreviewURL(req.MessageID)
	response.Status = "fallback"

	reason := "unsupported content"
	if tooLarge {
		reason = "message too large"
	}
	text := fmt.Sprintf("You have a multimedia message from %s. View it at %s", req.From, response.PreviewURL)
	if req.Subject != "" {
		text = fmt.Sprintf("MMS from %s: %s - %s", req.From, req.Subject, response.PreviewURL)
	}
	if s.sender == nil {
		response.Error = "SMS fallback is not configured (" + reason + ")"
		s.count("fallback", len(req.Content))
		s.recordCDR(ctx, req, "fallback", response.Error)
		return response, nil
	}
	var failures []string
	for _, to := range req.To {
		if err := s.sender.SendSMS(ctx, to, text); err != nil {
			failures = append(failures, to+": "+err.Error())
		}
	}
	if len(failures) > 0 {
		response.Error = "SMS fallback failed for " + strings.Join(failures, ", ")
	}
	s.count("fallback", len(req.Content))
	s.recordCDR(ctx, req, "fallback", response.Error)
	return response, nil
}

func rejected(response *proto.MMSResponse, err error) *proto.MMSResponse {
	response.Status = "rejected"
	response.Error = err.Error()
	return response
}

// Get returns message metadata.
func (s *Service) Get(messageID string) (*proto.MMSSubmit, error) {
	value, ok := s.messages.Get(messageID)
	if !ok {
		return nil, storage.ErrNotFound
	}
	message, ok := value.(*proto.MMSSubmit)
	if !ok {
		return nil, storage.ErrNotFound
	}
	return message, nil
}

// Media returns the stored payload for a message.
func (s *Service) Media(ctx context.Context, messageID string) ([]byte, string, error) {
	if s.store == nil {
		return nil, "", errors.New("mmsc: no media store")
	}
	data, contentType, err := s.store.Get(ctx, messageID)
	if err != nil {
		return nil, "", storage.ErrNotFound
	}
	return data, contentType, nil
}

// PreviewURL builds the public preview link for a message.
func (s *Service) PreviewURL(messageID string) string {
	base := s.cfg.PreviewBaseURL
	if base == "" {
		return messageID
	}
	if strings.Contains(base, "{id}") {
		return strings.ReplaceAll(base, "{id}", messageID)
	}
	return strings.TrimRight(base, "/") + "/" + messageID
}

func (s *Service) supported(contentType string) bool {
	if len(s.cfg.SupportedTypes) == 0 {
		ct := strings.ToLower(strings.TrimSpace(contentType))
		for _, prefix := range []string{"image/", "audio/", "video/", "text/plain", "application/smil"} {
			if strings.HasPrefix(ct, prefix) {
				return true
			}
		}
		return false
	}
	for _, allowed := range s.cfg.SupportedTypes {
		if strings.EqualFold(strings.TrimSpace(allowed), contentType) {
			return true
		}
	}
	return false
}

func (s *Service) count(status string, size int) {
	if s.metrics == nil {
		return
	}
	s.metrics.Inc("sigma_mmsc_messages_total", map[string]string{"status": status})
	s.metrics.Observe("sigma_mmsc_message_bytes", nil, float64(size))
}

func (s *Service) recordCDR(ctx context.Context, req *proto.MMSSubmit, result, errMessage string) {
	if s.recorder == nil {
		return
	}
	record := cdr.New(cdr.TypeMMS, "submit")
	record.MSISDN = strings.Join(req.To, ",")
	record.Result = result
	record.BytesIn = int64(len(req.Content))
	record.Metadata["message_id"] = req.MessageID
	record.Metadata["from"] = req.From
	record.Metadata["content_type"] = req.ContentType
	if errMessage != "" {
		record.Metadata["error"] = errMessage
	}
	_ = s.recorder.Record(ctx, record)
}
