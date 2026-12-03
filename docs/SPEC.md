# SIGMA — Specification Document

**Version:** 1.0.0-inception
**Status:** Inception Phase
**Last Updated:** 2026-11-28

---

## 1. Project Overview

**SIGMA** — **Si**gnaling **I**nterworking **G**ateway for **M**ulti-generation **A**pplications

A pure-Go multi-generation signaling interworking platform that bridges legacy SS7/SIGTRAN, Diameter, and 5G Service Based Architecture (SBA) via a shared multi-layer library (`pkg/sigma-core`) and an intelligent border gateway (`sigma-sgw`). It decouples telecom protocol complexity enabling modern value-added services with sub-millisecond latency and native integration with REST APIs, Webhooks, and AI.

### 1.1 Core Principles

- **Zero External C Dependencies**: Pure Go implementation where possible; only `ishidawataru/sctp` for SCTP transport
- **Spec-Driven Development**: Every component has a formal spec before implementation
- **Layered Architecture**: Clean separation between transport, routing, transaction, and application layers
- **Event-Driven**: NATS/gRPC internal bus for horizontal scaling
- **Observable by Default**: Structured logging, metrics (Prometheus), tracing (OpenTelemetry)

---

## 2. Architecture Specification

### 2.1 Component Diagram

```mermaid
flowchart TB
    subgraph External["External Networks (Multi-Generation)"]
        SS7["LEGACY SS7/SIGTRAN\nSCTP/M3UA/SCCP/TCAP/MAP"]
        Diameter["DIAMETER (SCTP/TCP)\nGx, Gy, Cx, Rx, Sh, S13"]
        SBA["5G SBA (HTTP/2 + JSON)\nN11/N16/N20/N26...\nSBI, NRF, AMF, SMF, AUSF, UDM, UDR, PCF, NEF"]
    end

    subgraph SGW["SIGNALING INTERWORKING GATEWAY (sigma-sgw)"]
        SS7Stack["SS7/SIGTRAN Stack\n(SCTP/M3UA/SCCP/TCAP/MAP)"]
        DiameterStack["Diameter Stack\n(Gx/Gy/Cx/Rx/Sh/S13)"]
        SBAStack["5G SBA Stack\n(HTTP/2, JSON, TLS)"]
        Router["Unified Signaling Router & Firewall\n(Protocol Translation, Rate Limiting,\nGT Routing, IMSI/MSISDN Mapping)"]
    end

    subgraph InternalBus["Internal Bus (NATS / gRPC) - Unified Event Fabric"]
        NATS[("NATS")]
    end

    subgraph VerticalNodes["Vertical Nodes"]
        USSD["sigma-ussd\n(SSN: 147) + Diameter (Sh/UDR)"]
        SMSC["sigma-smsc\n(SSN: 8) + Diameter (Gx/Gy)"]
        MMSC["sigma-mmsc\n(MM1/MM7) + HTTP"]
        HLR["sigma-hlr\n(SSN: 6) + Diameter (Cx/Sh)"]
        EIR["sigma-eir\n(SSN: 9) + Diameter (S13)"]
        SBA5G["sigma-5g\n(N11/N16/SBI Client)"]
    end

    subgraph SharedLib["SHARED LIBRARY: pkg/sigma-core"]
        SS7Core["SS7/SIGTRAN\n(M3UA/SCCP/TCAP/MAP)"]
        DiameterCore["Diameter\n(Base AVP, Gx/Gy/Cx/Rx/Sh/S13)"]
        SBACore["5G SBA\n(HTTP/2, JSON, TLS, NRF/SBI)"]
        ASN1Core["ASN.1 BER Codec\n+ Diameter Codec"]
        SessionCore["Unified Dialog/Session Manager\n(Redis-backed, Multi-protocol)"]
    end

    %% Connections
    SS7 -->|SCTP/M3UA/SCCP/TCAP/MAP| SS7Stack
    Diameter -->|TCP/SCTP + Diameter| DiameterStack
    SBA -->|HTTPS/2 + JSON| SBAStack

    SS7Stack --> Router
    DiameterStack --> Router
    SBAStack --> Router
    Router --> NATS

    NATS --> USSD
    NATS --> SMSC
    NATS --> MMSC
    NATS --> HLR
    NATS --> EIR
    NATS --> SBA5G

    USSD -.->|Import same Go package| SS7Core
    SMSC -.->|Import same Go package| SS7Core
    MMSC -.->|Import same Go package| SS7Core
    HLR -.->|Import same Go package| SS7Core
    EIR -.->|Import same Go package| SS7Core
    SBA5G -.->|Import same Go package| SS7Core

    SS7Core --> SS7Stack
    DiameterCore --> DiameterStack
    SBACore --> SBAStack
    ASN1Core -.-> SS7Stack
    ASN1Core -.-> DiameterStack
    SessionCore -.-> Router
```

### 2.1.1 Data, State & Modern Services Layer

```mermaid
flowchart TB
    subgraph Storage["Storage Layer"]
        Redis[("Redis Cluster\nSessions, Cache,\nRate Limiting")]
        PG[("PostgreSQL / ScyllaDB\nSubscriber Profiles,\nIMEIs, CDRs,\n5G SUPI/GPSI/PEI")]
        MinIO[("S3 / MinIO\nMMS Media,\nConfig Files")]
        Kafka[("Kafka\nEvent Streaming,\nCDR Pipeline")]
    end

    subgraph ModernServices["Modern Services"]
        APIs[["APIs / LLMs\n(Webhooks/IA)"]
        NRF[["NRF / Service\nDiscovery"]]
        OPA[["Policy Engine\n(OPA)"]]
    end
```

### 2.2 Monorepo Structure

```
sigma/
├── cmd/
│   ├── sigma-sgw/              # Signaling Interworking Gateway + Firewall
│   │   └── main.go
│   ├── sigma-ussd/             # USSD Gateway (SSN 147) + Webhook/LLM + Diameter Sh/UDR
│   │   └── main.go
│   ├── sigma-smsc/             # Short Message Service Center (SSN 8) + OMEGA + Diameter Gx/Gy
│   │   └── main.go
│   ├── sigma-mmsc/             # Multimedia Messaging Service Center (MM1/MM7 + Transcoder)
│   │   └── main.go
│   ├── sigma-hlr/              # Home Location Register / IoT (SSN 6) + Diameter Cx/Sh
│   │   └── main.go
│   ├── sigma-eir/              # Equipment Identity Register (SSN 9) + Diameter S13
│   │   └── main.go
│   └── sigma-5g/               # 5G SBA Client (N11/N16/N20/N26, NRF, SBI)
│       └── main.go
├── pkg/
│   └── sigma-core/             # Shared Multi-layer SDK
│       ├── sctp/               # Wrapper over ishidawataru/sctp (multi-homing, streams)
│       ├── m3ua/               # ASP State Machine (Up/Active), Point Codes (OPC/DPC)
│       ├── sccp/               # Global Title (GT) Routing & SubSystem Numbers (SSN)
│       ├── tcap/               # Transaction Management (Begin, Continue, End, Abort)
│       ├── asn1/               # ASN.1 BER Encoding/Decoding Engine (TLV)
│       ├── map/                # 3GPP TS 29.002 Definitions (USSD, SMS, HLR, EIR)
│       ├── diameter/           # Diameter Base Protocol + Applications (Gx, Gy, Cx, Rx, Sh, S13)
│       │   ├── avp/            # AVP Encoding/Decoding
│       │   ├── base/           # Diameter Base Protocol (RFC 6733)
│       │   ├── gx/             # 3GPP Gx (Policy/Charging)
│       │   ├── gy/             # 3GPP Gy (Online Charging)
│       │   ├── cx/             # 3GPP Cx (HSS/UE Auth)
│       │   ├── sh/             # 3GPP Sh (User Data)
│       │   └── swm/            # 3GPP S13 (EIR, historical package name)
│       └── sba/                # 5G Service Based Architecture
│           ├── http2/          # HTTP/2 Client with TLS
│           ├── nrf/            # NRF Service Discovery/Registration
│           ├── sbi/            # Service Based Interfaces (N11, N16, N20, N26...)
│           ├── json/           # JSON Codec for 3GPP TS 29.571
│           └── oauth2/         # OAuth2 Client Credentials for SBI
├── internal/
│   ├── bus/                    # Internal Transport Abstraction (NATS / gRPC)
│   ├── firewall/               # Unified Signaling Firewall (SS7, Diameter, 5G SBA)
│   ├── storage/                # Redis (sessions) & PostgreSQL/ScyllaDB Repositories
│   └── proto/                  # Protobuf Definitions for SGW <-> Nodes Communication
├── deploy/
│   ├── docker-compose.yml      # Local Env: osmo-stp + freeDiameter + NRF + NATS + Redis + Postgres
│   ├── osmocom/                # osmo-stp.cfg for SIGTRAN Testing
│   └── freediameter/           # freeDiameter config for Diameter Testing
├── go.mod
├── go.sum
├── README.md
├── SPEC.md
└── Makefile
```

---

## 3. Interface Contracts (pkg/sigma-core)

### 3.1 Transport & Routing Layer (sccp)

```go
package sccp

import "context"

// Address represents an SS7 signaling point (Point Code + SSN + Global Title)
type Address struct {
    PointCode     uint32
    SSN           uint8
    GlobalTitle   string
    NatureOfAddr  uint8
    NumberingPlan uint8
}

// Payload encapsulates an SCCP Unitdata (UDT) frame ready for TCAP
type Payload struct {
    CalledParty  Address
    CallingParty Address
    Data         []byte
}

// Transport defines the interface toward M3UA/SCTP link
type Transport interface {
    Send(ctx context.Context, msg Payload) error
    Receive(ctx context.Context) (<-chan Payload, error)
    Close() error
}
```

### 3.2 Transactional State Machine (tcap)

```go
package tcap

import (
    "context"
    "time"
)

type MessageType uint8

const (
    MsgBegin    MessageType = 0x62
    MsgContinue MessageType = 0x65
    MsgEnd      MessageType = 0x64
    MsgAbort    MessageType = 0x67
)

// Dialog represents an active session between two SS7 nodes
type Dialog struct {
    LocalTID   uint32            // Originating Transaction ID (OTID)
    RemoteTID  uint32            // Destination Transaction ID (DTID)
    State      MessageType
    CreatedAt  time.Time
    ExpiresAt  time.Time
    Metadata   map[string]string // Free context (e.g., USSD menu state or OMEGA ID)
}

// DialogManager manages lifecycle in memory/Redis
type DialogManager interface {
    StartDialog(ctx context.Context, remoteTID uint32, ttl time.Duration) (*Dialog, error)
    GetDialog(ctx context.Context, localTID uint32) (*Dialog, error)
    ContinueDialog(ctx context.Context, localTID uint32, payload []byte) error
    EndDialog(ctx context.Context, localTID uint32, payload []byte) error
    AbortDialog(ctx context.Context, localTID uint32, cause uint8) error
}
```

### 3.3 Diameter Session Manager (diameter)

```go
package diameter

import (
    "context"
    "time"
)

// Session represents a Diameter session (auth, accounting, etc.)
type Session struct {
    SessionID      string            // Diameter Session-Id AVP
    AppID          uint32            // Application ID (Gx=16777238, Gy=16777239, etc.)
    State          SessionState
    CreatedAt      time.Time
    ExpiresAt      time.Time
    PeerAddr       string            // Origin-Host/Origin-Realm of peer
    Metadata       map[string]string // Free context (IMSI, MSISDN, etc.)
}

// SessionState represents Diameter session state
type SessionState int

const (
    SessionStateIdle SessionState = iota
    SessionStateActive
    SessionStateTerminated
)

// SessionManager manages Diameter session lifecycle
type SessionManager interface {
    CreateSession(ctx context.Context, appID uint32, peerAddr string, ttl time.Duration) (*Session, error)
    GetSession(ctx context.Context, sessionID string) (*Session, error)
    UpdateSession(ctx context.Context, session *Session) error
    TerminateSession(ctx context.Context, sessionID string, cause uint32) error
}
```

### 3.4 5G SBA Client (sba)

```go
package sba

import (
    "context"
    "net/http"
)

// NRFClient handles NRF service discovery and registration
type NRFClient interface {
    RegisterNF(ctx context.Context, profile *NFProfile) error
    DeregisterNF(ctx context.Context, nfInstanceID string) error
    DiscoverNF(ctx context.Context, targetNFType, requestNFType string, params map[string]string) ([]*NFProfile, error)
    SubscribeNotifications(ctx context.Context, subscription *Subscription) error
}

// SBIClient handles Service Based Interface calls
type SBIClient interface {
    Do(req *http.Request) (*http.Response, error)
    GetNFService(ctx context.Context, nfType, serviceName string) (*NFService, error)
}

// NFProfile represents a Network Function profile (TS 29.510)
type NFProfile struct {
    NFInstanceID   string
    NFType         string
    NFStatus       string
    FQDN           string
    IPV4Addresses  []string
    IPV6Addresses  []string
    Capacity       int
    HeartbeatTimer int
    SNssais        []SNssai
    NFServiceList  []NFService
}

// NFService represents an NF Service (TS 29.510)
type NFService struct {
    ServiceInstanceID string
    ServiceName       string
    Versions          []NFServiceVersion
    Scheme            string // http/https
    NFServiceStatus   string
    FQDN              string
    IPEndPoints       []IPEndPoint
    ApiPrefix         string
    DefaultNotificationSubscriptions []NotificationSubscription
}
```

### 3.5 Signaling Firewall (internal/firewall)

```go
package firewall

import "github.com/org/sigma/pkg/sigma-core/sccp"

type Verdict int

const (
    VerdictAllow    Verdict = iota
    VerdictDrop
    VerdictAlertOnly
)

// InspectionContext contains decoded metadata up to MAP/Diameter/SBA layer
type InspectionContext struct {
    Protocol      string          // "ss7", "diameter", "sba"
    CallingParty  sccp.Address
    CalledParty   sccp.Address
    TCAPType      uint8
    MAPOpCode     int
    DiameterAppID uint32
    DiameterCmdCode uint32
    SBAMethod     string
    SBAPath       string
    RawPayload    []byte
}

// RuleEngine evaluates security rules in real-time before routing to internal bus
type RuleEngine interface {
    Evaluate(ctx InspectionContext) (Verdict, string)
}
```

---

## 4. ASN.1 BER / Diameter AVP / 5G JSON Specification

### 4.1 USSD ProcessUnstructuredSS-Request (OpCode 59)

**3GPP TS 29.002 - MAP Operation Code 59**

```
30 15                   -- SEQUENCE (Length: 21 bytes)
   02 01 01             -- InvokeID: INTEGER = 1
   02 01 3B             -- OpCode: INTEGER = 59 (processUnstructuredSS-Request)
   30 0D                -- Parameter SEQUENCE (Length: 13 bytes)
      04 01 0F          -- ussd-DataCodingScheme: OCTET STRING (0x0F = GSM 7-bit default alphabet)
      04 08 AA 58 2C 36 02 ... -- ussd-String: OCTET STRING ("*123#" packed in 7-bit)
```

### 4.2 Go Structure Mapping (pkg/sigma-core/map)

```go
package map3gpp

const OpCodeProcessUnstructuredSSRequest = 59

type USSDArg struct {
    DataCodingScheme byte   `asn1:"tag:0,universal"` // OctetString (1 byte)
    USSDString       []byte `asn1:"tag:1,universal"` // GSM 7-bit packed bytes
}

type USSDRes struct {
    DataCodingScheme byte   `asn1:"tag:0,universal"`
    USSDString       []byte `asn1:"tag:1,universal"`
}
```

### 4.3 Diameter Gx CCR/CCA (Policy/Charging)

**3GPP TS 29.212 - Gx Application (AppID: 16777238)**

```
CCR (Credit-Control-Request) Command Code: 272
  - Session-Id: UTF8String (Diameter Session-Id)
  - Origin-Host: DiameterIdentity
  - Origin-Realm: DiameterIdentity
  - Destination-Realm: DiameterIdentity
  - Auth-Application-Id: 16777238 (Gx)
  - CC-Request-Type: Enumerated (1=Initial, 2=Update, 3=Terminate)
  - CC-Request-Number: Unsigned32
  - Subscription-Id: Grouped (Subscription-Id-Type, Subscription-Id-Data)
  - Service-Context-Id: UTF8String
  - Requested-Service-Unit: Grouped (CC-Time, CC-Total-Octets, CC-Input-Octets, CC-Output-Octets)
  - Rating-Group: Unsigned32
  - Multiple-Services-Credit-Control: Grouped
```

**Go Structure Mapping:**

```go
package gx

type CCR struct {
    SessionID       string
    CCRequestType   uint32 // 1=Initial, 2=Update, 3=Terminate
    CCRequestNumber uint32
    SubscriptionID  *SubscriptionID
    RequestedServiceUnit *ServiceUnit
    RatingGroup     uint32
}

type CCA struct {
    SessionID       string
    ResultCode      uint32
    CCRequestType   uint32
    CCRequestNumber uint32
    GrantedServiceUnit *ServiceUnit
    ChargingRuleInstall []ChargingRuleDefinition
    ChargingRuleRemove []string
}
```

### 4.4 Diameter Gy CCR/CCA (Online Charging)

**3GPP TS 32.299 - Gy Application (AppID: 16777239)**

Uses RFC 4006 Credit-Control Application with 3GPP vendor-specific AVPs (Vendor-Id: 10415).

```
CCR (Credit-Control-Request) Command Code: 272
  - Session-Id: UTF8String
  - Origin-Host: DiameterIdentity
  - Origin-Realm: DiameterIdentity
  - Destination-Realm: DiameterIdentity
  - Auth-Application-Id: 16777239 (Gy)
  - CC-Request-Type: Enumerated
  - CC-Request-Number: Unsigned32
  - Subscription-Id: Grouped
  - Service-Context-Id: UTF8String
  - Requested-Service-Unit: Grouped
  - Rating-Group: Unsigned32
  - Service-Information: Grouped (Vendor 10415) - 3GPP specific
    - PS-Information: Grouped
    - 3GPP-Charging-Id: OctetString
    - 3GPP-PDP-Type: OctetString
    - 3GPP-Charging-Characteristics: OctetString
    - 3GPP-MSISDN: OctetString
```

### 4.5 Diameter Cx/Dx (Authentication)

**3GPP TS 29.272 - Cx Application (AppID: 16777216)**

```
MAR (Multimedia-Auth-Request) Command Code: 303
  - Session-Id: UTF8String
  - Origin-Host: DiameterIdentity
  - Origin-Realm: DiameterIdentity
  - Destination-Realm: DiameterIdentity
  - Destination-Host: DiameterIdentity
  - Auth-Application-Id: 16777216
  - User-Name: UTF8String (IMSI or NAI)
  - SIP-Authentication-Scheme: UTF8String (EAP-AKA, EAP-AKA', EAP-SIM)
  - Visited-Network-Identifier: UTF8String
  - Number-Of-Requested-Vectors: Unsigned32
  - Authentication-Info: Grouped (S6a style) OR
  - SIP-Auth-Data-Item: Grouped (IMS Cx style)
    - SIP-Item-Number: Unsigned32
    - SIP-Authentication-Scheme: UTF8String
    - SIP-Server-Name: UTF8String
    - Authentication-Info: Grouped (E-UTRAN/UTRAN/GERAN vectors)
```

**Go Structure Mapping:**

```go
package cx

const (
    AppID = 16777216 // 3GPP Cx
    CmdCodeAAR = 303 // MAR/MAA
    CmdCodeSAR = 301
    CmdCodeLIR = 302
)

type SIPAuthDataItem struct {
    ItemNumber             uint32
    SIPAuthenticationScheme string
    SIPServerName          string
    AuthenticationInfo     *AuthenticationInfo
}
```

### 4.6 Diameter Sh (User Data)

**3GPP TS 29.328 - Sh Application (AppID: 16777217)**

```
UDR (User-Data-Request) Command Code: 306
  - Session-Id: UTF8String
  - Origin-Host: DiameterIdentity
  - Origin-Realm: DiameterIdentity
  - Destination-Realm: DiameterIdentity
  - Destination-Host: DiameterIdentity
  - Auth-Application-Id: 16777217
  - User-Identity: UTF8String (Public Identity)
  - Data-Reference: Unsigned32 (RepositoryData, IMSUserState, etc.)
  - Service-Indication: Unsigned32
```

### 4.7 Diameter S13 (EIR Equipment Identity Check)

**3GPP TS 29.272 - S13 Application (AppID: 16777252)**

```
ESR (ME-Identity-Check-Request) Command Code: 324
  - Session-Id: UTF8String
  - Origin-Host: DiameterIdentity
  - Origin-Realm: DiameterIdentity
  - Destination-Realm: DiameterIdentity
  - Auth-Application-Id: 16777252
  - Terminal-Information: Grouped (AVP 1401)
    - IMEI: OctetString (AVP 1402)
    - Software-Version: UTF8String (AVP 1403)
  - 3GPP-IMEISV: OctetString (AVP 20)
```

### 4.8 5G SBA JSON Patch (RFC 6902)

```json
{
  "op": "replace",
  "path": "/session/managementData/sessionAmbr",
  "value": {
    "uplink": "100000000",
    "downlink": "200000000"
  }
}
```

---

## 5. Configuration

### 5.1 Unified Configuration Structure

```yaml
nats:
  urls: ["nats://nats:4222"]
  cluster_id: "sigma-cluster"
  subject_prefix: "sigma"
  consumer_group: "sigma-workers"

metrics:
  enabled: true
  port: 9090

sctp:
  local_ip: "0.0.0.0"
  local_port: 2905
  remote_ip: "osmo-stp"
  remote_port: 2905
  opc: 2
  dpc: 1
  multi_homing: ["10.0.0.1", "10.0.0.2"]

m3ua:
  asp_id: "sgw-asp-1"
  routing_context: 100
  heartbeat_interval: "30s"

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

firewall:
  default_action: "allow"
  rate_limit:
    enabled: true
    max_per_second: 10000

ussd:
  ssn: 147
  dialog_ttl: "180s"
  max_sessions: 100000
  webhook:
    url: "http://backend:8080/ussd"
    timeout: "5s"

hlr:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3868"
    local_host: "sigma-hlr.example.com"
    local_realm: "example.com"
    ims_mode: false

eir:
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3869"
    local_host: "sigma-eir.example.com"
    local_realm: "example.com"
    cache_ttl: "5m"

5g:
  nrf_url: "https://nrf:8000"
  nf_instance_id: ""
  nf_type: "SMF"
```

---

## 6. Testing Strategy

### 6.1 Unit Tests

- SS7/SIGTRAN: M3UA state machine, SCCP routing, TCAP dialog management, MAP encoding/decoding
- Diameter: AVP codec round-trip, base protocol (CER/CEA, DWR/DWA), Gx/Gy/Cx/Sh/S13 applications
- 5G SBA: NRF registration/discovery, SBI client, JSON patch, OAuth2 token management
- Firewall: Rule evaluation, rate limiting, anomaly detection, quarantine

### 6.2 Integration Tests (with docker-compose)

- SS7: osmo-stp + SIGMA SGW + MAP operations
- Diameter: freeDiameter + SIGMA SGW + Gx/Gy/Cx/Sh/S13
- 5G SBA: Open5GS NRF + SIGMA 5G client
- Cross-protocol: SGW routing between SS7/Diameter/SBA

### 6.3 Test Commands

```bash
# Unit tests
go test ./...

# With coverage
go test -cover ./...

# Integration tests (requires lab running)
docker-compose -f deploy/docker-compose.yml up -d
go test -tags=integration ./tests/...
```

---

## 7. Deployment

### 7.1 Docker Compose (Lab Environment)

```bash
# Start all services
docker-compose -f deploy/docker-compose.yml up -d

# Services:
# - osmo-stp (SS7/SIGTRAN)
# - freeDiameter (Diameter)
# - NRF (5G SBA)
# - NATS (Event Bus)
# - Redis (Sessions/Cache)
# - PostgreSQL (Persistent Storage)
# - MinIO (Object Storage)
# - Kafka (Event Streaming)
```

### 7.2 Kubernetes (Production)

```yaml
# See deploy/kubernetes/ for Helm charts
```

---

## 8. Standards References

### SS7/SIGTRAN
- ITU-T Q.701-Q.704 - MTP Level 3
- RFC 4666 - M3UA
- ITU-T Q.713/Q.714 - SCCP
- ITU-T Q.771-Q.775 - TCAP
- 3GPP TS 29.002 - MAP

### Diameter
- RFC 6733 - Diameter Base Protocol
- RFC 4006 - Credit-Control Application
- 3GPP TS 29.212 - Gx (Policy/Charging)
- 3GPP TS 32.299 - Gy (Online Charging)
- 3GPP TS 29.272 - Cx/Dx (Authentication)
- 3GPP TS 29.328 - Sh (User Data)
- 3GPP TS 29.272 - S13 (EIR equipment identity check)

### 5G SBA
- 3GPP TS 29.500 - SBA Principles
- 3GPP TS 29.510 - NRF Services
- 3GPP TS 29.571 - Common Data Types
- 3GPP TS 29.501-29.599 - Service APIs

### Other
- RFC 6902 - JSON Patch
- RFC 7519 - JWT (for OAuth2)
- RFC 8446 - TLS 1.3

---

*End of Specification*