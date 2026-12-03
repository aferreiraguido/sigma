package firewall

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// QuarantineEntry describes a quarantined identifier.
type QuarantineEntry struct {
	ID         string    `json:"id"`
	Identifier string    `json:"identifier"`
	Type       string    `json:"type"`
	Reason     string    `json:"reason,omitempty"`
	RuleID     string    `json:"rule_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Active     bool      `json:"active"`
}

// QuarantineManager tracks quarantined identifiers with TTL and bounded size.
type QuarantineManager struct {
	mu      sync.Mutex
	entries map[string]*QuarantineEntry
	max     int
	ttl     time.Duration
	now     func() time.Time
}

// NewQuarantineManager creates a quarantine table.
func NewQuarantineManager(maxEntries int, ttl time.Duration) *QuarantineManager {
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	return &QuarantineManager{entries: make(map[string]*QuarantineEntry), max: maxEntries, ttl: ttl, now: time.Now}
}

// SetClock overrides the manager clock (used by tests).
func (q *QuarantineManager) SetClock(now func() time.Time) { q.now = now }

// Quarantine adds or refreshes an entry.
func (q *QuarantineManager) Quarantine(entry *QuarantineEntry) error {
	if entry == nil || entry.Identifier == "" {
		return fmt.Errorf("firewall: quarantine identifier is required")
	}
	now := q.now()
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now
	}
	if entry.ExpiresAt.IsZero() {
		entry.ExpiresAt = now.Add(q.ttl)
	}
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("q-%d", now.UnixNano())
	}
	entry.Active = true

	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.entries[entry.Identifier]; !exists && len(q.entries) >= q.max {
		q.evictLocked()
	}
	cp := *entry
	q.entries[entry.Identifier] = &cp
	return nil
}

// QuarantineContext quarantines every strong identifier in the context.
func (q *QuarantineManager) QuarantineContext(ctx *InspectionContext, reason, ruleID string) error {
	if ctx == nil {
		return fmt.Errorf("firewall: nil context")
	}
	identifier, kind := primaryIdentifier(ctx)
	if identifier == "" {
		return fmt.Errorf("firewall: no quarantine identifier")
	}
	return q.Quarantine(&QuarantineEntry{Identifier: identifier, Type: kind, Reason: reason, RuleID: ruleID})
}

// IsQuarantined reports whether any identifier in the context is quarantined.
func (q *QuarantineManager) IsQuarantined(ctx *InspectionContext) bool {
	if ctx == nil {
		return false
	}
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, key := range quarantineKeys(ctx) {
		entry, ok := q.entries[key]
		if !ok {
			continue
		}
		if !entry.Active || now.After(entry.ExpiresAt) {
			delete(q.entries, key)
			continue
		}
		return true
	}
	return false
}

// Release removes an entry.
func (q *QuarantineManager) Release(identifier string) {
	q.mu.Lock()
	delete(q.entries, identifier)
	q.mu.Unlock()
}

// List returns active entries, newest first.
func (q *QuarantineManager) List() []*QuarantineEntry {
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*QuarantineEntry, 0, len(q.entries))
	for key, entry := range q.entries {
		if now.After(entry.ExpiresAt) {
			delete(q.entries, key)
			continue
		}
		cp := *entry
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Count returns the number of active entries.
func (q *QuarantineManager) Count() int {
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	count := 0
	for key, entry := range q.entries {
		if now.After(entry.ExpiresAt) {
			delete(q.entries, key)
			continue
		}
		count++
	}
	return count
}

func (q *QuarantineManager) evictLocked() {
	var oldestKey string
	var oldest time.Time
	for key, entry := range q.entries {
		if oldestKey == "" || entry.CreatedAt.Before(oldest) {
			oldestKey = key
			oldest = entry.CreatedAt
		}
	}
	if oldestKey != "" {
		delete(q.entries, oldestKey)
	}
}

func quarantineKeys(ctx *InspectionContext) []string {
	keys := make([]string, 0, 8)
	appendKey := func(k string) {
		if k != "" {
			keys = append(keys, k)
		}
	}
	appendKey(ctx.SourceIP)
	if ctx.OPC != 0 {
		appendKey(fmt.Sprintf("opc:%d", ctx.OPC))
	}
	if ctx.OriginHost != "" {
		appendKey("origin_host:" + ctx.OriginHost)
	}
	appendKey(ctx.IMSI)
	appendKey(ctx.MSISDN)
	appendKey(ctx.SUPI)
	appendKey(ctx.PEI)
	appendKey(ctx.Username)
	return keys
}

func primaryIdentifier(ctx *InspectionContext) (string, string) {
	switch {
	case ctx.SourceIP != "":
		return ctx.SourceIP, "ip"
	case ctx.OPC != 0:
		return fmt.Sprintf("opc:%d", ctx.OPC), "opc"
	case ctx.OriginHost != "":
		return "origin_host:" + ctx.OriginHost, "origin_host"
	case ctx.IMSI != "":
		return ctx.IMSI, "imsi"
	case ctx.MSISDN != "":
		return ctx.MSISDN, "msisdn"
	case ctx.SUPI != "":
		return ctx.SUPI, "supi"
	default:
		return "", ""
	}
}

// Honeypot produces plausible fake responses for quarantined traffic.
type Honeypot interface {
	Handle(ctx context.Context, ic *InspectionContext) (interface{}, error)
}

// SimpleHoneypot returns fabricated subscriber and equipment data.
type SimpleHoneypot struct {
	mu          sync.Mutex
	subscribers map[string]*FakeSubscriber
	equipment   map[string]*FakeEquipment
}

// FakeSubscriber is honeypot subscriber state.
type FakeSubscriber struct {
	IMSI     string `json:"imsi"`
	MSISDN   string `json:"msisdn"`
	MSCGT    string `json:"msc_gt"`
	VLRGT    string `json:"vlr_gt"`
	CellID   string `json:"cell_id,omitempty"`
	Location string `json:"location,omitempty"`
}

// FakeEquipment is honeypot equipment state.
type FakeEquipment struct {
	IMEI   string `json:"imei"`
	Status string `json:"status"`
	Model  string `json:"model,omitempty"`
}

// NewSimpleHoneypot creates a honeypot with a small deterministic dataset.
func NewSimpleHoneypot() *SimpleHoneypot {
	return &SimpleHoneypot{
		subscribers: map[string]*FakeSubscriber{
			"123456789012345": {IMSI: "123456789012345", MSISDN: "15551234567", MSCGT: "15550002", VLRGT: "15550001", CellID: "5678", Location: "lab"},
			"123456789012346": {IMSI: "123456789012346", MSISDN: "15551234568", MSCGT: "15550002", VLRGT: "15550001", CellID: "5679", Location: "lab"},
		},
		equipment: map[string]*FakeEquipment{
			"351234567890123": {IMEI: "351234567890123", Status: "white", Model: "Lab Phone"},
		},
	}
}

// Handle returns a fake response tailored to the protocol.
func (h *SimpleHoneypot) Handle(_ context.Context, ic *InspectionContext) (interface{}, error) {
	if ic == nil {
		return nil, fmt.Errorf("firewall: nil inspection context")
	}
	switch ic.Protocol {
	case "ss7":
		sub := h.subscriber(ic.IMSI, ic.MSISDN)
		return map[string]interface{}{
			"protocol": "ss7",
			"imsi":     sub.IMSI,
			"msisdn":   sub.MSISDN,
			"msc_gt":   sub.MSCGT,
			"vlr_gt":   sub.VLRGT,
			"cell_id":  sub.CellID,
			"location": sub.Location,
		}, nil
	case "diameter":
		sub := h.subscriber(ic.IMSI, ic.MSISDN)
		return map[string]interface{}{
			"protocol":   "diameter",
			"session_id": ic.SessionID,
			"user_name":  "imsi-" + sub.IMSI,
			"user_data": map[string]string{
				"imsi":   sub.IMSI,
				"msisdn": sub.MSISDN,
			},
		}, nil
	case "sba":
		sub := h.subscriber(ic.IMSI, ic.MSISDN)
		return map[string]interface{}{
			"protocol": "sba",
			"path":     ic.SBAPath,
			"supi":     "imsi-" + sub.IMSI,
			"gpsi":     "msisdn-" + sub.MSISDN,
		}, nil
	default:
		return nil, fmt.Errorf("firewall: unsupported honeypot protocol %q", ic.Protocol)
	}
}

// MarshalJSON returns the honeypot response as JSON bytes.
func (h *SimpleHoneypot) MarshalJSONResponse(ctx context.Context, ic *InspectionContext) ([]byte, error) {
	resp, err := h.Handle(ctx, ic)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resp)
}

func (h *SimpleHoneypot) subscriber(imsi, msisdn string) *FakeSubscriber {
	h.mu.Lock()
	defer h.mu.Unlock()
	if imsi != "" {
		if sub, ok := h.subscribers[imsi]; ok {
			return sub
		}
	}
	if msisdn != "" {
		for _, sub := range h.subscribers {
			if sub.MSISDN == msisdn {
				return sub
			}
		}
	}
	return &FakeSubscriber{IMSI: imsi, MSISDN: msisdn, MSCGT: "15550002", VLRGT: "15550001", Location: "lab"}
}
