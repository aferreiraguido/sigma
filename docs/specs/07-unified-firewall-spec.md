# Phase 7 Specification: Unified Signaling Firewall & Cross-Protocol Features

**Version:** 1.0.0
**Status:** Draft
**Phase:** 7 - Unified Firewall & Cross-Protocol Features
**Dependencies:** Phase 1-6 ✅

---

## 1. Overview

This specification defines the Unified Signaling Firewall that provides cross-protocol protection across SS7/SIGTRAN, Diameter, and 5G SBA. It includes real-time rule evaluation, rate limiting, anomaly detection, and correlation across signaling planes.

### 1.1 Threat Model

| Threat Category | SS7/SIGTRAN | Diameter | 5G SBA |
|----------------|-------------|----------|--------|
| **Location Tracking** | ATI, PSI, LCS | Sh UDR (LocationInformation) | N16/N20 (UDM Location) |
| **Subscriber Profiling** | SRI-SM, MAP | Sh UDR (RepositoryData) | N16 (UDM) |
| **Fraud/Interception** | Call Forwarding, SMS | Gx/CCR, Gy/CCR | N26 (PCF) |
| **DoS/Overload** | TCAP Flood | CCR Flood | SBI Flood |
| **Protocol Abuse** | Invalid MAP, TCAP | Invalid AVP, Command | Invalid JSON, HTTP |
| **Identity Theft** | IMSI Catching | Sh/UDR Impersonation | SUPI/GPSI Exposure |
| **Equipment Fraud** | - | S13/ESR | N20 (UDR) |

### 1.2 Architecture

```mermaid
flowchart TD
    subgraph "Ingress"
        SS7[SS7/SIGTRAN]
        DIA[Diameter]
        SBA[5G SBA]
    end
    
    subgraph "Firewall Pipeline"
        PARSE[Protocol Parsers]
        NORMALIZE[Normalizer]
        CORRELATE[Correlation Engine]
        RULES[Rule Engine]
        RATE[Rate Limiter]
        ANOMALY[Anomaly Detector]
    end
    
    subgraph "Actions"
        ALLOW[Allow]
        DROP[Drop]
        ALERT[Alert Only]
        QUARANTINE[Quarantine]
    end
    
    subgraph "State"
        REDIS[(Redis: Sessions, Counters)]
        PG[(PostgreSQL: Rules, Logs)]
        KAFKA[Kafka: Alerts]
    end
    
    SS7 --> PARSE
    DIA --> PARSE
    SBA --> PARSE
    
    PARSE --> NORMALIZE
    NORMALIZE --> CORRELATE
    CORRELATE --> RULES
    RULES --> RATE
    RATE --> ANOMALY
    ANOMALY --> ALLOW
    ANOMALY --> DROP
    ANOMALY --> ALERT
    ANOMALY --> QUARANTINE
    
    RULES <--> PG
    RATE <--> REDIS
    ANOMALY <--> REDIS
    ALERT --> KAFKA
```

---

## 2. Unified Inspection Context

### 2.1 Cross-Protocol Context

```go
// InspectionContext contains normalized metadata from all protocols
type InspectionContext struct {
    // Common
    Timestamp       time.Time
    Protocol        string          // "ss7", "diameter", "sba"
    SourceIP        string
    DestinationIP   string
    
    // SS7 Identifiers
    CallingParty    SCCPAddress     // GT, PC, SSN
    CalledParty     SCCPAddress
    OPC             uint32
    DPC             uint32
    TCAPType        uint8           // Begin, Continue, End, Abort
    MAPOpCode       int
    MAPVersion      int
    IMSI            string
    MSISDN          string
    IMEI            string
    TMSI            string
    
    // Diameter Identifiers
    DiameterAppID   uint32
    DiameterCmdCode uint32
    SessionID       string
    OriginHost      string
    OriginRealm     string
    DestinationHost string
    DestinationRealm string
    Username        string          // User-Name, Subscription-Id
    
    // 5G SBA Identifiers
    SBAMethod       string          // GET, POST, PUT, PATCH, DELETE
    SBAPath         string          // /nnrf-disc/v1/nf-instances
    SBAQuery        string
    SUPI            string
    GPSI            string
    PEI             string
    NFInstanceID    string
    NFType          string
    
    // Raw Data
    RawPayload      []byte
    
    // Derived
    RiskScore       int             // 0-100
    Tags            []string        // "location_tracking", "fraud", etc.
}

// SCCPAddress normalized representation
type SCCPAddress struct {
    GlobalTitle     string
    PointCode       uint32
    SSN             uint8
    GTFormat        uint8
    NatureOfAddress uint8
    NumberingPlan   uint8
}
```

### 2.2 Normalization Functions

```go
// Normalizer converts protocol-specific data to unified context
type Normalizer interface {
    NormalizeSS7(msg *SS7Message) *InspectionContext
    NormalizeDiameter(msg *DiameterMessage) *InspectionContext
    NormalizeSBA(req *http.Request) *InspectionContext
}

// SS7 Normalization
func (n *normalizer) NormalizeSS7(msg *SS7Message) *InspectionContext {
    ctx := &InspectionContext{
        Protocol:     "ss7",
        Timestamp:    time.Now(),
        CallingParty: msg.CallingParty,
        CalledParty:  msg.CalledParty,
        OPC:          msg.OPC,
        DPC:          msg.DPC,
        TCAPType:     msg.TCAPType,
        MAPOpCode:    msg.MAPOpCode,
        IMSI:         extractIMSI(msg),
        MSISDN:       extractMSISDN(msg),
        IMEI:         extractIMEI(msg),
        RawPayload:   msg.RawData,
    }
    return ctx
}

// Diameter Normalization
func (n *normalizer) NormalizeDiameter(msg *DiameterMessage) *InspectionContext {
    ctx := &InspectionContext{
        Protocol:        "diameter",
        Timestamp:       time.Now(),
        DiameterAppID:   msg.ApplicationID,
        DiameterCmdCode: msg.CommandCode,
        SessionID:       extractAVP(msg, AVPCodeSessionId),
        OriginHost:      extractAVP(msg, AVPCodeOriginHost),
        OriginRealm:     extractAVP(msg, AVPCodeOriginRealm),
        Username:        extractAVP(msg, AVPCodeUserName),
        IMSI:            extractIMSIFromDiameter(msg),
        MSISDN:          extractMSISDNFromDiameter(msg),
        RawPayload:      msg.RawData,
    }
    return ctx
}

// SBA Normalization
func (n *normalizer) NormalizeSBA(req *http.Request) *InspectionContext {
    ctx := &InspectionContext{
        Protocol:     "sba",
        Timestamp:    time.Now(),
        SBAMethod:    req.Method,
        SBAPath:      req.URL.Path,
        SBAQuery:     req.URL.RawQuery,
        SUPI:         extractSUPI(req),
        GPSI:         extractGPSI(req),
        PEI:          extractPEI(req),
        NFInstanceID: req.Header.Get("X-NF-Instance-ID"),
        RawPayload:   readBody(req),
    }
    return ctx
}
```

---

## 3. Rule Engine

### 3.1 Rule Definition

```go
// Rule represents a firewall rule
type Rule struct {
    ID          string        `json:"id" yaml:"id"`
    Name        string        `json:"name" yaml:"name"`
    Description string        `json:"description" yaml:"description"`
    Enabled     bool          `json:"enabled" yaml:"enabled"`
    Priority    int           `json:"priority" yaml:"priority"`    // Lower = higher priority
    Protocol    []string      `json:"protocol" yaml:"protocol"`    // ["ss7", "diameter", "sba", "*"]
    
    // Conditions (all must match)
    Conditions  []Condition   `json:"conditions" yaml:"conditions"`
    
    // Action
    Action      Action        `json:"action" yaml:"action"`
    
    // Rate Limiting (optional)
    RateLimit   *RateLimitConfig `json:"rate_limit,omitempty" yaml:"rate_limit,omitempty"`
    
    // Metadata
    Tags        []string      `json:"tags" yaml:"tags"`
    CreatedAt   time.Time     `json:"created_at" yaml:"created_at"`
    UpdatedAt   time.Time     `json:"updated_at" yaml:"updated_at"`
}

// Condition for rule matching
type Condition struct {
    Field    string      `json:"field" yaml:"field"`       // e.g., "MAPOpCode", "IMSI", "DiameterAppID"
    Operator string      `json:"operator" yaml:"operator"` // eq, ne, in, nin, gt, lt, regex, cidr
    Value    interface{} `json:"value" yaml:"value"`
}

// Action to take on match
type Action string

const (
    ActionAllow      Action = "allow"
    ActionDrop       Action = "drop"
    ActionAlertOnly  Action = "alert_only"
    ActionQuarantine Action = "quarantine"  // Redirect to honeypot
)

// RateLimitConfig for per-rule rate limiting
type RateLimitConfig struct {
    MaxRequests   int           `json:"max_requests" yaml:"max_requests"`
    Window        time.Duration `json:"window" yaml:"window"`
    KeyFields     []string      `json:"key_fields" yaml:"key_fields"` // Fields to group by (e.g., ["IMSI", "OPC"])
    BurstAllowance int          `json:"burst_allowance,omitempty" yaml:"burst_allowance,omitempty"`
}
```

### 3.2 Rule Evaluation

```go
// RuleEngine evaluates rules against inspection context
type RuleEngine interface {
    Evaluate(ctx *InspectionContext) (*RuleResult, error)
    AddRule(rule *Rule) error
    RemoveRule(ruleID string) error
    GetRules() []*Rule
    ReloadRules() error
}

type RuleResult struct {
    Matched     bool
    Rule        *Rule
    Action      Action
    RateLimited bool
    AnomalyScore int
    Tags        []string
    Duration    time.Duration
}

// Default rule engine implementation
type defaultRuleEngine struct {
    rules       []*Rule
    mu          sync.RWMutex
    rateLimiter *RateLimiter
    anomaly     *AnomalyDetector
}

func (e *defaultRuleEngine) Evaluate(ctx *InspectionContext) (*RuleResult, error) {
    start := time.Now()
    
    // 1. Check rate limits first
    rateResult := e.rateLimiter.Check(ctx)
    
    // 2. Check anomaly score
    anomalyScore := e.anomaly.Score(ctx)
    
    // 3. Evaluate rules in priority order
    e.mu.RLock()
    defer e.mu.RUnlock()
    
    for _, rule := range e.rules {
        if !rule.Enabled {
            continue
        }
        if !e.protocolMatches(rule, ctx.Protocol) {
            continue
        }
        if e.matchConditions(rule.Conditions, ctx) {
            return &RuleResult{
                Matched:      true,
                Rule:         rule,
                Action:       rule.Action,
                RateLimited:  rateResult.Limited,
                AnomalyScore: anomalyScore,
                Tags:         append(ctx.Tags, rule.Tags...),
                Duration:     time.Since(start),
            }, nil
        }
    }
    
    // Default allow
    return &RuleResult{
        Matched:      false,
        Action:       ActionAllow,
        RateLimited:  rateResult.Limited,
        AnomalyScore: anomalyScore,
        Duration:     time.Since(start),
    }, nil
}
```

### 3.3 Example Rules

```yaml
# firewall/rules.yaml
rules:
  # SS7 Attack Rules
  - id: "ss7-ati-block"
    name: "Block AnyTimeInterrogation (Location Tracking)"
    description: "Blocks MAP AnyTimeInterrogation operations used for subscriber location tracking"
    enabled: true
    priority: 10
    protocol: ["ss7"]
    conditions:
      - field: "MAPOpCode"
        operator: "eq"
        value: 19  # AnyTimeInterrogation
    action: "drop"
    tags: ["location_tracking", "privacy", "ati"]
  
  - id: "ss7-sri-sm-rate-limit"
    name: "Rate Limit SRI-SM (SMS Routing)"
    description: "Limits SendRoutingInfoForSM to prevent SMS routing enumeration"
    enabled: true
    priority: 20
    protocol: ["ss7"]
    conditions:
      - field: "MAPOpCode"
        operator: "eq"
        value: 42  # SRI-SM
    action: "allow"
    rate_limit:
      max_requests: 100
      window: "60s"
      key_fields: ["CallingParty.GlobalTitle", "OPC"]
    tags: ["sms", "rate_limit", "enumeration"]
  
  - id: "ss7-gt-spoofing"
    name: "Detect Global Title Spoofing"
    description: "Flags messages where Calling Party GT doesn't match known ranges"
    enabled: true
    priority: 30
    protocol: ["ss7"]
    conditions:
      - field: "CallingParty.GlobalTitle"
        operator: "not_in"
        value: ["1555*", "1800*", "1888*"]  # Known prefixes
    action: "alert_only"
    tags: ["gt_spoofing", "spoofing"]
  
  # Diameter Rules
  - id: "diameter-gx-overload"
    name: "Diameter Gx Overload Protection"
    description: "Detects and limits Gx CCR floods"
    enabled: true
    priority: 10
    protocol: ["diameter"]
    conditions:
      - field: "DiameterAppID"
        operator: "eq"
        value: 16777238  # Gx
      - field: "DiameterCmdCode"
        operator: "eq"
        value: 272  # CCR
    action: "allow"
    rate_limit:
      max_requests: 1000
      window: "1s"
      key_fields: ["OriginHost", "SessionID"]
    tags: ["gx", "overload", "rate_limit"]
  
  - id: "diameter-sh-enum"
    name: "Sh UDR Enumeration Detection"
    description: "Detects bulk User-Data-Request for subscriber enumeration"
    enabled: true
    priority: 20
    protocol: ["diameter"]
    conditions:
      - field: "DiameterAppID"
        operator: "eq"
        value: 16777217  # Sh
      - field: "DiameterCmdCode"
        operator: "eq"
        value: 306  # UDR
    action: "alert_only"
    rate_limit:
      max_requests: 50
      window: "60s"
      key_fields: ["OriginHost", "Username"]
    tags: ["sh", "enumeration", "privacy"]
  
  # 5G SBA Rules
  - id: "sba-nrf-unauthorized"
    name: "Unauthorized NRF Access"
    description: "Blocks NRF requests without valid OAuth2 token"
    enabled: true
    priority: 5
    protocol: ["sba"]
    conditions:
      - field: "SBAPath"
        operator: "prefix"
        value: "/nnrf-"
      - field: "Authorization"
        operator: "not_regex"
        value: "^Bearer\\s+.+"
    action: "drop"
    tags: ["nrf", "auth", "unauthorized"]
  
  - id: "sba-supi-enumeration"
    name: "SUPI Enumeration via N16"
    description: "Detects bulk subscription data queries for SUPI enumeration"
    enabled: true
    priority: 15
    protocol: ["sba"]
    conditions:
      - field: "SBAPath"
        operator: "prefix"
        value: "/nudm-sdm/v1/"
      - field: "SBAMethod"
        operator: "eq"
        value: "GET"
    action: "alert_only"
    rate_limit:
      max_requests: 100
      window: "60s"
      key_fields: ["NFInstanceID", "SUPI"]
    tags: ["nudm", "enumeration", "privacy"]
  
  # Cross-Protocol Correlation
  - id: "cross-ss7-diameter-correlation"
    name: "SS7 ATI + Diameter Sh Correlation"
    description: "Alerts when SS7 AnyTimeInterrogation followed by Diameter Sh UDR for same IMSI"
    enabled: true
    priority: 100
    protocol: ["ss7", "diameter"]
    conditions:
      - field: "CorrelationWindow"
        operator: "eq"
        value: "300s"
      - field: "CorrelatedFields"
        operator: "eq"
        value: ["IMSI"]
    action: "alert_only"
    tags: ["correlation", "location_tracking", "cross_protocol"]
```

---

## 4. Rate Limiting

### 4.1 Multi-Level Rate Limiting

```go
// RateLimiter provides multi-level rate limiting
type RateLimiter struct {
    // Global limits (per IP, per protocol)
    global   *TokenBucket
    
    // Per-rule limits
    rules    map[string]*RuleRateLimiter
    
    // Adaptive limits (based on system load)
    adaptive *AdaptiveLimiter
    
    // Redis backend for distributed rate limiting
    redis    *redis.Client
}

type RuleRateLimiter struct {
    ruleID      string
    maxRequests int
    window      time.Duration
    keyFields   []string
    buckets     map[string]*TokenBucket // key -> bucket
    mu          sync.RWMutex
}

// TokenBucket implements token bucket algorithm
type TokenBucket struct {
    capacity   int
    tokens     float64
    refillRate float64 // tokens per second
    lastRefill time.Time
    mu         sync.Mutex
}

func (tb *TokenBucket) Take(tokens int) bool {
    tb.mu.Lock()
    defer tb.mu.Unlock()
    
    now := time.Now()
    elapsed := now.Sub(tb.lastRefill).Seconds()
    tb.tokens = min(float64(tb.capacity), tb.tokens+elapsed*tb.refillRate)
    tb.lastRefill = now
    
    if tb.tokens >= float64(tokens) {
        tb.tokens -= float64(tokens)
        return true
    }
    return false
}
```

### 4.2 Rate Limit Key Extraction

```go
// ExtractRateLimitKey builds rate limit key from context
func ExtractRateLimitKey(ctx *InspectionContext, keyFields []string) string {
    var parts []string
    for _, field := range keyFields {
        val := extractField(ctx, field)
        if val != "" {
            parts = append(parts, fmt.Sprintf("%s=%s", field, val))
        }
    }
    return strings.Join(parts, "|")
}

// Example keys:
// "CallingParty.GlobalTitle=15551234567|OPC=2"
// "OriginHost=pcrf1|SessionID=session123"
// "NFInstanceID=smf-1|SUPI=imsi-123456789012345"
```

---

## 5. Anomaly Detection

### 5.1 Statistical Anomaly Detection

```go
// AnomalyDetector uses statistical models to detect anomalies
type AnomalyDetector struct {
    // Time-series models per metric
    models map[string]*TimeSeriesModel
    
    // Redis for historical data
    redis *redis.Client
    
    // Configuration
    windowSize    time.Duration
    sensitivity   float64 // 1.0 = normal, >1.0 = more sensitive
    minSamples    int
}

// TimeSeriesModel for a specific metric
type TimeSeriesModel struct {
    metricName string
    values     []float64 // Circular buffer
    mean       float64
    stdDev     float64
    lastUpdate time.Time
    mu         sync.RWMutex
}

func (m *TimeSeriesModel) Add(value float64) {
    m.mu.Lock()
    defer m.mu.Unlock()
    
    // Update circular buffer
    // Recalculate mean/stddev
}

func (m *TimeSeriesModel) Score(value float64) float64 {
    m.mu.RLock()
    defer m.mu.RUnlock()
    
    if m.stdDev == 0 {
        return 0
    }
    
    // Z-score
    z := math.Abs(value - m.mean) / m.stdDev
    return z
}
```

### 5.2 Detected Anomaly Types

| Anomaly | Metric | Description |
|---------|--------|-------------|
| **Traffic Spike** | messages/sec | Sudden increase in signaling traffic |
| **New Originator** | unique OPC/OriginHost | Previously unseen signaling source |
| **Enum Pattern** | unique destinations/sec | Sequential destination enumeration |
| **Protocol Violation** | error rate | Malformed messages, invalid AVPs |
| **Session Anomaly** | session duration | Abnormally short/long sessions |
| **Geo Anomaly** | GT/OriginRealm | Signaling from unexpected regions |

### 5.3 Scoring

```go
func (d *AnomalyDetector) Score(ctx *InspectionContext) int {
    score := 0
    
    // Check each anomaly type
    for _, model := range d.models {
        z := model.Score(extractMetric(ctx, model.metricName))
        if z > 3.0 { // 3-sigma
            score += int(z * 10)
        }
    }
    
    // Cross-protocol correlation bonus
    if ctx.Tags != nil {
        for _, tag := range ctx.Tags {
            if strings.HasPrefix(tag, "correlation_") {
                score += 20
            }
        }
    }
    
    return min(score, 100)
}
```

---

## 6. Correlation Engine

### 6.1 Cross-Protocol Correlation

```go
// CorrelationEngine correlates events across protocols
type CorrelationEngine struct {
    // Time-windowed event store
    events *TimeWindowStore
    
    // Correlation rules
    rules []CorrelationRule
    
    // Redis for distributed state
    redis *redis.Client
}

type CorrelationRule struct {
    ID          string
    Name        string
    Description string
    Protocols   []string           // ["ss7", "diameter"]
    TimeWindow  time.Duration      // 300s
    KeyFields   []string           // ["IMSI", "MSISDN"]
    Conditions  []CorrelationCondition
    Action      Action
    Tags        []string
}

type CorrelationCondition struct {
    Protocol string
    Field    string
    Operator string
    Value    interface{}
}
```

### 6.2 Example Correlations

```go
// ATI (SS7) + UDR (Diameter Sh) = Location Tracking
correlationRules := []CorrelationRule{
    {
        ID:         "corr-ati-udr-location",
        Name:       "SS7 ATI + Diameter Sh UDR = Location Tracking",
        Protocols:  []string{"ss7", "diameter"},
        TimeWindow: 300 * time.Second,
        KeyFields:  []string{"IMSI"},
        Conditions: []CorrelationCondition{
            {Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 19},      // ATI
            {Protocol: "diameter", Field: "DiameterAppID", Operator: "eq", Value: 16777217}, // Sh
            {Protocol: "diameter", Field: "DiameterCmdCode", Operator: "eq", Value: 306},    // UDR
        },
        Action: ActionAlertOnly,
        Tags:   []string{"location_tracking", "correlation", "privacy"},
    },
    
    // SRI-SM (SS7) + UDR (Diameter Sh) = SMS Routing Enumeration
    {
        ID:         "corr-sri-udr-enum",
        Name:       "SS7 SRI-SM + Diameter Sh UDR = SMS Routing Enum",
        Protocols:  []string{"ss7", "diameter"},
        TimeWindow: 60 * time.Second,
        KeyFields:  []string{"MSISDN"},
        Conditions: []CorrelationCondition{
            {Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 42},       // SRI-SM
            {Protocol: "diameter", Field: "DiameterAppID", Operator: "eq", Value: 16777217}, // Sh
            {Protocol: "diameter", Field: "DiameterCmdCode", Operator: "eq", Value: 306},    // UDR
        },
        Action: ActionAlertOnly,
        Tags:   []string{"sms_enum", "correlation"},
    },
    
    // SBA N16 + SS7 SRI-SM = SUPI/MSISDN Mapping
    {
        ID:         "corr-sba-ss7-mapping",
        Name:       "5G SBA N16 + SS7 SRI-SM = Identity Mapping",
        Protocols:  []string{"sba", "ss7"},
        TimeWindow: 120 * time.Second,
        KeyFields:  []string{"MSISDN", "SUPI"},
        Conditions: []CorrelationCondition{
            {Protocol: "sba", Field: "SBAPath", Operator: "prefix", Value: "/nudm-sdm/v1/"},
            {Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 42},
        },
        Action: ActionAlertOnly,
        Tags:   []string{"identity_mapping", "cross_protocol"},
    },
}
```

---

## 7. Quarantine & Honeypot

### 7.1 Quarantine Mechanism

```go
// QuarantineManager handles quarantined traffic
type QuarantineManager struct {
    // Quarantined identifiers
    quarantined map[string]*QuarantineEntry
    mu          sync.RWMutex
    
    // Honeypot backend
    honeypot    HoneypotBackend
    
    // Configuration
    defaultTTL  time.Duration
    maxEntries  int
}

type QuarantineEntry struct {
    ID        string
    Identifier string   // IP, OPC, OriginHost, IMSI, etc.
    Type      string    // "ip", "opc", "origin_host", "imsi", etc.
    Reason    string
    RuleID    string
    CreatedAt time.Time
    ExpiresAt time.Time
    Active    bool
}

func (q *QuarantineManager) Quarantine(entry *QuarantineEntry) error {
    q.mu.Lock()
    defer q.mu.Unlock()
    
    if len(q.quarantined) >= q.maxEntries {
        // Evict oldest
    }
    
    q.quarantined[entry.Identifier] = entry
    return nil
}

func (q *QuarantineManager) IsQuarantined(ctx *InspectionContext) bool {
    q.mu.RLock()
    defer q.mu.RUnlock()
    
    // Check various identifiers
    keys := []string{
        ctx.SourceIP,
        fmt.Sprintf("opc:%d", ctx.OPC),
        fmt.Sprintf("origin_host:%s", ctx.OriginHost),
        ctx.IMSI,
        ctx.MSISDN,
    }
    
    for _, key := range keys {
        if entry, ok := q.quarantined[key]; ok && entry.Active && time.Now().Before(entry.ExpiresAt) {
            return true
        }
    }
    return false
}
```

### 7.2 Honeypot Backend

```go
// HoneypotBackend simulates vulnerable services
type HoneypotBackend interface {
    HandleSS7(msg *SS7Message) *SS7Message
    HandleDiameter(msg *DiameterMessage) *DiameterMessage
    HandleSBA(req *http.Request) *http.Response
}

// SimpleHoneypot responds with fake but plausible responses
type SimpleHoneypot struct {
    // Fake subscriber database
    subscribers map[string]*FakeSubscriber
    
    // Fake equipment database
    equipment map[string]*FakeEquipment
}

func (h *SimpleHoneypot) HandleSS7(msg *SS7Message) *SS7Message {
    // Respond with fake but realistic data
    switch msg.MAPOpCode {
    case 19: // AnyTimeInterrogation
        return h.fakeATIResponse(msg)
    case 42: // SRI-SM
        return h.fakeSRIResponse(msg)
    case 39: // CheckIMEI
        return h.fakeCheckIMEIResponse(msg)
    }
    return nil
}
```

---

## 8. Logging & Alerting

### 8.1 Structured Logging

```go
// FirewallLogEntry for structured logging
type FirewallLogEntry struct {
    Timestamp     time.Time     `json:"timestamp"`
    RuleID        string        `json:"rule_id,omitempty"`
    RuleName      string        `json:"rule_name,omitempty"`
    Action        string        `json:"action"`
    Protocol      string        `json:"protocol"`
    SourceIP      string        `json:"source_ip"`
    DestinationIP string        `json:"destination_ip"`
    RiskScore     int           `json:"risk_score"`
    AnomalyScore  int           `json:"anomaly_score"`
    Tags          []string      `json:"tags"`
    CorrelatedIDs []string      `json:"correlated_ids,omitempty"`
    
    // Protocol-specific
    SS7           *SS7LogData     `json:"ss7,omitempty"`
    Diameter      *DiameterLogData `json:"diameter,omitempty"`
    SBA           *SBALogData     `json:"sba,omitempty"`
}

// SS7LogData for SS7-specific fields
type SS7LogData struct {
    OPC         uint32 `json:"opc"`
    DPC         uint32 `json:"dpc"`
    CallingGT   string `json:"calling_gt"`
    CalledGT    string `json:"called_gt"`
    MAPOpCode   int    `json:"map_op_code"`
    TCAPType    string `json:"tcap_type"`
    IMSI        string `json:"imsi,omitempty"`
    MSISDN      string `json:"msisdn,omitempty"`
}

// DiameterLogData for Diameter-specific fields
type DiameterLogData struct {
    AppID       uint32 `json:"app_id"`
    CmdCode     uint32 `json:"cmd_code"`
    SessionID   string `json:"session_id"`
    OriginHost  string `json:"origin_host"`
    OriginRealm string `json:"origin_realm"`
    ResultCode  uint32 `json:"result_code,omitempty"`
}

// SBALogData for SBA-specific fields
type SBALogData struct {
    Method      string `json:"method"`
    Path        string `json:"path"`
    NFInstanceID string `json:"nf_instance_id,omitempty"`
    NFType      string `json:"nf_type,omitempty"`
    StatusCode  int    `json:"status_code,omitempty"`
}
```

### 8.2 Alerting Rules

```yaml
# firewall/alerts.yaml
alerts:
  - name: "High Risk Score"
    condition: "risk_score > 80"
    severity: "critical"
    channels: ["pagerduty", "slack", "email"]
    cooldown: "5m"
  
  - name: "SS7 ATI Detected"
    condition: "protocol == 'ss7' && map_op_code == 19"
    severity: "high"
    channels: ["slack", "email"]
    cooldown: "1m"
  
  - name: "Diameter Gx Overload"
    condition: "protocol == 'diameter' && app_id == 16777238 && rate_limited == true"
    severity: "warning"
    channels: ["slack"]
    cooldown: "5m"
  
  - name: "SBA Unauthorized Access"
    condition: "protocol == 'sba' && action == 'drop' && path_prefix == '/nnrf-'"
    severity: "high"
    channels: ["pagerduty", "slack"]
    cooldown: "1m"
  
  - name: "Cross-Protocol Correlation"
    condition: "tags contains 'correlation_'"
    severity: "high"
    channels: ["pagerduty", "slack", "email"]
    cooldown: "10m"
  
  - name: "Anomaly Spike"
    condition: "anomaly_score > 50"
    severity: "warning"
    channels: ["slack"]
    cooldown: "10m"
```

---

## 9. Configuration

### 9.1 Unified Firewall Config

```yaml
firewall:
  enabled: true
  default_action: "allow"
  
  # Rule Engine
  rules:
    file: "/etc/sigma/firewall/rules.yaml"
    reload_interval: "60s"
  
  # Alerting
  alerts:
    file: "/etc/sigma/firewall/alerts.yaml"
    reload_interval: "60s"
  
  # Rate Limiting
  rate_limiting:
    enabled: true
    backend: "redis"  # redis, memory
    redis:
      addr: "redis:6379"
      db: 5
    global:
      max_requests: 100000
      window: "1s"
    adaptive:
      enabled: true
      cpu_threshold: 80
      memory_threshold: 85
  
  # Anomaly Detection
  anomaly_detection:
    enabled: true
    window_size: "300s"
    sensitivity: 1.5
    min_samples: 100
    metrics:
      - "messages_per_second"
      - "unique_originators_per_minute"
      - "error_rate"
      - "session_duration"
      - "destinations_per_originator"
  
  # Correlation
  correlation:
    enabled: true
    rules_file: "/etc/sigma/firewall/correlations.yaml"
    time_window: "300s"
    max_events_per_window: 100000
  
  # Quarantine
  quarantine:
    enabled: true
    default_ttl: "3600s"
    max_entries: 10000
    honeypot:
      enabled: true
      backend: "simple"
  
  # Logging
  logging:
    level: "info"
    format: "json"
    output: "stdout"
    kafka:
      enabled: true
      brokers: ["kafka:9092"]
      topic: "sigma.firewall.logs"
  
  # Metrics
  metrics:
    enabled: true
    port: 9090
    path: "/metrics"
```

---

## 10. Metrics

### 10.1 Prometheus Metrics

```go
var (
    // Rule Evaluation
    FirewallRulesEvaluated = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "rules_evaluated_total",
        },
        []string{"protocol", "result"}, // allow, drop, alert, quarantine
    )
    
    FirewallRuleMatches = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "rule_matches_total",
        },
        []string{"rule_id", "action"},
    )
    
    // Rate Limiting
    FirewallRateLimited = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "rate_limited_total",
        },
        []string{"rule_id", "key"},
    )
    
    FirewallRateLimitCurrent = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "rate_limit_current",
        },
        []string{"rule_id", "key"},
    )
    
    // Anomaly Detection
    FirewallAnomalyScore = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "anomaly_score",
            Buckets:   []float64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100},
        },
        []string{"protocol"},
    )
    
    // Correlation
    FirewallCorrelations = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "correlations_total",
        },
        []string{"correlation_id", "action"},
    )
    
    // Quarantine
    FirewallQuarantined = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "quarantined_entries",
        },
    )
    
    // Latency
    FirewallEvaluationDuration = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: "sigma",
            Subsystem: "firewall",
            Name:      "evaluation_duration_seconds",
            Buckets:   []float64{0.0001, 0.0005, 0.001, 0.005, 0.01, 0.05, 0.1},
        },
        []string{"protocol"},
    )
)
```

---

## 11. Testing Strategy

### 11.1 Unit Tests

- [ ] Rule engine: condition matching (eq, ne, in, regex, cidr)
- [ ] Rule engine: priority ordering
- [ ] Rate limiter: token bucket algorithm
- [ ] Rate limiter: distributed (Redis) mode
- [ ] Anomaly detector: Z-score calculation
- [ ] Correlation engine: time-window correlation
- [ ] Quarantine manager: entry lifecycle
- [ ] Normalization: SS7, Diameter, SBA contexts
- [ ] Rule YAML parsing

### 11.2 Integration Tests

- [ ] SS7 ATI blocked by rule
- [ ] Diameter Gx rate limiting
- [ ] SBA unauthorized access blocked
- [ ] Cross-protocol correlation (ATI + UDR)
- [ ] Rate limit exceeded → drop
- [ ] Anomaly spike detection
- [ ] Quarantine entry blocks traffic
- [ ] Honeypot responds to quarantined traffic
- [ ] Alerting on high risk score

### 11.3 Load Tests

- [ ] 100,000 rules evaluated/sec
- [ ] 10,000 rate limit checks/sec
- [ ] 1,000 correlation evaluations/sec
- [ ] <1ms p99 evaluation latency

### 11.4 Chaos Tests

- [ ] Redis unavailable → fallback to memory
- [ ] Rule file corrupted → last good config
- [ ] Alert channel down → queue alerts
- [ ] High CPU → adaptive rate limiting activates

---

## 12. Acceptance Criteria

Phase 7 is complete when:

1. [ ] Unified firewall evaluates SS7, Diameter, SBA traffic
2. [ ] Rule engine supports complex conditions (eq, regex, cidr, etc.)
3. [ ] Multi-level rate limiting (global, per-rule, adaptive)
4. [ ] Statistical anomaly detection with Z-scoring
5. [ ] Cross-protocol correlation engine with time windows
6. [ ] Quarantine with TTL and honeypot backend
7. [ ] Structured logging to Kafka + Loki
8. [ ] Prometheus metrics for all components
9. [ ] Alerting with multiple channels (PagerDuty, Slack, Email)
10. [ ] YAML-based rule/alert/correlation configuration
11. [ ] Hot reload of rules without restart
12. [ ] Integration tests pass with attack simulators
13. [ ] <1ms p99 latency at 100k TPS
14. [ ] Code coverage > 85% for firewall packages

---

*End of Phase 7 Specification*