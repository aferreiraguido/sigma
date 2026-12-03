# Phase 6 Specification: Messaging & Core Nodes Integration

**Version:** 1.0.0
**Status:** Draft
**Phase:** 6 - Messaging & Core Nodes Integration
**Dependencies:** Phase 1-5 ✅

---

## 1. Overview

This specification covers the integration of messaging nodes (SMSC, MMSC) with the OMEGA omnichannel gateway, and core network nodes (HLR, EIR) with database persistence and Diameter interfaces. It also includes the unified CDR pipeline.

### 1.1 Integration Architecture

```
┌─────────────────────────────────────────────────────────────────────────┐
│                        SIGMA + OMEGA Integration                         │
├─────────────────────────────────────────────────────────────────────────┤
│                                                                          │
│  OMEGA Platform                              SIGMA Platform              │
│  ┌─────────────────────┐                    ┌─────────────────────┐     │
│  │  SMPP Server        │◄─────────────────►│  sigma-smsc         │     │
│  │  (Port 2775)        │    SubmitSM /     │  (SSN 8)            │     │
│  └─────────────────────┘    DeliverSM      └──────────┬──────────┘     │
│                                                         │                │
│  ┌─────────────────────┐                    ┌──────────▼──────────┐    │
│  │  HTTP/MM7 API       │◄─────────────────►│  sigma-mmsc         │    │
│  │  (Port 8082)        │    MM7 Submit /   │  (MM1/MM7)          │    │
│  └─────────────────────┘    Notifications  └──────────┬──────────┘    │
│                                                         │                │
│  ┌─────────────────────┐                    ┌──────────▼──────────┐    │
│  │  Subscriber API     │◄─────────────────►│  sigma-hlr          │    │
│  │  (REST/gRPC)        │    Provisioning   │  (SSN 6 + Diameter) │    │
│  └─────────────────────┘                    └──────────┬──────────┘    │
│                                                         │                │
│  ┌─────────────────────┐                    ┌──────────▼──────────┐    │
│  │  Device API         │◄─────────────────►│  sigma-eir          │    │
│  │  (REST)             │    IMEI Mgmt      │  (SSN 9 + Diameter) │    │
│  └─────────────────────┘                    └─────────────────────┘    │
│                                                                          │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## 2. sigma-smsc + OMEGA Integration

### 2.1 SMPP Interface (OMEGA → SIGMA)

```go
// SMPP Configuration for OMEGA integration
type SMPPConfig struct {
    Enabled       bool   `yaml:"enabled"`
    Host          string `yaml:"host"`           // OMEGA SMPP host
    Port          int    `yaml:"port"`           // 2775
    SystemID      string `yaml:"system_id"`      // sigma-smsc
    Password      string `yaml:"password"`
    SystemType    string `yaml:"system_type"`    // "SMSC"
    InterfaceVersion byte `yaml:"interface_version"` // 0x34 (SMPP 3.4)
    
    // Connection
    MaxConnections  int           `yaml:"max_connections"`   // 10
    ConnectTimeout  time.Duration `yaml:"connect_timeout"`   // 10s
    EnquireLinkInterval time.Duration `yaml:"enquire_link_interval"` // 30s
    
    // Throughput
    WindowSize      int           `yaml:"window_size"`       // 100
    MaxPending      int           `yaml:"max_pending"`       // 1000
    
    // TLV Parameters
    ServiceType     string `yaml:"service_type"`    // "OMEGA"
    DefaultPriority byte   `yaml:"default_priority"` // 0
}

// SMPP PDU Structures
type SubmitSM struct {
    ServiceType         string
    SourceAddr          Address
    DestAddr            Address
    ESMClass            byte
    ProtocolID          byte
    PriorityFlag        byte
    ScheduleDeliveryTime string
    ValidityPeriod      string
    RegisteredDelivery  byte
    ReplaceIfPresentFlag byte
    DataCoding          byte
    SMDefaultMsgID      byte
    ShortMessage        []byte
    // Optional TLVs
    MessagePayload      []byte
    SarMsgRefNum        uint16
    SarTotalSegments    byte
    SarSegmentSeqnum    byte
}

type DeliverSM struct {
    ServiceType         string
    SourceAddr          Address
    DestAddr            Address
    ESMClass            byte
    ProtocolID          byte
    PriorityFlag        byte
    ScheduleDeliveryTime string
    ValidityPeriod      string
    RegisteredDelivery  byte
    ReplaceIfPresentFlag byte
    DataCoding          byte
    SMDefaultMsgID      byte
    ShortMessage        []byte
    ReceiptedMessageID  string
}

// Address for SMPP
type Address struct {
    Ton byte   // Type of Number
    Npi byte   // Numbering Plan Indicator
    Addr string // Address string
}
```

### 2.2 SMPP Flow

```mermaid
sequenceDiagram
    participant OMEGA
    participant SMSC as sigma-smsc
    participant SGW as sigma-sgw
    participant HLR as sigma-hlr
    participant MSC
    
    OMEGA->>SMSC: Bind Transceiver
    SMSC-->>OMEGA: Bind Transceiver Resp
    
    OMEGA->>SMSC: SubmitSM (MT SMS)
    SMSC->>SMSC: Validate, Rate Limit
    SMSC->>HLR: MAP SendRoutingInfoForSM (SRI-SM)
    HLR-->>SMSC: SRI-SM Resp (IMSI + MSC GT)
    
    alt Success
        SMSC->>MSC: MAP MT-ForwardSM
        MSC-->>SMSC: MT-ForwardSM Ack
        SMSC-->>OMEGA: SubmitSM Resp (MessageID)
        SMSC->>OMEGA: DeliverSM (Delivery Receipt)
    else Failed
        SMSC-->>OMEGA: SubmitSM Resp (Error)
    end
```

### 2.3 Delivery Receipt Generation

```go
// DeliveryReceiptGenerator creates delivery receipts
type DeliveryReceiptGenerator struct {
    smsc *SMSC
}

// Generate creates a delivery receipt for a submitted message
func (g *DeliveryReceiptGenerator) Generate(msgID string, status DeliveryStatus, errCode int) *DeliverSM {
    receipt := fmt.Sprintf(
        "id:%s sub:001 dlvrd:001 submit date:%s done date:%s stat:%s err:%d",
        msgID,
        time.Now().Format("yyMMddHHmm"),
        time.Now().Format("yyMMddHHmm"),
        status.String(),
        errCode,
    )
    
    return &DeliverSM{
        SourceAddr: Address{Ton: 1, Npi: 1, Addr: g.smsc.config.ServiceCenterAddress},
        DestAddr:   Address{Ton: 1, Npi: 1, Addr: g.smsc.config.ServiceCenterAddress},
        ESMClass:   0x04, // Delivery receipt
        DataCoding: 0x00,
        ShortMessage: []byte(receipt),
        ReceiptedMessageID: msgID,
    }
}

type DeliveryStatus string

const (
    DeliveryStatusDelivered   DeliveryStatus = "DELIVRD"
    DeliveryStatusExpired     DeliveryStatus = "EXPIRED"
    DeliveryStatusDeleted     DeliveryStatus = "DELETED"
    DeliveryStatusUndelivered DeliveryStatus = "UNDELIV"
    DeliveryStatusAccepted    DeliveryStatus = "ACCEPTD"
    DeliveryStatusUnknown     DeliveryStatus = "UNKNOWN"
    DeliveryStatusRejected    DeliveryStatus = "REJECTD"
)
```

### 2.4 gRPC Interface (Alternative)

```protobuf
// smsc.proto
syntax = "proto3";

package sigma.smsc;

service SMSCService {
  rpc SubmitSM (SubmitSMRequest) returns (SubmitSMResponse);
  rpc QuerySM (QuerySMRequest) returns (QuerySMResponse);
  rpc CancelSM (CancelSMRequest) returns (CancelSMResponse);
  rpc ReplaceSM (ReplaceSMRequest) returns (ReplaceSMResponse);
  rpc DataSM (DataSMRequest) returns (DataSMResponse);
}

message SubmitSMRequest {
  string service_type = 1;
  Address source_addr = 2;
  Address dest_addr = 3;
  bytes short_message = 4;
  int32 data_coding = 5;
  int32 esm_class = 6;
  int32 priority = 7;
  int32 registered_delivery = 8;
  string validity_period = 9;
  map<string, bytes> tlv_params = 10;
}

message SubmitSMResponse {
  string message_id = 1;
  int32 result_code = 2;
  string error_message = 3;
}

message Address {
  int32 ton = 1;
  int32 npi = 2;
  string addr = 3;
}
```

---

## 3. sigma-mmsc + OMEGA Integration

### 3.1 MM7 Interface (SOAP/HTTP)

```go
// MM7 Configuration
type MM7Config struct {
    Enabled       bool   `yaml:"enabled"`
    Host          string `yaml:"host"`           // Listen address
    Port          int    `yaml:"port"`           // 8082
    VASPID        string `yaml:"vasp_id"`        // sigma-mmsc
    VASPPassword  string `yaml:"vasp_password"`
    
    // SOAP
    Namespace     string `yaml:"namespace"`      // "http://www.3gpp.org/ftp/Specs/archive/23_series/23.140/"
    SchemaLocation string `yaml:"schema_location"`
    
    // Security
    TLSEnabled    bool   `yaml:"tls_enabled"`
    CertFile      string `yaml:"cert_file"`
    KeyFile       string `yaml:"key_file"`
}

// MM7 SubmitReq (VASP -> MMSC)
type MM7SubmitReq struct {
    XMLName         xml.Name `xml:"SubmitReq"`
    TransactionID   string   `xml:"TransactionID"`
    VASPID          string   `xml:"VASPID"`
    VASID           string   `xml:"VASID,omitempty"`
    Sender          *Address `xml:"Sender"`
    Recipients      []*Recipient `xml:"Recipients>Recipient"`
    Subject         string   `xml:"Subject,omitempty"`
    TimeStamp       string   `xml:"TimeStamp,omitempty"`
    Priority        string   `xml:"Priority,omitempty"` // Low, Normal, High
    DeliveryReport  bool     `xml:"DeliveryReport,omitempty"`
    ReadReply       bool     `xml:"ReadReply,omitempty"`
    Charging        *Charging `xml:"Charging,omitempty"`
    Content         *Content `xml:"Content"`
    DRMContent      *DRMContent `xml:"DRMContent,omitempty"`
    Adaptations     bool     `xml:"Adaptations,omitempty"`
    ApplicID        string   `xml:"ApplicID,omitempty"`
    ReplyCharging   *ReplyCharging `xml:"ReplyCharging,omitempty"`
    AuxApplicInfo   string   `xml:"AuxApplicInfo,omitempty"`
    ContentClass    string   `xml:"ContentClass,omitempty"` // text, image-basic, video, etc.
    DRM             bool     `xml:"DRM,omitempty"`
}

// MM7 SubmitRsp (MMSC -> VASP)
type MM7SubmitRsp struct {
    XMLName       xml.Name `xml:"SubmitRsp"`
    TransactionID string   `xml:"TransactionID"`
    MMSCURL       string   `xml:"MMSCURL,omitempty"`
    MessageID     string   `xml:"MessageID"`
    Status        *Status  `xml:"Status"`
}

// MM7 DeliveryReportReq (MMSC -> VASP)
type MM7DeliveryReportReq struct {
    XMLName       xml.Name `xml:"DeliveryReportReq"`
    TransactionID string   `xml:"TransactionID"`
    MMSCURL       string   `xml:"MMSCURL,omitempty"`
    MessageID     string   `xml:"MessageID"`
    Recipient     *Address `xml:"Recipient"`
    Sender        *Address `xml:"Sender"`
    DateTime      string   `xml:"DateTime"`
    Status        *Status  `xml:"Status"`
}
```

### 3.2 MM1 Interface (WAP Push / HTTP)

```go
// MM1 Configuration for mobile client
type MM1Config struct {
    Enabled       bool   `yaml:"enabled"`
    Host          string `yaml:"host"`           // Listen address
    Port          int    `yaml:"port"`           // 8081
    MaxMessageSize int64 `yaml:"max_message_size"` // 307200 (300KB)
    
    // WAP Push
    PushProxyGateway string `yaml:"push_proxy_gateway"`
    Bearer           string `yaml:"bearer"`        // "WAP", "HTTP"
    
    // Media
    SupportedContentTypes []string `yaml:"supported_content_types"`
}

// MMS Message Structure
type MMSMessage struct {
    MessageID       string
    From            string
    To              []string
    CC              []string
    BCC             []string
    Subject         string
    Date            time.Time
    Priority        string        // Low, Normal, High
    ReadReport      bool
    DeliveryReport  bool
    Parts           []*MMSPart
}

type MMSPart struct {
    ContentType   string
    ContentID     string
    ContentLocation string
    Data          []byte
    Size          int64
}
```

### 3.3 Transcoding Pipeline

```go
// Transcoder handles media format conversion
type Transcoder struct {
    FFmpegPath     string
    Workers        int
    OutputFormats  []string
    MaxDuration    time.Duration
    JobQueue       chan *TranscodeJob
    ResultQueue    chan *TranscodeResult
}

type TranscodeJob struct {
    MessageID    string
    PartIndex    int
    InputData    []byte
    InputFormat  string
    OutputFormat string
    Options      map[string]string
}

type TranscodeResult struct {
    MessageID   string
    PartIndex   int
    OutputData  []byte
    OutputFormat string
    Error       error
}

// Start workers
func (t *Transcoder) Start(ctx context.Context) {
    for i := 0; i < t.Workers; i++ {
        go t.worker(ctx)
    }
}

func (t *Transcoder) worker(ctx context.Context) {
    for {
        select {
        case <-ctx.Done():
            return
        case job := <-t.JobQueue:
            result := t.transcode(job)
            t.ResultQueue <- result
        }
    }
}

func (t *Transcoder) transcode(job *TranscodeJob) *TranscodeResult {
    // Write input to temp file
    // Run ffmpeg
    // Read output
    // Return result
}
```

---

## 4. sigma-hlr + OMEGA Provisioning

### 4.1 REST API for Subscriber Management

```go
// HLR REST API Server
type HLRAPIServer struct {
    hlr     *HLR
    server  *http.Server
    router  *mux.Router
}

// Routes
func (s *HLRAPIServer) SetupRoutes() {
    s.router.HandleFunc("/subscribers", s.createSubscriber).Methods("POST")
    s.router.HandleFunc("/subscribers/{imsi}", s.getSubscriber).Methods("GET")
    s.router.HandleFunc("/subscribers/{imsi}", s.updateSubscriber).Methods("PUT")
    s.router.HandleFunc("/subscribers/{imsi}", s.deleteSubscriber).Methods("DELETE")
    s.router.HandleFunc("/subscribers/{imsi}/location", s.getLocation).Methods("GET")
    s.router.HandleFunc("/subscribers/{imsi}/services", s.getServices).Methods("GET")
    s.router.HandleFunc("/subscribers/{imsi}/auth", s.getAuthVectors).Methods("POST")
    s.router.HandleFunc("/subscribers/bulk", s.bulkProvision).Methods("POST")
}

// Request/Response Models
type SubscriberRequest struct {
    IMSI             string   `json:"imsi" validate:"required,len=15"`
    MSISDN           string   `json:"msisdn" validate:"required"`
    ICCID            string   `json:"iccid,omitempty"`
    Status           string   `json:"status,omitempty"`          // active, suspended, terminated
    ServiceProfile   string   `json:"service_profile,omitempty"` // default, premium, iot
    Teleservices     []string `json:"teleservices,omitempty"`
    BearerServices   []string `json:"bearer_services,omitempty"`
    SupplementaryServices []string `json:"supplementary_services,omitempty"`
    ODBData          string   `json:"odb_data,omitempty"`
    RoamingAllowed   bool     `json:"roaming_allowed,omitempty"`
    RoamingRestricted bool    `json:"roaming_restricted,omitempty"`
    // Authentication
    KI               string `json:"ki,omitempty"`   // Encrypted
    OPC              string `json:"opc,omitempty"`  // Encrypted
    AMF              string `json:"amf,omitempty"`
}

type SubscriberResponse struct {
    IMSI               string   `json:"imsi"`
    MSISDN             string   `json:"msisdn"`
    ICCID              string   `json:"iccid,omitempty"`
    Status             string   `json:"status"`
    ServiceProfile     string   `json:"service_profile"`
    CurrentVLRGT       string   `json:"current_vlr_gt,omitempty"`
    CurrentMSCGT       string   `json:"current_msc_gt,omitempty"`
    LastLocationUpdate string   `json:"last_location_update,omitempty"`
    CreatedAt          string   `json:"created_at"`
    UpdatedAt          string   `json:"updated_at"`
}
```

### 4.2 gRPC Interface

```protobuf
// hlr.proto
syntax = "proto3";

package sigma.hlr;

service HLRService {
  rpc CreateSubscriber (CreateSubscriberRequest) returns (Subscriber);
  rpc GetSubscriber (GetSubscriberRequest) returns (Subscriber);
  rpc UpdateSubscriber (UpdateSubscriberRequest) returns (Subscriber);
  rpc DeleteSubscriber (DeleteSubscriberRequest) returns (google.protobuf.Empty);
  rpc GetLocation (GetLocationRequest) returns (LocationInfo);
  rpc GetServices (GetServicesRequest) returns (ServicesInfo);
  rpc GetAuthVectors (GetAuthVectorsRequest) returns (AuthVectors);
  rpc BulkProvision (BulkProvisionRequest) returns (BulkProvisionResponse);
}

message CreateSubscriberRequest {
  string imsi = 1;
  string msisdn = 2;
  string iccid = 3;
  string status = 4;
  string service_profile = 5;
  repeated string teleservices = 6;
  repeated string bearer_services = 7;
  repeated string supplementary_services = 8;
  string odb_data = 9;
  bool roaming_allowed = 10;
  bool roaming_restricted = 11;
  AuthKeys auth_keys = 12;
}

message AuthKeys {
  string ki = 1;
  string opc = 2;
  string amf = 3;
}

message GetAuthVectorsRequest {
  string imsi = 1;
  int32 eutran_count = 2;
  int32 utran_count = 3;
  int32 geran_count = 4;
}
```

---

## 5. sigma-eir + Device Management

### 5.1 REST API for Equipment Management

```go
// EIR REST API Server
type EIRAPIServer struct {
    eir    *EIR
    server *http.Server
    router *mux.Router
}

func (s *EIRAPIServer) SetupRoutes() {
    s.router.HandleFunc("/equipment", s.listEquipment).Methods("GET")
    s.router.HandleFunc("/equipment", s.createEquipment).Methods("POST")
    s.router.HandleFunc("/equipment/{imei}", s.getEquipment).Methods("GET")
    s.router.HandleFunc("/equipment/{imei}", s.updateEquipment).Methods("PUT")
    s.router.HandleFunc("/equipment/{imei}", s.deleteEquipment).Methods("DELETE")
    s.router.HandleFunc("/equipment/check", s.checkIMEI).Methods("POST")
    s.router.HandleFunc("/equipment/bulk", s.bulkImport).Methods("POST")
    s.router.HandleFunc("/equipment/export", s.exportEquipment).Methods("GET")
}

// Models
type EquipmentRequest struct {
    IMEI           string `json:"imei" validate:"required,len=15"`
    IMEISV         string `json:"imei_sv,omitempty"` // IMEI + Software Version
    Status         string `json:"status"`            // white, grey, black
    Manufacturer   string `json:"manufacturer,omitempty"`
    Model          string `json:"model,omitempty"`
    DeviceType     string `json:"device_type,omitempty"` // phone, tablet, iot, wearable
    ListReason     string `json:"list_reason,omitempty"`
    ReportedBy     string `json:"reported_by,omitempty"`
}

type CheckIMEIRequest struct {
    IMEI string `json:"imei" validate:"required,len=15"`
}

type CheckIMEIResponse struct {
    IMEI            string `json:"imei"`
    Status          string `json:"status"`            // white, grey, black
    EquipmentStatus int    `json:"equipment_status"`  // 0, 1, 2
    TAC             string `json:"tac,omitempty"`
    Manufacturer    string `json:"manufacturer,omitempty"`
    Model           string `json:"model,omitempty"`
    DeviceType      string `json:"device_type,omitempty"`
}
```

### 5.2 Bulk Operations

```go
// BulkImport imports equipment from CSV/JSON
func (s *EIRAPIServer) bulkImport(w http.ResponseWriter, r *http.Request) {
    // Parse multipart form
    // Validate each record
    // Batch insert with transaction
    // Return summary
}

// ExportEquipment exports all equipment
func (s *EIRAPIServer) exportEquipment(w http.ResponseWriter, r *http.Request) {
    format := r.URL.Query().Get("format") // csv, json
    // Stream response
}
```

---

## 6. Unified CDR Pipeline

### 6.1 CDR Structure

```go
// CDR Types
type CDRType string

const (
    CDRTypeVoice CDRType = "voice"
    CDRTypeSMS   CDRType = "sms"
    CDRTypeUSSD  CDRType = "ussd"
    CDRTypeMMS   CDRType = "mms"
    CDRTypeData  CDRType = "data"
)

// CDR Record
type CDR struct {
    ID              uuid.UUID       `json:"id"`
    RecordType      CDRType         `json:"record_type"`
    Direction       string          `json:"direction"` // MO, MT
    
    // Parties
    CallingIMSI     string          `json:"calling_imsi,omitempty"`
    CallingMSISDN   string          `json:"calling_msisdn,omitempty"`
    CallingIMEI     string          `json:"calling_imei,omitempty"`
    CalledIMSI      string          `json:"called_imsi,omitempty"`
    CalledMSISDN    string          `json:"called_msisdn,omitempty"`
    CalledIMEI      string          `json:"called_imei,omitempty"`
    
    // Network Elements
    OriginatingMSCGT  string      `json:"originating_msc_gt,omitempty"`
    TerminatingMSCGT  string      `json:"terminating_msc_gt,omitempty"`
    OriginatingVLRGT  string      `json:"originating_vlr_gt,omitempty"`
    TerminatingVLRGT  string      `json:"terminating_vlr_gt,omitempty"`
    
    // Timing
    SetupTime       time.Time     `json:"setup_time"`
    AnswerTime      *time.Time    `json:"answer_time,omitempty"`
    ReleaseTime     *time.Time    `json:"release_time,omitempty"`
    DurationSeconds int           `json:"duration_seconds,omitempty"`
    
    // Result
    CauseCode       int           `json:"cause_code,omitempty"`
    CauseDescription string       `json:"cause_description,omitempty"`
    
    // Billing
    ChargedParty    string        `json:"charged_party,omitempty"` // calling, called
    ChargeAmount    float64       `json:"charge_amount,omitempty"`
    Currency        string        `json:"currency,omitempty"`      // USD
    
    // Raw Data
    RawMAPData      json.RawMessage `json:"raw_map_data,omitempty"`
    
    CreatedAt       time.Time     `json:"created_at"`
}
```

### 6.2 CDR Pipeline Flow

```mermaid
flowchart LR
    subgraph Nodes["Vertical Nodes"]
        USSD[sigma-ussd]
        SMSC[sigma-smsc]
        MMSC[sigma-mmsc]
        HLR[sigma-hlr]
        EIR[sigma-eir]
    end
    
    subgraph Pipeline["CDR Pipeline"]
        KAFKA[Kafka Topic: sigma.cdr.raw]
        PROCESSOR[CDR Processor]
        ENRICH[Enrichment]
        STORAGE[(PostgreSQL/ScyllaDB)]
        BILLING[Billing System]
    end
    
    USSD -->|Publish CDR| KAFKA
    SMSC -->|Publish CDR| KAFKA
    MMSC -->|Publish CDR| KAFKA
    HLR -->|Publish CDR| KAFKA
    EIR -->|Publish CDR| KAFKA
    
    KAFKA --> PROCESSOR
    PROCESSOR --> ENRICH
    ENRICH --> STORAGE
    ENRICH --> BILLING
```

### 6.3 CDR Producer (in each node)

```go
// CDRProducer publishes CDRs to Kafka
type CDRProducer struct {
    writer *kafka.Writer
    topic  string
}

func NewCDRProducer(brokers []string, topic string) *CDRProducer {
    return &CDRProducer{
        writer: &kafka.Writer{
            Addr:     kafka.TCP(brokers...),
            Topic:    topic,
            Balancer: &kafka.LeastBytes{},
            Async:    true,
        },
        topic: topic,
    }
}

func (p *CDRProducer) Publish(ctx context.Context, cdr *CDR) error {
    data, err := json.Marshal(cdr)
    if err != nil {
        return err
    }
    
    return p.writer.WriteMessages(ctx, kafka.Message{
        Key:   []byte(cdr.CallingIMSI),
        Value: data,
    })
}
```

---

## 7. Database Schema Extensions

### 7.1 CDR Table

```sql
CREATE TABLE cdrs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    record_type VARCHAR(20) NOT NULL,
    direction VARCHAR(10) NOT NULL,
    
    calling_imsi VARCHAR(15),
    calling_msisdn VARCHAR(15),
    calling_imei VARCHAR(15),
    called_imsi VARCHAR(15),
    called_msisdn VARCHAR(15),
    called_imei VARCHAR(15),
    
    originating_msc_gt VARCHAR(20),
    terminating_msc_gt VARCHAR(20),
    originating_vlr_gt VARCHAR(20),
    terminating_vlr_gt VARCHAR(20),
    
    setup_time TIMESTAMPTZ NOT NULL,
    answer_time TIMESTAMPTZ,
    release_time TIMESTAMPTZ,
    duration_seconds INTEGER,
    
    cause_code INTEGER,
    cause_description VARCHAR(100),
    
    charged_party VARCHAR(10),
    charge_amount DECIMAL(10,4),
    currency VARCHAR(3) DEFAULT 'USD',
    
    raw_map_data JSONB,
    
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_cdr_calling_imsi ON cdrs(calling_imsi);
CREATE INDEX idx_cdr_called_imsi ON cdrs(called_imsi);
CREATE INDEX idx_cdr_setup_time ON cdrs(setup_time);
CREATE INDEX idx_cdr_record_type ON cdrs(record_type);
CREATE INDEX idx_cdr_direction ON cdrs(direction);
```

### 7.2 Partitioning (for high volume)

```sql
-- Partition CDRs by month
CREATE TABLE cdrs_2026_01 PARTITION OF cdrs
    FOR VALUES FROM ('2026-01-01') TO ('2026-02-01');
```

---

## 8. Configuration

### 8.1 Unified Messaging Config

```yaml
messaging:
  # SMPP (OMEGA)
  smpp:
    enabled: true
    host: "omega"
    port: 2775
    system_id: "sigma-smsc"
    password: "secret"
    max_connections: 10
    window_size: 100
    enquire_link_interval: 30s
  
  # gRPC (Alternative)
  grpc:
    enabled: false
    addr: "omega:50051"
  
  # MM7 (OMEGA)
  mm7:
    enabled: true
    host: "0.0.0.0"
    port: 8082
    vasp_id: "sigma-mmsc"
    vasp_password: "secret"
    tls_enabled: false
  
  # MM1 (Mobile)
  mm1:
    enabled: true
    host: "0.0.0.0"
    port: 8081
    max_message_size: 307200
  
  # Transcoder
  transcoder:
    enabled: true
    ffmpeg_path: "/usr/bin/ffmpeg"
    workers: 4
    output_formats: ["jpg", "mp4", "3gp"]
    max_duration: 30s
  
  # CDR Pipeline
  cdr:
    enabled: true
    kafka:
      brokers: ["kafka:9092"]
      topic: "sigma.cdr.raw"
      batch_size: 100
      flush_interval: 1s
  
  # HLR API
  hlr_api:
    rest:
      enabled: true
      addr: ":8080"
    grpc:
      enabled: true
      addr: ":9090"
  
  # EIR API
  eir_api:
    rest:
      enabled: true
      addr: ":8080"
```

---

## 9. Testing Strategy

### 9.1 Unit Tests

- [ ] SMPP: SubmitSM/DeliverSM encode/decode
- [ ] SMPP: Bind/Unbind/EnquireLink
- [ ] SMPP: TLV parameter handling
- [ ] MM7: SubmitReq/SubmitRsp SOAP marshal
- [ ] MM7: DeliveryReport/ReadReply
- [ ] MM1: MMS message assembly
- [ ] Transcoder: FFmpeg wrapper
- [ ] HLR API: Subscriber CRUD validation
- [ ] EIR API: Equipment CRUD validation
- [ ] CDR: Serialization/deserialization

### 9.2 Integration Tests

- [ ] OMEGA SMPP → sigma-smsc → SGW → HLR/MSC
- [ ] OMEGA MM7 → sigma-mmsc → SGW → Mobile
- [ ] HLR REST → sigma-hlr → Database + MAP
- [ ] EIR REST → sigma-eir → Database + MAP/S13
- [ ] CDR Pipeline: All nodes → Kafka → Processor → DB
- [ ] MMS Transcoding: Image/Video format conversion
- [ ] MMS Fallback: Failed delivery → SMS with link

### 9.3 Load Tests

- [ ] SMPP: 10,000 SubmitSM/sec
- [ ] MM7: 1,000 SubmitReq/sec
- [ ] HLR API: 500 req/sec
- [ ] EIR API: 2,000 CheckIMEI/sec
- [ ] CDR Pipeline: 50,000 CDR/sec ingestion

---

## 10. Acceptance Criteria

Phase 6 is complete when:

1. [ ] sigma-smsc: SMPP integration with OMEGA (SubmitSM, DeliverSM, Receipts)
2. [ ] sigma-smsc: gRPC interface as alternative
3. [ ] sigma-mmsc: MM7 interface with OMEGA (Submit, DeliveryReport, ReadReply)
4. [ ] sigma-mmsc: MM1 interface for mobile clients (WAP Push, HTTP)
5. [ ] sigma-mmsc: Media transcoding with FFmpeg workers
6. [ ] sigma-mmsc: Smart fallback to SMS with preview link
7. [ ] sigma-hlr: REST/gRPC API for subscriber provisioning
8. [ ] sigma-hlr: MAP operations (Insert/Delete/UpdateLocation, Auth)
9. [ ] sigma-hlr: Diameter Cx/Sh integration
10. [ ] sigma-eir: REST API for equipment management
11. [ ] sigma-eir: CheckIMEI via MAP + Diameter S13
12. [ ] CDR Pipeline: All nodes publish to Kafka
13. [ ] CDR Processor: Consumes, enriches, stores in PostgreSQL
14. [ ] Integration tests pass with OMEGA simulator
15. [ ] Code coverage > 80% for all messaging/core packages

---

*End of Phase 6 Specification*