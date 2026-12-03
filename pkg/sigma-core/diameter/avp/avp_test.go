package avp

import (
	"bytes"
	"testing"
)

func TestBaseAVPCodes(t *testing.T) {
	cases := []struct {
		name string
		got  uint32
		want uint32
	}{
		{"Session-Id", AVPCodeSessionId, 263},
		{"Origin-Host", AVPCodeOriginHost, 264},
		{"Origin-Realm", AVPCodeOriginRealm, 296},
		{"Result-Code", AVPCodeResultCode, 268},
		{"Destination-Realm", AVPCodeDestinationRealm, 283},
		{"Destination-Host", AVPCodeDestinationHost, 293},
		{"Auth-Application-Id", AVPCodeAuthApplicationId, 258},
		{"Acct-Application-Id", AVPCodeAcctApplicationId, 259},
		{"Vendor-Specific-Application-Id", AVPCodeVendorSpecificAppId, 260},
		{"Vendor-Id", AVPCodeVendorId, 266},
		{"Auth-Session-State", AVPCodeAuthSessionState, 277},
		{"Auth-Request-Type", AVPCodeAuthRequestType, 274},
		{"CC-Request-Type", AVPCodeCCRequestType, 416},
		{"CC-Request-Number", AVPCodeCCRequestNumber, 415},
		{"CC-Sub-Session-Id", AVPCodeCCSubSessionId, 419},
		{"CC-Session-Failover", AVPCodeCCSessionFailover, 418},
		{"Time-Quota-Threshold", AVPCodeTimeQuotaThreshold, 868},
		{"Volume-Quota-Threshold", AVPCodeVolumeQuotaThreshold, 869},
		{"Quota-Holding-Time", AVPCodeQuotaHoldingTime, 871},
		{"Quota-Consumption-Time", AVPCodeQuotaConsumptionTime, 881},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Fatalf("%s: got %d, want %d", c.name, c.got, c.want)
		}
	}
}

func TestVendorAVPRoundTrip(t *testing.T) {
	original := NewVendorOctetStringAVP(AVPCodeIMEI, VendorID3GPP, []byte("351234567890123"), true)

	var buf bytes.Buffer
	if err := original.Encode(&buf); err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := Decode(&buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Code != AVPCodeIMEI {
		t.Fatalf("code mismatch: %d", decoded.Code)
	}
	if decoded.VendorID != VendorID3GPP {
		t.Fatalf("vendor mismatch: %d", decoded.VendorID)
	}
	if decoded.Flags&AVPFlagVendor == 0 {
		t.Fatal("V-bit not set")
	}
	if got := decoded.GetString(); got != "351234567890123" {
		t.Fatalf("data mismatch: %q", got)
	}
}

func TestGroupedVendorAVPRoundTrip(t *testing.T) {
	child := NewVendorUTF8StringAVP(AVPCodeSoftwareVersion, VendorID3GPP, "1.2.3", false)
	original := NewGroupedAVP(AVPCodeTerminalInformation, []*AVP{child}, VendorID3GPP, true)

	var buf bytes.Buffer
	if err := original.Encode(&buf); err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := Decode(&buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded.Children) != 1 {
		t.Fatalf("expected one child, got %d", len(decoded.Children))
	}
	if decoded.Children[0].Code != AVPCodeSoftwareVersion {
		t.Fatalf("child code mismatch: %d", decoded.Children[0].Code)
	}
	if decoded.Children[0].VendorID != VendorID3GPP {
		t.Fatalf("child vendor mismatch: %d", decoded.Children[0].VendorID)
	}
}

func TestIsGroupedAVP(t *testing.T) {
	if isGroupedAVP(AVPCodeRouteRecord, 0) {
		t.Fatal("Route-Record must not be treated as grouped")
	}
	if !isGroupedAVP(AVPCodeVendorSpecificAppId, 0) {
		t.Fatal("Vendor-Specific-Application-Id must be grouped")
	}
	if !isGroupedAVP(AVPCodeTerminalInformation, VendorID3GPP) {
		t.Fatal("Terminal-Information must be grouped")
	}
	if isGroupedAVP(AVPCodeIMEI, VendorID3GPP) {
		t.Fatal("IMEI must not be grouped")
	}
}
