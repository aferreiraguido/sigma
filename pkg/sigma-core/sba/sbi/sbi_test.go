package sbi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
)

func TestRequestSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nsmf-pdusession/v1/sm-contexts" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing Accept header")
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"pduSessionId": 5})
	}))
	defer srv.Close()

	client, err := NewSBIClient(&SBIConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	var out struct {
		PduSessionID int `json:"pduSessionId"`
	}
	if err := client.GetJSON(context.Background(), "/nsmf-pdusession/v1/sm-contexts", nil, &out); err != nil {
		t.Fatalf("get: %v", err)
	}
	if out.PduSessionID != 5 {
		t.Fatalf("unexpected response: %+v", out)
	}
}

func TestRequestProblemDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(sbaJSON.ProblemDetails{
			Status: 404,
			Cause:  sbaJSON.CauseUserNotFound,
			Detail: "SUPI not found",
		})
	}))
	defer srv.Close()

	client, _ := NewSBIClient(&SBIConfig{BaseURL: srv.URL})
	err := client.GetJSON(context.Background(), "/nudm-sdm/v2/imsi-1", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	problem, ok := err.(*sbaJSON.ProblemDetails)
	if !ok {
		t.Fatalf("expected ProblemDetails, got %T: %v", err, err)
	}
	if problem.Cause != sbaJSON.CauseUserNotFound || problem.Status != 404 {
		t.Fatalf("unexpected problem: %+v", problem)
	}
}

type fakeNRF struct {
	calls int
	url   string
}

func (f *fakeNRF) GetNFServiceURL(_ context.Context, _, _ string) (string, error) {
	f.calls++
	return f.url, nil
}

func TestServiceResolverCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}))
	defer srv.Close()

	base, _ := NewSBIClient(&SBIConfig{BaseURL: srv.URL})
	nrf := &fakeNRF{url: srv.URL}
	resolver := NewServiceResolver(base, nrf, time.Minute)

	client1, err := resolver.Resolve(context.Background(), "AMF", "namf-comm")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	client2, err := resolver.Resolve(context.Background(), "AMF", "namf-comm")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if client1 != client2 {
		t.Fatal("expected cached client")
	}
	if nrf.calls != 1 {
		t.Fatalf("expected one NRF call, got %d", nrf.calls)
	}

	resolver.Invalidate("AMF", "namf-comm")
	if _, err := resolver.Resolve(context.Background(), "AMF", "namf-comm"); err != nil {
		t.Fatalf("resolve after invalidate: %v", err)
	}
	if nrf.calls != 2 {
		t.Fatalf("expected two NRF calls, got %d", nrf.calls)
	}
}
