package hlr

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/cx"
	"github.com/org/sigma/pkg/sigma-core/diameter/sh"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc := NewService(storage.NewMemorySubscribers(), []byte("test-secret"), nil, nil)
	if err := svc.Create(context.Background(), &proto.Subscriber{
		IMSI: "123456789012345", MSISDN: "15551234567", Status: "active",
		ServiceProfile: "default", RoamingAllowed: true,
		TeleserviceList: []string{"sms"},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	return svc
}

func TestAuthVectorsAndSRI(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	vectors, err := svc.Vectors(ctx, "123456789012345", 2, "EUTRAN")
	if err != nil {
		t.Fatalf("vectors: %v", err)
	}
	if len(vectors) != 2 {
		t.Fatalf("vectors = %d", len(vectors))
	}
	if len(vectors[0].RAND) != 16 || len(vectors[0].AUTN) != 16 || len(vectors[0].KASME) != 32 {
		t.Fatalf("unexpected vector lengths: %+v", vectors[0])
	}

	if routing, err := svc.SRIForSM(ctx, &proto.SRISMRequest{MSISDN: "15551234567"}); err != nil || routing.ErrorCode == 0 {
		t.Fatal("expected a routing failure before a location update")
	}
	if _, err := svc.UpdateLocation(ctx, &proto.UpdateLocationRequest{
		IMSI: "123456789012345", MSCGT: "15550002", VLRGT: "15550001", CellID: "5678",
	}); err != nil {
		t.Fatalf("update location: %v", err)
	}
	routing, err := svc.SRIForSM(ctx, &proto.SRISMRequest{MSISDN: "+1 555-123-4567"})
	if err != nil {
		t.Fatalf("sri-sm: %v", err)
	}
	if routing.IMSI != "123456789012345" || routing.MSCGT != "15550002" {
		t.Fatalf("routing = %+v", routing)
	}
	if _, err := svc.AuthInfo(ctx, &proto.AuthInfoRequest{IMSI: "123456789012345", Count: 1, VectorType: "GERAN"}); err != nil {
		t.Fatalf("auth info: %v", err)
	}
}

func TestCxAdapter(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	adapter := NewCxAdapter(svc, "hss.example.com", "example.com", false)

	aaa, err := adapter.HandleAAR(ctx, &cx.AAR{
		SessionID: "sess-1", UserName: "imsi-123456789012345", NumberOfVectors: 1,
		AuthRequestType: cx.AuthRequestTypeAuthorizeAuthenticate,
	})
	if err != nil {
		t.Fatalf("aar: %v", err)
	}
	if aaa.ResultCode != cx.ResultCodeSuccess || aaa.AuthenticationInfo == nil || len(aaa.AuthenticationInfo.EUTRAN) != 1 {
		t.Fatalf("aaa = %+v", aaa)
	}

	saa, err := adapter.HandleSAR(ctx, &cx.SAR{
		SessionID: "sess-1", UserName: "imsi-123456789012345", ServerAssignmentType: cx.ServerAssignmentTypeRegistration,
	})
	if err != nil || saa.ResultCode != cx.ResultCodeSuccess || len(saa.UserData) == 0 {
		t.Fatalf("saa = %+v err=%v", saa, err)
	}

	lia, err := adapter.HandleLIR(ctx, &cx.LIR{SessionID: "sess-2", UserName: "imsi-123456789012345"})
	if err != nil || lia.ResultCode != cx.ResultCodeSuccess {
		t.Fatalf("lia = %+v err=%v", lia, err)
	}
}

func TestShAdapter(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	adapter := NewShAdapter(svc, "hss.example.com", "example.com")
	identity := &sh.UserIdentity{MSISDN: "15551234567"}

	uda, err := adapter.HandleUDR(ctx, &sh.UDR{SessionID: "s", UserIdentity: identity, DataReference: []uint32{sh.DataReferenceRepositoryData}})
	if err != nil || uda.ResultCode != sh.ResultCodeSuccess || len(uda.UserData) == 0 {
		t.Fatalf("uda = %+v err=%v", uda, err)
	}

	sub, _ := svc.Get(ctx, "123456789012345")
	sub.ServiceProfile = "premium"
	payload, _ := json.Marshal(sub)
	pua, err := adapter.HandlePUR(ctx, &sh.PUR{SessionID: "s2", UserIdentity: identity, UserData: payload})
	if err != nil || pua.ResultCode != sh.ResultCodeSuccess {
		t.Fatalf("pua = %+v err=%v", pua, err)
	}
	updated, _ := svc.Get(ctx, "123456789012345")
	if updated.ServiceProfile != "premium" {
		t.Fatalf("service profile = %q", updated.ServiceProfile)
	}

	sna, err := adapter.HandleSNR(ctx, &sh.SNR{SessionID: "s3", UserIdentity: identity})
	if err != nil || sna.ResultCode != sh.ResultCodeSuccess || sna.SubscriptionID == "" {
		t.Fatalf("sna = %+v err=%v", sna, err)
	}
}

func TestRESTAPI(t *testing.T) {
	svc := newTestService(t)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	resp, err := http.Get(server.URL + "/subscribers/123456789012345")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	body := []byte(`{"imsi":"123456789012346","msisdn":"15551234568"}`)
	resp, err = http.Post(server.URL+"/subscribers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("post status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp, err = http.Post(server.URL+"/subscribers/123456789012345/auth", "application/json",
		bytes.NewReader([]byte(`{"count":2,"vector_type":"UTRAN"}`)))
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auth status = %d", resp.StatusCode)
	}
	var authResp proto.AuthInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
		t.Fatalf("decode auth: %v", err)
	}
	resp.Body.Close()
	if len(authResp.Vectors) != 2 || authResp.Vectors[0].Type != "UTRAN" {
		t.Fatalf("auth response = %+v", authResp)
	}

	resp, err = http.Get(server.URL + "/subscribers/000000000000000")
	if err != nil {
		t.Fatalf("missing: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}
