package storage

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Equipment status values.
const (
	StatusWhite = "white"
	StatusGrey  = "grey"
	StatusBlack = "black"
)

// Equipment is an EIR equipment record.
type Equipment struct {
	ID           string     `json:"id,omitempty"`
	IMEI         string     `json:"imei"`
	IMEISV       string     `json:"imei_sv,omitempty"`
	Status       string     `json:"status"`
	TAC          string     `json:"tac,omitempty"`
	Manufacturer string     `json:"manufacturer,omitempty"`
	Model        string     `json:"model,omitempty"`
	DeviceType   string     `json:"device_type,omitempty"`
	ListReason   string     `json:"list_reason,omitempty"`
	ReportedBy   string     `json:"reported_by,omitempty"`
	ReportedAt   *time.Time `json:"reported_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at,omitempty"`
}

// StatusValue maps the EIR list name to the MAP/Diameter equipment status
// value (0 = white, 1 = grey, 2 = black).
func StatusValue(status string) int {
	switch strings.ToLower(status) {
	case StatusGrey, "gray", "greylist", "graylist":
		return 1
	case StatusBlack, "blacklist":
		return 2
	default:
		return 0
	}
}

// StatusName maps an equipment status value to its list name.
func StatusName(value int) string {
	switch value {
	case 1:
		return StatusGrey
	case 2:
		return StatusBlack
	default:
		return StatusWhite
	}
}

// NormalizeIMEI strips whitespace and separators from an IMEI.
func NormalizeIMEI(imei string) string {
	imei = strings.TrimSpace(imei)
	imei = strings.ReplaceAll(imei, " ", "")
	imei = strings.ReplaceAll(imei, "-", "")
	return imei
}

// TACFromIMEI returns the 8-digit type allocation code.
func TACFromIMEI(imei string) string {
	imei = NormalizeIMEI(imei)
	if len(imei) >= 8 {
		return imei[:8]
	}
	return imei
}

func normalizeEquipment(e *Equipment) error {
	if e == nil {
		return ErrInvalid
	}
	e.IMEI = NormalizeIMEI(e.IMEI)
	if !isDigits(e.IMEI) || len(e.IMEI) < 14 || len(e.IMEI) > 16 {
		return ErrInvalid
	}
	if e.Status == "" {
		e.Status = StatusWhite
	}
	e.Status = StatusName(StatusValue(e.Status))
	if e.TAC == "" {
		e.TAC = TACFromIMEI(e.IMEI)
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	e.UpdatedAt = time.Now().UTC()
	return nil
}

// EquipmentStore is the EIR equipment repository contract.
type EquipmentStore interface {
	Create(ctx context.Context, equipment *Equipment) error
	Get(ctx context.Context, imei string) (*Equipment, error)
	Update(ctx context.Context, equipment *Equipment) error
	Delete(ctx context.Context, imei string) error
	List(ctx context.Context) ([]*Equipment, error)
	Count(ctx context.Context) (int, error)
	BulkUpsert(ctx context.Context, equipment []*Equipment) (inserted, updated int, err error)
}

// MemoryEquipment is an in-memory EquipmentStore.
type MemoryEquipment struct {
	mu     sync.RWMutex
	byIMEI map[string]*Equipment
}

// NewMemoryEquipment creates an empty in-memory equipment store.
func NewMemoryEquipment() *MemoryEquipment {
	return &MemoryEquipment{byIMEI: make(map[string]*Equipment)}
}

func (m *MemoryEquipment) Create(_ context.Context, equipment *Equipment) error {
	if err := normalizeEquipment(equipment); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byIMEI[equipment.IMEI]; ok {
		return ErrConflict
	}
	m.byIMEI[equipment.IMEI] = cloneEquipment(equipment)
	return nil
}

func (m *MemoryEquipment) Get(_ context.Context, imei string) (*Equipment, error) {
	imei = NormalizeIMEI(imei)
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.byIMEI[imei]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneEquipment(e), nil
}

func (m *MemoryEquipment) Update(_ context.Context, equipment *Equipment) error {
	if err := normalizeEquipment(equipment); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.byIMEI[equipment.IMEI]
	if !ok {
		return ErrNotFound
	}
	equipment.CreatedAt = old.CreatedAt
	m.byIMEI[equipment.IMEI] = cloneEquipment(equipment)
	return nil
}

func (m *MemoryEquipment) Delete(_ context.Context, imei string) error {
	imei = NormalizeIMEI(imei)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byIMEI[imei]; !ok {
		return ErrNotFound
	}
	delete(m.byIMEI, imei)
	return nil
}

func (m *MemoryEquipment) List(_ context.Context) ([]*Equipment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Equipment, 0, len(m.byIMEI))
	for _, e := range m.byIMEI {
		out = append(out, cloneEquipment(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IMEI < out[j].IMEI })
	return out, nil
}

func (m *MemoryEquipment) Count(_ context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.byIMEI), nil
}

func (m *MemoryEquipment) BulkUpsert(ctx context.Context, equipment []*Equipment) (int, int, error) {
	inserted, updated := 0, 0
	for _, e := range equipment {
		if e == nil {
			continue
		}
		if err := normalizeEquipment(e); err != nil {
			return inserted, updated, err
		}
		m.mu.Lock()
		_, exists := m.byIMEI[e.IMEI]
		if exists {
			e.CreatedAt = m.byIMEI[e.IMEI].CreatedAt
			updated++
		} else {
			inserted++
		}
		m.byIMEI[e.IMEI] = cloneEquipment(e)
		m.mu.Unlock()
	}
	return inserted, updated, nil
}

func cloneEquipment(e *Equipment) *Equipment {
	cp := *e
	if e.ReportedAt != nil {
		t := *e.ReportedAt
		cp.ReportedAt = &t
	}
	return &cp
}

// CheckEquipment performs a lookup and returns the EIR check response. An
// unknown IMEI is reported as white (unknown devices are allowed by default in
// the SIGMA lab configuration).
func CheckEquipment(ctx context.Context, store EquipmentStore, imei string) *EquipmentCheckResult {
	imei = NormalizeIMEI(imei)
	result := &EquipmentCheckResult{
		IMEI:        imei,
		Status:      StatusWhite,
		StatusValue: 0,
		TAC:         TACFromIMEI(imei),
	}
	e, err := store.Get(ctx, imei)
	if err != nil {
		return result
	}
	result.Status = e.Status
	result.StatusValue = StatusValue(e.Status)
	result.Manufacturer = e.Manufacturer
	result.Model = e.Model
	result.DeviceType = e.DeviceType
	result.ListReason = e.ListReason
	return result
}

// EquipmentCheckResult is the internal representation of a CheckIMEI result.
type EquipmentCheckResult struct {
	IMEI         string
	Status       string
	StatusValue  int
	TAC          string
	Manufacturer string
	Model        string
	DeviceType   string
	ListReason   string
}
