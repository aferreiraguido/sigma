package n26

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

func testClient(t *testing.T, handler http.Handler) *sbi.SBIClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client, err := sbi.NewSBIClient(&sbi.SBIConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("new SBI client: %v", err)
	}
	return client
}

func TestAppSessionLifecycle(t *testing.T) {
	var methods []string
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		switch r.Method {
		case http.MethodPost:
			_ = json.NewEncoder(w).Encode(AppSessionCreateResponse{AppSessionID: "app-sess-1"})
		case http.MethodPatch:
			_ = json.NewEncoder(w).Encode(AppSessionUpdateResponse{})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	pcf := NewNpcfClient(client)

	created, err := pcf.CreateAppSession(context.Background(), &AppSessionCreateRequest{
		Supi:   "imsi-1",
		Dnn:    "internet",
		SNssai: &sbaJSON.SNssai{SST: 1},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.AppSessionID != "app-sess-1" {
		t.Fatalf("unexpected session: %+v", created)
	}
	if _, err := pcf.UpdateAppSession(context.Background(), "app-sess-1", &AppSessionUpdateRequest{}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := pcf.DeleteAppSession(context.Background(), "app-sess-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(methods) != 3 {
		t.Fatalf("unexpected methods: %v", methods)
	}
}

func TestSelectNetworkSlice(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nnssf-nsselection/v2/network-slice-information" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("slice-info-request-for-registration") == "" {
			t.Errorf("missing query parameter")
		}
		_ = json.NewEncoder(w).Encode(SliceSelectionResponse{
			AllowedNssai: []sbaJSON.SNssai{{SST: 1, SD: "010203"}},
		})
	}))
	nssf := NewNnssfClient(client)
	resp, err := nssf.SelectNetworkSlice(context.Background(), map[string]string{
		"slice-info-request-for-registration": "sst=1",
	})
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if len(resp.AllowedNssai) != 1 || resp.AllowedNssai[0].SST != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestAppSessionValidation(t *testing.T) {
	if err := (&AppSessionCreateRequest{Dnn: "internet"}).Validate(); err == nil {
		t.Fatal("expected validation error")
	}
	if err := (&AppSessionCreateRequest{Supi: "imsi-1"}).Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}
