package n20

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestSubscriptionDataCRUD(t *testing.T) {
	var methods []string
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		switch r.Method {
		case http.MethodPut:
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(SubscriptionData{Supi: "imsi-1", AmData: map[string]interface{}{"a": 1}})
		case http.MethodPatch:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	nudr := NewNudrClient(client)

	if err := nudr.CreateSubscriptionData(context.Background(), "imsi-1", &SubscriptionData{Supi: "imsi-1"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	data, err := nudr.GetSubscriptionData(context.Background(), "imsi-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if data.Supi != "imsi-1" {
		t.Fatalf("unexpected data: %+v", data)
	}
	if err := nudr.UpdateSubscriptionData(context.Background(), "imsi-1", sbaJSON.JsonPatch{{Op: "replace", Path: "/supi", Value: "imsi-2"}}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := nudr.DeleteSubscriptionData(context.Background(), "imsi-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(methods) != 4 {
		t.Fatalf("unexpected methods: %v", methods)
	}
}

func TestPolicyAndApplicationData(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/nudr-dr/v2/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(PolicyData{Supi: "imsi-1"})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	nudr := NewNudrClient(client)
	if err := nudr.CreatePolicyData(context.Background(), "imsi-1", &PolicyData{Supi: "imsi-1"}); err != nil {
		t.Fatalf("create policy: %v", err)
	}
	if _, err := nudr.GetPolicyData(context.Background(), "imsi-1"); err != nil {
		t.Fatalf("get policy: %v", err)
	}
	if err := nudr.CreateApplicationData(context.Background(), "imsi-1", "app-1", &AppData{ApplicationID: "app-1"}); err != nil {
		t.Fatalf("create app: %v", err)
	}
}
