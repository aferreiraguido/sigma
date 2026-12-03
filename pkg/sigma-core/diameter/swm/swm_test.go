package swm

import (
	"context"
	"testing"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

func TestESRESARoundTrip(t *testing.T) {
	esr := &ESR{
		SessionID:        "swm-sess-1",
		OriginHost:       "msc.example.com",
		OriginRealm:      "example.com",
		DestinationRealm: "example.com",
		IMEI:             "351234567890123",
		TerminalInformation: &TerminalInformation{
			SoftwareVersion: "1.2.3",
		},
	}
	avps, err := esr.Encode()
	if err != nil {
		t.Fatalf("encode ESR: %v", err)
	}
	decoded, err := DecodeESR(avps)
	if err != nil {
		t.Fatalf("decode ESR: %v", err)
	}
	if decoded.IMEI != esr.IMEI {
		t.Fatalf("imei mismatch: %q", decoded.IMEI)
	}
	if decoded.TerminalInformation == nil || decoded.TerminalInformation.SoftwareVersion != "1.2.3" {
		t.Fatalf("terminal information mismatch: %+v", decoded.TerminalInformation)
	}

	esa := &ESA{
		SessionID:       esr.SessionID,
		ResultCode:      ResultCodeSuccess,
		IMEI:            esr.IMEI,
		EquipmentStatus: EquipmentStatusBlacklist,
	}
	avps, err = esa.Encode()
	if err != nil {
		t.Fatalf("encode ESA: %v", err)
	}
	decodedESA, err := DecodeESA(avps)
	if err != nil {
		t.Fatalf("decode ESA: %v", err)
	}
	if decodedESA.EquipmentStatus != EquipmentStatusBlacklist {
		t.Fatalf("status mismatch: %d", decodedESA.EquipmentStatus)
	}
}

type fakeHandler struct {
	calls int
}

func (f *fakeHandler) HandleESR(_ context.Context, esr *ESR) (*ESA, error) {
	f.calls++
	return &ESA{
		SessionID:       esr.SessionID,
		ResultCode:      ResultCodeSuccess,
		IMEI:            esr.IMEI,
		EquipmentStatus: EquipmentStatusWhitelist,
	}, nil
}

func TestHandlerAndCache(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	fake := &fakeHandler{}
	handler := NewHandler(peer, fake, time.Minute)

	esr := &ESR{SessionID: "s1", IMEI: "351234567890123"}
	avps, _ := esr.Encode()
	for i := 0; i < 2; i++ {
		answer, err := handler.HandleRequest(context.Background(), &base.Message{
			CommandCode: CmdCodeESR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
		})
		if err != nil {
			t.Fatalf("ESR %d: %v", i, err)
		}
		decoded, err := DecodeESA(answer.AVPs)
		if err != nil {
			t.Fatalf("decode ESA: %v", err)
		}
		if decoded.EquipmentStatus != EquipmentStatusWhitelist {
			t.Fatalf("status mismatch: %d", decoded.EquipmentStatus)
		}
	}
	if fake.calls != 1 {
		t.Fatalf("expected cache hit, handler calls=%d", fake.calls)
	}
	if handler.Cache().Size() != 1 {
		t.Fatalf("expected one cache entry, got %d", handler.Cache().Size())
	}
}

func TestCacheExpiry(t *testing.T) {
	cache := NewCache(time.Millisecond)
	now := time.Now()
	cache.now = func() time.Time { return now }
	cache.Set("imei", EquipmentStatusGreylist)
	if _, ok := cache.Get("imei"); !ok {
		t.Fatal("expected cache hit")
	}
	cache.now = func() time.Time { return now.Add(time.Second) }
	if _, ok := cache.Get("imei"); ok {
		t.Fatal("expected cache miss after expiry")
	}
}

func TestStatusName(t *testing.T) {
	if StatusName(EquipmentStatusBlacklist) != "BLACK_LIST" {
		t.Fatal("unexpected status name")
	}
}
