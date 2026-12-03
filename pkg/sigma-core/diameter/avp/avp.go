package avp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// AVP Header Flags (RFC 6733)
const (
	AVPFlagVendor    = 0x80 // V-bit: Vendor-Specific
	AVPFlagMandatory = 0x40 // M-bit: Mandatory
	AVPFlagProtected = 0x20 // P-bit: Protected (encryption)
	AVPFlagReserved  = 0x1F // Reserved bits
)

// AVP Base Structure
type AVP struct {
	Code     uint32
	Flags    uint8
	VendorID uint32
	Length   uint32
	Data     []byte
	Children []*AVP // For Grouped AVPs
	Decoded  interface{}
}

// AVP codes. The base protocol values come from RFC 6733 (and the RFCs that
// register NASREQ/credit-control AVPs); 3GPP values are taken from the
// vendor-10415 registry (TS 29.212, 29.229, 29.272, 29.328, 32.299).
const (
	// RFC 6733 base protocol AVPs.
	AVPCodeSessionId            = 263
	AVPCodeOriginHost           = 264
	AVPCodeOriginRealm          = 296
	AVPCodeDestinationRealm     = 283
	AVPCodeDestinationHost      = 293
	AVPCodeUserName             = 1
	AVPCodeResultCode           = 268
	AVPCodeProductName          = 269
	AVPCodeFirmwareRevision     = 267
	AVPCodeSupportedVendorId    = 265
	AVPCodeVendorId             = 266
	AVPCodeAuthApplicationId    = 258
	AVPCodeAcctApplicationId    = 259
	AVPCodeVendorSpecificAppId  = 260
	AVPCodeAuthSessionState     = 277
	AVPCodeErrorMessage         = 281
	AVPCodeErrorReportingHost   = 294
	AVPCodeFailedAVP            = 279
	AVPCodeMultiRoundTimeOut    = 272
	AVPCodeDisconnectCause      = 273
	AVPCodeReAuthRequestType    = 285
	AVPCodeTerminationCause     = 295
	AVPCodeOriginStateId        = 278
	AVPCodeRedirectHost         = 292
	AVPCodeRedirectHostUsage    = 261
	AVPCodeRedirectMaxCacheTime = 262
	AVPCodeProxyInfo            = 284
	AVPCodeRouteRecord          = 282
	AVPCodeAuthRequestType      = 274
	AVPCodeSessionTimeout       = 27
	AVPCodeIdleTimeout          = 28
	AVPCodeExperimentalResult   = 297

	// RFC 6733 accounting AVPs.
	AVPCodeAccountingRecordType       = 480
	AVPCodeAccountingRecordNumber     = 485
	AVPCodeAccountingSubSessionId     = 287
	AVPCodeAccountingInputOctets      = 363
	AVPCodeAccountingOutputOctets     = 364
	AVPCodeAccountingInputPackets     = 365
	AVPCodeAccountingOutputPackets    = 366
	AVPCodeAccountingRealtimeRequired = 483

	// RFC 4005 / 7155 NASREQ AVPs used by Gx.
	AVPCodeFramedIPAddress  = 8
	AVPCodeFramedIPv6Prefix = 97
	AVPCodeCalledStationId  = 30
	AVPCodeCallingStationId = 31
	AVPCodeNASPort          = 5
	AVPCodeNASPortType      = 61
	AVPCodeNASIPAddress     = 4

	// RFC 4006 / 8506 credit-control AVPs.
	AVPCodeCCRequestType                 = 416
	AVPCodeCCRequestNumber               = 415
	AVPCodeCCSubSessionId                = 419
	AVPCodeCCSessionFailover             = 418
	AVPCodeSubscriptionId                = 443
	AVPCodeSubscriptionIdType            = 450
	AVPCodeSubscriptionIdData            = 444
	AVPCodeServiceContextId              = 461
	AVPCodeRequestedServiceUnit          = 437
	AVPCodeGrantedServiceUnit            = 431
	AVPCodeUsedServiceUnit               = 446
	AVPCodeRatingGroup                   = 432
	AVPCodeServiceIdentifier             = 439
	AVPCodeMultipleServicesCreditControl = 456
	AVPCodeMultipleServicesIndicator     = 455
	AVPCodeFinalUnitIndication           = 430
	AVPCodeFinalUnitAction               = 449
	AVPCodeRedirectServer                = 434
	AVPCodeRedirectAddressType           = 433
	AVPCodeRedirectServerAddress         = 435
	AVPCodeValidityTime                  = 448
	AVPCodeCCTime                        = 420
	AVPCodeCCTotalOctets                 = 421
	AVPCodeCCInputOctets                 = 412
	AVPCodeCCOutputOctets                = 414
	AVPCodeCCServiceSpecificUnits        = 417
	AVPCodeTimeQuotaThreshold            = 868
	AVPCodeVolumeQuotaThreshold          = 869
	AVPCodeQuotaHoldingTime              = 871
	AVPCodeReportingReason               = 872
	AVPCodeQuotaConsumptionTime          = 881
	AVPCodeUserEquipmentInfo             = 458
	AVPCodeUserEquipmentInfoType         = 459
	AVPCodeUserEquipmentInfoValue        = 460
	AVPCodeRestrictionFilterRule         = 438
	AVPCodeQoSFinalUnitIndication        = 669

	// 3GPP vendor identifier.
	VendorID3GPP = 10415

	// 3GPP common AVPs.
	AVPCode3GPPIMSI                    = 1
	AVPCode3GPPChargingId              = 2
	AVPCode3GPPPDPType                 = 3
	AVPCode3GPPSGSNAddress             = 6
	AVPCode3GPPGGSNAddress             = 7
	AVPCode3GPPSelectionMode           = 12
	AVPCode3GPPChargingCharacteristics = 13
	AVPCode3GPPRATType                 = 21
	AVPCode3GPPUserLocationInfo        = 22
	AVPCode3GPPMSTimeZone              = 23
	AVPCodeMSISDN                      = 701

	// 3GPP TS 29.212 Gx AVPs.
	AVPCodeChargingRuleInstall      = 1001
	AVPCodeChargingRuleRemove       = 1002
	AVPCodeChargingRuleDefinition   = 1003
	AVPCodeChargingRuleBaseName     = 1004
	AVPCodeChargingRuleName         = 1005
	AVPCodeEventTrigger             = 1006
	AVPCodePrecedence               = 1010
	AVPCodeQoSInformation           = 1016
	AVPCodeChargingRuleReport       = 1018
	AVPCodePCCRuleStatus            = 1019
	AVPCodeRuleActivationTime       = 1043
	AVPCodeRuleDeactivationTime     = 1044
	AVPCodeFlowInformation          = 1058
	AVPCodeFlowDescription          = 507
	AVPCodeFlowDirection            = 1080
	AVPCodeFlowStatus               = 511
	AVPCodeFlowUsage                = 512
	AVPCodeMonitoringKey            = 1066
	AVPCodeQCI                      = 1028
	AVPCodeMaxRequestedBandwidthUL  = 516
	AVPCodeMaxRequestedBandwidthDL  = 515
	AVPCodeGuaranteedBitrateUL      = 1026
	AVPCodeGuaranteedBitrateDL      = 1025
	AVPCodeAPNAggregateMaxBitrateUL = 1041
	AVPCodeAPNAggregateMaxBitrateDL = 1040
	AVPCodeBearerIdentifier         = 1020
	AVPCodeBearerOperation          = 1021
	AVPCodeBearerControlMode        = 1023
	AVPCodeDefaultEPSBearerQoS      = 1049

	// 3GPP TS 29.229 Cx AVPs.
	AVPCodeVisitedNetworkId         = 600
	AVPCodePublicIdentity           = 601
	AVPCodeServerName               = 602
	AVPCodeServerCapabilities       = 603
	AVPCodeMandatoryCapability      = 604
	AVPCodeOptionalCapability       = 605
	AVPCodeUserData                 = 606
	AVPCodeSIPAuthenticationScheme  = 608
	AVPCodeSIPItemNumber            = 613
	AVPCodeServerAssignmentType     = 614
	AVPCodeUserDataAlreadyAvailable = 624
	AVPCodeConfidentialityKey       = 625
	AVPCodeIntegrityKey             = 626
	AVPCodeSupportedFeatures        = 628
	AVPCodeOriginatingRequest       = 633
	AVPCodeSessionPriority          = 650

	// 3GPP TS 29.272 S6a/S13 AVPs.
	AVPCodeSubscriptionData            = 1400
	AVPCodeTerminalInformation         = 1401
	AVPCodeIMEI                        = 1402
	AVPCodeSoftwareVersion             = 1403
	AVPCodeRequestedEUTRANAuthInfo     = 1408
	AVPCodeRequestedUTRANGERANAuthInfo = 1409
	AVPCodeNumberRequestedVectors      = 1410
	AVPCodeReSynchronizationInfo       = 1411
	AVPCodeAuthenticationInfo          = 1413
	AVPCodeEUTRANVector                = 1414
	AVPCodeUTRANVector                 = 1415
	AVPCodeGERANVector                 = 1416
	AVPCodeItemNumber                  = 1419
	AVPCodeEquipmentStatus             = 1445
	AVPCodeRAND                        = 1447
	AVPCodeXRES                        = 1448
	AVPCodeAUTN                        = 1449
	AVPCodeKASME                       = 1450
	AVPCodeKC                          = 1453
	AVPCodeSRES                        = 1454
	AVPCode3GPPIMEISV                  = 20

	// 3GPP TS 29.328 Sh AVPs.
	AVPCodeUserIdentity       = 700
	AVPCodeShUserData         = 702
	AVPCodeDataReference      = 703
	AVPCodeServiceIndication  = 704
	AVPCodeSubsReqType        = 705
	AVPCodeExpiryTime         = 709
	AVPCodeSendDataIndication = 710
	AVPCodeDSAITag            = 711
	AVPCodeRequestedNodes     = 713
	AVPCodeRepositoryData     = 715
	AVPCodeApplicationServer  = 836
	AVPCodeServiceInformation = 873
	AVPCodePSInformation      = 874
)

// AVP Type for data encoding
type AVPType int

const (
	AVPTypeOctetString AVPType = iota
	AVPTypeUTF8String
	AVPTypeDiameterIdentity
	AVPTypeDiameterURI
	AVPTypeTime
	AVPTypeAddress
	AVPTypeGrouped
	AVPTypeUnsigned32
	AVPTypeUnsigned64
	AVPTypeSigned32
	AVPTypeSigned64
	AVPTypeFloat32
	AVPTypeFloat64
	AVPTypeEnumerated
	AVPTypeIPFilterRule
)

// Encode writes the AVP to a writer
func (a *AVP) Encode(w io.Writer) error {
	// Calculate length
	dataLen := uint32(len(a.Data))
	headerLen := uint32(8) // Code(4) + Flags+Length(3) + Reserved(1)
	if a.Flags&AVPFlagVendor != 0 {
		headerLen += 4 // Vendor-ID
	}
	// The AVP Length field covers the header and data but excludes padding.
	totalLen := headerLen + dataLen

	// Padding to 4-byte boundary
	padding := (4 - (totalLen % 4)) % 4

	// Check length fits in 24 bits
	if totalLen > 0xFFFFFF {
		return errors.New("AVP length exceeds 24 bits")
	}

	// Write Code (4 bytes)
	if err := binary.Write(w, binary.BigEndian, a.Code); err != nil {
		return err
	}

	// Write Flags (1 byte) followed by Length (3 bytes).
	if err := binary.Write(w, binary.BigEndian, a.Flags); err != nil {
		return err
	}
	if err := writeUint24(w, totalLen); err != nil {
		return err
	}

	// Write Vendor-ID if V-bit set
	if a.Flags&AVPFlagVendor != 0 {
		if err := binary.Write(w, binary.BigEndian, a.VendorID); err != nil {
			return err
		}
	}

	// Write Data
	if _, err := w.Write(a.Data); err != nil {
		return err
	}

	// Write padding
	if padding > 0 {
		pad := make([]byte, padding)
		if _, err := w.Write(pad); err != nil {
			return err
		}
	}

	return nil
}

// Decode reads an AVP from a reader
func Decode(r io.Reader) (*AVP, error) {
	// Read Code (4 bytes)
	var code uint32
	if err := binary.Read(r, binary.BigEndian, &code); err != nil {
		return nil, err
	}

	// Read Flags (1 byte) followed by Length (3 bytes).
	var flags uint8
	if err := binary.Read(r, binary.BigEndian, &flags); err != nil {
		return nil, err
	}
	length, err := readUint24(r)
	if err != nil {
		return nil, err
	}

	if length < 8 {
		return nil, errors.New("AVP length too small")
	}

	// Read Vendor-ID if V-bit set
	var vendorID uint32
	if flags&AVPFlagVendor != 0 {
		if err := binary.Read(r, binary.BigEndian, &vendorID); err != nil {
			return nil, err
		}
	}

	// Calculate data length
	headerLen := 8
	if flags&AVPFlagVendor != 0 {
		headerLen = 12
	}
	dataLen := int(length - uint32(headerLen))
	if dataLen < 0 {
		return nil, errors.New("AVP length smaller than header")
	}

	// Read Data
	data := make([]byte, dataLen)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}

	// Read padding
	padding := (4 - (int(length) % 4)) % 4
	if padding > 0 {
		pad := make([]byte, padding)
		if _, err := io.ReadFull(r, pad); err != nil {
			return nil, err
		}
	}

	avp := &AVP{
		Code:     code,
		Flags:    flags,
		VendorID: vendorID,
		Length:   length,
		Data:     data,
	}

	// If Grouped, decode children
	if isGroupedAVP(code, vendorID) {
		children, err := decodeGrouped(data)
		if err != nil {
			log.Warn().Err(err).Uint32("code", code).Uint32("vendor", vendorID).Msg("Failed to decode grouped AVP")
		} else {
			avp.Children = children
		}
	}

	return avp, nil
}

// decodeGrouped decodes a Grouped AVP's children
func decodeGrouped(data []byte) ([]*AVP, error) {
	var children []*AVP
	r := newBytesReader(data)

	for r.Len() > 0 {
		avp, err := Decode(r)
		if err != nil {
			return nil, err
		}
		children = append(children, avp)
	}

	return children, nil
}

// grouped3GPP is the set of vendor-10415 AVP codes whose base type is Grouped.
// Keeping this explicit avoids mis-decoding scalar 3GPP AVPs as grouped.
var grouped3GPP = map[uint32]struct{}{
	603: {}, 628: {}, 700: {}, 715: {}, 836: {}, 873: {},
	1001: {}, 1002: {}, 1003: {}, 1016: {}, 1018: {}, 1049: {}, 1058: {},
	1400: {}, 1401: {}, 1408: {}, 1409: {}, 1411: {}, 1413: {}, 1414: {}, 1415: {}, 1416: {},
	1600: {}, 1601: {},
}

// isGroupedAVP checks if an AVP code represents a Grouped type.
func isGroupedAVP(code, vendorID uint32) bool {
	if vendorID == VendorID3GPP {
		_, ok := grouped3GPP[code]
		return ok
	}
	if vendorID != 0 {
		return false
	}
	switch code {
	case AVPCodeVendorSpecificAppId, // 260
		AVPCodeFailedAVP,                     // 279
		AVPCodeProxyInfo,                     // 284
		AVPCodeExperimentalResult,            // 297
		AVPCodeFinalUnitIndication,           // 430
		AVPCodeGrantedServiceUnit,            // 431
		AVPCodeRedirectServer,                // 434
		AVPCodeRequestedServiceUnit,          // 437
		AVPCodeSubscriptionId,                // 443
		AVPCodeUsedServiceUnit,               // 446
		AVPCodeMultipleServicesCreditControl, // 456
		AVPCodeUserEquipmentInfo:             // 458
		return true
	}
	return false
}

// bytesReader implements io.Reader for []byte
type bytesReader struct {
	data []byte
	pos  int
}

func newBytesReader(data []byte) *bytesReader {
	return &bytesReader{data: data}
}

// NewBytesReader creates a new bytes reader for decoding AVPs
func NewBytesReader(data []byte) *bytesReader {
	return newBytesReader(data)
}

func (b *bytesReader) Read(p []byte) (n int, err error) {
	if b.pos >= len(b.data) {
		return 0, io.EOF
	}
	n = copy(p, b.data[b.pos:])
	b.pos += n
	return n, nil
}

func (b *bytesReader) Len() int {
	return len(b.data) - b.pos
}

// writeUint24 writes a 24-bit unsigned integer
func writeUint24(w io.Writer, v uint32) error {
	buf := []byte{
		byte(v >> 16),
		byte(v >> 8),
		byte(v),
	}
	_, err := w.Write(buf)
	return err
}

// readUint24 reads a 24-bit unsigned integer
func readUint24(r io.Reader) (uint32, error) {
	buf := make([]byte, 3)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, err
	}
	return uint32(buf[0])<<16 | uint32(buf[1])<<8 | uint32(buf[2]), nil
}

// Helper functions to create common AVPs.

// NewAVP builds an AVP from raw data.
func NewAVP(code uint32, data []byte, mandatory bool) *AVP {
	return NewVendorAVP(code, 0, data, mandatory)
}

// NewVendorAVP builds an AVP from raw data, setting the V-bit when vendorID is
// non-zero.
func NewVendorAVP(code, vendorID uint32, data []byte, mandatory bool) *AVP {
	flags := uint8(0)
	if mandatory {
		flags |= AVPFlagMandatory
	}
	if vendorID != 0 {
		flags |= AVPFlagVendor
	}
	return &AVP{
		Code:     code,
		Flags:    flags,
		VendorID: vendorID,
		Data:     data,
	}
}

// NewUTF8StringAVP creates a UTF8String AVP.
func NewUTF8StringAVP(code uint32, value string, mandatory bool) *AVP {
	return NewVendorUTF8StringAVP(code, 0, value, mandatory)
}

// NewVendorUTF8StringAVP creates a vendor-specific UTF8String AVP.
func NewVendorUTF8StringAVP(code, vendorID uint32, value string, mandatory bool) *AVP {
	return NewVendorAVP(code, vendorID, []byte(value), mandatory)
}

// NewOctetStringAVP creates an OctetString AVP.
func NewOctetStringAVP(code uint32, value []byte, mandatory bool) *AVP {
	return NewVendorOctetStringAVP(code, 0, value, mandatory)
}

// NewVendorOctetStringAVP creates a vendor-specific OctetString AVP.
func NewVendorOctetStringAVP(code, vendorID uint32, value []byte, mandatory bool) *AVP {
	return NewVendorAVP(code, vendorID, value, mandatory)
}

// NewUnsigned32AVP creates an Unsigned32 AVP.
func NewUnsigned32AVP(code uint32, value uint32, mandatory bool) *AVP {
	return NewVendorUnsigned32AVP(code, 0, value, mandatory)
}

// NewVendorUnsigned32AVP creates a vendor-specific Unsigned32 AVP.
func NewVendorUnsigned32AVP(code, vendorID uint32, value uint32, mandatory bool) *AVP {
	data := make([]byte, 4)
	binary.BigEndian.PutUint32(data, value)
	return NewVendorAVP(code, vendorID, data, mandatory)
}

// NewUnsigned64AVP creates an Unsigned64 AVP.
func NewUnsigned64AVP(code uint32, value uint64, mandatory bool) *AVP {
	return NewVendorUnsigned64AVP(code, 0, value, mandatory)
}

// NewVendorUnsigned64AVP creates a vendor-specific Unsigned64 AVP.
func NewVendorUnsigned64AVP(code, vendorID uint32, value uint64, mandatory bool) *AVP {
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, value)
	return NewVendorAVP(code, vendorID, data, mandatory)
}

// NewTimeAVP creates a Time AVP (seconds since 1900-01-01).
func NewTimeAVP(code uint32, value time.Time, mandatory bool) *AVP {
	return NewVendorTimeAVP(code, 0, value, mandatory)
}

// NewVendorTimeAVP creates a vendor-specific Time AVP.
func NewVendorTimeAVP(code, vendorID uint32, value time.Time, mandatory bool) *AVP {
	// Diameter time is seconds since 1900-01-01 00:00:00 UTC
	epoch1900 := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	seconds := uint32(value.Sub(epoch1900).Seconds())
	data := make([]byte, 4)
	binary.BigEndian.PutUint32(data, seconds)
	return NewVendorAVP(code, vendorID, data, mandatory)
}

// NewGroupedAVP creates a Grouped AVP with children. When vendorID is non-zero
// the V-bit is set and the vendor id is written on the wire.
func NewGroupedAVP(code uint32, children []*AVP, vendorID uint32, mandatory bool) *AVP {
	// Encode children to data
	var buf []byte
	for _, child := range children {
		childBuf := new(bytes.Buffer)
		if err := child.Encode(childBuf); err != nil {
			log.Error().Err(err).Uint32("code", child.Code).Msg("Failed to encode child AVP")
			continue
		}
		buf = append(buf, childBuf.Bytes()...)
	}

	a := NewVendorAVP(code, vendorID, buf, mandatory)
	a.Children = children
	return a
}

// NewVendorGroupedAVP creates a vendor-specific Grouped AVP.
func NewVendorGroupedAVP(code, vendorID uint32, children []*AVP, mandatory bool) *AVP {
	return NewGroupedAVP(code, children, vendorID, mandatory)
}

// NewVendorSpecificAVP creates a Vendor-Specific-Application-Id AVP (260).
func NewVendorSpecificAVP(vendorID uint32, children []*AVP, mandatory bool) *AVP {
	return NewGroupedAVP(AVPCodeVendorSpecificAppId, children, 0, mandatory)
}

// GetString returns the AVP data as string (for UTF8String/OctetString)
func (a *AVP) GetString() string {
	return string(a.Data)
}

// GetUnsigned32 returns the AVP data as uint32
func (a *AVP) GetUnsigned32() (uint32, error) {
	if len(a.Data) != 4 {
		return 0, errors.New("invalid length for Unsigned32")
	}
	return binary.BigEndian.Uint32(a.Data), nil
}

// GetUnsigned64 returns the AVP data as uint64
func (a *AVP) GetUnsigned64() (uint64, error) {
	if len(a.Data) != 8 {
		return 0, errors.New("invalid length for Unsigned64")
	}
	return binary.BigEndian.Uint64(a.Data), nil
}

// GetTime returns the AVP data as time.Time
func (a *AVP) GetTime() (time.Time, error) {
	if len(a.Data) != 4 {
		return time.Time{}, errors.New("invalid length for Time")
	}
	seconds := binary.BigEndian.Uint32(a.Data)
	epoch1900 := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	return epoch1900.Add(time.Duration(seconds) * time.Second), nil
}

// FindAVP finds a child AVP by code in a Grouped AVP
func (a *AVP) FindAVP(code uint32) *AVP {
	for _, child := range a.Children {
		if child.Code == code {
			return child
		}
	}
	return nil
}

// FindAVPByVendor finds a child AVP by code and vendor ID
func (a *AVP) FindAVPByVendor(code, vendorID uint32) *AVP {
	for _, child := range a.Children {
		if child.Code == code && child.VendorID == vendorID {
			return child
		}
	}
	return nil
}

// String returns a string representation of the AVP
func (a *AVP) String() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("AVP(Code=%d, Flags=0x%02X, VendorID=%d, Len=%d)",
		a.Code, a.Flags, a.VendorID, a.Length))
	if len(a.Children) > 0 {
		sb.WriteString(" [")
		for i, child := range a.Children {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(child.String())
		}
		sb.WriteString("]")
	} else if len(a.Data) > 0 {
		if len(a.Data) <= 32 {
			sb.WriteString(fmt.Sprintf(" Data=%v", a.Data))
		} else {
			sb.WriteString(fmt.Sprintf(" Data=[%d bytes]", len(a.Data)))
		}
	}
	return sb.String()
}
