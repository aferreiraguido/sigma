package gy

import (
	"context"
	"testing"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

func TestCCRRoundTrip(t *testing.T) {
	ccr := &CCR{
		SessionID:            "sess-1;1234;ocs.example.com",
		OriginHost:           "sgw.example.com",
		OriginRealm:          "example.com",
		DestinationRealm:     "example.com",
		CCRequestType:        CCRequestTypeInitial,
		CCRequestNumber:      1,
		ServiceContextID:     "32251@3gpp.org",
		RatingGroup:          10,
		ServiceIdentifier:    1,
		SubscriptionID:       &SubscriptionID{Type: SubscriptionIDTypeIMSI, Value: "001010000000001"},
		RequestedServiceUnit: &ServiceUnit{TimeQuota: 3600, VolumeQuota: 1 << 20},
	}

	avps, err := ccr.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := DecodeCCR(avps)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.SessionID != ccr.SessionID {
		t.Fatalf("session id mismatch: %q", decoded.SessionID)
	}
	if decoded.CCRequestType != CCRequestTypeInitial || decoded.CCRequestNumber != 1 {
		t.Fatalf("cc request fields mismatch: %+v", decoded)
	}
	if decoded.SubscriptionID == nil || decoded.SubscriptionID.Value != "001010000000001" {
		t.Fatalf("subscription id mismatch: %+v", decoded.SubscriptionID)
	}
	if decoded.RequestedServiceUnit == nil || decoded.RequestedServiceUnit.TimeQuota != 3600 {
		t.Fatalf("requested unit mismatch: %+v", decoded.RequestedServiceUnit)
	}
}

func TestCCARoundTrip(t *testing.T) {
	cca := &CCA{
		SessionID:          "sess-2",
		ResultCode:         ResultCodeSuccess,
		CCRequestType:      CCRequestTypeUpdate,
		CCRequestNumber:    2,
		RatingGroup:        10,
		GrantedServiceUnit: &ServiceUnit{TimeQuota: 600, VolumeQuota: 4096},
		ValidityTime:       300,
		QuotaHoldingTime:   60,
	}
	avps, err := cca.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := DecodeCCA(avps)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.ResultCode != ResultCodeSuccess {
		t.Fatalf("result code mismatch: %d", decoded.ResultCode)
	}
	if decoded.GrantedServiceUnit == nil || decoded.GrantedServiceUnit.VolumeQuota != 4096 {
		t.Fatalf("granted unit mismatch: %+v", decoded.GrantedServiceUnit)
	}
	if decoded.ValidityTime != 300 {
		t.Fatalf("validity mismatch: %d", decoded.ValidityTime)
	}
}

func TestQuotaManager(t *testing.T) {
	qm := NewQuotaManager()
	grant := &QuotaGrant{
		RatingGroup:  1,
		TimeQuota:    100 * time.Second,
		VolumeQuota:  1000,
		ValidityTime: time.Now().Add(time.Minute),
	}
	if err := qm.Grant("s1", grant); err != nil {
		t.Fatalf("grant: %v", err)
	}

	if _, err := qm.Consume("s1", 1, 40*time.Second, 400, 0); err != nil {
		t.Fatalf("consume: %v", err)
	}
	remTime, remVolume, _ := qm.Remaining("s1", 1)
	if remTime != 60*time.Second || remVolume != 600 {
		t.Fatalf("unexpected remaining quota: %v %d", remTime, remVolume)
	}

	if _, err := qm.Consume("s1", 1, 70*time.Second, 0, 0); err == nil {
		t.Fatal("expected time quota exceeded error")
	}
	if _, err := qm.Consume("s1", 2, 0, 0, 0); err == nil {
		t.Fatal("expected missing grant error")
	}

	qm.Release("s1")
	if _, ok := qm.GetGrant("s1", 1); ok {
		t.Fatal("grant should be released")
	}
}

type fakeHandler struct {
	initial int
	update  int
	term    int
	grant   *QuotaGrant
}

func (f *fakeHandler) HandleCCRInitial(_ context.Context, ccr *CCR) (*CCA, error) {
	f.initial++
	return &CCA{
		SessionID:          ccr.SessionID,
		ResultCode:         ResultCodeSuccess,
		CCRequestType:      ccr.CCRequestType,
		CCRequestNumber:    ccr.CCRequestNumber,
		RatingGroup:        ccr.RatingGroup,
		GrantedServiceUnit: &ServiceUnit{TimeQuota: 600},
		ValidityTime:       300,
	}, nil
}

func (f *fakeHandler) HandleCCRUpdate(_ context.Context, _ *Session, ccr *CCR) (*CCA, error) {
	f.update++
	return &CCA{
		SessionID:       ccr.SessionID,
		ResultCode:      ResultCodeSuccess,
		CCRequestType:   ccr.CCRequestType,
		CCRequestNumber: ccr.CCRequestNumber,
		RatingGroup:     ccr.RatingGroup,
	}, nil
}

func (f *fakeHandler) HandleCCRTerminate(_ context.Context, _ *Session, ccr *CCR) (*CCA, error) {
	f.term++
	return &CCA{
		SessionID:       ccr.SessionID,
		ResultCode:      ResultCodeSuccess,
		CCRequestType:   ccr.CCRequestType,
		CCRequestNumber: ccr.CCRequestNumber,
	}, nil
}

func TestHandlerLifecycle(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	fake := &fakeHandler{}
	handler := NewHandler(peer, fake)

	initial := &CCR{
		SessionID:            "sess-lifecycle",
		CCRequestType:        CCRequestTypeInitial,
		CCRequestNumber:      1,
		RatingGroup:          5,
		SubscriptionID:       &SubscriptionID{Type: SubscriptionIDTypeIMSI, Value: "001010000000002"},
		RequestedServiceUnit: &ServiceUnit{TimeQuota: 60},
	}
	avps, _ := initial.Encode()
	answer, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeCC, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	})
	if err != nil {
		t.Fatalf("initial: %v", err)
	}
	decoded, err := DecodeCCA(answer.AVPs)
	if err != nil {
		t.Fatalf("decode answer: %v", err)
	}
	if decoded.ResultCode != ResultCodeSuccess {
		t.Fatalf("unexpected result: %d", decoded.ResultCode)
	}
	if handler.SessionCount() != 1 {
		t.Fatalf("expected one session, got %d", handler.SessionCount())
	}
	if _, ok := handler.Quotas().GetGrant("sess-lifecycle", 5); !ok {
		t.Fatal("expected stored grant")
	}

	update := &CCR{SessionID: "sess-lifecycle", CCRequestType: CCRequestTypeUpdate, CCRequestNumber: 2, RatingGroup: 5}
	avps, _ = update.Encode()
	if _, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeCC, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}

	term := &CCR{SessionID: "sess-lifecycle", CCRequestType: CCRequestTypeTerm, CCRequestNumber: 3, RatingGroup: 5}
	avps, _ = term.Encode()
	if _, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeCC, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if handler.SessionCount() != 0 {
		t.Fatalf("expected session removed, got %d", handler.SessionCount())
	}
	if fake.initial != 1 || fake.update != 1 || fake.term != 1 {
		t.Fatalf("unexpected handler counts: %+v", fake)
	}
}

func TestHandlerUnknownSession(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	handler := NewHandler(peer, &fakeHandler{})
	update := &CCR{SessionID: "missing", CCRequestType: CCRequestTypeUpdate, CCRequestNumber: 1}
	avps, _ := update.Encode()
	answer, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeCC, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	found := false
	for _, a := range answer.AVPs {
		if a.Code == avp.AVPCodeResultCode {
			code, _ := a.GetUnsigned32()
			found = code == ResultCodeUnknownSessionID
		}
	}
	if !found {
		t.Fatal("expected UNKNOWN_SESSION_ID result code")
	}
}
