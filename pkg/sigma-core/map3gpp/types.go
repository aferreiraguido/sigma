package map3gpp

import (
	"errors"
	"strings"
)

// MAP Operation Codes (3GPP TS 29.002)

const (
	// USSD Operations
	OpCodeProcessUnstructuredSSRequest  = 59
	OpCodeProcessUnstructuredSSResponse = 60
	OpCodeUnstructuredSSRequest         = 61
	OpCodeUnstructuredSSNotify          = 62

	// SMS Operations
	OpCodeSendRoutingInfoForSM   = 42
	OpCodeMTForwardSM            = 44
	OpCodeMOForwardSM            = 46
	OpCodeReportSMDeliveryStatus = 47
	OpCodeAlertServiceCentre     = 48
	OpCodeInformServiceCentre    = 49

	// HLR Operations
	OpCodeInsertSubscriberData             = 32
	OpCodeDeleteSubscriberData             = 33
	OpCodeProvideRoamingNumber             = 25
	OpCodeSendAuthenticationInfo           = 34
	OpCodeUpdateLocation                   = 2
	OpCodeCancelLocation                   = 3
	OpCodePurgeMS                          = 14
	OpCodeAnyTimeInterrogation             = 19
	OpCodeAnyTimeModification              = 20
	OpCodeAnyTimeSubscriptionInterrogation = 18

	// Supplementary Services
	OpCodeRegisterSS                = 10
	OpCodeEraseSS                   = 11
	OpCodeActivateSS                = 12
	OpCodeDeactivateSS              = 13
	OpCodeInterrogateSS             = 14
	OpCodeRegisterPassword          = 15
	OpCodeGetPassword               = 16
	OpCodeProcessUnstructuredSSData = 63

	// EIR Operations
	OpCodeCheckIMEI  = 39
	OpCodeObtainIMEI = 40

	// LCS Operations
	OpCodeProvideSubscriberLocation = 82
	OpCodeSendLocationReport        = 83

	// GPRS Operations
	OpCodeInsertSubscriberDataGPRS = 64
	OpCodeDeleteSubscriberDataGPRS = 65
)

// ============================================================
// USSD Types
// ============================================================

// USSDArg represents ProcessUnstructuredSS-Request argument
type USSDArg struct {
	DataCodingScheme byte   `asn1:"tag:0,universal"`
	USSDString       []byte `asn1:"tag:1,universal"`
}

// USSDRes represents ProcessUnstructuredSS-Response result
type USSDRes struct {
	DataCodingScheme byte   `asn1:"tag:0,universal"`
	USSDString       []byte `asn1:"tag:1,universal"`
}

// USSDDataCodingScheme values
const (
	USSDDCSGSM7BitDefault    = 0x00
	USSDDCS8BitData          = 0x01
	USSDDCSUCS2              = 0x02
	USSDDCSGSM7BitDefaultAlt = 0x0F
)

// Pack7Bit packs GSM 7-bit characters into octets
// Uses the standard GSM 7-bit packing algorithm (bit stream approach)
func Pack7Bit(input string) []byte {
	if len(input) == 0 {
		return []byte{}
	}

	// GSM 7-bit default alphabet mapping
	gsm7bit := map[rune]byte{
		'@': 0x00, '£': 0x01, '$': 0x02, '¥': 0x03, 'è': 0x04, 'é': 0x05, 'ù': 0x06, 'ì': 0x07,
		'ò': 0x08, 'Ç': 0x09, '\n': 0x0A, 'Ø': 0x0B, 'ø': 0x0C, '\r': 0x0D, 'Å': 0x0E, 'å': 0x0F,
		'Δ': 0x10, '_': 0x11, 'Φ': 0x12, 'Γ': 0x13, 'Λ': 0x14, 'Ω': 0x15, 'Π': 0x16, 'Ψ': 0x17,
		'Σ': 0x18, 'Θ': 0x19, 'Ξ': 0x1A, ' ': 0x20, '!': 0x21, '"': 0x22, '#': 0x23, '¤': 0x24,
		'%': 0x25, '&': 0x26, '\'': 0x27, '(': 0x28, ')': 0x29, '*': 0x2A, '+': 0x2B, ',': 0x2C,
		'-': 0x2D, '.': 0x2E, '/': 0x2F, '0': 0x30, '1': 0x31, '2': 0x32, '3': 0x33, '4': 0x34,
		'5': 0x35, '6': 0x36, '7': 0x37, '8': 0x38, '9': 0x39, ':': 0x3A, ';': 0x3B, '<': 0x3C,
		'=': 0x3D, '>': 0x3E, '?': 0x3F, '¡': 0x40, 'A': 0x41, 'B': 0x42, 'C': 0x43, 'D': 0x44,
		'E': 0x45, 'F': 0x46, 'G': 0x47, 'H': 0x48, 'I': 0x49, 'J': 0x4A, 'K': 0x4B, 'L': 0x4C,
		'M': 0x4D, 'N': 0x4E, 'O': 0x4F, 'P': 0x50, 'Q': 0x51, 'R': 0x52, 'S': 0x53, 'T': 0x54,
		'U': 0x55, 'V': 0x56, 'W': 0x57, 'X': 0x58, 'Y': 0x59, 'Z': 0x5A, 'Ä': 0x5B, 'Ö': 0x5C,
		'Ñ': 0x5D, 'Ü': 0x5E, '§': 0x5F, '¿': 0x60, 'a': 0x61, 'b': 0x62, 'c': 0x63, 'd': 0x64,
		'e': 0x65, 'f': 0x66, 'g': 0x67, 'h': 0x68, 'i': 0x69, 'j': 0x6A, 'k': 0x6B, 'l': 0x6C,
		'm': 0x6D, 'n': 0x6E, 'o': 0x6F, 'p': 0x70, 'q': 0x71, 'r': 0x72, 's': 0x73, 't': 0x74,
		'u': 0x75, 'v': 0x76, 'w': 0x77, 'x': 0x78, 'y': 0x79, 'z': 0x7A, 'ä': 0x7B, 'ö': 0x7C,
		'ñ': 0x7D, 'ü': 0x7E, 'à': 0x7F,
	}

	// Convert to 7-bit values
	var bitBuffer uint32
	bitCount := 0
	var output []byte

	for _, r := range input {
		var septet byte
		if val, ok := gsm7bit[r]; ok {
			septet = val
		} else {
			septet = 0x20 // space as fallback
		}

		// Add 7 bits to buffer
		bitBuffer |= uint32(septet) << bitCount
		bitCount += 7

		// Extract complete bytes
		for bitCount >= 8 {
			output = append(output, byte(bitBuffer&0xFF))
			bitBuffer >>= 8
			bitCount -= 8
		}
	}

	// Handle remaining bits
	if bitCount > 0 {
		output = append(output, byte(bitBuffer&0xFF))
	}

	return output
}

// Unpack7Bit unpacks GSM 7-bit packed octets to string
func Unpack7Bit(data []byte) string {
	if len(data) == 0 {
		return ""
	}

	// Reverse GSM 7-bit mapping
	gsm7bitRev := map[byte]rune{
		0x00: '@', 0x01: '£', 0x02: '$', 0x03: '¥', 0x04: 'è', 0x05: 'é', 0x06: 'ù', 0x07: 'ì',
		0x08: 'ò', 0x09: 'Ç', 0x0A: '\n', 0x0B: 'Ø', 0x0C: 'ø', 0x0D: '\r', 0x0E: 'Å', 0x0F: 'å',
		0x10: 'Δ', 0x11: '_', 0x12: 'Φ', 0x13: 'Γ', 0x14: 'Λ', 0x15: 'Ω', 0x16: 'Π', 0x17: 'Ψ',
		0x18: 'Σ', 0x19: 'Θ', 0x1A: 'Ξ', 0x20: ' ', 0x21: '!', 0x22: '"', 0x23: '#', 0x24: '¤',
		0x25: '%', 0x26: '&', 0x27: '\'', 0x28: '(', 0x29: ')', 0x2A: '*', 0x2B: '+', 0x2C: ',',
		0x2D: '-', 0x2E: '.', 0x2F: '/', 0x30: '0', 0x31: '1', 0x32: '2', 0x33: '3', 0x34: '4',
		0x35: '5', 0x36: '6', 0x37: '7', 0x38: '8', 0x39: '9', 0x3A: ':', 0x3B: ';', 0x3C: '<',
		0x3D: '=', 0x3E: '>', 0x3F: '?', 0x40: '¡', 0x41: 'A', 0x42: 'B', 0x43: 'C', 0x44: 'D',
		0x45: 'E', 0x46: 'F', 0x47: 'G', 0x48: 'H', 0x49: 'I', 0x4A: 'J', 0x4B: 'K', 0x4C: 'L',
		0x4D: 'M', 0x4E: 'N', 0x4F: 'O', 0x50: 'P', 0x51: 'Q', 0x52: 'R', 0x53: 'S', 0x54: 'T',
		0x55: 'U', 0x56: 'V', 0x57: 'W', 0x58: 'X', 0x59: 'Y', 0x5A: 'Z', 0x5B: 'Ä', 0x5C: 'Ö',
		0x5D: 'Ñ', 0x5E: 'Ü', 0x5F: '§', 0x60: '¿', 0x61: 'a', 0x62: 'b', 0x63: 'c', 0x64: 'd',
		0x65: 'e', 0x66: 'f', 0x67: 'g', 0x68: 'h', 0x69: 'i', 0x6A: 'j', 0x6B: 'k', 0x6C: 'l',
		0x6D: 'm', 0x6E: 'n', 0x6F: 'o', 0x70: 'p', 0x71: 'q', 0x72: 'r', 0x73: 's', 0x74: 't',
		0x75: 'u', 0x76: 'v', 0x77: 'w', 0x78: 'x', 0x79: 'y', 0x7A: 'z', 0x7B: 'ä', 0x7C: 'ö',
		0x7D: 'ñ', 0x7E: 'ü', 0x7F: 'à',
	}

	var bitBuffer uint32
	bitCount := 0
	var septets []byte

	for _, b := range data {
		// Add 8 bits to buffer
		bitBuffer |= uint32(b) << bitCount
		bitCount += 8

		// Extract 7-bit septets
		for bitCount >= 7 {
			septets = append(septets, byte(bitBuffer&0x7F))
			bitBuffer >>= 7
			bitCount -= 7
		}
	}

	// Handle remaining bits (padding)
	if bitCount > 0 {
		// Ignore padding bits
	}

	// Convert to string
	var sb strings.Builder
	for _, septet := range septets {
		if r, ok := gsm7bitRev[septet]; ok {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('?')
		}
	}

	return sb.String()
}

// USSDString helper functions
func EncodeUSSDString(text string, dcs byte) []byte {
	switch dcs {
	case USSDDCSGSM7BitDefault, USSDDCSGSM7BitDefaultAlt:
		return Pack7Bit(text)
	case USSDDCS8BitData:
		return []byte(text)
	case USSDDCSUCS2:
		// UCS2 encoding (big-endian UTF-16)
		var buf []byte
		for _, r := range text {
			buf = append(buf, byte(r>>8), byte(r&0xFF))
		}
		return buf
	default:
		return Pack7Bit(text)
	}
}

func DecodeUSSDString(data []byte, dcs byte) string {
	switch dcs {
	case USSDDCSGSM7BitDefault, USSDDCSGSM7BitDefaultAlt:
		return Unpack7Bit(data)
	case USSDDCS8BitData:
		return string(data)
	case USSDDCSUCS2:
		// UCS2 decoding
		var sb strings.Builder
		for i := 0; i < len(data); i += 2 {
			if i+1 < len(data) {
				r := rune(data[i])<<8 | rune(data[i+1])
				sb.WriteRune(r)
			}
		}
		return sb.String()
	default:
		return Unpack7Bit(data)
	}
}

// ============================================================
// SMS Types
// ============================================================

// SRIForSMArg represents SendRoutingInfoForSM argument
type SRIForSMArg struct {
	MSISDN            []byte `asn1:"tag:0,context"`
	ServiceCentreAddr []byte `asn1:"tag:1,context,optional"`
	SMRPPRI           int    `asn1:"tag:2,context,optional"`
	AlertReason       int    `asn1:"tag:3,context,optional"`
}

// SRIForSMRes represents SendRoutingInfoForSM result
type SRIForSMRes struct {
	IMSI       []byte `asn1:"tag:0,context"`
	MSCNumber  []byte `asn1:"tag:1,context"`
	LMSI       []byte `asn1:"tag:2,context,optional"`
	SMSSupport bool   `asn1:"tag:3,context,optional"`
}

// MTForwardSMArg represents MT-ForwardSM argument
type MTForwardSMArg struct {
	IMSI               []byte `asn1:"tag:0,context"`
	TPDU               []byte `asn1:"tag:1,context"`
	MoreMessagesToSend bool   `asn1:"tag:2,context,optional"`
	AlertReason        int    `asn1:"tag:3,context,optional"`
}

// MTForwardSMRes represents MT-ForwardSM result
type MTForwardSMRes struct{}

// MOForwardSMArg represents MO-ForwardSM argument
type MOForwardSMArg struct {
	TPDU              []byte `asn1:"tag:0,context"`
	ServiceCentreAddr []byte `asn1:"tag:1,context,optional"`
}

// MOForwardSMRes represents MO-ForwardSM result
type MOForwardSMRes struct {
	RPACK []byte `asn1:"tag:0,context,optional"`
	RPDU  []byte `asn1:"tag:1,context,optional"`
}

// ReportSMDeliveryStatusArg represents ReportSMDeliveryStatus argument
type ReportSMDeliveryStatusArg struct {
	IMSI               []byte `asn1:"tag:0,context"`
	ServiceCentreAddr  []byte `asn1:"tag:1,context"`
	DeliveryOutcome    int    `asn1:"tag:2,context"` // 0=delivered, 1=not delivered
	FailureCause       int    `asn1:"tag:3,context,optional"`
	MoreMessagesToSend bool   `asn1:"tag:4,context,optional"`
}

// ReportSMDeliveryStatusRes represents ReportSMDeliveryStatus result
type ReportSMDeliveryStatusRes struct{}

// SMS TPDU structures (TS 23.040)

const (
	// TP-MTI (Message Type Indicator)
	TPMTISMSDeliver      = 0x00 // SMS-DELIVER
	TPMTISMSSubmit       = 0x01 // SMS-SUBMIT
	TPMTISMSCommand      = 0x02 // SMS-COMMAND
	TPMTISMSStatusReport = 0x03 // SMS-STATUS-REPORT

	// TP-RP (Reply Path)
	TPRPNoReplyPath = 0x00
	TPRPReplyPath   = 0x01

	// TP-UDHI (User Data Header Indicator)
	TPUDHINoHeader = 0x00
	TPUDHIHeader   = 0x01

	// TP-SRI (Status Report Indication)
	TPSRINoReport = 0x00
	TPSRIReport   = 0x01

	// TP-VPF (Validity Period Format)
	TPVPFNotPresent = 0x00
	TPVPFEnhanced   = 0x01
	TPVPFRelative   = 0x02
	TPVPFAbsolute   = 0x03

	// TP-RD (Reject Duplicates)
	TPRDNoReject = 0x00
	TPRDReject   = 0x01

	// Data Coding Scheme
	TPDCSDefault    = 0x00 // GSM 7-bit
	TPDCS8Bit       = 0x01 // 8-bit data
	TPDCSUCS2       = 0x02 // UCS2
	TPDCSCompressed = 0x03 // Compressed
)

// SMSDeliverTPDU represents SMS-DELIVER TPDU
type SMSDeliverTPDU struct {
	TPMTI  byte
	TPMMS  bool
	TPRP   bool
	TPUDHI bool
	TPSRI  bool
	TPLP   bool
	TPVPF  int
	TPSVP  []byte
	TPOA   Address
	TPPID  byte
	TPDCS  byte
	TPSCTS []byte // 7 bytes
	TPUDL  byte
	TPUD   []byte
}

// SMSSubmitTPDU represents SMS-SUBMIT TPDU
type SMSSubmitTPDU struct {
	TPMTI  byte
	TPRD   bool
	TPVPF  int
	TPRP   bool
	TPUDHI bool
	TPSRR  bool
	TPMR   byte
	TPDA   Address
	TPPID  byte
	TPDCS  byte
	TPSVP  []byte
	TPUDL  byte
	TPUD   []byte
}

// Address represents an SMS address (TS 23.040)
type Address struct {
	Ton  byte // Type of Number
	Npi  byte // Numbering Plan Indicator
	Addr string
}

// EncodeAddress encodes an SMS address
func (a *Address) Encode() []byte {
	// Semi-octet encoding
	addr := a.Addr
	if len(addr)%2 != 0 {
		addr += "F"
	}

	semiOctets := make([]byte, len(addr)/2)
	for i := 0; i < len(addr); i += 2 {
		high := charToSemiOctet(addr[i])
		low := charToSemiOctet(addr[i+1])
		semiOctets[i/2] = (low << 4) | high
	}

	// First byte: number of digits in the address
	// Second byte: TON/NPI
	result := make([]byte, 2+len(semiOctets))
	result[0] = byte(len(a.Addr))
	result[1] = (a.Npi << 4) | a.Ton
	copy(result[2:], semiOctets)

	return result
}

func charToSemiOctet(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c == '*':
		return 0x0A
	case c == '#':
		return 0x0B
	case c == 'a' || c == 'A':
		return 0x0C
	case c == 'b' || c == 'B':
		return 0x0D
	case c == 'c' || c == 'C':
		return 0x0E
	case c == 'F' || c == 'f':
		return 0x0F
	default:
		return 0x0F
	}
}

// DecodeAddress decodes an SMS address
func DecodeAddress(data []byte) (*Address, error) {
	if len(data) < 2 {
		return nil, errors.New("address too short")
	}

	length := int(data[0])
	ton := data[1] & 0x07
	npi := (data[1] >> 4) & 0x07

	semiOctets := data[2:]
	var addr strings.Builder
	for _, b := range semiOctets {
		low := b & 0x0F
		high := (b >> 4) & 0x0F
		if low != 0x0F {
			addr.WriteByte(semiOctetToChar(low))
		}
		if high != 0x0F {
			addr.WriteByte(semiOctetToChar(high))
		}
	}
	addrStr := addr.String()

	// Trim to actual length
	if len(addrStr) > length {
		addrStr = addrStr[:length]
	}

	return &Address{
		Ton:  ton,
		Npi:  npi,
		Addr: addrStr,
	}, nil
}

func semiOctetToChar(b byte) byte {
	switch b {
	case 0x0A:
		return '*'
	case 0x0B:
		return '#'
	case 0x0C:
		return 'a'
	case 0x0D:
		return 'b'
	case 0x0E:
		return 'c'
	case 0x0F:
		return 'F'
	default:
		return '0' + b
	}
}

// ============================================================
// HLR Types
// ============================================================

// InsertSubscriberDataArg represents InsertSubscriberData argument
type InsertSubscriberDataArg struct {
	IMSI                  []byte `asn1:"tag:0,context"`
	MSISDN                []byte `asn1:"tag:1,context,optional"`
	Category              int    `asn1:"tag:2,context"`
	SubscriberStatus      int    `asn1:"tag:3,context"`
	RegionalSubscription  []byte `asn1:"tag:4,context,optional"`
	CAMELSubscriptionInfo []byte `asn1:"tag:5,context,optional"`
	ODB                   []byte `asn1:"tag:6,context,optional"`
	SupportedCAMELPhases  int    `asn1:"tag:7,context,optional"`
	VLRSupervision        bool   `asn1:"tag:8,context,optional"`
	LSAInformation        []byte `asn1:"tag:9,context,optional"`
	ISTAlertTimer         int    `asn1:"tag:10,context,optional"`
}

// DeleteSubscriberDataArg represents DeleteSubscriberData argument
type DeleteSubscriberDataArg struct {
	IMSI             []byte `asn1:"tag:0,context"`
	VLRNumber        []byte `asn1:"tag:1,context"`
	CancellationType int    `asn1:"tag:2,context"`
}

// ProvideRoamingNumberArg represents ProvideRoamingNumber argument
type ProvideRoamingNumberArg struct {
	MSISDN              []byte `asn1:"tag:0,context"`
	RequestedNumberType int    `asn1:"tag:1,context,optional"`
	LMSI                []byte `asn1:"tag:2,context,optional"`
}

// ProvideRoamingNumberRes represents ProvideRoamingNumber result
type ProvideRoamingNumberRes struct {
	RoamingNumber []byte `asn1:"tag:0,context"`
	LMSI          []byte `asn1:"tag:1,context,optional"`
}

// SendAuthenticationInfoArg represents SendAuthenticationInfo argument
type SendAuthenticationInfoArg struct {
	IMSI                  []byte `asn1:"tag:0,context"`
	AuthenticationSetList []int  `asn1:"tag:1,context"` // Number of vectors
	ResyncInfo            []byte `asn1:"tag:2,context,optional"`
}

// SendAuthenticationInfoRes represents SendAuthenticationInfo result
type SendAuthenticationInfoRes struct {
	AuthenticationInfoList []AuthenticationInfo `asn1:"tag:0,context"`
}

// AuthenticationInfo represents an authentication vector
type AuthenticationInfo struct {
	EUTRANVector *EUTRANVector `asn1:"tag:0,context,optional"`
	UTRANVector  *UTRANVector  `asn1:"tag:1,context,optional"`
	GERANVector  *GERANVector  `asn1:"tag:2,context,optional"`
}

// EUTRANVector represents EPS authentication vector
type EUTRANVector struct {
	RAND  []byte `asn1:"tag:0,context"` // 16 bytes
	XRES  []byte `asn1:"tag:1,context"`
	AUTN  []byte `asn1:"tag:2,context"`
	KASME []byte `asn1:"tag:3,context"`
}

// UTRANVector represents UMTS authentication vector
type UTRANVector struct {
	RAND []byte `asn1:"tag:0,context"` // 16 bytes
	XRES []byte `asn1:"tag:1,context"`
	AUTN []byte `asn1:"tag:2,context"`
	CK   []byte `asn1:"tag:3,context"`
	IK   []byte `asn1:"tag:4,context"`
}

// GERANVector represents GSM authentication vector
type GERANVector struct {
	RAND []byte `asn1:"tag:0,context"` // 16 bytes
	SRES []byte `asn1:"tag:1,context"` // 4 bytes
	Kc   []byte `asn1:"tag:2,context"` // 8 bytes
}

// UpdateLocationArg represents UpdateLocation argument
type UpdateLocationArg struct {
	IMSI                 []byte `asn1:"tag:0,context"`
	MSISDN               []byte `asn1:"tag:1,context,optional"`
	LMSI                 []byte `asn1:"tag:2,context"`
	CellGlobalID         []byte `asn1:"tag:3,context,optional"`
	LocationAreaID       []byte `asn1:"tag:4,context"`
	VLRNumber            []byte `asn1:"tag:5,context"`
	MSCNumber            []byte `asn1:"tag:6,context,optional"`
	SupportedCAMELPhases int    `asn1:"tag:7,context,optional"`
	ISTAlertTimer        int    `asn1:"tag:8,context,optional"`
	IMEI                 []byte `asn1:"tag:9,context,optional"`
	IMEISV               []byte `asn1:"tag:10,context,optional"`
}

// UpdateLocationRes represents UpdateLocation result
type UpdateLocationRes struct {
	InsertSubscriberDataArg // Reuse the same structure
}

// CancelLocationArg represents CancelLocation argument
type CancelLocationArg struct {
	IMSI             []byte `asn1:"tag:0,context"`
	CancellationType int    `asn1:"tag:1,context"`
}

// PurgeMSArg represents PurgeMS argument
type PurgeMSArg struct {
	IMSI []byte `asn1:"tag:0,context"`
	VLR  []byte `asn1:"tag:1,context"`
}

// AnyTimeInterrogationArg represents AnyTimeInterrogation argument
type AnyTimeInterrogationArg struct {
	IMSI          []byte `asn1:"tag:0,context"`
	RequestedInfo int    `asn1:"tag:1,context"` // Bitmask of requested info
}

// AnyTimeInterrogationRes represents AnyTimeInterrogation result
type AnyTimeInterrogationRes struct {
	SubscriberStatus  int    `asn1:"tag:0,context"`
	CurrentLocation   []byte `asn1:"tag:1,context,optional"`
	IMSI              []byte `asn1:"tag:2,context,optional"`
	MSISDN            []byte `asn1:"tag:3,context,optional"`
	RoamingRestricted bool   `asn1:"tag:4,context,optional"`
}

// ============================================================
// EIR Types
// ============================================================

// CheckIMEIArg represents CheckIMEI argument
type CheckIMEIArg struct {
	IMEI            []byte `asn1:"tag:0,context"`
	EquipmentStatus int    `asn1:"tag:1,context,optional"`
}

// CheckIMEIRes represents CheckIMEI result
type CheckIMEIRes struct {
	EquipmentStatus int    `asn1:"tag:0,context"`
	IMEI            []byte `asn1:"tag:1,context,optional"`
}

// Equipment Status values
const (
	EquipmentStatusWhiteList = 0
	EquipmentStatusGreyList  = 1
	EquipmentStatusBlackList = 2
)

// ============================================================
// Supplementary Services Types
// ============================================================

// RegisterSSArg represents RegisterSS argument
type RegisterSSArg struct {
	SSCode            int    `asn1:"tag:0,context"`
	BasicServiceCode  []byte `asn1:"tag:1,context,optional"`
	ForwardedToNumber []byte `asn1:"tag:2,context,optional"`
	NoReplyTimer      int    `asn1:"tag:3,context,optional"`
}

// InterrogateSSArg represents InterrogateSS argument
type InterrogateSSArg struct {
	SSCode           int    `asn1:"tag:0,context"`
	BasicServiceCode []byte `asn1:"tag:1,context,optional"`
}

// ============================================================
// LCS Types
// ============================================================

// ProvideSubscriberLocationArg represents ProvideSubscriberLocation argument
type ProvideSubscriberLocationArg struct {
	IMSI           []byte `asn1:"tag:0,context"`
	MSISDN         []byte `asn1:"tag:1,context,optional"`
	LMSI           []byte `asn1:"tag:2,context,optional"`
	LocationType   int    `asn1:"tag:3,context"`
	LocationMethod int    `asn1:"tag:4,context,optional"`
	Accuracy       int    `asn1:"tag:5,context,optional"`
	Timeout        int    `asn1:"tag:6,context,optional"`
}

// ============================================================
// Helper Functions
// ============================================================

// EncodeMSISDN encodes MSISDN to BCD
func EncodeMSISDN(msisdn string) []byte {
	// Remove leading + if present
	msisdn = strings.TrimPrefix(msisdn, "+")
	if len(msisdn)%2 != 0 {
		msisdn += "F"
	}

	buf := make([]byte, len(msisdn)/2)
	for i := 0; i < len(msisdn); i += 2 {
		high := charToBCD(msisdn[i])
		low := charToBCD(msisdn[i+1])
		buf[i/2] = (high << 4) | low
	}
	return buf
}

// DecodeMSISDN decodes MSISDN from BCD
func DecodeMSISDN(data []byte) string {
	var sb strings.Builder
	for _, b := range data {
		high := (b >> 4) & 0x0F
		low := b & 0x0F
		if high != 0x0F {
			sb.WriteByte(bcdToChar(high))
		}
		if low != 0x0F {
			sb.WriteByte(bcdToChar(low))
		}
	}
	return sb.String()
}

// EncodeIMSI encodes IMSI to BCD
func EncodeIMSI(imsi string) []byte {
	return EncodeMSISDN(imsi)
}

// DecodeIMSI decodes IMSI from BCD
func DecodeIMSI(data []byte) string {
	return DecodeMSISDN(data)
}

// BCD encoding/decoding helpers
func charToBCD(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c == 'F' || c == 'f':
		return 0x0F
	default:
		return 0x0F
	}
}

func bcdToChar(b byte) byte {
	if b <= 9 {
		return '0' + b
	}
	return 'F'
}

// EncodeAddressString encodes a generic address string
func EncodeAddressString(addr string, ton, npi byte) []byte {
	addr = strings.TrimPrefix(addr, "+")
	if len(addr)%2 != 0 {
		addr += "F"
	}

	semiOctets := make([]byte, len(addr)/2)
	for i := 0; i < len(addr); i += 2 {
		high := charToBCD(addr[i])
		low := charToBCD(addr[i+1])
		semiOctets[i/2] = (high << 4) | low
	}

	result := make([]byte, 2+len(semiOctets))
	result[0] = byte(len(addr))
	result[1] = (npi << 4) | ton
	copy(result[2:], semiOctets)
	return result
}

// DecodeAddressString decodes a generic address string
func DecodeAddressString(data []byte) (string, byte, byte, error) {
	if len(data) < 2 {
		return "", 0, 0, errors.New("address too short")
	}

	length := int(data[0])
	ton := data[1] & 0x07
	npi := (data[1] >> 4) & 0x07

	semiOctets := data[2:]
	var sb strings.Builder
	for _, b := range semiOctets {
		high := (b >> 4) & 0x0F
		low := b & 0x0F
		if high != 0x0F {
			sb.WriteByte(bcdToChar(high))
		}
		if low != 0x0F {
			sb.WriteByte(bcdToChar(low))
		}
	}

	addr := sb.String()
	if len(addr) > length {
		addr = addr[:length]
	}

	return addr, ton, npi, nil
}
