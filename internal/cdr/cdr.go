// Package cdr implements the SIGMA CDR pipeline: producers record CDRs to a
// store and publish them on the internal bus; the processor consumes events,
// enriches them and persists the final record.
package cdr

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
	"github.com/rs/zerolog/log"
)

// Subject is the NATS subject carrying raw CDRs.
const Subject = "sigma.cdr"

// Type identifiers.
const (
	TypeSMS      = "sms"
	TypeUSSD     = "ussd"
	TypeMMS      = "mms"
	TypeDiameter = "diameter"
	TypeSBA      = "sba"
)

// Publisher publishes CDRs to an external sink.
type Publisher interface {
	Publish(ctx context.Context, cdr *proto.CDR) error
}

// NATSPublisher publishes CDRs as envelopes on the internal bus.
type NATSPublisher struct {
	bus     *bus.Bus
	subject string
	source  string
}

// NewNATSPublisher creates a NATS CDR publisher.
func NewNATSPublisher(b *bus.Bus, subject, source string) *NATSPublisher {
	if subject == "" {
		subject = Subject
	}
	return &NATSPublisher{bus: b, subject: subject, source: source}
}

// Publish implements Publisher.
func (p *NATSPublisher) Publish(_ context.Context, cdr *proto.CDR) error {
	if p.bus == nil {
		return errors.New("cdr: nil bus")
	}
	return p.bus.PublishEnvelope(p.subject, "cdr", p.source, cdr)
}

// MemoryPublisher keeps CDRs in memory; useful for tests and as a fallback
// when no bus is configured.
type MemoryPublisher struct {
	mu   sync.Mutex
	cdrs []*proto.CDR
}

// Publish implements Publisher.
func (m *MemoryPublisher) Publish(_ context.Context, cdr *proto.CDR) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *cdr
	m.cdrs = append(m.cdrs, &cp)
	return nil
}

// Records returns the recorded CDRs.
func (m *MemoryPublisher) Records() []*proto.CDR {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*proto.CDR(nil), m.cdrs...)
}

// Enricher mutates a CDR before persistence.
type Enricher func(*proto.CDR)

// Recorder writes CDRs to the store and publishes them.
type Recorder struct {
	store      storage.CDRStore
	publishers []Publisher
	enrichers  []Enricher
	mu         sync.RWMutex
}

// NewRecorder creates a CDR recorder. A nil store disables persistence.
func NewRecorder(store storage.CDRStore, publishers ...Publisher) *Recorder {
	return &Recorder{store: store, publishers: publishers}
}

// AddEnricher appends an enrichment function.
func (r *Recorder) AddEnricher(e Enricher) {
	r.mu.Lock()
	r.enrichers = append(r.enrichers, e)
	r.mu.Unlock()
}

// Record stores and publishes a CDR.
func (r *Recorder) Record(ctx context.Context, cdr *proto.CDR) error {
	if cdr == nil {
		return errors.New("cdr: nil record")
	}
	if cdr.ID == "" {
		cdr.ID = uuid.NewString()
	}
	if cdr.Timestamp.IsZero() {
		cdr.Timestamp = time.Now().UTC()
	}
	r.mu.RLock()
	enrichers := append([]Enricher(nil), r.enrichers...)
	publishers := append([]Publisher(nil), r.publishers...)
	r.mu.RUnlock()

	for _, enrich := range enrichers {
		enrich(cdr)
	}
	var firstErr error
	if r.store != nil {
		if err := r.store.Store(ctx, cdr); err != nil {
			firstErr = err
		}
	}
	for _, publisher := range publishers {
		if err := publisher.Publish(ctx, cdr); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// New builds a CDR with the common fields populated.
func New(cdrType, operation string) *proto.CDR {
	return &proto.CDR{
		ID:        uuid.NewString(),
		Type:      cdrType,
		Operation: operation,
		Timestamp: time.Now().UTC(),
		Metadata:  map[string]string{},
	}
}

// SMS creates an SMS CDR.
func SMS(operation, direction, msisdn, imsi, result string) *proto.CDR {
	c := New(TypeSMS, operation)
	c.MSISDN = msisdn
	c.IMSI = imsi
	c.Result = result
	c.Metadata["direction"] = direction
	return c
}

// USSD creates a USSD CDR.
func USSD(operation, msisdn, imsi, sessionID string) *proto.CDR {
	c := New(TypeUSSD, operation)
	c.MSISDN = msisdn
	c.IMSI = imsi
	c.Metadata["session_id"] = sessionID
	return c
}

// Processor consumes CDR envelopes from the bus and persists them.
type Processor struct {
	store     storage.CDRStore
	enrichers []Enricher
	bus       *bus.Bus
	sub       interface{ Unsubscribe() error }
}

// NewProcessor creates a CDR processor.
func NewProcessor(store storage.CDRStore, b *bus.Bus, enrichers ...Enricher) *Processor {
	return &Processor{store: store, bus: b, enrichers: enrichers}
}

// Start subscribes to the CDR subject.
func (p *Processor) Start(ctx context.Context) error {
	if p.bus == nil {
		return errors.New("cdr: nil bus")
	}
	sub, err := p.bus.Subscribe(Subject, func(_ context.Context, env *proto.Envelope) {
		var cdr proto.CDR
		if err := env.Decode(&cdr); err != nil {
			log.Error().Err(err).Msg("cdr: decode failed")
			return
		}
		p.handle(context.Background(), &cdr)
	})
	if err != nil {
		return err
	}
	p.sub = sub
	log.Info().Str("subject", Subject).Msg("CDR processor started")
	return nil
}

// Handle processes a CDR directly (also used by tests).
func (p *Processor) Handle(ctx context.Context, cdr *proto.CDR) error {
	return p.handle(ctx, cdr)
}

func (p *Processor) handle(ctx context.Context, cdr *proto.CDR) error {
	if cdr.ID == "" {
		cdr.ID = uuid.NewString()
	}
	if cdr.Timestamp.IsZero() {
		cdr.Timestamp = time.Now().UTC()
	}
	for _, enrich := range p.enrichers {
		enrich(cdr)
	}
	if p.store == nil {
		return nil
	}
	if err := p.store.Store(ctx, cdr); err != nil {
		log.Error().Err(err).Str("cdr_id", cdr.ID).Msg("cdr: store failed")
		return err
	}
	return nil
}

// DecodeCDR decodes a raw JSON CDR.
func DecodeCDR(data []byte) (*proto.CDR, error) {
	var cdr proto.CDR
	if err := json.Unmarshal(data, &cdr); err != nil {
		return nil, err
	}
	return &cdr, nil
}
