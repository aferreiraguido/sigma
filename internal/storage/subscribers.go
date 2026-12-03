package storage

import (
	"context"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/org/sigma/internal/proto"
)

// SubscriberStore is the HLR subscriber repository contract.
type SubscriberStore interface {
	Create(ctx context.Context, subscriber *proto.Subscriber) error
	Get(ctx context.Context, imsi string) (*proto.Subscriber, error)
	GetByMSISDN(ctx context.Context, msisdn string) (*proto.Subscriber, error)
	Update(ctx context.Context, subscriber *proto.Subscriber) error
	Delete(ctx context.Context, imsi string) error
	List(ctx context.Context) ([]*proto.Subscriber, error)
	Count(ctx context.Context) (int, error)
}

// NormalizeMSISDN strips separators and a leading plus sign.
func NormalizeMSISDN(msisdn string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(msisdn) {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeSubscriber(s *proto.Subscriber) error {
	if s == nil {
		return ErrInvalid
	}
	s.IMSI = strings.TrimSpace(s.IMSI)
	s.MSISDN = NormalizeMSISDN(s.MSISDN)
	if s.IMSI == "" || !isDigits(s.IMSI) {
		return ErrInvalid
	}
	if s.MSISDN == "" || !isDigits(s.MSISDN) {
		return ErrInvalid
	}
	if s.Status == "" {
		s.Status = "active"
	}
	if s.ServiceProfile == "" {
		s.ServiceProfile = "default"
	}
	return nil
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// MemorySubscribers is an in-memory SubscriberStore.
type MemorySubscribers struct {
	mu       sync.RWMutex
	byIMSI   map[string]*proto.Subscriber
	byMSISDN map[string]string
}

// NewMemorySubscribers creates an empty in-memory subscriber store.
func NewMemorySubscribers() *MemorySubscribers {
	return &MemorySubscribers{
		byIMSI:   make(map[string]*proto.Subscriber),
		byMSISDN: make(map[string]string),
	}
}

func (m *MemorySubscribers) Create(_ context.Context, subscriber *proto.Subscriber) error {
	if err := normalizeSubscriber(subscriber); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byIMSI[subscriber.IMSI]; ok {
		return ErrConflict
	}
	if owner, ok := m.byMSISDN[subscriber.MSISDN]; ok && owner != subscriber.IMSI {
		return ErrConflict
	}
	m.byIMSI[subscriber.IMSI] = cloneSubscriber(subscriber)
	m.byMSISDN[subscriber.MSISDN] = subscriber.IMSI
	return nil
}

func (m *MemorySubscribers) Get(_ context.Context, imsi string) (*proto.Subscriber, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.byIMSI[imsi]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSubscriber(s), nil
}

func (m *MemorySubscribers) GetByMSISDN(_ context.Context, msisdn string) (*proto.Subscriber, error) {
	msisdn = NormalizeMSISDN(msisdn)
	m.mu.RLock()
	defer m.mu.RUnlock()
	imsi, ok := m.byMSISDN[msisdn]
	if !ok {
		return nil, ErrNotFound
	}
	s, ok := m.byIMSI[imsi]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSubscriber(s), nil
}

func (m *MemorySubscribers) Update(_ context.Context, subscriber *proto.Subscriber) error {
	if err := normalizeSubscriber(subscriber); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.byIMSI[subscriber.IMSI]
	if !ok {
		return ErrNotFound
	}
	if owner, ok := m.byMSISDN[subscriber.MSISDN]; ok && owner != subscriber.IMSI {
		return ErrConflict
	}
	if old.MSISDN != subscriber.MSISDN {
		delete(m.byMSISDN, old.MSISDN)
	}
	m.byIMSI[subscriber.IMSI] = cloneSubscriber(subscriber)
	m.byMSISDN[subscriber.MSISDN] = subscriber.IMSI
	return nil
}

func (m *MemorySubscribers) Delete(_ context.Context, imsi string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.byIMSI[imsi]
	if !ok {
		return ErrNotFound
	}
	delete(m.byIMSI, imsi)
	delete(m.byMSISDN, s.MSISDN)
	return nil
}

func (m *MemorySubscribers) List(_ context.Context) ([]*proto.Subscriber, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*proto.Subscriber, 0, len(m.byIMSI))
	for _, s := range m.byIMSI {
		out = append(out, cloneSubscriber(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IMSI < out[j].IMSI })
	return out, nil
}

func (m *MemorySubscribers) Count(_ context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.byIMSI), nil
}

func cloneSubscriber(s *proto.Subscriber) *proto.Subscriber {
	cp := *s
	cp.TeleserviceList = append([]string(nil), s.TeleserviceList...)
	cp.BearerServiceList = append([]string(nil), s.BearerServiceList...)
	cp.SSList = append([]string(nil), s.SSList...)
	if s.LastLocationUpdate != nil {
		t := *s.LastLocationUpdate
		cp.LastLocationUpdate = &t
	}
	return &cp
}

// SetLocation records a location update for a subscriber.
func SetLocation(ctx context.Context, store SubscriberStore, update *proto.UpdateLocationRequest) (*proto.Subscriber, error) {
	if update == nil || update.IMSI == "" {
		return nil, ErrInvalid
	}
	sub, err := store.Get(ctx, update.IMSI)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	sub.CurrentVLRGT = update.VLRGT
	sub.CurrentMSCGT = update.MSCGT
	sub.LocationAreaID = update.LocationAreaID
	sub.CellID = update.CellID
	sub.LastLocationUpdate = &now
	if err := store.Update(ctx, sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// SeedFromFile loads subscribers from a JSON file when it exists. It is used
// by lab images that ship a bootstrap dataset.
func SeedFromFile(ctx context.Context, store SubscriberStore, path string) (int, error) {
	if path == "" {
		return 0, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	var subscribers []*proto.Subscriber
	if err := jsonUnmarshal(data, &subscribers); err != nil {
		return 0, err
	}
	count := 0
	for _, sub := range subscribers {
		if err := store.Create(ctx, sub); err != nil && err != ErrConflict {
			return count, err
		}
		count++
	}
	return count, nil
}
