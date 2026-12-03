# Phase 2 Specification: MAP Layer Implementation

**Version:** 1.0.0
**Status:** Draft
**Phase:** 2 - MAP Layer
**Dependencies:** Phase 1 (SS7/SIGTRAN Stack) ✅

---

## 1. Overview

This specification defines the Mobile Application Part (MAP) layer implementation for SIGMA. The MAP layer provides the application-level protocols for mobile core network operations including USSD, SMS, HLR, and EIR services as defined in 3GPP TS 29.002.

### 1.1 Scope

- ASN.1 BER encoder/decoder for MAP operations
- MAP operation definitions (USSD, SMS, HLR, EIR)
- TCAP-MAP integration
- Redis-backed session state for MAP dialogues

### 1.2 References

- **3GPP TS 29.002** - MAP specification
- **3GPP TS 23.038** - GSM 7-bit default alphabet
- **3GPP TS 29.018** - TCAP
- **ITU-T X.690** - ASN.1 BER encoding rules

---

## 2. Architecture

```
pkg/sigma-core/map/
├── asn1.go          # ASN.1 BER codec primitives
├── types.go         # MAP data types (USSD, SMS, HLR, EIR)
├── operations.go    # MAP operation definitions
├── codec.go         # MAP encode/decode logic
├── ussd.go          # USSD-specific helpers
├── sms.go           # SMS-specific helpers
├── hlr.go           # HLR-specific helpers
├── eir.go           # EIR-specific helpers
└── map_test.go      # Unit tests
```

---

## 3. ASN.1 BER Codec Specification

### 3.1 Primitive Types

| ASN.1 Type | Go Type | Tag Class | Tag Number |
|------------|---------|-----------|------------|
| INTEGER | int64 | Universal | 0x02 |
| OCTET STRING | []byte | Universal | 0x04 |
| NULL | nil | Universal | 0x05 |
| OBJECT IDENTIFIER | string | Universal | 0x06 |
| SEQUENCE | struct | Universal | 0x30 |
| SEQUENCE OF | slice | Universal | 0x30 |
| CHOICE | interface{} | Context | varies |
| ENUMERATED | int | Universal | 0x0A |

### 3.2 Tag Encoding

```
Tag Byte Format:
┌───┬───┬─────────────────┐
│Class│P/C│  Tag Number   │
│(2b) │(1b)│  (5b or ext)  │
└───┴───┴─────────────────┘

Class: 00=Universal, 01=Application, 10=Context, 11=Private
P/C: 0=Primitive, 1=Constructed
Tag Number: 0-30 in single byte, >30 uses long form (0x1F + subsequent bytes)
```

### 3.3 Length Encoding

```
Short Form: 0xxxxxxx (0-127 bytes)
Long Form:  1xxxxxxx followed by n bytes of length (big-endian)
```

### 3.4 Codec Interface

```go
package map

// Encoder encodes Go values to ASN.1 BER
type Encoder struct {
    buf *bytes.Buffer
}

// Decoder decodes ASN.1 BER to Go values
type Decoder struct {
    data []byte
    pos  int
}

// Marshal encodes a MAP PDU to BER
func Marshal(v interface{}) ([]byte, error)

// Unmarshal decodes BER to a MAP PDU
func Unmarshal(data []byte, v interface{}) error
```

---

## 4. MAP Operation Definitions

### 4.1 Operation Codes (TS 29.002)

| Operation | OpCode | Direction | Description |
|-----------|--------|-----------|-------------|
| processUnstructuredSS-Request | 59 | MS→Network | USSD Request |
| processUnstructuredSS-Request | 60 | Network→MS | USSD Response |
| unstructuredSS-Request | 61 | MS→Network | USSD Notify |
| unstructuredSS-Notify | 62 | Network→MS | USSD Notify |
| sendRoutingInfoForSM | 42 | Network→HLR | SMS Routing Query |
| mt-ForwardShortMessage | 44 | Network→MSC | SMS Delivery |
| mo-ForwardShortMessage | 46 | MSC→Network | MO SMS |
| reportSM-DeliveryStatus | 47 | Network→HLR | SMS Delivery Report |
| insertSubscriberData | 32 | HLR→VLR | Subscriber Data |
| deleteSubscriberData | 33 | HLR→VLR | Delete Subscriber |
| provideRoamingNumber | 25 | HLR→MSC | Roaming Number |
| anyTimeInterrogation | 19 | Network→VLR | Location Query |
| checkIMEI | 39 | MSC→EIR | IMEI Check |

### 4.2 Operation Structure

```go
// MAP operation codes
const (
    OpCodeProcessUnstructuredSSRequest  = 59
    OpCodeProcessUnstructuredSSResponse = 60
    OpCodeUnstructuredSSRequest         = 61
    OpCodeUnstructuredSSNotify          = 62
    OpCodeSendRoutingInfoForSM          = 42
    OpCodeMTForwardShortMessage         = 44
    OpCodeMOForwardShortMessage         = 46
    OpCodeReportSMDeliveryStatus        = 47
    OpCodeInsertSubscriberData          = 32
    OpCodeDeleteSubscriberData          = 33
    OpCodeProvideRoamingNumber          = 25
    OpCodeAnyTimeInterrogation          = 19
    OpCodeCheckIMEI                     = 39
)
```

---

## 5. USSD Data Structures

### 5.1 ProcessUnstructuredSS-Request (OpCode 59)

**ASN.1 Definition (TS 29.002):**
```
ProcessUnstructuredSS-Request ::= SEQUENCE {
    ussd-DataCodingScheme  DataCodingScheme,
    ussd-String            USSDString
}
```

```go
// USSDArg represents ProcessUnstructuredSS-Request argument
type USSDArg struct {
    DataCodingScheme byte     `asn1:"tag:0,universal"`
    USSDString       []byte   `asn1:"tag:1,universal"`
}

// USSDRes represents ProcessUnstructuredSS-Response result
type USSDRes struct {
    DataCodingScheme byte     `asn1:"tag:0,universal"`
    USSDString       []byte   `asn1:"tag:1,universal"`
}
```

### 5.2 Data Coding Scheme Values

| Value | Description |
|-------|-------------|
| 0x00 | GSM 7-bit default alphabet |
| 0x01 | 8-bit data |
| 0x02 | UCS2 (16-bit) |
| 0x0F | GSM 7-bit (alternative) |

### 5.3 GSM 7-bit Packing

```go
// Pack7Bit packs GSM 7-bit characters into octets
func Pack7Bit(input string) []byte

// Unpack7Bit unpacks octets to GSM 7-bit string
func Unpack7Bit(data []byte) string
```

**Example:**
```
Input:  "*123#"
Packed: 0xAA 0x58 0x2C 0x36 0x02 (5 septets = 5 bytes)
```

---

## 6. SMS Data Structures

### 6.1 SendRoutingInfoForSM (OpCode 42)

```go
// SRIForSMArg represents SendRoutingInfoForSM argument
type SRIForSMArg struct {
    MSISDN              []byte `asn1:"tag:0,context"`
    ServiceCentreAddress []byte `asn1:"tag:1,context,optional"`
    SM_RP_PRI           int    `asn1:"tag:2,context,optional"`
    AlertReason         int    `asn1:"tag:3,context,optional"`
}

// SRIForSMRes represents SendRoutingInfoForSM result
type SRIForSMRes struct {
    IMSI           []byte `asn1:"tag:0,context"`
    MSCNumber      []byte `asn1:"tag:1,context"`
    LMSI           []byte `asn1:"tag:2,context,optional"`
    SMSSupport     bool   `asn1:"tag:3,context,optional"`
}
```

### 6.2 MT-ForwardShortMessage (OpCode 44)

```go
// MTForwardSMArg represents MT-ForwardShortMessage argument
type MTForwardSMArg struct {
    IMSI               []byte `asn1:"tag:0,context"`
    TPDU               []byte `asn1:"tag:1,context"`
    MoreMessagesToSend bool   `asn1:"tag:2,context,optional"`
    AlertReason        int    `asn1:"tag:3,context,optional"`
}

// MTForwardSMRes represents MT-ForwardShortMessage result (empty on success)
type MTForwardSMRes struct{}
```

### 6.3 SMS TPDU Structure (TS 23.040)

```go
// SMSDeliverTPDU represents SMS-DELIVER TPDU
type SMSDeliverTPDU struct {
    TP_MTI        byte   // 00 = SMS-DELIVER
    TP_MMS        bool   // More Messages to Send
    TP_RP         bool   // Reply Path
    TP_UDHI       bool   // User Data Header Indicator
    TP_SRI        bool   // Status Report Indication
    TP_OA         Address // Originating Address
    TP_PID        byte   // Protocol Identifier
    TP_DCS        byte   // Data Coding Scheme
    TP_SCTS       TimeStamp // Service Centre Time Stamp
    TP_UDL        byte   // User Data Length
    TP_UD         []byte // User Data
}
```

---

## 7. HLR Data Structures

### 7.1 InsertSubscriberData (OpCode 32)

```go
// InsertSubscriberDataArg represents InsertSubscriberData argument
type InsertSubscriberDataArg struct {
    IMSI                 []byte   `asn1:"tag:0,context"`
    MSISDN               []byte   `asn1:"tag:1,context,optional"`
    Category             int      `asn1:"tag:2,context"`
    SubscriberStatus     int      `asn1:"tag:3,context"`
    RegionalSubscription []byte   `asn1:"tag:4,context,optional"`
    CAMELSubscriptionInfo []byte  `asn1:"tag:5,context,optional"`
    ODB                  []byte   `asn1:"tag:6,context,optional"`
    SupportedCAMELPhases int      `asn1:"tag:7,context,optional"`
    VLRSupervision       bool     `asn1:"tag:8,context,optional"`
    LSAInformation       []byte   `asn1:"tag:9,context,optional"`
    ISTAlertTimer        int      `asn1:"tag:10,context,optional"`
}
```

### 7.2 DeleteSubscriberData (OpCode 33)

```go
// DeleteSubscriberDataArg represents DeleteSubscriberData argument
type DeleteSubscriberDataArg struct {
    IMSI           []byte `asn1:"tag:0,context"`
    VLRNumber      []byte `asn1:"tag:1,context"`
    CancellationType int  `asn1:"tag:2,context"`
}
```

### 7.3 ProvideRoamingNumber (OpCode 25)

```go
// ProvideRoamingNumberArg represents ProvideRoamingNumber argument
type ProvideRoamingNumberArg struct {
    MSISDN         []byte `asn1:"tag:0,context"`
    RequestedNumberType int `asn1:"tag:1,context,optional"`
    LMSI           []byte `asn1:"tag:2,context,optional"`
}

// ProvideRoamingNumberRes represents ProvideRoamingNumber result
type ProvideRoamingNumberRes struct {
    RoamingNumber    []byte `asn1:"tag:0,context"`
    LMSI             []byte `asn1:"tag:1,context,optional"`
}
```

---

## 8. EIR Data Structures

### 8.1 CheckIMEI (OpCode 39)

```go
// CheckIMEIArg represents CheckIMEI argument
type CheckIMEIArg struct {
    IMEI           []byte `asn1:"tag:0,context"`
    EquipmentStatus int   `asn1:"tag:1,context,optional"`
}

// CheckIMEIRes represents CheckIMEI result
type CheckIMEIRes struct {
    EquipmentStatus int    `asn1:"tag:0,context"`
    IMEI            []byte `asn1:"tag:1,context,optional"`
}
```

### 8.2 Equipment Status Values

| Value | Description |
|-------|-------------|
| 0 | White List (valid) |
| 1 | Grey List (tracked) |
| 2 | Black List (blocked) |

---

## 9. TCAP-MAP Integration

### 9.1 MAP Dialogue Flow

```
TCAP Begin
  └─ Dialogue Portion
       ├─ Dialogue Control (Application Context = MAP)
       └─ Component Portion
            └─ MAP Operation (Invoke)

TCAP Continue
  └─ Component Portion
       └─ MAP Operation (Return Result/Error)

TCAP End
  └─ Component Portion
       └─ MAP Operation (Return Result/Error)
```

### 9.2 Application Context Names

```go
const (
    MAPApplicationContextV1 = "1.0.8.8.1.1"    // MAP v1
    MAPApplicationContextV2 = "1.0.8.8.1.2"    // MAP v2
    MAPApplicationContextV3 = "1.0.8.8.1.3"    // MAP v3
)
```

---

## 10. Redis Session Storage

### 10.1 Key Schema

```
map:dialog:{localTID}          -> JSON serialized Dialog
map:ussd:{sessionID}           -> USSD session state
map:sms:{messageID}            -> SMS transaction state
map:hlr:{imsi}                 -> HLR subscriber cache
map:eir:{imei}                 -> EIR equipment cache
```

### 10.2 TTL Values

| Session Type | TTL |
|--------------|-----|
| USSD Dialog | 180s |
| TCAP Dialog | 180s |
| SMS Transaction | 300s |
| HLR Cache | 3600s |
| EIR Cache | 86400s |

---

## 11. API Interface

### 11.1 MAP Codec Interface

```go
package map

// Codec provides MAP encoding/decoding
type Codec interface {
    // USSD
    EncodeUSSDRequest(arg *USSDArg) ([]byte, error)
    DecodeUSSDRequest(data []byte) (*USSDArg, error)
    EncodeUSSDResponse(res *USSDRes) ([]byte, error)
    DecodeUSSDResponse(data []byte) (*USSDRes, error)
    
    // SMS
    EncodeSRIForSM(arg *SRIForSMArg) ([]byte, error)
    DecodeSRIForSM(data []byte) (*SRIForSMArg, error)
    EncodeSRIForSMResponse(res *SRIForSMRes) ([]byte, error)
    DecodeSRIForSMResponse(data []byte) (*SRIForSMRes, error)
    EncodeMTForwardSM(arg *MTForwardSMArg) ([]byte, error)
    DecodeMTForwardSM(data []byte) (*MTForwardSMArg, error)
    
    // HLR
    EncodeInsertSubscriberData(arg *InsertSubscriberDataArg) ([]byte, error)
    DecodeInsertSubscriberData(data []byte) (*InsertSubscriberDataArg, error)
    EncodeDeleteSubscriberData(arg *DeleteSubscriberDataArg) ([]byte, error)
    DecodeDeleteSubscriberData(data []byte) (*DeleteSubscriberDataArg, error)
    EncodeProvideRoamingNumber(arg *ProvideRoamingNumberArg) ([]byte, error)
    DecodeProvideRoamingNumber(data []byte) (*ProvideRoamingNumberArg, error)
    
    // EIR
    EncodeCheckIMEI(arg *CheckIMEIArg) ([]byte, error)
    DecodeCheckIMEI(data []byte) (*CheckIMEIArg, error)
    EncodeCheckIMEIResponse(res *CheckIMEIRes) ([]byte, error)
    DecodeCheckIMEIResponse(data []byte) (*CheckIMEIRes, error)
}
```

---

## 12. Testing Requirements

### 12.1 Unit Tests

- [ ] ASN.1 BER encode/decode round-trip for all types
- [ ] USSD GSM 7-bit packing/unpacking
- [ ] SMS TPDU encoding/decoding
- [ ] MAP operation encode/decode for all operations
- [ ] Redis session persistence

### 12.2 Test Vectors (from TS 29.002)

```go
// Example test vector for USSD
func TestUSSDPacking(t *testing.T) {
    input := "*123#"
    expected := []byte{0xAA, 0x58, 0x2C, 0x36, 0x02}
    result := Pack7Bit(input)
    assert.Equal(t, expected, result)
}
```

### 12.3 Integration Tests

- [ ] TCAP Begin → MAP USSD Request → TCAP Continue → MAP USSD Response → TCAP End
- [ ] SRI-SM + MT-FSM flow with mock HLR
- [ ] CheckIMEI flow with mock EIR

---

## 13. Configuration

```yaml
map:
  redis:
    addr: "redis:6379"
    db: 1
    key_prefix: "sigma:map:"
  tcap_dialog_ttl: 180s
  ussd_session_ttl: 180s
  sms_transaction_ttl: 300s
  hlr_cache_ttl: 3600s
  eir_cache_ttl: 86400s
```

---

## 14. Acceptance Criteria

Phase 2 is complete when:

1. [ ] `pkg/sigma-core/map` package builds and passes all unit tests
2. [ ] ASN.1 BER codec handles all MAP primitive types
3. [ ] USSD encode/decode works with GSM 7-bit packing
4. [ ] SMS SRI-SM and MT-FSM operations encode/decode correctly
5. [ ] HLR Insert/Delete/ProvideRoamingNumber operations work
6. [ ] EIR CheckIMEI operation works
7. [ ] Redis session storage integrated with TCAP dialog manager
8. [ ] Integration test: Full USSD flow via osmo-stp simulator
9. [ ] Code coverage > 80% for map package

---

*End of Phase 2 Specification*