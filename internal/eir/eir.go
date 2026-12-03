// Package eir implements the SIGMA Equipment Identity Register service and
// the Diameter Swm adapter.
package eir

import (
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/swm"
)

// Service is the EIR business logic.
type Service struct {
	store    storage.EquipmentStore
	recorder *cdr.Recorder
	metrics  *observability.Registry
	now      func() time.Time
}

// NewService creates an EIR service. recorder and metrics may be nil.
func NewService(store storage.EquipmentStore, recorder *cdr.Recorder, metrics *observability.Registry) *Service {
	return &Service{store: store, recorder: recorder, metrics: metrics, now: time.Now}
}

// Store exposes the equipment repository.
func (s *Service) Store() storage.EquipmentStore { return s.store }

// Create stores a new equipment record.
func (s *Service) Create(ctx context.Context, equipment *storage.Equipment) error {
	if equipment == nil {
		return storage.ErrInvalid
	}
	if equipment.ReportedAt == nil {
		now := s.now().UTC()
		equipment.ReportedAt = &now
	}
	if err := s.store.Create(ctx, equipment); err != nil {
		return err
	}
	s.count("create")
	return nil
}

// Get loads equipment by IMEI.
func (s *Service) Get(ctx context.Context, imei string) (*storage.Equipment, error) {
	return s.store.Get(ctx, imei)
}

// Update replaces an equipment record.
func (s *Service) Update(ctx context.Context, equipment *storage.Equipment) error {
	if equipment == nil {
		return storage.ErrInvalid
	}
	if err := s.store.Update(ctx, equipment); err != nil {
		return err
	}
	s.count("update")
	return nil
}

// Delete removes an equipment record.
func (s *Service) Delete(ctx context.Context, imei string) error {
	if err := s.store.Delete(ctx, imei); err != nil {
		return err
	}
	s.count("delete")
	return nil
}

// List returns every equipment record.
func (s *Service) List(ctx context.Context) ([]*storage.Equipment, error) {
	return s.store.List(ctx)
}

// Count returns the number of records.
func (s *Service) Count(ctx context.Context) (int, error) {
	return s.store.Count(ctx)
}

// Check performs an IMEI check and records a CDR.
func (s *Service) Check(ctx context.Context, imei string) (*proto.EquipmentCheckResponse, error) {
	imei = storage.NormalizeIMEI(imei)
	if imei == "" || len(imei) < 14 {
		return nil, storage.ErrInvalid
	}
	result := storage.CheckEquipment(ctx, s.store, imei)
	response := &proto.EquipmentCheckResponse{
		IMEI:         result.IMEI,
		Status:       result.Status,
		StatusValue:  result.StatusValue,
		TAC:          result.TAC,
		Manufacturer: result.Manufacturer,
		Model:        result.Model,
		DeviceType:   result.DeviceType,
		Reason:       result.ListReason,
	}
	s.count("check_" + result.Status)
	if s.recorder != nil {
		record := cdr.New("equipment", "check_imei")
		record.IMEI = result.IMEI
		record.Result = result.Status
		record.Metadata["status_value"] = strconv.Itoa(result.StatusValue)
		_ = s.recorder.Record(ctx, record)
	}
	return response, nil
}

// BulkResult summarises a bulk import.
type BulkResult struct {
	Inserted int      `json:"inserted"`
	Updated  int      `json:"updated"`
	Failed   int      `json:"failed"`
	Errors   []string `json:"errors,omitempty"`
}

// Bulk imports equipment records, skipping invalid ones.
func (s *Service) Bulk(ctx context.Context, equipment []*storage.Equipment) *BulkResult {
	result := &BulkResult{}
	valid := make([]*storage.Equipment, 0, len(equipment))
	for _, e := range equipment {
		if e == nil {
			result.Failed++
			result.Errors = append(result.Errors, "nil equipment")
			continue
		}
		if e.Status == "" {
			e.Status = storage.StatusWhite
		}
		valid = append(valid, e)
	}
	inserted, updated, err := s.store.BulkUpsert(ctx, valid)
	result.Inserted = inserted
	result.Updated = updated
	if err != nil {
		result.Failed += len(valid) - inserted - updated
		result.Errors = append(result.Errors, err.Error())
	}
	s.count("bulk")
	return result
}

// ExportCSV writes the equipment list as CSV.
func (s *Service) ExportCSV(ctx context.Context) ([]byte, error) {
	items, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	writer := csv.NewWriter(&b)
	header := []string{"imei", "imei_sv", "status", "tac", "manufacturer", "model", "device_type", "list_reason", "reported_by"}
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	for _, e := range items {
		row := []string{e.IMEI, e.IMEISV, e.Status, e.TAC, e.Manufacturer, e.Model, e.DeviceType, e.ListReason, e.ReportedBy}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// ParseCSV imports equipment records from CSV data.
func ParseCSV(data []byte) ([]*storage.Equipment, error) {
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("eir: empty CSV")
	}
	index := map[string]int{}
	for i, name := range records[0] {
		index[strings.ToLower(strings.TrimSpace(name))] = i
	}
	if _, ok := index["imei"]; !ok {
		return nil, fmt.Errorf("eir: CSV must contain an imei column")
	}
	out := make([]*storage.Equipment, 0, len(records)-1)
	for _, row := range records[1:] {
		get := func(name string) string {
			if i, ok := index[name]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		imei := get("imei")
		if imei == "" {
			continue
		}
		out = append(out, &storage.Equipment{
			IMEI: imei, IMEISV: get("imei_sv"), Status: get("status"),
			Manufacturer: get("manufacturer"), Model: get("model"),
			DeviceType: get("device_type"), ListReason: get("list_reason"),
			ReportedBy: get("reported_by"),
		})
	}
	return out, nil
}

// SwmAdapter implements swm.ApplicationHandler on top of the EIR service.
type SwmAdapter struct {
	service     *Service
	originHost  string
	originRealm string
}

// NewSwmAdapter creates a Swm application handler.
func NewSwmAdapter(service *Service, originHost, originRealm string) *SwmAdapter {
	return &SwmAdapter{service: service, originHost: originHost, originRealm: originRealm}
}

// HandleESR answers an equipment status request.
func (a *SwmAdapter) HandleESR(ctx context.Context, esr *swm.ESR) (*swm.ESA, error) {
	imei := esr.IMEI
	if imei == "" {
		imei = esr.IMEISV
	}
	result, err := a.service.Check(ctx, imei)
	if err != nil {
		return &swm.ESA{
			SessionID: esr.SessionID, ResultCode: swm.ResultCodeInvalidAVPValue,
			OriginHost: a.originHost, OriginRealm: a.originRealm,
			ErrorMessage: err.Error(),
		}, nil
	}
	return &swm.ESA{
		SessionID: esr.SessionID, ResultCode: swm.ResultCodeSuccess,
		OriginHost: a.originHost, OriginRealm: a.originRealm,
		IMEI: result.IMEI, IMEISV: esr.IMEISV,
		EquipmentStatus: uint32(result.StatusValue),
	}, nil
}

func (s *Service) count(operation string) {
	if s.metrics == nil {
		return
	}
	s.metrics.Inc("sigma_eir_operations_total", map[string]string{"operation": operation})
	if n, err := s.store.Count(context.Background()); err == nil {
		s.metrics.SetGauge("sigma_eir_equipment", nil, float64(n))
	}
}
