# Phase 4 Specification: Diameter Applications

**Version:** 1.0.0
**Status:** Draft
**Phase:** 4 - Diameter Applications (Gy, Cx, Sh, S13)
**Dependencies:** Phase 1 (Base Protocol) ✅, Phase 2 (Gx) ✅

---

## 1. Overview

This specification defines the implementation of additional Diameter applications beyond Gx (Policy/Charging Control) which was implemented in Phase 1. The applications include:

- **Gy** - Online Charging (3GPP TS 32.299)
- **Cx/Dx** - Authentication & Authorization (3GPP TS 29.272)
- **Sh** - User Data (3GPP TS 29.328)
- **S13** - Equipment Identity Check (3GPP TS 29.272). The Go package keeps the historical name `swm`, but the wire protocol is S13.

### 1.1 Architecture

```
pkg/sigma-core/diameter/
├── avp/              # AVP Codec (Phase 1 ✅)
├── base/             # Base Protocol (Phase 1 ✅)
├── gx/               # Policy/Charging (Phase 1 ✅)
├── gy/               # Online Charging (Phase 4)
├── cx/               # Authentication (Phase 4)
├── sh/               # User Data (Phase 4)
├── swm/              # S13 equipment identity check (Phase 4, historical name)
├── handler.go        # Application dispatcher
└── session.go        # Session management
```

### 1.2 Application IDs

| Application | AppID | Command Codes | RFC/TS |
|-------------|-------|---------------|--------|
| Gx | 16777238 | CCR/CCA (272) | TS 29.212 |
| Gy | 16777239 | CCR/CCA (272) | TS 32.299 |
| Cx | 16777216 | MAR/MAA (303), SAR/SAA (301), LIR/LIA (302) | TS 29.229 |
| Sh | 16777217 | UDR/UDA (306), PUR/PUA (307), SNR/SNA (308), PNR/PNA (309) | TS 29.328 |
| S13 | 16777252 | ME-Identity-Check-Request/Answer (324) | TS 29.272 |

---

## 2. Gy - Online Charging (TS 32.299)

### 2.1 Overview

Gy provides real-time charging with quota management. The client (CTF - Charging Trigger Function) requests quota from the server (OCS - Online Charging System) before allowing service usage.

### 2.2 CCR/CCA Message Types

| CC-Request-Type | Value | Description |
|----------------|-------|-------------|
| INITIAL_REQUEST | 1 | First request for quota |
| UPDATE_REQUEST | 2 | Quota exhausted or re-authorization |
| TERMINATION_REQUEST | 3 | Session end, final reporting |
| EVENT_REQUEST | 4 | One-time charging event |

### 2.3 Key AVPs (Gy Specific)

```go
// Gy AVPs: RFC 4006/8506 credit-control AVPs (vendor 0) plus 3GPP
// service-information AVPs (vendor 10415).
const (
    // Service Information (3GPP vendor 10415)
    AVPCodeServiceInformation       = 873
    AVPCodePSInformation            = 874
    AVPCode3GPPChargingId           = 2
    AVPCode3GPPPDPType              = 3
    AVPCode3GPPChargingCharacteristics = 13
    AVPCode3GPPMSISDN               = 701

    // Credit Control (RFC 4006/8506, vendor 0)
    AVPCodeSubscriptionId           = 443
    AVPCodeServiceContextId         = 461
    AVPCodeRequestedServiceUnit     = 437
    AVPCodeGrantedServiceUnit       = 431
    AVPCodeUsedServiceUnit          = 446
    AVPCodeRatingGroup              = 432
    AVPCodeResultCode               = 268
    AVPCodeFinalUnitIndication      = 430
    AVPCodeValidityTime             = 448
    AVPCodeTimeQuotaThreshold       = 868
    AVPCodeVolumeQuotaThreshold     = 869
    AVPCodeQuotaConsumptionTime     = 881
    AVPCodeQuotaHoldingTime         = 871
    AVPCodeReportingReason          = 872
    AVPCodeServiceIdentifier        = 439
)
```

### 2.4 Session State Machine

```mermaid
stateDiagram-v2
    [*] --> IDLE
    IDLE --> ACTIVE: CCR(Initial) sent
    ACTIVE --> ACTIVE: CCR(Update) / CCA(Granted)
    ACTIVE --> TERMINATING: CCR(Terminate) sent
    TERMINATING --> IDLE: CCA(Success)
    ACTIVE --> ABORTED: CCA(Reject/Timeout) / Network Failure
    ABORTED --> IDLE: Cleanup
    
    note right of ACTIVE
        Quota management active
        Multiple rating groups
        Validity timer per grant
    end note
```

### 2.5 Quota Management

```go
// QuotaGrant represents a granted quota
type QuotaGrant struct {
    RatingGroup       uint32
    ServiceIdentifier uint32
    TimeQuota         time.Duration    // seconds
    VolumeQuota       uint64           // bytes
    EventQuota        uint32           // events
    ValidityTime      time.Time
    QuotaHoldingTime  time.Duration
    ReportingReason   uint32
}

// QuotaConsumption tracks usage
type QuotaConsumption struct {
    RatingGroup       uint32
    TimeUsed          time.Duration
    VolumeUsed        uint64
    EventsUsed        uint32
    LastUpdate        time.Time
}
```

### 2.6 Configuration

```yaml
diameter_gy:
  enabled: true
  peer_host: "ocs.example.com"
  peer_realm: "example.com"
  app_id: 16777239
  
  session:
    timeout: 300s
    max_retries: 3
    retry_interval: 1s
  
  quota:
    default_time_quota: 3600s
    default_volume_quota: 1048576  # 1MB
    default_event_quota: 100
    validity_time: 300s
    quota_holding_time: 60s
  
  ccf:
    enabled: true  # Credit Control Failure Handling
    action: "continue"  # continue, terminate, retry
```

---

## 3. Cx/Dx - Authentication (TS 29.229, vector containers from TS 29.272)

### 3.1 Overview

Cx/Dx interfaces handle authentication and authorization between MME/SGSN and HSS. Cx is used for LTE (MME-HSS), Dx for 2G/3G (SGSN-HSS).

### 3.2 Command Codes

| Command | Code | Description |
|---------|------|-------------|
| MAR/MAA | 303 | Multimedia-Authentication-Request/Answer (exposed as `AAR`/`AAA` in Go for historical reasons) |
| SAR/SAA | 301 | Server-Assignment-Request/Answer |
| LIR/LIA | 302 | Location-Info-Request/Answer |
| UAR/UAA | 300 | User-Authorization-Request/Answer (not implemented) |

### 3.3 Key AVPs (Cx Specific)

```go
// Cx (TS 29.229) and reused S6a (TS 29.272) AVPs. Vendor ID 10415.
const (
    // Authentication / server assignment
    AVPCodeAuthRequestType        = 274  // RFC 6733 base AVP
    AVPCodeOriginatingRequest     = 633
    AVPCodeUserIdentity           = 700
    AVPCodeVisitedNetworkId       = 600
    AVPCodeAuthenticationInfo     = 1413
    AVPCodeEUTRANVector           = 1414
    AVPCodeUTRANVector            = 1415
    AVPCodeGERANVector            = 1416
    AVPCodeAuthScheme             = 608  // SIP-Authentication-Scheme (UTF8String)
    AVPCodeReSynchronizationInfo  = 1411
    AVPCodeConfidentialityKey     = 625
    AVPCodeIntegrityKey           = 626
    AVPCodeKASME                  = 1450
    AVPCodeItemNumber             = 1419
    AVPCodeNumberRequestedVectors = 1410
    AVPCodeRAND                   = 1447
    AVPCodeXRES                   = 1448
    AVPCodeAUTN                   = 1449
    AVPCodeSRES                   = 1454
    AVPCodeKC                     = 1453

    // Server assignment
    AVPCodeServerName             = 602
    AVPCodeServerAssignmentType   = 614

    // IMS Cx (TS 29.229) — SIP-Auth-Data-Item container
    AVPCodeSIPAuthDataItem        = 612  // Grouped
    AVPCodeSIPItemNumber          = 613
    AVPCodeSIPAuthenticationScheme = 608 // Same as AuthScheme
    AVPCodeSIPServerName          = 602  // Same as ServerName
    AVPCodeAuthenticate           = 615  // EAP-AKA/AKA'/SIM
)
```

### 3.4 Authentication Vectors

```go
// EUTRANVector represents EPS authentication vector
type EUTRANVector struct {
    RAND   []byte  // 16 bytes
    XRES   []byte  // Expected response
    AUTN   []byte  // Authentication token
    KASME  []byte  // Key for ASME
}

// UTRANVector represents UMTS authentication vector
type UTRANVector struct {
    RAND []byte  // 16 bytes
    XRES []byte  // Expected response
    AUTN []byte  // Authentication token
    CK   []byte  // Cipher key
    IK   []byte  // Integrity key
}

// GERANVector represents GSM authentication vector
type GERANVector struct {
    RAND []byte  // 16 bytes
    SRES []byte  // Signed response
    Kc   []byte  // Cipher key
}

// SIPAuthDataItem is the IMS Cx authentication container (TS 29.229).
type SIPAuthDataItem struct {
    ItemNumber             uint32
    SIPAuthenticationScheme string
    SIPServerName          string
    AuthenticationInfo     *AuthenticationInfo // Reused S6a vectors
}
```

### 3.5 MAR/MAA Flow

The Go API keeps the historical `AAR`/`AAA` type names for this exchange.
On the wire the command is `MAR`/`MAA` (303). The authentication payload uses
the 3GPP `Authentication-Info` container with E-UTRAN/UTRAN/GERAN vectors,
which is the same container used by S6a; a production Cx deployment against an
IMS HSS should use `SIP-Auth-Data-Item` instead (see the interoperability
note in section 3.7).

```mermaid
sequenceDiagram
    autonumber
    participant MME as MME/SGSN
    participant SGW as sigma-sgw
    participant NATS as NATS Bus
    participant HLR as sigma-hlr (HSS)

    MME->>SGW: MAR (Multimedia-Auth-Request, cmd 303)
    SGW->>NATS: Publish: sigma.diameter.cx.mar
    NATS->>HLR: Deliver: sigma.diameter.cx.mar
    
    HLR->>HLR: Auth Lookup
    HLR->>HLR: Generate Vectors (E-UTRAN/UTRAN/GERAN)
    
    HLR->>NATS: Publish: sigma.diameter.cx.maa
    NATS->>SGW: Deliver: sigma.diameter.cx.maa
    
    SGW->>MME: MAA (vectors)
```

### 3.6 Configuration

```yaml
diameter_cx:
  enabled: true
  peer_host: "hss.example.com"
  peer_realm: "example.com"
  app_id: 16777216
  
  authentication:
    supported_schemes: ["EAP-AKA", "EAP-AKA'", "EAP-SIM"]
    eutran_vectors: 5
    utran_vectors: 5
    geran_vectors: 5
  
  server_assignment:
    enabled: true
    server_types: ["MME", "SGSN"]
  
  location:
    enabled: true
    supported_types: ["MME", "SGSN", "GMLC"]

# Per-node HLR config (in hlr section of unified config.yaml)
hlr:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3868"
    local_host: "sigma-hlr.example.com"
    local_realm: "example.com"
    ims_mode: false  # true = SIP-Auth-Data-Item (IMS Cx), false = Authentication-Info (S6a)
```

### 3.7 Interoperability Note

The package advertises the Cx application id (`16777216`) and uses the Cx
command codes (`MAR`/`MAA` 303, `SAR`/`SAA` 301, `LIR`/`LIA` 302). It now
supports **both** authentication payload shapes, selectable via the
`hlr.diameter.ims_mode` configuration flag:

- **S6a style** (`ims_mode: false`, default, backward compatible): `Authentication-Info` (1413)
  with E-UTRAN/UTRAN/GERAN vectors — used by `sigma-hlr` and lab HSS paths.
- **IMS Cx style** (`ims_mode: true`, TS 29.229): `SIP-Auth-Data-Item` (612) grouped AVP
  containing `SIP-Authentication-Scheme` (608), `SIP-Item-Number` (613),
  `SIP-Server-Name` (602), and an embedded `Authentication-Info` (1413).

The `AAA` struct carries both `AuthenticationInfo` and `SIPAuthDataItem` fields;
the encoder emits whichever is non-nil (based on `imsMode`). This enables
interoperability with production IMS HSS while keeping the existing S6a path working.

---

## 4. Sh - User Data (TS 29.328)

### 4.1 Overview

Sh interface allows application servers to access and modify user data in the HSS. It supports query, update, and notification subscription.

### 4.2 Command Codes

| Command | Code | Description |
|---------|------|-------------|
| UDR/UDA | 306 | User-Data-Request/Answer |
| PUR/PUA | 307 | Profile-Update-Request/Answer |
| SNR/SNA | 308 | Subscribe-Notifications-Request/Answer |
| PNR/PNA | 309 | Push-Notification-Request/Answer |

### 4.3 Data References

| Data Reference | Value | Description |
|----------------|-------|-------------|
| RepositoryData | 0 | Generic repository data |
| IMSUserState | 1 | IMS registration state |
| SCSF | 2 | Serving-CSCF name |
| InitialFilterCriteria | 3 | iFC for IM CN subsystem |
| LocationInformation | 4 | User location |
| UserState | 5 | User state (PS/CS) |
| ChargingInfo | 6 | Charging information |
| MSISDN | 7 | MSISDN |
| PSIActivation | 8 | PSI activation state |
| DSAI | 9 | DSAI tag |
| UEReachability | 10 | UE reachability |
| UserIdentity | 11 | User identity (IMSI/IMPU) |
| AliasedPublicIdentity | 12 | Aliased public identity |

### 4.4 Key AVPs (Sh Specific)

```go
// Sh AVPs (TS 29.328), vendor ID 10415. Note that Sh User-Data (702)
// differs from the Cx User-Data AVP (606).
const (
    AVPCodeUserIdentity       = 700
    AVPCodeMSISDN             = 701
    AVPCodeUserData           = 702
    AVPCodeDataReference      = 703
    AVPCodeServiceIndication  = 704
    AVPCodeSubsReqType        = 705
    AVPCodeExpiryTime         = 709
    AVPCodeSendDataIndication = 710
    AVPCodeDSAITag            = 711
    AVPCodeRequestedNodes     = 713
    AVPCodeRepositoryData     = 715

    AVPCodePublicIdentity      = 601
    AVPCodeVisitedNetworkId    = 600
    AVPCodeServerName          = 602
    AVPCodeServerCapabilities  = 603
    AVPCodeMandatoryCapability = 604
    AVPCodeOptionalCapability  = 605
    AVPCodeApplicationServer   = 836
    AVPCodeServiceInformation  = 873
)
```

### 4.5 UDR/UDA Flow

```
AS (Application Server)    sigma-sgw           NATS            sigma-hlr (HSS)
    |                         |                 |                  |
    |-- UDR(RepositoryData) ->|                 |                  |
    |                         |-- NATS Pub ---->|----------------->|
    |                         |                 |                  |-- Query Repository
    |                         |<-- NATS Resp ---|<-----------------|
    |<-- UDA(Data) -----------|                 |                  |
```

### 4.6 Configuration

```yaml
diameter_sh:
  enabled: true
  peer_host: "hss.example.com"
  peer_realm: "example.com"
  app_id: 16777217
  
  data_references:
    - "RepositoryData"
    - "IMSUserState"
    - "InitialFilterCriteria"
    - "LocationInformation"
    - "MSISDN"
    - "UserIdentity"
  
  notifications:
    enabled: true
    expiry: 3600s
```

---

## 5. S13 - Equipment Identity Check (TS 29.272)

### 5.1 Overview

S13 allows an EIR to check equipment identity. The implementation lives in
`pkg/sigma-core/diameter/swm` and keeps the historical `swm` package name and
`ESR`/`ESA` type names, but the wire protocol is 3GPP S13: application id
16777252 and command 324 (ME-Identity-Check-Request/Answer).

### 5.2 Command Codes

| Command | Code | Description |
|---------|------|-------------|
| ME-Identity-Check-Request/Answer (ESR/ESA) | 324 | Equipment identity check |

### 5.3 Key AVPs (S13 Specific)

```go
// S13 AVPs (TS 29.272), vendor ID 10415.
const (
    AVPCodeTerminalInformation = 1401 // Grouped
    AVPCodeIMEI                = 1402 // OctetString
    AVPCodeSoftwareVersion     = 1403 // UTF8String
    AVPCodeEquipmentStatus     = 1445 // Enumerated
    AVPCodeIMEISV              = 20   // 3GPP-IMEISV, OctetString
)
```

### 5.4 Equipment Status Values

| Value | Status | Description |
|-------|--------|-------------|
| 0 | WHITE_LIST | Valid equipment |
| 1 | GREY_LIST | Under observation |
| 2 | BLACK_LIST | Stolen/lost/fraudulent |

### 5.5 ESR/ESA Flow

```
MSC/VLR          sigma-sgw           NATS            sigma-eir (EIR)
    |                  |                 |                  |
    |-- ESR(IMEI) ----->|                 |                  |
    |                  |-- NATS Pub ---->|----------------->|
    |                  |                 |                  |-- Check IMEI
    |                  |<-- NATS Resp ---|<-----------------|
    |<-- ESA(Status) ---|                 |                  |
```

### 5.6 Configuration

```yaml
eir:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3869"
    local_host: "sigma-eir.example.com"
    local_realm: "example.com"
    cache_ttl: "86400s"  # 24 hours
```

---

## 6. Unified Application Dispatcher

### 6.1 Architecture

```go
// ApplicationDispatcher routes Diameter messages to application handlers
type ApplicationDispatcher struct {
    handlers map[uint32]ApplicationHandler  // AppID -> Handler
    base     *base.Peer
    router   *Router
    firewall *Firewall
}

// ApplicationHandler interface for each Diameter application
type ApplicationHandler interface {
    HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error)
    HandleAnswer(ctx context.Context, msg *base.Message) error
    GetAppID() uint32
    GetSupportedCommands() []uint32
}
```

### 6.2 Message Routing

```mermaid
flowchart TD
    DiameterMsg[Diameter Message] --> Dispatcher
    Dispatcher -->|AppID: 16777238| GxHandler
    Dispatcher -->|AppID: 16777239| GyHandler
    Dispatcher -->|AppID: 16777216| CxHandler
    Dispatcher -->|AppID: 16777217| ShHandler
    Dispatcher -->|AppID: 16777252| S13Handler
    Dispatcher -->|Unknown| ErrorHandler
    
    GxHandler --> Router
    GyHandler --> Router
    CxHandler --> Router
    ShHandler --> Router
    S13Handler --> Router
    
    Router --> Firewall
    Firewall --> NATS
```

### 6.3 Dispatcher Configuration

```go
func NewDispatcher(peer *base.Peer, router *Router, fw *Firewall) *ApplicationDispatcher {
    d := &ApplicationDispatcher{
        base:     peer,
        router:   router,
        firewall: fw,
        handlers: make(map[uint32]ApplicationHandler),
    }
    
    // Register all applications
    d.RegisterHandler(gx.NewHandler(peer, router, fw))
    d.RegisterHandler(gy.NewHandler(peer, router, fw))
    d.RegisterHandler(cx.NewHandler(peer, router, fw))
    d.RegisterHandler(sh.NewHandler(peer, router, fw))
    d.RegisterHandler(swm.NewHandler(peer, router, fw)) // S13 wire semantics
    
    return d
}
```

---

## 7. Session Management

### 7.1 Diameter Session State

```go
// DiameterSession represents a Diameter session across applications
type DiameterSession struct {
    SessionID    string            // Session-Id AVP
    AppID        uint32            // Application ID
    State        SessionState
    PeerHost     string
    PeerRealm    string
    CreatedAt    time.Time
    ExpiresAt    time.Time
    Metadata     map[string]string // IMSI, MSISDN, RatingGroup, etc.
    Quotas       map[uint32]*QuotaGrant // For Gy
    Vectors      []*AuthVector      // For Cx
}
```

### 7.2 Redis Storage

```go
// Session keys
// sigma:diameter:session:{session_id} -> JSON session
// sigma:diameter:session:app:{app_id}:{key} -> App-specific index
// sigma:diameter:session:peer:{peer_host} -> Peer sessions

const (
    SessionTTL        = 300 * time.Second  // Default
    GySessionTTL      = 3600 * time.Second // Longer for charging
    CxSessionTTL      = 180 * time.Second
    ShSessionTTL      = 3600 * time.Second
    SwmSessionTTL     = 86400 * time.Second // S13 (historical name)
)
```

---

## 8. Configuration Integration

### 8.1 Per-Node Diameter Config

Diameter applications are hosted by the node that owns the corresponding
business logic. `sigma-sgw` terminates Gx/Gy; `sigma-hlr` terminates Cx/Sh; and
`sigma-eir` terminates S13. Each node has its own `diameter` block.

```yaml
# sigma-sgw: policy and charging
diameter:
  enabled: true
  local_host: "sigma-sgw.example.com"
  local_realm: "example.com"
  listen_addr: "0.0.0.0:3868"
  peers:
    - host: "pcrf.example.com"
      realm: "example.com"
      port: 3868
      apps: ["gx", "gy"]
    - host: "ocs.example.com"
      realm: "example.com"
      port: 3868
      apps: ["gy"]

# sigma-hlr: authentication (Cx 16777216) and user data (Sh 16777217)
hlr:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3868"
    local_host: "sigma-hlr.example.com"
    local_realm: "example.com"

# sigma-eir: equipment identity check (S13)
eir:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3869"
    local_host: "sigma-eir.example.com"
    local_realm: "example.com"
    cache_ttl: "5m"
```

---

## 9. Testing Strategy

### 9.1 Unit Tests

- [ ] Gy: CCR/CCA encode/decode for all request types
- [ ] Gy: Quota grant/consumption logic
- [ ] Gy: Validity timer and quota holding time
- [ ] Cx: MAR/MAA with EUTRAN/UTRAN/GERAN vectors (historical AAR/AAA names)
- [x] Cx: SIPAuthDataItem encode/decode round-trip (AVP 612, vendor 10415)
- [x] Cx: AAA dual-mode: S6a Authentication-Info (1413) vs IMS SIP-Auth-Data-Item (612)
- [ ] Cx: MAR/MAA with SIP-Auth-Data-Item (IMS Cx style)
- [ ] Cx: SAR/SAA server assignment
- [ ] Sh: UDR/UDA for all data references
- [ ] Sh: PUR/PUA profile updates
- [ ] Sh: SNR/SNA notification subscription
- [ ] S13: ME-Identity-Check (ESR/ESA) equipment status
- [ ] Session management across applications

### 9.2 Integration Tests (with freeDiameter)

- [ ] Gx: CCR Initial/Update/Terminate flow
- [ ] Gy: Online charging with quota management
- [x] Cx: IMS mode authentication vector retrieval (MAR/MAA with SIP-Auth-Data-Item)
- [ ] Cx: Server assignment
- [ ] Sh: User data query and update
- [ ] Sh: Notification subscription
- [ ] S13: Equipment status check
- [ ] Multi-application: Concurrent Gx + Gy + Cx on same peer

#### 9.2.1 Running the IMS Cx Integration Test

```bash
# Start dependencies (freeDiameter, Redis, NATS)
docker-compose -f deploy/docker-compose.yml up -d freediameter redis nats

# Run the integration test (requires build tag)
go test -tags=integration -v ./tests/integration/... -run TestIMSModeAgainstFreeDiameter
```

The test:
1. Starts a SIGMA HLR in IMS mode (`ims_mode: true`) on port 3870
2. Connects to freeDiameter as an MME peer on port 3868
3. Sends a MAR (Multimedia-Auth-Request, cmd 303) with IMSI
4. Verifies the MAA response contains `SIP-Auth-Data-Item` (AVP 612) with:
   - `SIP-Authentication-Scheme` = "EAP-AKA"
   - Embedded `Authentication-Info` with EUTRAN vectors (RAND, XRES, AUTN, KASME)

### 9.3 Test Vectors

```go
// Example Gy test vector
func TestGyCCRInitial(t *testing.T) {
    ccr := &gy.CCR{
        SessionID:       "test-session;12345;ocs.example.com",
        CCRequestType:   gy.CCRequestTypeInitial,
        CCRequestNumber: 1,
        SubscriptionID: &gy.SubscriptionID{
            Type:  0, // E.164
            Value: "15551234567",
        },
        RequestedServiceUnit: &gy.ServiceUnit{
            TimeQuota: 3600,
        },
        RatingGroup: 1,
    }
    
    data, err := ccr.Encode()
    assert.NoError(t, err)
    
    decoded, err := gy.DecodeCCR(data)
    assert.NoError(t, err)
    assert.Equal(t, ccr.SessionID, decoded.SessionID)
}
```

---

## 10. Acceptance Criteria

Phase 4 is complete when:

1. [ ] All 4 applications (Gy, Cx, Sh, S13) implemented in `pkg/sigma-core/diameter/`
2. [ ] Each application builds and passes unit tests
3. [ ] Gy: Online charging with quota management working against freeDiameter OCS
4. [ ] Cx: Authentication vector retrieval (EUTRAN/UTRAN/GERAN) working
5. [ ] Cx: Server assignment (SAR/SAA) working
6. [ ] Sh: User data query (UDR/UDA) for all data references
7. [ ] Sh: Profile update (PUR/PUA) and notifications (SNR/SNA) working
8. [ ] S13: Equipment status check (ME-Identity-Check) working
9. [ ] Unified dispatcher routes messages by AppID correctly
10. [ ] Session management with Redis persistence
11. [ ] Integration tests pass with freeDiameter simulating PCRF, HSS, OCS, EIR
12. [ ] Code coverage > 80% for all diameter application packages

---

*End of Phase 4 Specification*