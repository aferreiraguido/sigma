# Phase 5 Specification: 5G Service Based Architecture (SBA)

**Version:** 1.0.0
**Status:** Draft
**Phase:** 5 - 5G SBA Foundation
**Dependencies:** Phase 1 (HTTP/2, OAuth2) ✅

---

## 1. Overview

This specification defines the complete 5G Service Based Architecture implementation for SIGMA, including NRF registration/discovery, SBI client for standard interfaces, OAuth2 security, and JSON codec for 3GPP TS 29.571 data types.

### 1.1 5G SBA Architecture (TS 29.500)

```
┌─────────────────────────────────────────────────────────────────┐
│                      5G Core Network Functions                   │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│   ┌─────────┐    ┌─────────┐    ┌─────────┐    ┌─────────┐     │
│   │  AMF    │    │  SMF    │    │  AUSF   │    │  PCF    │     │
│   │ (N1/N2) │    │ (N4/N7) │    │ (N5/N12)│    │ (N7/N16)│     │
│   └────┬────┘    └────┬────┘    └────┬────┘    └────┬────┘     │
│        │              │              │              │           │
│        └──────────────┼──────────────┼──────────────┘           │
│                       ▼              ▼                           │
│              ┌─────────────────────────┐                         │
│              │         NRF             │                         │
│              │  (Service Discovery)    │                         │
│              └───────────┬─────────────┘                         │
│                          │                                       │
│         ┌───────────────┼───────────────┐                       │
│         ▼               ▼               ▼                       │
│   ┌──────────┐    ┌──────────┐    ┌──────────┐                 │
│   │   UDM    │    │   UDR    │    │   NEF    │                 │
│   │ (N8/N10) │    │ (N8/N10) │    │ (N33)    │                 │
│   └──────────┘    └──────────┘    └──────────┘                 │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 1.2 SIGMA 5G SBA Components

```
pkg/sigma-core/sba/
├── http2/              # HTTP/2 Client with TLS (Phase 1 ✅)
├── oauth2/             # OAuth2 Client Credentials (Phase 1 ✅)
├── json/               # TS 29.571 JSON Codec (Phase 1 ✅)
├── nrf/                # NRF Registration/Discovery (Phase 5)
├── sbi/                # Generic SBI Client (Phase 5)
├── n11/                # Nsmf_PDUSession, Namf_Communication
├── n16/                # Nudm_SDM, Nudm_UEAU
├── n20/                # Nudr_DataRepository
├── n26/                # Npcf_PolicyAuthorization, Nnssf_NSSelection
└── client.go           # Unified SBA Client
```

---

## 2. NRF - Network Repository Function (TS 29.510)

### 2.1 Services

| Service | API | Description |
|---------|-----|-------------|
| Nnrf_NFManagement | NFRegister, NFDeregister, NFStatusSubscribe | NF Lifecycle |
| Nnrf_NFDiscovery | NFDiscover, Search | Service Discovery |

### 2.2 NF Profile (TS 29.510)

```go
// NFProfile represents a Network Function profile
type NFProfile struct {
    NFInstanceID    string          `json:"nfInstanceId"`
    NFType          string          `json:"nfType"`          // AMF, SMF, UPF, PCF, etc.
    NFStatus        string          `json:"nfStatus"`        // REGISTERED, SUSPENDED, UNDISCOVERABLE
    FQDN            string          `json:"fqdn,omitempty"`
    IPv4Addresses   []string        `json:"ipv4Addresses,omitempty"`
    IPv6Addresses   []string        `json:"ipv6Addresses,omitempty"`
    Capacity        int             `json:"capacity,omitempty"`         // 0-65535
    HeartbeatTimer  int             `json:"heartbeatTimer,omitempty"`   // seconds
    SNssais         []SNssai        `json:"snssais,omitempty"`
    NFServiceList   []NFService     `json:"nfServiceList,omitempty"`
    CustomData      map[string]string `json:"customData,omitempty"`
}

// NFService represents an NF service instance
type NFService struct {
    ServiceInstanceID string                `json:"serviceInstanceId"`
    ServiceName       string                `json:"serviceName"`       // Nsmf_PDUSession, etc.
    Versions          []NFServiceVersion    `json:"versions"`
    Scheme            string                `json:"scheme"`            // http, https
    NFServiceStatus   string                `json:"nfServiceStatus"`   // REGISTERED, SUSPENDED
    FQDN              string                `json:"fqdn,omitempty"`
    IPEndPoints       []IPEndPoint          `json:"ipEndPoints,omitempty"`
    APIPrefix         string                `json:"apiPrefix,omitempty"`
    DefaultNotificationSubscriptions []NotificationSubscription `json:"defaultNotificationSubscriptions,omitempty"`
}
```

### 2.3 Registration Flow

```mermaid
sequenceDiagram
    participant NF as Network Function (e.g., SMF)
    participant SGW as sigma-sgw
    participant NRF as NRF
    
    NF->>SGW: Register NF (NFProfile)
    SGW->>SGW: Generate NFInstanceID if not provided
    SGW->>SGW: OAuth2 Token (Client Credentials)
    SGW->>NRF: PUT /nnrf-nfm/v1/nf-instances/{nfInstanceId}
    NRF-->>SGW: 201 Created / 200 OK
    SGW-->>NF: Registration Success
    
    loop Heartbeat (every 30s)
        SGW->>NRF: PUT /nnrf-nfm/v1/nf-instances/{nfInstanceId} (update heartbeat)
        NRF-->>SGW: 200 OK
    end
    
    NF->>SGW: Deregister
    SGW->>NRF: DELETE /nnrf-nfm/v1/nf-instances/{nfInstanceId}
    NRF-->>SGW: 204 No Content
```

### 2.4 Discovery Flow

```mermaid
sequenceDiagram
    participant NF as Requesting NF (e.g., SMF)
    participant SGW as sigma-sgw
    participant NRF as NRF
    
    NF->>SGW: Discover NF (targetNFType=AMF, requestNFType=SMF)
    SGW->>SGW: OAuth2 Token
    SGW->>NRF: GET /nnrf-disc/v1/nf-instances?target-nf-type=AMF&request-nf-type=SMF
    NRF-->>SGW: 200 OK { nfInstances: [...] }
    SGW-->>NF: Discovered AMF instances with N11 service URLs
    
    NF->>SGW: Select AMF, Call N11 (Nsmf_PDUSession_Create)
    SGW->>AMF: POST /namf-comm/v1/ue-contexts (HTTPS/2)
```

### 2.5 Subscription to Notifications

```go
// Subscription for NF status changes
type Subscription struct {
    SubscriptionID   string   `json:"subscriptionId,omitempty"`
    NFType           string   `json:"nfType,omitempty"`
    NFStatus         []string `json:"nfStatus,omitempty"`         // REGISTERED, SUSPENDED
    ServiceNames     []string `json:"serviceNames,omitempty"`     // Nsmf_PDUSession, etc.
    NotificationURI  string   `json:"notificationUri"`
    ReqNotifEvents   []string `json:"reqNotifEvents,omitempty"`   // NF_REGISTERED, NF_DEREGISTERED, NF_PROFILE_CHANGED
    PLMNID           *PLMNID  `json:"plmnId,omitempty"`
    NFInstanceID     string   `json:"nfInstanceId,omitempty"`
    SNssais          []SNssai `json:"snssais,omitempty"`
    NsiList          []string `json:"nsiList,omitempty"`
}
```

---

## 3. SBI - Service Based Interfaces

### 3.1 Standard Interfaces Mapping

| Reference Point | Service API | Consumer | Producer | TS Spec |
|----------------|-------------|----------|----------|---------|
| N11 | Nsmf_PDUSession | AMF | SMF | TS 29.502 |
| N11 | Namf_Communication | SMF | AMF | TS 29.518 |
| N16 | Nudm_SDM | SMF/AMF | UDM | TS 29.503 |
| N16 | Nudm_UEAU | AUSF | UDM | TS 29.504 |
| N20 | Nudr_DataRepository | SMF/AMF | UDR | TS 29.504 |
| N26 | Npcf_PolicyAuthorization | SMF | PCF | TS 29.513 |
| N26 | Nnssf_NSSelection | AMF/SMF | NSSF | TS 29.531 |

### 3.2 Generic SBI Client

```go
// SBIClient provides generic Service Based Interface calls
type SBIClient struct {
    client     *http.Client
    nrf        *NRFClient
    oauth2     *oauth2.TokenManager
    baseURL    string  // Discovered from NRF
    serviceName string // e.g., "Nsmf_PDUSession"
}

// Do executes an SBI request with service discovery
func (c *SBIClient) Do(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
    // 1. Ensure we have a valid base URL (discover if needed)
    // 2. Build full URL
    // 3. Add OAuth2 token
    // 4. Execute request
    // 5. Handle 401/404 -> re-discover -> retry once
}

// GetNFService discovers and caches service URL
func (c *SBIClient) GetNFService(ctx context.Context, targetNFType, serviceName string) (*NFService, error)
```

### 3.3 Service Discovery Parameters

```go
type DiscoveryParams struct {
    TargetNFType        string            // AMF, SMF, PCF, etc.
    RequestNFType       string            // SMF, AMF, etc.
    ServiceNames        []string          // Nsmf_PDUSession, etc.
    SNssais             []SNssai          // Slice selection
    PreferredLocality   string            // Geographic preference
    PreferredAPIVersions map[string]string // Service -> version
    PLMNID              *PLMNID
    NsiList             []string          // Network Slice Instance
}
```

---

## 4. Interface Implementations

### 4.1 N11 - Nsmf_PDUSession (TS 29.502)

```go
// N11Client for SMF PDU Session Management
type N11Client struct {
    *SBIClient
}

// CreatePDUSession - N11 Create (AMF -> SMF)
func (c *N11Client) CreatePDUSession(ctx context.Context, req *CreatePDUSessionRequest) (*CreatePDUSessionResponse, error)

// UpdatePDUSession - N11 Update
func (c *N11Client) UpdatePDUSession(ctx context.Context, pduSessionID string, req *UpdatePDUSessionRequest) (*UpdatePDUSessionResponse, error)

// ReleasePDUSession - N11 Release
func (c *N11Client) ReleasePDUSession(ctx context.Context, pduSessionID string, req *ReleasePDUSessionRequest) (*ReleasePDUSessionResponse, error)

// PDUSessionStatusSubscribe - N11 Status Notification
func (c *N11Client) PDUSessionStatusSubscribe(ctx context.Context, req *StatusSubscribeRequest) (*StatusSubscribeResponse, error)

// Request Types (TS 29.502)
type CreatePDUSessionRequest struct {
    Supi                    string              `json:"supi"`
    PduSessionID            int                 `json:"pduSessionId"`
    Dnn                     string              `json:"dnn"`
    SNssai                  SNssai              `json:"snssai"`
    ServingNfIdentity       string              `json:"servingNfIdentity"`
    AnType                  AccessType          `json:"anType"`
    RatType                 RatType             `json:"ratType"`
    UeLocation              *UserLocation       `json:"ueLocation,omitempty"`
    UeTimeZone              string              `json:"ueTimeZone,omitempty"`
    RequestedQos            *RequestedQos       `json:"requestedQos,omitempty"`
    AlwaysOnRequested       bool                `json:"alwaysOnRequested,omitempty"`
    // ... additional fields per TS 29.502
}

type CreatePDUSessionResponse struct {
    PduSessionID            int                 `json:"pduSessionId"`
    N1SmInfoFromUe          *RefToBinaryData    `json:"n1SmInfoFromUe,omitempty"`
    N1SmInfoToUe            *RefToBinaryData    `json:"n1SmInfoToUe,omitempty"`
    PduSessionType          PduSessionType      `json:"pduSessionType"`
    SscMode                 SscMode             `json:"sscMode"`
    AuthorizedQos           *AuthorizedQos      `json:"authorizedQos"`
    UpSecurity              *UpSecurity         `json:"upSecurity,omitempty"`
    // ... additional fields
}
```

### 4.2 N11 - Namf_Communication (TS 29.518)

```go
// NamfClient for AMF Communication
type NamfClient struct {
    *SBIClient
}

// NonUeN2MessageTransfer - N2 info transfer (SMF -> AMF)
func (c *NamfClient) NonUeN2MessageTransfer(ctx context.Context, req *N2MessageTransferRequest) (*N2MessageTransferResponse, error)

// N1N2MessageTransfer - N1/N2 message transfer (SMF -> AMF -> UE)
func (c *NamfClient) N1N2MessageTransfer(ctx context.Context, ueContextID string, req *N1N2MessageTransferRequest) (*N1N2MessageTransferResponse, error)

// UEContextCreate - Create UE context in AMF
func (c *NamfClient) UEContextCreate(ctx context.Context, req *UEContextCreateRequest) (*UEContextCreateResponse, error)

// UEContextRelease - Release UE context
func (c *NamfClient) UEContextRelease(ctx context.Context, ueContextID string, req *UEContextReleaseRequest) error
```

### 4.3 N16 - Nudm_SDM (TS 29.503)

```go
// NudmClient for UDM Subscription Data Management
type NudmClient struct {
    *SBIClient
}

// GetSubscriptionData - Query subscription data
func (c *NudmClient) GetSubscriptionData(ctx context.Context, supi string, dataSets []DataSetName) (*SubscriptionDataSets, error)

// GetSharedData - Get shared data
func (c *NudmClient) GetSharedData(ctx context.Context, sharedDataIds []SharedDataId) (*SharedData, error)

// SubscribeToNotifications - Subscribe to data changes
func (c *NudmClient) SubscribeToNotifications(ctx context.Context, supi string, req *SubscriptionRequest) (*SubscriptionResponse, error)

// Unsubscribe - Unsubscribe from notifications
func (c *NudmClient) Unsubscribe(ctx context.Context, supi, subscriptionID string) error

// Data Sets (TS 29.503)
type DataSetName string

const (
    DataSetAM       DataSetName = "AM"         // Access and Mobility
    DataSetSMFSel   DataSetName = "SMF_SEL"    // SMF Selection
    DataSetUESliceMbr DataSetName = "UE_SLICE_MBR" // UE Slice MBR
    DataSetSMSMng   DataSetName = "SMS_MNG"    // SMS Management
    DataSetSMS      DataSetName = "SMS"        // SMS Subscription
    DataSetSM       DataSetName = "SM"         // Session Management
    DataSetTrace    DataSetName = "TRACE"      // Trace Configuration
)
```

### 4.4 N20 - Nudr_DataRepository (TS 29.504)

```go
// NudrClient for UDR Data Repository
type NudrClient struct {
    *SBIClient
}

// Subscription Data
func (c *NudrClient) CreateSubscriptionData(ctx context.Context, ueID string, data *SubscriptionData) error
func (c *NudrClient) GetSubscriptionData(ctx context.Context, ueID string) (*SubscriptionData, error)
func (c *NudrClient) UpdateSubscriptionData(ctx context.Context, ueID string, patch *JsonPatch) error
func (c *NudrClient) DeleteSubscriptionData(ctx context.Context, ueID string) error

// Policy Data
func (c *NudrClient) CreatePolicyData(ctx context.Context, ueID string, data *PolicyData) error
func (c *NudrClient) GetPolicyData(ctx context.Context, ueID string) (*PolicyData, error)

// Application Data
func (c *NudrClient) CreateApplicationData(ctx context.Context, ueID string, appID string, data *AppData) error
```

### 4.5 N26 - Npcf_PolicyAuthorization (TS 29.513)

```go
// NpcfClient for PCF Policy Authorization
type NpcfClient struct {
    *SBIClient
}

// CreateAppSession - Create application session (SMF -> PCF)
func (c *NpcfClient) CreateAppSession(ctx context.Context, req *AppSessionCreateRequest) (*AppSessionCreateResponse, error)

// UpdateAppSession - Update application session
func (c *NpcfClient) UpdateAppSession(ctx context.Context, appSessionID string, req *AppSessionUpdateRequest) (*AppSessionUpdateResponse, error)

// DeleteAppSession - Delete application session
func (c *NpcfClient) DeleteAppSession(ctx context.Context, appSessionID string) error

// App Session Events (TS 29.513)
type AppSessionCreateRequest struct {
    Supi                   string           `json:"supi"`
    Gpsi                   string           `json:"gpsi,omitempty"`
    PduSessionID           int              `json:"pduSessionId"`
    Dnn                    string           `json:"dnn"`
    SNssai                 SNssai           `json:"snssai"`
    ServingNetwork         PLMNID           `json:"servingNetwork"`
    UeLocation             *UserLocation    `json:"ueLocation,omitempty"`
    UeTimeZone             string           `json:"ueTimeZone,omitempty"`
    RequestedQos           *RequestedQos    `json:"requestedQos,omitempty"`
    SubscriptionID         string           `json:"subscriptionId,omitempty"`
    // ... additional fields
}
```

---

## 5. JSON Codec for TS 29.571

### 5.1 Common Data Types

```go
// Duration - ISO 8601 duration
type Duration string

// DateTime - ISO 8601 date-time
type DateTime time.Time

// SupportedFeatures - 3GPP feature bitmask
type SupportedFeatures string

// PLMNID - PLMN Identity
type PLMNID struct {
    MCC string `json:"mcc"`  // 3 digits
    MNC string `json:"mnc"`  // 2-3 digits
}

// SNssai - Single Network Slice Selection Assistance Information
type SNssai struct {
    SST int    `json:"sst"`              // 0-255
    SD  string `json:"sd,omitempty"`     // 6 hex chars
}

// Guami - Globally Unique AMF Identifier
type Guami struct {
    PLMNID PLMNID `json:"plmnId"`
    AMFID  string `json:"amfId"`          // 6 hex chars
}

// Tai - Tracking Area Identity
type Tai struct {
    PLMNID PLMNID `json:"plmnId"`
    TAC    string `json:"tac"`            // 4-6 hex chars
}

// Ecgi - E-UTRAN Cell Global Identity
type Ecgi struct {
    PLMNID      PLMNID `json:"plmnId"`
    EutraCellID string `json:"eutraCellId"` // 28 bits
}

// Ncgi - NR Cell Global Identity
type Ncgi struct {
    PLMNID   PLMNID `json:"plmnId"`
    NRCellID string `json:"nrCellId"`   // 36 bits
}

// UeId - UE Identity (SUPI/GPSI/PEI)
type UeId struct {
    SUPI string `json:"supi,omitempty"`  // Subscription Permanent Identifier
    GPSI string `json:"gpsi,omitempty"`  // Generic Public Subscription Identifier
    PEI  string `json:"pei,omitempty"`   // Permanent Equipment Identifier
}
```

### 5.2 Problem Details (RFC 7807)

```go
// ProblemDetails for HTTP error responses
type ProblemDetails struct {
    Type     string                 `json:"type,omitempty"`
    Title    string                 `json:"title,omitempty"`
    Status   int                    `json:"status,omitempty"`
    Detail   string                 `json:"detail,omitempty"`
    Instance string                 `json:"instance,omitempty"`
    Cause    string                 `json:"cause,omitempty"`
    InvalidParams []InvalidParam    `json:"invalidParams,omitempty"`
}

const (
    CauseUserUnknown           = "USER_UNKNOWN"
    CauseUserNotFound          = "USER_NOT_FOUND"
    CauseInvalidSupi           = "INVALID_SUPI"
    CauseInvalidGpsi           = "INVALID_GPSI"
    CauseInvalidPduSessionId   = "INVALID_PDU_SESSION_ID"
    CausePduSessionNotFound    = "PDU_SESSION_NOT_FOUND"
    CauseServiceNotAuthorized  = "SERVICE_NOT_AUTHORIZED"
    CauseInsufficientResources = "INSUFFICIENT_RESOURCES"
    CauseServiceUnavailable    = "SERVICE_UNAVAILABLE"
    CauseNfCongestion          = "NF_CONGESTION"
    CauseUnspecified           = "UNSPECIFIED"
)
```

### 5.3 JSON Patch (RFC 6902)

```go
// JsonPatchOperation for PATCH requests
type JsonPatchOperation struct {
    Op    string      `json:"op"`    // add, remove, replace, move, copy, test
    Path  string      `json:"path"`  // JSON Pointer
    Value interface{} `json:"value,omitempty"`
    From  string      `json:"from,omitempty"`
}
```

---

## 6. OAuth2 Security (Client Credentials Flow)

### 6.1 Token Management

```go
// TokenManager handles OAuth2 client credentials flow
type TokenManager struct {
    config       *ClientCredentialsConfig
    token        *oauth2.Token
    mu           sync.RWMutex
    refreshing   bool
    refreshChan  chan struct{}
}

// ClientCredentialsConfig for SBA
type ClientCredentialsConfig struct {
    TokenURL     string   // https://nrf:8000/oauth2/token
    ClientID     string   // NF Instance ID
    ClientSecret string   // Shared secret
    Scopes       []string // ["nnrf-nfm", "nnrf-disc", "nsmf-pdusession", ...]
}

// GetValidToken returns a valid access token
func (tm *TokenManager) GetValidToken(ctx context.Context) (string, error)

// AddAuthHeader adds Authorization header to request
func (tm *TokenManager) AddAuthHeader(req *http.Request) error
```

### 6.2 Token Flow

```mermaid
sequenceDiagram
    participant NF as Network Function
    participant SGW as sigma-sgw (Token Manager)
    participant NRF as NRF (Auth Server)
    
    NF->>SGW: SBI Request (needs auth)
    SGW->>SGW: Check token cache
    alt Token Valid
        SGW->>NF: Add Authorization: Bearer <token>
        SGW->>Producer: Forward SBI Request
    else Token Expired/Missing
        SGW->>NRF: POST /oauth2/token (client_credentials)
        NRF-->>SGW: 200 OK { access_token, expires_in }
        SGW->>SGW: Cache token with expiry
        SGW->>NF: Add Authorization: Bearer <new_token>
        SGW->>Producer: Forward SBI Request
    end
```

### 6.3 Scope Mapping

| SBA Interface | Required Scopes |
|---------------|-----------------|
| Nnrf_NFManagement | nnrf-nfm |
| Nnrf_NFDiscovery | nnrf-disc |
| Nsmf_PDUSession | nsmf-pdusession |
| Namf_Communication | namf-comm |
| Nudm_SDM | nudm-sdm |
| Nudm_UEAU | nudm-ueau |
| Nudr_DataRepository | nudr-dr |
| Npcf_PolicyAuthorization | npcf-polauth |
| Nnssf_NSSelection | nnssf-nsselection |

---

## 7. Configuration

### 7.1 SBA Client Config

```yaml
sba:
  # NRF Configuration
  nrf:
    url: "https://nrf:8000"
    nf_instance_id: ""  # Auto-generated if empty
    nf_type: "SMF"      # AMF, SMF, PCF, etc.
    nf_status: "REGISTERED"
    fqdn: "smf.example.com"
    ipv4_addresses: ["10.0.1.10"]
    capacity: 65535
    heartbeat_timer: 30
    snssais:
      - sst: 1
        sd: "010203"
    service_names:
      - "Nsmf_PDUSession"
      - "Nsmf_EventExposure"
  
  # OAuth2 Configuration
  oauth2:
    token_url: "https://nrf:8000/oauth2/token"
    client_id: "sigma-sba-client"
    client_secret: "secret"
    scopes:
      - "nnrf-nfm"
      - "nnrf-disc"
      - "nsmf-pdusession"
      - "namf-comm"
      - "nudm-sdm"
      - "nudr-dr"
      - "npcf-polauth"
  
  # TLS Configuration
  tls:
    cert_file: "/etc/sigma/certs/sba.crt"
    key_file: "/etc/sigma/certs/sba.key"
    ca_file: "/etc/sigma/certs/ca.crt"
    insecure_skip_verify: false
  
  # HTTP/2 Settings
  http2:
    max_concurrent_streams: 100
    idle_conn_timeout: 90s
    max_conns_per_host: 100
    request_timeout: 30s
  
  # Service Discovery Cache
  discovery:
    cache_ttl: 300s
    max_retries: 3
    retry_interval: 1s
```

---

## 7. Implementation Structure

### 7.1 Package Organization

```
pkg/sigma-core/sba/
├── http2/
│   ├── http2.go          # HTTP/2 client (Phase 1 ✅)
│   └── http2_test.go
├── oauth2/
│   ├── oauth2.go         # Token manager (Phase 1 ✅)
│   └── oauth2_test.go
├── json/
│   ├── json.go           # TS 29.571 codec (Phase 1 ✅)
│   ├── types.go          # Common types
│   ├── patch.go          # RFC 6902 JSON Patch
│   └── json_test.go
├── nrf/
│   ├── nrf.go            # NRF client (Phase 5)
│   ├── types.go          # NF Profile, Service types
│   ├── registration.go   # NF Register/Deregister
│   ├── discovery.go      # NF Discover
│   ├── subscription.go   # Status subscriptions
│   └── nrf_test.go
├── sbi/
│   ├── sbi.go            # Generic SBI client (Phase 5)
│   ├── discovery.go      # Service discovery
│   ├── client.go         # HTTP client wrapper
│   └── sbi_test.go
├── n11/
│   ├── n11.go            # Nsmf_PDUSession client
│   ├── pdu_session.go    # PDU session types
│   └── n11_test.go
├── n16/
│   ├── nudm.go           # Nudm_SDM client
│   ├── ueau.go           # Nudm_UEAU client
│   └── n16_test.go
├── n20/
│   ├── nudr.go           # Nudr_DataRepository client
│   └── n20_test.go
├── n26/
│   ├── npcf.go           # Npcf_PolicyAuthorization
│   ├── nnssf.go          # Nnssf_NSSelection
│   └── n26_test.go
└── client.go             # Unified SBA client factory
```

---

## 8. Testing Strategy

### 8.1 Unit Tests

- [ ] NRF: NFProfile marshal/unmarshal
- [ ] NRF: Registration request/response
- [ ] NRF: Discovery query/response
- [ ] NRF: Subscription management
- [ ] SBI: Service discovery caching
- [ ] SBI: Request execution with auth
- [ ] OAuth2: Token fetch/refresh
- [ ] OAuth2: Scope handling
- [ ] JSON: TS 29.571 types marshal/unmarshal
- [ ] JSON: ProblemDetails RFC 7807
- [ ] JSON: RFC 6902 JSON Patch
- [ ] N11: PDU Session request/response types
- [ ] N16: Subscription data types
- [ ] N20: Repository data types
- [ ] N26: Policy authorization types

### 8.2 Integration Tests (with Open5GS NRF)

- [ ] NF Registration → NRF
- [ ] NF Heartbeat → NRF
- [ ] NF Deregistration → NRF
- [ ] NF Discovery (target-nf-type=AMF)
- [ ] NF Discovery with SNSSAI filtering
- [ ] Subscription to NF status changes
- [ ] SBI Call: N11 Create PDU Session
- [ ] SBI Call: N16 Get Subscription Data
- [ ] SBI Call: N20 Create Subscription Data
- [ ] SBI Call: N26 Create App Session
- [ ] OAuth2: Token refresh on expiry
- [ ] OAuth2: Scope validation
- [ ] mTLS: Mutual TLS authentication

### 8.3 Load Tests

- [ ] NRF: 1000 concurrent registrations
- [ ] SBI: 2000 RPS with connection pooling
- [ ] Discovery: 500 QPS with caching

---

## 9. Acceptance Criteria

Phase 5 is complete when:

1. [ ] NRF client implements full Nnrf_NFManagement and Nnrf_NFDiscovery
2. [ ] NF Registration, Heartbeat, Deregistration working with Open5GS NRF
3. [ ] NF Discovery with all filter parameters (target-nf-type, SNSSAI, etc.)
4. [ ] Status subscription with notifications working
5. [ ] Generic SBI client with service discovery and caching
6. [ ] N11 Nsmf_PDUSession client (Create/Update/Release PDU Session)
7. [ ] N11 Namf_Communication client (N1/N2 message transfer)
8. [ ] N16 Nudm_SDM client (Get subscription data, notifications)
9. [ ] N20 Nudr_DataRepository client (CRUD operations)
10. [ ] N26 Npcf_PolicyAuthorization client (App session management)
11. [ ] OAuth2 Client Credentials flow with automatic token refresh
12. [ ] JSON codec for all TS 29.571 types + ProblemDetails + JSON Patch
13. [ ] mTLS support for SBI communication
14. [ ] Integration tests pass with Open5GS NRF
15. [ ] Code coverage > 80% for all SBA packages

---

*End of Phase 5 Specification*