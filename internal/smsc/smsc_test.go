package smsc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/sms"
	"github.com/org/sigma/internal/storage"
)

type fakeLookup struct {
	response *proto.SRISMResponse
	err      error
	calls    int
}

func (f *fakeLookup) Lookup(_ context.Context, _ string) (*proto.SRISMResponse, error) {
	f.calls++
	return f.response, f.err
}

type fakeForwarder struct {
	requests []*proto.MTForwardSM
	err      error
}

func (f *fakeForwarder) ForwardMT(_ context.Context, req *proto.MTForwardSM) error {
	f.requests = append(f.requests, req)
	return f.err
}

func TestSubmitRoutesAndForwards(t *testing.T) {
	ctx := context.Background()
	journal := storage.NewMemoryMessages(100)
	lookup := &fakeLookup{response: &proto.SRISMResponse{IMSI: "123456789012345", MSCGT: "15550002", Network: "allowed"}}
	forward := &fakeForwarder{}
	svc := NewService(journal, lookup, forward, nil, nil)

	response, err := svc.Submit(ctx, &proto.SMSSubmit{
		Source: "+1 555 0001", Destination: "+1 (555) 123-4567", Text: "hello", DataCoding: 0,
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if response.Status != storage.SMSStatusAccepted || response.IMSI != "123456789012345" {
		t.Fatalf("response = %+v", response)
	}
	if lookup.calls != 1 || len(forward.requests) != 1 {
		t.Fatalf("lookup calls = %d forward = %d", lookup.calls, len(forward.requests))
	}
	mt := forward.requests[0]
	if mt.IMSI != "123456789012345" || mt.MSCGT != "15550002" || mt.Destination != "15551234567" || mt.Text != "hello" {
		t.Fatalf("mt = %+v", mt)
	}
	record, err := journal.Get(ctx, response.MessageID)
	if err != nil {
		t.Fatalf("get journal: %v", err)
	}
	if record.Direction != "MT" || record.Status != storage.SMSStatusAccepted || record.Destination != "15551234567" {
		t.Fatalf("record = %+v", record)
	}
}

func TestSubmitRouteFailure(t *testing.T) {
	journal := storage.NewMemoryMessages(10)
	lookup := &fakeLookup{response: &proto.SRISMResponse{ErrorCode: 1, Error: "unknown subscriber"}}
	forward := &fakeForwarder{}
	svc := NewService(journal, lookup, forward, nil, nil)

	response, err := svc.Submit(context.Background(), &proto.SMSSubmit{Destination: "15551234567", Text: "x"})
	if err == nil {
		t.Fatal("expected a routing error")
	}
	if response == nil || response.Status != storage.SMSStatusFailed {
		t.Fatalf("response = %+v", response)
	}
	if len(forward.requests) != 0 {
		t.Fatal("message must not be forwarded when routing fails")
	}
	record, err := journal.Get(context.Background(), response.MessageID)
	if err != nil || record.Status != storage.SMSStatusFailed || record.ErrorCode != "SRI_SM_1" {
		t.Fatalf("record = %+v err=%v", record, err)
	}
}

func TestMOAndDeliveryReport(t *testing.T) {
	ctx := context.Background()
	journal := storage.NewMemoryMessages(10)
	svc := NewService(journal, nil, nil, nil, nil)

	response, err := svc.HandleMO(ctx, &proto.SMSSubmit{Source: "15550001", Destination: "15559999", Text: "mo"})
	if err != nil {
		t.Fatalf("mo: %v", err)
	}
	if _, err := svc.Submit(ctx, &proto.SMSSubmit{MessageID: "mt-1", Destination: "15551234567", Text: "mt"}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := svc.DeliveryReport(ctx, &proto.SMSDeliveryReport{MessageID: "mt-1", Status: "DELIVRD"}); err != nil {
		t.Fatalf("report: %v", err)
	}
	record, err := journal.Get(ctx, "mt-1")
	if err != nil || record.Status != storage.SMSStatusDelivered || record.DeliveredAt == nil {
		t.Fatalf("record = %+v err=%v", record, err)
	}
	if response.MessageID == "" {
		t.Fatal("missing MO message id")
	}
}

func TestSMPPShortMessageCodec(t *testing.T) {
	packed := sms.Pack7Bit(sms.EncodeGSM7("hello"), nil)
	if got := DecodeShortMessage(0x00, packed); got != "hello" {
		t.Fatalf("gsm7 = %q", got)
	}
	encoded, coding := EncodeShortMessage(0x08, "caf\u00e9")
	if coding != 0x08 || DecodeShortMessage(coding, encoded) != "caf\u00e9" {
		t.Fatalf("ucs2 round trip failed: %q", DecodeShortMessage(coding, encoded))
	}
}

func TestHTTPAPI(t *testing.T) {
	svc := NewService(storage.NewMemoryMessages(10), nil, nil, nil, nil)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	body, _ := json.Marshal(&proto.SMSSubmit{Destination: "15551234567", Text: "hi"})
	resp, err := http.Post(server.URL+"/submit", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit status = %d", resp.StatusCode)
	}
	var submitted proto.SMSSubmitResponse
	if err := json.NewDecoder(resp.Body).Decode(&submitted); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()

	resp, err = http.Get(server.URL + "/messages/" + submitted.MessageID)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	report := bytes.NewReader([]byte(`{"status":"delivered"}`))
	resp, err = http.Post(server.URL+"/messages/"+submitted.MessageID+"/report", "application/json", report)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("report status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
}
