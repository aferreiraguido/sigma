package map3gpp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPack7Bit(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []byte
	}{
		{
			name:     "empty string",
			input:    "",
			expected: []byte{},
		},
		{
			name:  "simple USSD code",
			input: "*123#",
			// Using standard GSM 7-bit packing algorithm (bit stream)
			expected: []byte{0xAA, 0x98, 0x6C, 0x36, 0x02},
		},
		{
			name:     "menu text",
			input:    "1. Balance\n2. Data",
			expected: []byte{0x31, 0x17, 0x48, 0x18, 0x66, 0x87, 0xDD, 0xE3, 0xB2, 0x42, 0xE6, 0x02, 0x11, 0xC3, 0xF4, 0x30},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Pack7Bit(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestUnpack7Bit(t *testing.T) {
	tests := []struct {
		name     string
		input    []byte
		expected string
	}{
		{
			name:     "empty",
			input:    []byte{},
			expected: "",
		},
		{
			name:     "simple USSD code",
			input:    []byte{0xAA, 0x98, 0x6C, 0x36, 0x02},
			expected: "*123#",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Unpack7Bit(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestPackUnpackRoundTrip(t *testing.T) {
	inputs := []string{
		"*123#",
		"1. Balance\n2. Data\n3. Exit",
		"Hello World",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"0123456789",
	}

	for _, input := range inputs {
		packed := Pack7Bit(input)
		unpacked := Unpack7Bit(packed)
		assert.Equal(t, input, unpacked, "Round trip failed for: %s", input)
	}
}

func TestEncodeDecodeUSSDString(t *testing.T) {
	tests := []struct {
		name string
		text string
		dcs  byte
	}{
		{"GSM 7-bit default", "*123#", 0x0F},
		{"GSM 7-bit default alt", "*123#", 0x00},
		{"8-bit data", "Hello", 0x01},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded := EncodeUSSDString(tt.text, tt.dcs)
			decoded := DecodeUSSDString(encoded, tt.dcs)
			assert.Equal(t, tt.text, decoded)
		})
	}
}

func TestEncodeDecodeMSISDN(t *testing.T) {
	tests := []string{
		"15551234567",
		"+15551234567",
		"447911123456",
		"123456789012345",
	}

	for _, msisdn := range tests {
		encoded := EncodeMSISDN(msisdn)
		decoded := DecodeMSISDN(encoded)
		// Remove + prefix for comparison
		expected := msisdn
		if expected[0] == '+' {
			expected = expected[1:]
		}
		assert.Equal(t, expected, decoded, "MSISDN round trip failed for: %s", msisdn)
	}
}

func TestEncodeDecodeIMSI(t *testing.T) {
	tests := []string{
		"123456789012345",
		"310260123456789",
		"208011234567890",
	}

	for _, imsi := range tests {
		encoded := EncodeIMSI(imsi)
		decoded := DecodeIMSI(encoded)
		assert.Equal(t, imsi, decoded, "IMSI round trip failed for: %s", imsi)
	}
}

func TestSMSAddressEncoding(t *testing.T) {
	addr := &Address{
		Ton:  1,
		Npi:  1,
		Addr: "15551234567",
	}

	encoded := addr.Encode()
	decoded, err := DecodeAddress(encoded)
	require.NoError(t, err)
	assert.Equal(t, addr.Ton, decoded.Ton)
	assert.Equal(t, addr.Npi, decoded.Npi)
	assert.Equal(t, addr.Addr, decoded.Addr)
}

func TestSMSDeliverTPDU(t *testing.T) {
	oa := &Address{Ton: 1, Npi: 1, Addr: "15551234567"}
	ud := []byte{0x48, 0x65, 0x6C, 0x6C, 0x6F} // "Hello" in 7-bit

	tpdu, err := BuildSMSDeliverTPDU(oa, 0, 0x00, []byte{0x23, 0x12, 0x31, 0x04, 0x15, 0x30, 0x00}, ud)
	require.NoError(t, err)

	decoded, err := DecodeSMSDeliverTPDU(tpdu)
	require.NoError(t, err)

	assert.Equal(t, oa.Ton, decoded.TPOA.Ton)
	assert.Equal(t, oa.Npi, decoded.TPOA.Npi)
	assert.Equal(t, oa.Addr, decoded.TPOA.Addr)
	assert.Equal(t, byte(0), decoded.TPPID)
	assert.Equal(t, byte(0x00), decoded.TPDCS)
	assert.Equal(t, ud, decoded.TPUD)
}

func TestSMSSubmitTPDU(t *testing.T) {
	da := &Address{Ton: 1, Npi: 1, Addr: "15551234567"}
	ud := []byte{0x48, 0x65, 0x6C, 0x6C, 0x6F}

	tpdu, err := BuildSMSSubmitTPDU(da, 0, 0x00, 0xAA, ud)
	require.NoError(t, err)

	decoded, err := DecodeSMSSubmitTPDU(tpdu)
	require.NoError(t, err)

	assert.Equal(t, da.Ton, decoded.TPDA.Ton)
	assert.Equal(t, da.Npi, decoded.TPDA.Npi)
	assert.Equal(t, da.Addr, decoded.TPDA.Addr)
	assert.Equal(t, byte(0), decoded.TPPID)
	assert.Equal(t, byte(0x00), decoded.TPDCS)
	assert.Equal(t, ud, decoded.TPUD)
}

func TestMAPUSSDOperations(t *testing.T) {
	mapLayer := NewMAPLayer()

	// Test USSD Request encoding
	ussdReq, err := mapLayer.EncodeUSSDRequest(1, "*123#", 0x0F)
	require.NoError(t, err)
	assert.NotEmpty(t, ussdReq)

	// Test USSD Response encoding
	ussdResp, err := mapLayer.EncodeUSSDResponse(1, "1. Balance\n2. Data", 0x0F)
	require.NoError(t, err)
	assert.NotEmpty(t, ussdResp)
}

func TestMAPSMSOPerations(t *testing.T) {
	mapLayer := NewMAPLayer()

	// Test SRI-SM
	sriReq, err := mapLayer.EncodeSRIForSM(1, []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7}, []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7})
	require.NoError(t, err)
	assert.NotEmpty(t, sriReq)

	// Test MT-ForwardSM
	mtFsm, err := mapLayer.EncodeMTForwardSM(2, []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x34}, []byte{0x00, 0x01, 0x02})
	require.NoError(t, err)
	assert.NotEmpty(t, mtFsm)
}

func TestMAPHLROperations(t *testing.T) {
	mapLayer := NewMAPLayer()

	// Test InsertSubscriberData
	arg := &InsertSubscriberDataArg{
		IMSI:             []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x34},
		MSISDN:           []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7},
		Category:         4,
		SubscriberStatus: 0,
	}
	data, err := mapLayer.EncodeInsertSubscriberData(1, arg)
	require.NoError(t, err)
	assert.NotEmpty(t, data)

	// Test UpdateLocation
	locArg := &UpdateLocationArg{
		IMSI:           []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x34},
		LMSI:           []byte{0x11, 0x22, 0x33, 0x44},
		LocationAreaID: []byte{0x12, 0x34},
		VLRNumber:      []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7},
	}
	data, err = mapLayer.EncodeUpdateLocation(1, locArg)
	require.NoError(t, err)
	assert.NotEmpty(t, data)
}

func TestMAPEIROperations(t *testing.T) {
	mapLayer := NewMAPLayer()

	// Test CheckIMEI
	imei := []byte{0x35, 0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x33}
	checkIMEI, err := mapLayer.EncodeCheckIMEI(1, imei)
	require.NoError(t, err)
	assert.NotEmpty(t, checkIMEI)

	// Test CheckIMEI Response
	resp, err := mapLayer.EncodeCheckIMEResponse(1, EquipmentStatusWhiteList, imei)
	require.NoError(t, err)
	assert.NotEmpty(t, resp)
}

func TestSRIForSMRoundTrip(t *testing.T) {
	mapLayer := NewMAPLayer()

	msisdn := []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7}
	scAddr := []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7}

	// Encode
	req, err := mapLayer.EncodeSRIForSM(1, msisdn, scAddr)
	require.NoError(t, err)

	// Decode
	decoded, err := mapLayer.DecodeSRIForSM(req)
	require.NoError(t, err)
	assert.Equal(t, msisdn, decoded.MSISDN)
	assert.Equal(t, scAddr, decoded.ServiceCentreAddr)

	// Encode response
	_, err = mapLayer.EncodeSRIForSMResponse(1, []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x34}, []byte{0x91, 0x55, 0x51, 0x23, 0x45, 0x67, 0xF7})
	require.NoError(t, err)

	// Note: full response decode would need the same opCode handling
}

func TestMTForwardSMRoundTrip(t *testing.T) {
	mapLayer := NewMAPLayer()

	imsi := []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x34}
	tpdu := []byte{0x00, 0x01, 0x02, 0x03, 0x04}

	req, err := mapLayer.EncodeMTForwardSM(1, imsi, tpdu)
	require.NoError(t, err)

	decoded, err := mapLayer.DecodeMTForwardSM(req)
	require.NoError(t, err)
	assert.Equal(t, imsi, decoded.IMSI)
	assert.Equal(t, tpdu, decoded.TPDU)
}

func TestCheckIMEIRoundTrip(t *testing.T) {
	mapLayer := NewMAPLayer()

	imei := []byte{0x35, 0x12, 0x34, 0x56, 0x78, 0x90, 0x12, 0x33}

	req, err := mapLayer.EncodeCheckIMEI(1, imei)
	require.NoError(t, err)

	decoded, err := mapLayer.DecodeCheckIMEI(req)
	require.NoError(t, err)
	assert.Equal(t, imei, decoded.IMEI)

	resp, err := mapLayer.EncodeCheckIMEResponse(1, EquipmentStatusWhiteList, imei)
	require.NoError(t, err)

	decodedResp, err := mapLayer.DecodeCheckIMEResponse(resp)
	require.NoError(t, err)
	assert.Equal(t, EquipmentStatusWhiteList, decodedResp.EquipmentStatus)
	assert.Equal(t, imei, decodedResp.IMEI)
}
