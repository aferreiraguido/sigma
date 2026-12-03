package cx

import (
	"context"
	"testing"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

func TestAARAAARoundTrip(t *testing.T) {
	aar := &AAR{
		SessionID:        "cx-sess-1",
		OriginHost:       "mme.example.com",
		OriginRealm:      "example.com",
		DestinationRealm: "example.com",
		UserName:         "001010000000001@example.com",
		AuthRequestType:  AuthRequestTypeAuthorizeAuthenticate,
		AuthSessionState: AuthSessionStateStateMaintained,
		NumberOfVectors:  2,
	}
	avps, err := aar.Encode()
	if err != nil {
		t.Fatalf("encode AAR: %v", err)
	}
	decoded, err := DecodeAAR(avps)
	if err != nil {
		t.Fatalf("decode AAR: %v", err)
	}
	if decoded.UserName != aar.UserName || decoded.NumberOfVectors != 2 {
		t.Fatalf("unexpected AAR: %+v", decoded)
	}

	aaa := &AAA{
		SessionID:        aar.SessionID,
		ResultCode:       ResultCodeSuccess,
		UserName:         aar.UserName,
		AuthRequestType:  aar.AuthRequestType,
		AuthSessionState: aar.AuthSessionState,
		AuthenticationInfo: &AuthenticationInfo{
			EUTRAN: []*EUTRANVector{{
				ItemNumber: 1,
				RAND:       make([]byte, 16),
				XRES:       []byte{1, 2, 3, 4, 5, 6, 7, 8},
				AUTN:       make([]byte, 16),
				KASME:      make([]byte, 32),
			}},
		},
	}
	avps, err = aaa.Encode()
	if err != nil {
		t.Fatalf("encode AAA: %v", err)
	}
	decodedAAA, err := DecodeAAA(avps)
	if err != nil {
		t.Fatalf("decode AAA: %v", err)
	}
	if decodedAAA.ResultCode != ResultCodeSuccess {
		t.Fatalf("unexpected result: %d", decodedAAA.ResultCode)
	}
	if decodedAAA.AuthenticationInfo == nil || len(decodedAAA.AuthenticationInfo.EUTRAN) != 1 {
		t.Fatalf("missing EUTRAN vector: %+v", decodedAAA.AuthenticationInfo)
	}
	if got := decodedAAA.AuthenticationInfo.EUTRAN[0].XRES; len(got) != 8 || got[0] != 1 {
		t.Fatalf("vector mismatch: %v", got)
	}
}

func TestAllVectorTypes(t *testing.T) {
	info := &AuthenticationInfo{
		EUTRAN: []*EUTRANVector{{RAND: make([]byte, 16), AUTN: make([]byte, 16), KASME: make([]byte, 32)}},
		UTRAN:  []*UTRANVector{{RAND: make([]byte, 16), AUTN: make([]byte, 16), CK: make([]byte, 16), IK: make([]byte, 16)}},
		GERAN:  []*GERANVector{{RAND: make([]byte, 16), SRES: make([]byte, 4), Kc: make([]byte, 8)}},
	}
	avpValue := EncodeAuthenticationInfo(info)
	decoded := DecodeAuthenticationInfo(avpValue)
	if decoded.VectorCount() != 3 {
		t.Fatalf("expected 3 vectors, got %d", decoded.VectorCount())
	}
	if len(decoded.UTRAN[0].CK) != 16 || len(decoded.GERAN[0].Kc) != 8 {
		t.Fatalf("vector field mismatch: %+v", decoded)
	}
}

func TestSARSAA(t *testing.T) {
	sar := &SAR{
		SessionID:            "cx-sess-2",
		OriginHost:           "mme.example.com",
		OriginRealm:          "example.com",
		DestinationRealm:     "example.com",
		UserName:             "001010000000001",
		ServerName:           "hss.example.com",
		ServerAssignmentType: ServerAssignmentTypeRegistration,
		AuthSessionState:     AuthSessionStateStateMaintained,
	}
	avps, err := sar.Encode()
	if err != nil {
		t.Fatalf("encode SAR: %v", err)
	}
	decoded, err := DecodeSAR(avps)
	if err != nil {
		t.Fatalf("decode SAR: %v", err)
	}
	if decoded.ServerAssignmentType != ServerAssignmentTypeRegistration {
		t.Fatalf("unexpected SAR: %+v", decoded)
	}

	saa := &SAA{
		SessionID:  sar.SessionID,
		ResultCode: ResultCodeSuccess,
		UserName:   sar.UserName,
		ServerName: "hss.example.com",
		UserData:   []byte("profile"),
	}
	avps, err = saa.Encode()
	if err != nil {
		t.Fatalf("encode SAA: %v", err)
	}
	decodedSAA, err := DecodeSAA(avps)
	if err != nil {
		t.Fatalf("decode SAA: %v", err)
	}
	if string(decodedSAA.UserData) != "profile" {
		t.Fatalf("user data mismatch: %q", decodedSAA.UserData)
	}
}

type fakeHandler struct {
	aarCalls int
	sarCalls int
	lirCalls int
}

func (f *fakeHandler) HandleAAR(_ context.Context, aar *AAR) (*AAA, error) {
	f.aarCalls++
	return &AAA{
		SessionID:       aar.SessionID,
		ResultCode:      ResultCodeSuccess,
		UserName:        aar.UserName,
		AuthRequestType: aar.AuthRequestType,
		AuthenticationInfo: &AuthenticationInfo{
			EUTRAN: []*EUTRANVector{{RAND: make([]byte, 16), AUTN: make([]byte, 16), KASME: make([]byte, 32)}},
		},
	}, nil
}

func (f *fakeHandler) HandleSAR(_ context.Context, sar *SAR) (*SAA, error) {
	f.sarCalls++
	return &SAA{SessionID: sar.SessionID, ResultCode: ResultCodeSuccess, UserName: sar.UserName}, nil
}

func (f *fakeHandler) HandleLIR(_ context.Context, lir *LIR) (*LIA, error) {
	f.lirCalls++
	return &LIA{SessionID: lir.SessionID, ResultCode: ResultCodeSuccess, UserName: lir.UserName}, nil
}

func TestHandlerDispatch(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	fake := &fakeHandler{}
	handler := NewHandler(peer, fake)

	aar := &AAR{SessionID: "s1", UserName: "user", AuthRequestType: AuthRequestTypeAuthorizeAuthenticate}
	avps, _ := aar.Encode()
	answer, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeAAR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	})
	if err != nil {
		t.Fatalf("AAR: %v", err)
	}
	if _, err := DecodeAAA(answer.AVPs); err != nil {
		t.Fatalf("decode AAA: %v", err)
	}
	if handler.SessionCount() != 1 {
		t.Fatalf("expected one session, got %d", handler.SessionCount())
	}

	sar := &SAR{SessionID: "s2", UserName: "user", ServerAssignmentType: ServerAssignmentTypeRegistration}
	avps, _ = sar.Encode()
	if _, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeSAR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	}); err != nil {
		t.Fatalf("SAR: %v", err)
	}

	lir := &LIR{SessionID: "s3", UserName: "user"}
	avps, _ = lir.Encode()
	if _, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: CmdCodeLIR, ApplicationID: AppID, Flags: base.CmdFlagRequest, AVPs: avps,
	}); err != nil {
		t.Fatalf("LIR: %v", err)
	}
	if fake.aarCalls != 1 || fake.sarCalls != 1 || fake.lirCalls != 1 {
		t.Fatalf("unexpected dispatch counts: %+v", fake)
	}
}

func TestUnsupportedCommand(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	handler := NewHandler(peer, &fakeHandler{})
	answer, err := handler.HandleRequest(context.Background(), &base.Message{
		CommandCode: 9999, ApplicationID: AppID, Flags: base.CmdFlagRequest,
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if answer == nil {
		t.Fatal("expected an error answer")
	}
}

func TestSIPAuthDataItemRoundTrip(t *testing.T) {
	item := &SIPAuthDataItem{
		ItemNumber:             1,
		SIPAuthenticationScheme: "EAP-AKA",
		SIPServerName:          "hss.example.com",
		AuthenticationInfo: &AuthenticationInfo{
			EUTRAN: []*EUTRANVector{{
				ItemNumber: 1,
				RAND:       make([]byte, 16),
				XRES:       []byte{1, 2, 3, 4, 5, 6, 7, 8},
				AUTN:       make([]byte, 16),
				KASME:      make([]byte, 32),
			}},
		},
	}
	encodedAVP := EncodeSIPAuthDataItem(item)
	if encodedAVP == nil {
		t.Fatal("encode returned nil")
	}
	if encodedAVP.Code != AVPCodeSIPAuthDataItem {
		t.Fatalf("unexpected code: %d", encodedAVP.Code)
	}
	if encodedAVP.Flags&avp.AVPFlagVendor == 0 {
		t.Fatal("missing V-bit")
	}
	if encodedAVP.VendorID != avp.VendorID3GPP {
		t.Fatalf("unexpected vendor: %d", encodedAVP.VendorID)
	}
	decoded := DecodeSIPAuthDataItem(encodedAVP)
	if decoded == nil {
		t.Fatal("decode returned nil")
	}
	if decoded.ItemNumber != 1 || decoded.SIPAuthenticationScheme != "EAP-AKA" || decoded.SIPServerName != "hss.example.com" {
		t.Fatalf("item fields mismatch: %+v", decoded)
	}
	if decoded.AuthenticationInfo == nil || len(decoded.AuthenticationInfo.EUTRAN) != 1 {
		t.Fatal("missing embedded AuthenticationInfo")
	}
	if got := decoded.AuthenticationInfo.EUTRAN[0].XRES; len(got) != 8 || got[0] != 1 {
		t.Fatalf("vector mismatch: %v", got)
	}
}

func TestAAADualMode(t *testing.T) {
	// Test S6a style (AuthenticationInfo)
	aaaS6a := &AAA{
		SessionID:        "sess-1",
		ResultCode:       ResultCodeSuccess,
		AuthenticationInfo: &AuthenticationInfo{
			EUTRAN: []*EUTRANVector{{RAND: make([]byte, 16), XRES: []byte{1}, AUTN: make([]byte, 16), KASME: make([]byte, 32)}},
		},
	}
	avps, err := aaaS6a.Encode()
	if err != nil {
		t.Fatalf("encode S6a: %v", err)
	}
	decoded, err := DecodeAAA(avps)
	if err != nil {
		t.Fatalf("decode S6a: %v", err)
	}
	if decoded.AuthenticationInfo == nil || decoded.SIPAuthDataItem != nil {
		t.Fatalf("S6a: expected AuthenticationInfo, got SIPAuthDataItem")
	}

	// Test IMS Cx style (SIPAuthDataItem)
	aaaIMS := &AAA{
		SessionID: "sess-2",
		ResultCode: ResultCodeSuccess,
		SIPAuthDataItem: &SIPAuthDataItem{
			ItemNumber:             1,
			SIPAuthenticationScheme: "EAP-AKA",
			SIPServerName:          "hss.example.com",
			AuthenticationInfo: &AuthenticationInfo{
				EUTRAN: []*EUTRANVector{{RAND: make([]byte, 16), XRES: []byte{2}, AUTN: make([]byte, 16), KASME: make([]byte, 32)}},
			},
		},
	}
	avps, err = aaaIMS.Encode()
	if err != nil {
		t.Fatalf("encode IMS: %v", err)
	}
	decoded, err = DecodeAAA(avps)
	if err != nil {
		t.Fatalf("decode IMS: %v", err)
	}
	if decoded.SIPAuthDataItem == nil || decoded.AuthenticationInfo != nil {
		t.Fatalf("IMS: expected SIPAuthDataItem, got AuthenticationInfo")
	}
	if decoded.SIPAuthDataItem.AuthenticationInfo.EUTRAN[0].XRES[0] != 2 {
		t.Fatalf("IMS vector mismatch")
	}

	// Test both nil (should not panic)
	aaaEmpty := &AAA{SessionID: "sess-3", ResultCode: ResultCodeSuccess}
	avps, err = aaaEmpty.Encode()
	if err != nil {
		t.Fatalf("encode empty: %v", err)
	}
	decoded, err = DecodeAAA(avps)
	if err != nil {
		t.Fatalf("decode empty: %v", err)
	}
	if decoded.AuthenticationInfo != nil || decoded.SIPAuthDataItem != nil {
		t.Fatalf("empty: expected neither field")
	}
}
