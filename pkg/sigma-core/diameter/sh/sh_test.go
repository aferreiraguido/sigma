package sh

import (
	"context"
	"testing"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

func TestUDRUDARoundTrip(t *testing.T) {
	udr := &UDR{
		SessionID:         "sh-sess-1",
		OriginHost:        "as.example.com",
		OriginRealm:       "example.com",
		DestinationRealm:  "example.com",
		UserIdentity:      &UserIdentity{PublicIdentity: "sip:user@example.com", MSISDN: "15551234567"},
		DataReference:     []uint32{DataReferenceRepositoryData, DataReferenceLocationInformation},
		ServiceIndication: []string{"service-1"},
	}
	avps, err := udr.Encode()
	if err != nil {
		t.Fatalf("encode UDR: %v", err)
	}
	decoded, err := DecodeUDR(avps)
	if err != nil {
		t.Fatalf("decode UDR: %v", err)
	}
	if decoded.UserIdentity == nil || decoded.UserIdentity.MSISDN != "15551234567" {
		t.Fatalf("user identity mismatch: %+v", decoded.UserIdentity)
	}
	if len(decoded.DataReference) != 2 {
		t.Fatalf("data references mismatch: %v", decoded.DataReference)
	}

	uda := &UDA{
		SessionID:     udr.SessionID,
		ResultCode:    ResultCodeSuccess,
		UserData:      []byte(`{"repositoryData":{}}`),
		DataReference: udr.DataReference,
	}
	avps, err = uda.Encode()
	if err != nil {
		t.Fatalf("encode UDA: %v", err)
	}
	decodedUDA, err := DecodeUDA(avps)
	if err != nil {
		t.Fatalf("decode UDA: %v", err)
	}
	if string(decodedUDA.UserData) != `{"repositoryData":{}}` {
		t.Fatalf("user data mismatch: %q", decodedUDA.UserData)
	}
}

func TestPURPUA(t *testing.T) {
	pur := &PUR{
		SessionID:     "sh-sess-2",
		UserIdentity:  &UserIdentity{PublicIdentity: "sip:user@example.com"},
		DataReference: []uint32{DataReferenceRepositoryData},
		UserData:      []byte("updated"),
	}
	avps, err := pur.Encode()
	if err != nil {
		t.Fatalf("encode PUR: %v", err)
	}
	decoded, err := DecodePUR(avps)
	if err != nil {
		t.Fatalf("decode PUR: %v", err)
	}
	if string(decoded.UserData) != "updated" {
		t.Fatalf("user data mismatch: %q", decoded.UserData)
	}

	pua := &PUA{SessionID: pur.SessionID, ResultCode: ResultCodeSuccess}
	avps, _ = pua.Encode()
	decodedPUA, err := DecodePUA(avps)
	if err != nil {
		t.Fatalf("decode PUA: %v", err)
	}
	if decodedPUA.ResultCode != ResultCodeSuccess {
		t.Fatalf("unexpected result: %d", decodedPUA.ResultCode)
	}
}

func TestSNRSNA(t *testing.T) {
	snr := &SNR{
		SessionID:     "sh-sess-3",
		UserIdentity:  &UserIdentity{PublicIdentity: "sip:user@example.com"},
		DataReference: []uint32{DataReferenceUserState},
		SubsReqType:   SubsReqTypeSubscribe,
	}
	avps, err := snr.Encode()
	if err != nil {
		t.Fatalf("encode SNR: %v", err)
	}
	decoded, err := DecodeSNR(avps)
	if err != nil {
		t.Fatalf("decode SNR: %v", err)
	}
	if decoded.SubsReqType != SubsReqTypeSubscribe {
		t.Fatalf("subs req type mismatch: %d", decoded.SubsReqType)
	}

	sna := &SNA{
		SessionID:      snr.SessionID,
		ResultCode:     ResultCodeSuccess,
		SubscriptionID: "sub-1",
		ExpiryTime:     time.Now().Add(time.Hour).Truncate(time.Second),
	}
	avps, _ = sna.Encode()
	decodedSNA, err := DecodeSNA(avps)
	if err != nil {
		t.Fatalf("decode SNA: %v", err)
	}
	if decodedSNA.SubscriptionID != "sub-1" {
		t.Fatalf("subscription mismatch: %q", decodedSNA.SubscriptionID)
	}
}

type fakeHandler struct {
	udr int
	pur int
	snr int
	pnr int
}

func (f *fakeHandler) HandleUDR(_ context.Context, udr *UDR) (*UDA, error) {
	f.udr++
	return &UDA{SessionID: udr.SessionID, ResultCode: ResultCodeSuccess, UserData: []byte("data")}, nil
}

func (f *fakeHandler) HandlePUR(_ context.Context, pur *PUR) (*PUA, error) {
	f.pur++
	return &PUA{SessionID: pur.SessionID, ResultCode: ResultCodeSuccess}, nil
}

func (f *fakeHandler) HandleSNR(_ context.Context, snr *SNR) (*SNA, error) {
	f.snr++
	return &SNA{SessionID: snr.SessionID, ResultCode: ResultCodeSuccess, SubscriptionID: "sub-x"}, nil
}

func (f *fakeHandler) HandlePNR(_ context.Context, pnr *PNR) (*PNA, error) {
	f.pnr++
	return &PNA{SessionID: pnr.SessionID, ResultCode: ResultCodeSuccess}, nil
}

func TestHandlerDispatchAndSubscription(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	fake := &fakeHandler{}
	handler := NewHandler(peer, fake)

	udr := &UDR{SessionID: "s1", UserIdentity: &UserIdentity{PublicIdentity: "user"}, DataReference: []uint32{0}}
	avps, _ := udr.Encode()
	answer, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeUDR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	})
	if err != nil {
		t.Fatalf("UDR: %v", err)
	}
	if _, err := DecodeUDA(answer.AVPs); err != nil {
		t.Fatalf("decode UDA: %v", err)
	}

	snr := &SNR{SessionID: "s2", UserIdentity: &UserIdentity{PublicIdentity: "user"}, DataReference: []uint32{1}, SubsReqType: SubsReqTypeSubscribe}
	avps, _ = snr.Encode()
	if _, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeSNR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	}); err != nil {
		t.Fatalf("SNR: %v", err)
	}
	if handler.SubscriptionCount() != 1 {
		t.Fatalf("expected one subscription, got %d", handler.SubscriptionCount())
	}

	if fake.udr != 1 || fake.snr != 1 {
		t.Fatalf("unexpected dispatch counts: %+v", fake)
	}
}

func TestDataReferenceName(t *testing.T) {
	if DataReferenceName(DataReferenceLocationInformation) != "LocationInformation" {
		t.Fatal("unexpected data reference name")
	}
	if DataReferenceName(99) != "Unknown(99)" {
		t.Fatal("unexpected unknown data reference name")
	}
}
