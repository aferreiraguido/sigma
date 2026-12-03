# Phase 3 Specification: Vertical Nodes Implementation

**Version:** 1.0.0
**Status:** Draft
**Phase:** 3 - Vertical Nodes
**Dependencies:** Phase 1 (SS7/SIGTRAN) ✅, Phase 2 (MAP Layer)

---

## 1. Overview

This specification defines the implementation of vertical signaling nodes that handle specific SubSystem Numbers (SSN) or network functions. Each node is an independent Go binary that imports the shared `pkg/sigma-core` library and communicates via the internal NATS event bus.

### 1.1 Node Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                      Vertical Node Structure                     │
├─────────────────────────────────────────────────────────────────┤
│  cmd/sigma-{node}/                                              │
│  ├── main.go                 # Entry point, config, lifecycle   │
│  ├── config.yaml             # Node-specific configuration      │
│  ├── handler.go              # Protocol message handlers        │
│  ├── session.go              # Session/Dialog management        │
│  ├── storage.go              # Redis/PostgreSQL repositories    │
│  ├── webhook.go              # External API connectors          │
│  └── metrics.go              # Prometheus metrics               │
└─────────────────────────────────────────────────────────────────┘
```

### 1.2 Common Interfaces

```go
// Node interface - all vertical nodes implement this
type Node interface {
    Start(ctx context.Context) error
    Stop() error
    Name() string
    SSN() uint8  // For SS7 nodes
    HealthCheck() error
}

// MessageHandler processes incoming signaling messages
type MessageHandler interface {
    Handle(ctx context.Context, msg *Message) error
}
```

---

## 2. sigma-ussd (SSN 147) - USSD Gateway

### 2.1 Responsibilities

- Handle USSD dialogues (ProcessUnstructuredSS-Request/Response)
- Maintain session state in Redis (180s TTL)
- Connect to external backends via HTTP webhooks
- Support GSM 7-bit packing/unpacking
- Diameter Sh interface for subscriber data (optional)

### 2.2 Configuration

```yaml
ussd:
  ssn: 147
  dialog_ttl: 180s
  max_sessions: 100000
  
  redis:
    addr: "redis:6379"
    db: 0
    key_prefix: "sigma:ussd:"
  
  webhook:
    url: "http://backend:8080/ussd"
    timeout: 5s
    retries: 3
    retry_backoff: 500ms
    headers:
      X-Sigma-Source: "sigma-ussd"
  
  diameter_sh:
    enabled: false
    peer_host: "hss.example.com"
    peer_realm: "example.com"
    app_id: 16777217  # Sh
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.ussd"
    consumer_group: "ussd-workers"
  
  metrics:
    enabled: true
    port: 9090
```

### 2.3 Webhook API Contract

**Request (USSD Begin/Continue):**
```json
{
  "session_id": "uuid",
  "event": "begin|continue|end",
  "ussd_string": "*123#",
  "dcs": 15,
  "msisdn": "+15551234567",
  "imsi": "123456789012345",
  "imei": "351234567890123",
  "timestamp": "2026-11-28T10:00:00Z",
  "metadata": {
    "menu_state": "main",
    "step": 1
  }
}
```

**Response:**
```json
{
  "ussd_string": "1. Check Balance\n2. AI Assistant\n3. Exit",
  "dcs": 15,
  "action": "continue|end",
  "session_metadata": {
    "menu_state": "main",
    "step": 1
  }
}
```

### 2.4 NATS Subjects

| Subject | Direction | Payload |
|---------|-----------|---------|
| `sigma.ussd.begin` | Subscribe | TCAP Begin + MAP USSD |
| `sigma.ussd.continue` | Subscribe | TCAP Continue + MAP USSD |
| `sigma.ussd.end` | Subscribe | TCAP End |
| `sigma.sgw.continue` | Publish | TCAP Continue to SGW |
| `sigma.sgw.end` | Publish | TCAP End to SGW |

### 2.5 Session State Machine

```mermaid
stateDiagram-v2
    [*] --> IDLE
    IDLE --> ACTIVE: Receive Begin(*123#)
    ACTIVE --> WAITING: Send Prompt to Mobile
    WAITING --> ACTIVE: Receive Continue(User Input)
    WAITING --> TIMEOUT: No Response (180s)
    ACTIVE --> ENDING: Backend returns action=end
    ACTIVE --> ABORTED: Network Abort / Error
    ENDING --> IDLE: Send End, Cleanup Redis
    TIMEOUT --> IDLE: Send End, Cleanup Redis
    ABORTED --> IDLE: Cleanup Redis
```

---

## 3. sigma-smsc (SSN 8) - SMSC Gateway

### 3.1 Responsibilities

- Handle SMS-MT (MT-ForwardSM) and SMS-MO (MO-ForwardSM)
- Interface with OMEGA via SMPP/gRPC
- Diameter Gx for policy control
- Diameter Gy for online charging
- SRI-SM for routing lookup via HLR
- Delivery receipt generation

### 3.2 Configuration

```yaml
smsc:
  ssn: 8
  max_tps: 5000
  
  redis:
    addr: "redis:6379"
    db: 1
    key_prefix: "sigma:smsc:"
  
  omega:
    smpp:
      enabled: true
      host: "omega"
      port: 2775
      system_id: "sigma-smsc"
      password: "secret"
      throughput: 1000
    grpc:
      enabled: false
      addr: "omega:50051"
  
  diameter_gx:
    enabled: true
    peer_host: "pcrf.example.com"
    peer_realm: "example.com"
    app_id: 16777238
  
  diameter_gy:
    enabled: true
    peer_host: "charging.example.com"
    peer_realm: "example.com"
    app_id: 16777239
  
  hlr_lookup:
    enabled: true
    timeout: 2s
    retry: 1
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.smsc"
  
  metrics:
    enabled: true
    port: 9090
```

### 3.3 OMEGA SMPP Interface

```go
// SMPP Bind Transceiver
type SMPPConfig struct {
    Host        string
    Port        int
    SystemID    string
    Password    string
    SystemType  string
    Throughput  int
    WindowSize  int
}

// SubmitSM from OMEGA
type SubmitSM struct {
    ServiceType     string
    SourceAddr      Address
    DestAddr        Address
    ESMClass        byte
    ProtocolID      byte
    PriorityFlag    byte
    ScheduleDeliveryTime string
    ValidityPeriod  string
    RegisteredDelivery byte
    ReplaceIfPresentFlag byte
    DataCoding      byte
    SMDefaultMsgID  byte
    ShortMessage    []byte
}
```

### 3.4 Message Flow

```
OMEGA (SMPP)          sigma-smsc           sigma-sgw            sigma-hlr            MSC/VLR
    |                    |                    |                    |                    |
    |-- SubmitSM ------->|                    |                    |                    |
    |                    |-- SRI-SM --------->|------------------->|                    |
    |                    |                    |                    |-- Lookup IMSI/VLR  |
    |                    |<-- SRI-SM Resp ----|<-------------------|                    |
    |                    |   (IMSI + MSC GT)  |                    |                    |
    |                    |                    |                    |                    |
    |                    |-- MT-FSM --------->|------------------------------------------>|
    |                    |   (IMSI + TPDU)    |                    |                    |-- Deliver SMS
    |                    |<-- MT-FSM Ack -----|<------------------------------------------|
    |<-- DeliverReceipt -|                    |                    |                    |
```

### 3.5 NATS Subjects

| Subject | Direction | Description |
|---------|-----------|-------------|
| `sigma.smsc.submit` | Subscribe | OMEGA SubmitSM |
| `sigma.smsc.deliver` | Subscribe | MT-FSM from network |
| `sigma.smsc.sri_sm` | Publish | SRI-SM to HLR |
| `sigma.smsc.mt_fsm` | Publish | MT-FSM to MSC |
| `sigma.smsc.report` | Publish | Delivery Report to OMEGA |
| `sigma.diameter.gx.ccr` | Subscribe | Gx CCR from SGW |
| `sigma.diameter.gy.ccr` | Subscribe | Gy CCR from SGW |

---

## 4. sigma-hlr (SSN 6) - Home Location Register

### 4.1 Responsibilities

- Subscriber profile management (IMSI, MSISDN, ICCID)
- Authentication vectors (EUTRAN, UTRAN, GERAN)
- Location management (VLR/MSC updates)
- Supplementary services
- Operator Determined Barring (ODB)
- Diameter Cx (authentication) and Sh (user data) interfaces
- REST/gRPC API for provisioning

### 4.2 Configuration

```yaml
hlr:
  ssn: 6
  
  redis:
    addr: "redis:6379"
    db: 2
    key_prefix: "sigma:hlr:"
  
  database:
    driver: "postgres"
    dsn: "postgres://sigma:sigma@postgres:5432/sigma?sslmode=disable"
    max_open_conns: 50
    max_idle_conns: 10
  
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3868"
    local_host: "sigma-hlr.example.com"
    local_realm: "example.com"
    ims_mode: false  # true = SIP-Auth-Data-Item (IMS Cx), false = Authentication-Info (S6a)
    # The same listener serves Cx (16777216) and Sh (16777217).
  
  api:
    rest:
      enabled: true
      addr: ":8080"
    grpc:
      enabled: true
      addr: ":9090"
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.hlr"
  
  metrics:
    enabled: true
    port: 9090
```

### 4.3 Database Schema

```sql
-- Subscribers table (from init-schema.sql)
CREATE TABLE hlr_subscribers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    imsi VARCHAR(15) UNIQUE NOT NULL,
    msisdn VARCHAR(15) UNIQUE NOT NULL,
    iccid VARCHAR(20) UNIQUE,
    status VARCHAR(20) DEFAULT 'active',
    service_profile VARCHAR(50) DEFAULT 'default',
    
    -- Location
    current_vlr_gt VARCHAR(20),
    current_msc_gt VARCHAR(20),
    location_area_id VARCHAR(10),
    cell_id VARCHAR(10),
    last_location_update TIMESTAMPTZ,
    
    -- Authentication
    ki VARCHAR(32),        -- Encrypted
    opc VARCHAR(32),       -- Encrypted
    amf VARCHAR(4),
    
    -- Subscription
    teleservice_list TEXT[],
    bearer_service_list TEXT[],
    ss_list TEXT[],
    odb_data TEXT,
    
    -- Roaming
    roaming_allowed BOOLEAN DEFAULT true,
    roaming_restricted BOOLEAN DEFAULT false,
    
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW(),
    provisioned_at TIMESTAMPTZ
);
```

### 4.4 MAP Operations

| Operation | OpCode | Direction | Description |
|-----------|--------|-----------|-------------|
| InsertSubscriberData | 32 | HLR→VLR | Provision subscriber |
| DeleteSubscriberData | 33 | HLR→VLR | Remove subscriber |
| ProvideRoamingNumber | 25 | HLR→MSC | Get MSRN |
| SendAuthInfo | 34 | VLR→HLR | Get auth vectors |
| UpdateLocation | 2 | VLR→HLR | Location update |
| CancelLocation | 3 | HLR→VLR | Cancel location |
| PurgeMS | 14 | HLR→VLR | Purge subscriber |

### 4.5 Diameter Cx/Sh

**Cx - Authentication (TS 29.272):**
- Multimedia-Auth-Request/Answer (MAR/MAA)
- Server-Assignment-Request/Answer (SAR/SAA)

**Sh - User Data (TS 29.328):**
- User-Data-Request/Answer (UDR/UDA)
- Profile-Update-Request/Answer (PUR/PUA)
- Subscribe-Notifications-Request/Answer (SNR/SNA)

### 4.6 REST API

```
GET    /subscribers/{imsi}           # Get subscriber
POST   /subscribers                  # Create subscriber
PUT    /subscribers/{imsi}           # Update subscriber
DELETE /subscribers/{imsi}           # Delete subscriber
GET    /subscribers/{imsi}/location  # Get location
POST   /subscribers/{imsi}/auth      # Get auth vectors
GET    /subscribers/{imsi}/services  # Get services
```

---

## 5. sigma-eir (SSN 9) - Equipment Identity Register

### 5.1 Responsibilities

- IMEI status management (White/Grey/Black lists)
- CheckIMEI operation handling
- Diameter S13 interface (package `swm`, historical name)
- REST API for list management
- Bulk import/export

### 5.2 Configuration

```yaml
eir:
  ssn: 9
  
  redis:
    addr: "redis:6379"
    db: 3
    key_prefix: "sigma:eir:"
  
  database:
    driver: "postgres"
    dsn: "postgres://sigma:sigma@postgres:5432/sigma?sslmode=disable"
    max_open_conns: 20
    max_idle_conns: 5
  
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3869"
    local_host: "sigma-eir.example.com"
    local_realm: "example.com"
    cache_ttl: "5m"   # S13 (ME-Identity-Check, app 16777252)
  
  api:
    rest:
      enabled: true
      addr: ":8080"
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.eir"
  
  metrics:
    enabled: true
    port: 9090
```

### 5.2 Database Schema

```sql
CREATE TABLE eir_equipment (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    imei VARCHAR(15) UNIQUE NOT NULL,
    imei_sv VARCHAR(16),
    status VARCHAR(20) DEFAULT 'white',  -- white, grey, black
    tac VARCHAR(8) NOT NULL,
    manufacturer VARCHAR(100),
    model VARCHAR(100),
    device_type VARCHAR(50),  -- phone, tablet, iot, wearable
    list_reason VARCHAR(200),
    reported_by VARCHAR(100),
    reported_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_eir_imei ON eir_equipment(imei);
CREATE INDEX idx_eir_tac ON eir_equipment(tac);
CREATE INDEX idx_eir_status ON eir_equipment(status);
```

### 5.3 MAP Operation - CheckIMEI (OpCode 39)

```go
// CheckIMEIArg represents CheckIMEI argument
type CheckIMEIArg struct {
    IMEI []byte `asn1:"tag:0,context"`
}

// CheckIMEIRes represents CheckIMEI result
type CheckIMEIRes struct {
    EquipmentStatus int    `asn1:"tag:0,context"`  // 0=white, 1=grey, 2=black
    IMEI            []byte `asn1:"tag:1,context,optional"`
}
```

### 5.4 Diameter S13 (TS 29.272)

- ME-Identity-Check-Request/Answer (command 324), exposed as `ESR`/`ESA` in the `swm` package
- Key AVPs: Terminal-Information (1401), IMEI (1402), Software-Version (1403), Equipment-Status (1445)

### 5.5 REST API

```
GET    /equipment/{imei}        # Check IMEI status
POST   /equipment               # Add equipment
PUT    /equipment/{imei}        # Update status
DELETE /equipment/{imei}        # Remove equipment
POST   /equipment/bulk          # Bulk import (CSV/JSON)
GET    /equipment/export        # Export list
```

---

## 6. sigma-mmsc (MM1/MM7) - Multimedia Messaging Service Center

### 6.1 Responsibilities

- MM1 interface (WAP Push/OMA MMS)
- MM7 interface (SOAP/HTTP to VASPs)
- Media transcoding (FFmpeg workers)
- S3/MinIO storage for media
- Smart fallback to SMS with preview link
- Delivery reporting

### 6.2 Configuration

```yaml
mmsc:
  mm1:
    enabled: true
    addr: ":8081"
    max_message_size: 307200  # 300KB
  
  mm7:
    enabled: true
    addr: ":8082"
    vasp_id: "sigma-mmsc"
    vasp_password: "secret"
  
  transcoder:
    enabled: true
    ffmpeg_path: "/usr/bin/ffmpeg"
    workers: 4
    output_formats: ["jpg", "mp4", "3gp"]
    max_duration: 30s
  
  storage:
    s3:
      endpoint: "minio:9000"
      bucket: "mms-media"
      access_key: "sigma"
      secret_key: "sigma123"
      use_ssl: false
  
  fallback:
    enabled: true
    sms_gateway: "sigma-smsc"
    preview_base_url: "https://mms.example.com/preview/"
    expiry: 24h
  
  redis:
    addr: "redis:6379"
    db: 4
    key_prefix: "sigma:mmsc:"
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.mmsc"
  
  metrics:
    enabled: true
    port: 9090
```

### 6.3 MM1 Flow (WAP Push)

```
Mobile/MMS Client          sigma-sgw           NATS            sigma-mmsc           MinIO
    |                         |                 |                  |                  |
    |-- MMS Submit (HTTP) -->|                 |                  |                  |
    |                         |-- NATS Pub ---->|----------------->|                  |
    |                         |                 |                  |-- Store Media -->|
    |                         |                 |                  |                  |
    |                         |                 |                  |-- Transcode  -->|
    |                         |                 |                  |                  |
    |                         |<-- NATS Resp ---|<-----------------|                  |
    |<-- MMS Response --------|                 |                  |                  |
    |                         |                 |                  |                  |
    |-- MMS Notification -->|                 |                  |                  |
    |   (WAP Push)           |-- NATS Pub ---->|----------------->|                  |
    |                         |                 |                  |-- Create Link -->|
    |                         |                 |                  |                  |
    |<-- Fetch MMS (HTTP) ---|                 |                  |                  |
    |                         |-- NATS Pub ---->|----------------->|                  |
    |                         |                 |                  |-- Get Media  -->|
    |                         |<-- NATS Resp ---|<-----------------|                  |
    |<-- MMS Content --------|                 |                  |                  |
```

### 6.4 Fallback Flow

```
MMS Delivery Failed (timeout/unsupported)
         |
         v
Generate Preview Link (MinIO presigned URL)
         |
         v
Send SMS via sigma-smsc with Preview Link
         |
         v
Mobile receives SMS with link -> Opens in browser -> Views MMS
```

---

## 7. sigma-5g - 5G SBA Client Library

### 7.1 Responsibilities

- NRF Registration/Discovery
- Generic SBI Client for N11, N16, N20, N26...
- OAuth2 Client Credentials management
- HTTP/2 connection pooling
- JSON codec for TS 29.571 types

### 7.2 Configuration

```yaml
sba:
  nrf:
    url: "https://nrf:8000"
    nf_instance_id: "auto-generated-uuid"
    nf_type: "SMF"
    nf_status: "REGISTERED"
    heartbeat_interval: 30s
  
  oauth2:
    token_url: "https://nrf:8000/oauth2/token"
    client_id: "sigma-sba-client"
    client_secret: "secret"
    scopes: ["nnrf-nfm", "nnrf-disc", "nsmf-pdusession", "namf-comm"]
  
  tls:
    cert_file: "/etc/sigma/certs/sba.crt"
    key_file: "/etc/sigma/certs/sba.key"
    ca_file: "/etc/sigma/certs/ca.crt"
    insecure_skip_verify: false
  
  http2:
    max_concurrent_streams: 100
    idle_conn_timeout: 90s
    max_conns_per_host: 100
  
  nats:
    urls: ["nats://nats:4222"]
    subject_prefix: "sigma.5g"
```

### 7.3 Supported Service Based Interfaces

| Interface | Service | Description |
|-----------|---------|-------------|
| N11 | Nsmf_PDUSession | SMF PDU Session Management |
| N11 | Namf_Communication | AMF Communication |
| N16 | Nudm_SDM | UDM Subscription Data Management |
| N20 | Nudm_UEAU | UDM UE Authentication |
| N26 | Nudr_DataRepository | UDR Data Repository |
| N26 | Npcf_PolicyAuthorization | PCF Policy Authorization |
| N26 | Nnssf_NSSelection | NSSF Network Slice Selection |

---

## 8. Implementation Requirements

### 8.1 Common Patterns

**Main Function Structure:**
```go
func main() {
    // 1. Parse flags
    // 2. Setup logging
    // 3. Load config
    // 4. Create node
    // 5. Start node
    // 6. Wait for signal
    // 7. Graceful shutdown
}
```

**Config Loading:**
```go
func loadConfig(path string) (*Config, error) {
    data, err := os.ReadFile(path)
    if err != nil {
        return defaultConfig(), nil
    }
    var cfg Config
    if err := yaml.Unmarshal(data, &cfg); err != nil {
        return nil, err
    }
    return &cfg, nil
}
```

**NATS Connection:**
```go
func connectNATS(urls []string) (*nats.Conn, error) {
    return nats.Connect(
        strings.Join(urls, ","),
        nats.MaxReconnects(-1),
        nats.ReconnectWait(2*time.Second),
        nats.DisconnectErrHandler(func(nc *nats.Conn, err error) {
            log.Error().Err(err).Msg("NATS disconnected")
        }),
    )
}
```

### 8.2 Error Handling

```go
// Standard error types
var (
    ErrSessionNotFound   = errors.New("session not found")
    ErrSessionExpired    = errors.New("session expired")
    ErrInvalidMessage    = errors.New("invalid message format")
    ErrBackendUnavailable = errors.New("backend unavailable")
    ErrRateLimited       = errors.New("rate limited")
)

// Retry with exponential backoff
func retryWithBackoff(ctx context.Context, maxRetries int, fn func() error) error {
    backoff := 100 * time.Millisecond
    for i := 0; i <= maxRetries; i++ {
        if err := fn(); err == nil {
            return nil
        }
        select {
        case <-ctx.Done():
            return ctx.Err()
        case <-time.After(backoff):
            backoff *= 2
        }
    }
    return ErrMaxRetriesExceeded
}
```

### 8.3 Metrics

```go
// Standard metrics per node
var (
    messagesReceived = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: "sigma",
            Subsystem: "node",
            Name:      "messages_received_total",
        },
        []string{"node", "type", "result"},
    )
    sessionDuration = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: "sigma",
            Subsystem: "node",
            Name:      "session_duration_seconds",
            Buckets:   []float64{1, 5, 10, 30, 60, 120, 180},
        },
        []string{"node", "type"},
    )
    activeSessions = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Namespace: "sigma",
            Subsystem: "node",
            Name:      "active_sessions",
        },
        []string{"node"},
    )
)
```

---

## 9. Testing Strategy

### 9.1 Unit Tests

- [ ] Config loading (valid, invalid, defaults)
- [ ] Session state machine transitions
- [ ] Message encoding/decoding
- [ ] Webhook request/response handling
- [ ] Redis session CRUD operations
- [ ] Database repository methods

### 9.2 Integration Tests

- [ ] Full USSD flow: Mobile → SGW → USSD → Backend → Mobile
- [ ] SMS MT flow: OMEGA → SMSC → HLR → MSC
- [ ] HLR provisioning via REST → MAP InsertSubscriberData
- [ ] EIR CheckIMEI via Diameter S13
- [ ] MMS submit → store → transcode → deliver
- [ ] 5G SBA: Register → Discover → Call N11

### 9.3 Load Tests

- [ ] USSD: 1000 concurrent sessions
- [ ] SMS: 5000 TPS
- [ ] HLR: 1000 lookups/sec
- [ ] EIR: 2000 checks/sec

---

## 10. Acceptance Criteria

Phase 3 is complete when:

1. [ ] All 6 vertical nodes build and start
2. [ ] Each node registers with NATS and consumes correct subjects
3. [ ] sigma-ussd: Full USSD dialogue with webhook backend
4. [ ] sigma-smsc: SMS MT/MO with OMEGA and HLR
5. [ ] sigma-hlr: Subscriber CRUD via REST + MAP operations
6. [ ] sigma-eir: IMEI check via MAP + Diameter S13
7. [ ] sigma-mmsc: MM1 submit + MM7 + fallback to SMS
8. [ ] sigma-5g: NRF register + discover + N11 call
9. [ ] All nodes expose Prometheus metrics on :9090
10. [ ] Integration tests pass in full lab environment
11. [ ] Code coverage > 80% for all node packages

---

*End of Phase 3 Specification*