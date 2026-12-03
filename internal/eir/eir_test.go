package eir

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/swm"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc := NewService(storage.NewMemoryEquipment(), nil, nil)
	if err := svc.Create(context.Background(), &storage.Equipment{
		IMEI: "351234567890123", Status: storage.StatusBlack, Manufacturer: "Acme",
		Model: "Lab", DeviceType: "phone", ListReason: "stolen",
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	return svc
}

func TestCheckAndSwm(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	result, err := svc.Check(ctx, "351234567890123")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if result.Status != storage.StatusBlack || result.StatusValue != 2 || result.TAC != "35123456" {
		t.Fatalf("result = %+v", result)
	}

	unknown, err := svc.Check(ctx, "359999999999999")
	if err != nil {
		t.Fatalf("unknown check: %v", err)
	}
	if unknown.Status != storage.StatusWhite {
		t.Fatalf("unknown status = %s", unknown.Status)
	}

	adapter := NewSwmAdapter(svc, "eir.example.com", "example.com")
	esa, err := adapter.HandleESR(ctx, &swm.ESR{SessionID: "s", IMEI: "351234567890123"})
	if err != nil || esa.ResultCode != swm.ResultCodeSuccess || esa.EquipmentStatus != 2 {
		t.Fatalf("esa = %+v err=%v", esa, err)
	}
}

func TestCSVImportExport(t *testing.T) {
	ctx := context.Background()
	svc := NewService(storage.NewMemoryEquipment(), nil, nil)
	items, err := ParseCSV([]byte("imei,status,manufacturer\n351234567890123,black,Acme\n351234567890124,white,Beta\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	result := svc.Bulk(ctx, items)
	if result.Inserted != 2 || result.Failed != 0 {
		t.Fatalf("bulk = %+v", result)
	}
	data, err := svc.ExportCSV(ctx)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !bytes.Contains(data, []byte("351234567890123")) {
		t.Fatalf("export = %s", data)
	}
}

func TestRESTAPI(t *testing.T) {
	svc := newTestService(t)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	body, _ := json.Marshal(map[string]string{"imei": "351234567890123"})
	resp, err := http.Post(server.URL+"/equipment/check", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("check status = %d", resp.StatusCode)
	}
	var result struct {
		Status      string `json:"status"`
		StatusValue int    `json:"status_value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if result.Status != storage.StatusBlack || result.StatusValue != 2 {
		t.Fatalf("result = %+v", result)
	}

	resp, err = http.Get(server.URL + "/equipment/export?format=csv")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("export status=%d type=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()
}
