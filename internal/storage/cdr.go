package storage

import (
	"context"
	"sync"
	"time"

	"github.com/org/sigma/internal/proto"
)

// CDRFilter selects CDRs for reporting.
type CDRFilter struct {
	Type   string
	IMSI   string
	MSISDN string
	Since  time.Time
	Limit  int
}

// CDRStats aggregates stored CDRs.
type CDRStats struct {
	Total  int            `json:"total"`
	ByType map[string]int `json:"by_type"`
}

// CDRStore is the CDR persistence contract.
type CDRStore interface {
	Store(ctx context.Context, cdr *proto.CDR) error
	Query(ctx context.Context, filter CDRFilter) ([]*proto.CDR, error)
	Stats(ctx context.Context) (CDRStats, error)
}

// MemoryCDRs is a bounded in-memory CDR store, suitable for the lab and for
// unit tests. Production deployments should provide a PostgreSQL-backed
// implementation of CDRStore.
type MemoryCDRs struct {
	mu    sync.RWMutex
	items []*proto.CDR
	max   int
}

// NewMemoryCDRs creates a CDR store; max <= 0 defaults to 100000.
func NewMemoryCDRs(max int) *MemoryCDRs {
	if max <= 0 {
		max = 100000
	}
	return &MemoryCDRs{max: max}
}

// Store appends a CDR, evicting the oldest records when full.
func (m *MemoryCDRs) Store(_ context.Context, cdr *proto.CDR) error {
	if cdr == nil || cdr.ID == "" {
		return ErrInvalid
	}
	cp := *cdr
	if cp.Timestamp.IsZero() {
		cp.Timestamp = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = append(m.items, &cp)
	if len(m.items) > m.max {
		m.items = m.items[len(m.items)-m.max:]
	}
	return nil
}

// Query returns CDRs matching the filter, newest first.
func (m *MemoryCDRs) Query(_ context.Context, filter CDRFilter) ([]*proto.CDR, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*proto.CDR, 0)
	for i := len(m.items) - 1; i >= 0; i-- {
		cdr := m.items[i]
		if filter.Type != "" && cdr.Type != filter.Type {
			continue
		}
		if filter.IMSI != "" && cdr.IMSI != filter.IMSI {
			continue
		}
		if filter.MSISDN != "" && cdr.MSISDN != filter.MSISDN {
			continue
		}
		if !filter.Since.IsZero() && cdr.Timestamp.Before(filter.Since) {
			continue
		}
		cp := *cdr
		out = append(out, &cp)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, nil
}

// Stats aggregates CDRs by type.
func (m *MemoryCDRs) Stats(_ context.Context) (CDRStats, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	stats := CDRStats{Total: len(m.items), ByType: make(map[string]int)}
	for _, cdr := range m.items {
		stats.ByType[cdr.Type]++
	}
	return stats, nil
}

// Count returns the number of stored CDRs.
func (m *MemoryCDRs) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.items)
}
