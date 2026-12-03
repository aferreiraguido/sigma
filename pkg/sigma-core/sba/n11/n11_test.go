package n11

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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

func TestPDUSessionLifecycle(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nsmf-pdusession/v1/sm-contexts":
			_ = json.NewEncoder(w).Encode(CreatePDUSessionResponse{PduSessionID: 5, PduSessionType: "IPV4"})
		case "/nsmf-pdusession/v1/sm-contexts/5/modify":
			_ = json.NewEncoder(w).Encode(UpdatePDUSessionResponse{Cause: "OK"})
		case "/nsmf-pdusession/v1/sm-contexts/5/release":
			_ = json.NewEncoder(w).Encode(ReleasePDUSessionResponse{Cause: "OK"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	n11 := NewN11Client(client)

	created, err := n11.CreatePDUSession(context.Background(), &CreatePDUSessionRequest{Supi: "imsi-1", PduSessionID: 5, Dnn: "internet"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.PduSessionID != 5 {
		t.Fatalf("unexpected response: %+v", created)
	}
	if _, err := n11.UpdatePDUSession(context.Background(), 5, &UpdatePDUSessionRequest{}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := n11.ReleasePDUSession(context.Background(), 5, &ReleasePDUSessionRequest{}); err != nil {
		t.Fatalf("release: %v", err)
	}
}

func TestNamfTransferAndContext(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/namf-comm/v1/ue-contexts/ue-1/n1-n2-messages":
			_ = json.NewEncoder(w).Encode(N1N2MessageTransferResponse{Cause: "OK"})
		case r.URL.Path == "/namf-comm/v1/ue-contexts":
			_ = json.NewEncoder(w).Encode(UEContextCreateResponse{UeContextID: "ue-1"})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	namf := NewNamfClient(client)

	if _, err := namf.N1N2MessageTransfer(context.Background(), "ue-1", &N1N2MessageTransferRequest{}); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	ctx, err := namf.UEContextCreate(context.Background(), &UEContextCreateRequest{Supi: "imsi-1"})
	if err != nil {
		t.Fatalf("context create: %v", err)
	}
	if ctx.UeContextID != "ue-1" {
		t.Fatalf("unexpected context: %+v", ctx)
	}
	if err := namf.UEContextRelease(context.Background(), "ue-1", &UEContextReleaseRequest{}); err != nil {
		t.Fatalf("context release: %v", err)
	}
}
