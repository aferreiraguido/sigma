package storage

import (
	"context"
	"sort"
	"sync"
	"time"
)

// SMS record status values.
const (
	SMSStatusAccepted  = "accepted"
	SMSStatusSubmitted = "submitted"
	SMSStatusDelivered = "delivered"
	SMSStatusFailed    = "failed"
	SMSStatusExpired   = "expired"
	SMSStatusRejected  = "rejected"
)

// SMSRecord is the SMSC message journal entry.
type SMSRecord struct {
	MessageID   string     `json:"message_id"`
	Direction   string     `json:"direction"` // MT or MO
	Source      string     `json:"source"`
	Destination string     `json:"destination"`
	IMSI        string     `json:"imsi,omitempty"`
	MSCGT       string     `json:"msc_gt,omitempty"`
	Text        string     `json:"text,omitempty"`
	DCS         int        `json:"dcs"`
	Status      string     `json:"status"`
	ErrorCode   string     `json:"error_code,omitempty"`
	Segments    int        `json:"segments,omitempty"`
	SubmittedAt time.Time  `json:"submitted_at"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
	RawTPDU     []byte     `json:"raw_tpdu,omitempty"`
}

// MessageStore is the SMSC message journal contract.
type MessageStore interface {
	Save(ctx context.Context, record *SMSRecord) error
	Get(ctx context.Context, messageID string) (*SMSRecord, error)
	Update(ctx context.Context, record *SMSRecord) error
	List(ctx context.Context, limit int) ([]*SMSRecord, error)
	Count(ctx context.Context) (int, error)
}

// MemoryMessages is an in-memory MessageStore with bounded capacity.
type MemoryMessages struct {
	mu    sync.RWMutex
	items map[string]*SMSRecord
	order []string
	max   int
}

// NewMemoryMessages creates a message store; max <= 0 means unbounded.
func NewMemoryMessages(max int) *MemoryMessages {
	return &MemoryMessages{items: make(map[string]*SMSRecord), max: max}
}

func (m *MemoryMessages) Save(_ context.Context, record *SMSRecord) error {
	if record == nil || record.MessageID == "" {
		return ErrInvalid
	}
	if record.SubmittedAt.IsZero() {
		record.SubmittedAt = time.Now().UTC()
	}
	if record.Status == "" {
		record.Status = SMSStatusAccepted
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.items[record.MessageID]; !exists {
		m.order = append(m.order, record.MessageID)
		if m.max > 0 && len(m.order) > m.max {
			oldest := m.order[0]
			m.order = m.order[1:]
			delete(m.items, oldest)
		}
	}
	m.items[record.MessageID] = cloneSMSRecord(record)
	return nil
}

func (m *MemoryMessages) Get(_ context.Context, messageID string) (*SMSRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.items[messageID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSMSRecord(r), nil
}

func (m *MemoryMessages) Update(_ context.Context, record *SMSRecord) error {
	if record == nil || record.MessageID == "" {
		return ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[record.MessageID]; !ok {
		return ErrNotFound
	}
	m.items[record.MessageID] = cloneSMSRecord(record)
	return nil
}

func (m *MemoryMessages) List(_ context.Context, limit int) ([]*SMSRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*SMSRecord, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		r, ok := m.items[m.order[i]]
		if !ok {
			continue
		}
		out = append(out, cloneSMSRecord(r))
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryMessages) Count(_ context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.items), nil
}

func cloneSMSRecord(r *SMSRecord) *SMSRecord {
	cp := *r
	cp.RawTPDU = append([]byte(nil), r.RawTPDU...)
	if r.DeliveredAt != nil {
		t := *r.DeliveredAt
		cp.DeliveredAt = &t
	}
	return &cp
}

type ttlItem struct {
	value   interface{}
	expires time.Time
}

// TTLStore is a small generic TTL cache used for USSD dialog state and other
// short-lived node state.
type TTLStore struct {
	mu    sync.RWMutex
	items map[string]ttlItem
	max   int
}

// NewTTLStore creates a TTL cache; max <= 0 means unbounded.
func NewTTLStore(max int) *TTLStore {
	return &TTLStore{items: make(map[string]ttlItem), max: max}
}

// Set stores a value with a TTL.
func (s *TTLStore) Set(key string, value interface{}, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.max > 0 && len(s.items) >= s.max {
		s.evictOldestLocked()
	}
	s.items[key] = ttlItem{value: value, expires: time.Now().Add(ttl)}
}

// Get returns the value if present and not expired.
func (s *TTLStore) Get(key string) (interface{}, bool) {
	s.mu.RLock()
	item, ok := s.items[key]
	s.mu.RUnlock()
	if !ok || time.Now().After(item.expires) {
		if ok {
			s.Delete(key)
		}
		return nil, false
	}
	return item.value, true
}

// Delete removes a key.
func (s *TTLStore) Delete(key string) {
	s.mu.Lock()
	delete(s.items, key)
	s.mu.Unlock()
}

// Len returns the number of stored items.
func (s *TTLStore) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items)
}

// Cleanup removes expired entries.
func (s *TTLStore) Cleanup() int {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for key, item := range s.items {
		if now.After(item.expires) {
			delete(s.items, key)
			removed++
		}
	}
	return removed
}

func (s *TTLStore) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for key, item := range s.items {
		if oldestKey == "" || item.expires.Before(oldest) {
			oldestKey = key
			oldest = item.expires
		}
	}
	if oldestKey != "" {
		delete(s.items, oldestKey)
	}
}

// SortSMSRecords orders records by submission time descending.
func SortSMSRecords(records []*SMSRecord) {
	sort.Slice(records, func(i, j int) bool {
		return records[i].SubmittedAt.After(records[j].SubmittedAt)
	})
}
