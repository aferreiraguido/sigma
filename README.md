# SIGMA — Signaling Interworking Gateway for Multi-generation Applications

[![Go Version](https://img.shields.io/badge/Go-1.26+-blue.svg)](https://golang.org)
[![License](https://img.shields.io/badge/License-PolyForm%20Noncommercial-blue.svg)](LICENSE)
[![Build Status](https://img.shields.io/badge/Build-Passing-brightgreen.svg)](https://github.com/org/sigma/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/org/sigma)](https://goreportcard.com/report/github.com/org/sigma)

A pure-Go multi-generation signaling interworking platform that bridges **legacy SS7/SIGTRAN**, **Diameter**, and **5G Service Based Architecture (SBA)** via a shared multi-layer library (`pkg/sigma-core`) and an intelligent border gateway (`sigma-sgw`).

## 🎯 Overview

SIGMA decouples telecom protocol complexity enabling modern value-added services with sub-millisecond latency and native integration with REST APIs, Webhooks, and AI.

### Supported Protocols

| Generation | Protocols | Status |
|------------|-----------|--------|
| **2G/3G** | SS7, SIGTRAN (M3UA, SCCP, TCAP, MAP) | ✅ Core |
| **4G** | Diameter (Gx, Gy, Cx, Rx, Sh, S13) | ✅ Core |
| **5G** | SBA (HTTP/2, JSON, NRF, OAuth2, N11/N16/N20/N26) | ✅ Core |

### Key Features

- **🔄 Multi-Protocol Interworking**: Seamless translation between SS7, Diameter, and 5G SBA
- **🛡️ Unified Signaling Firewall**: Cross-protocol rule engine with GT/IMSI/MSISDN/SUPI correlation
- **📱 Conversational USSD**: Connect `*123#` sessions directly to LLMs/Fintech/Web3 via Webhooks
- **💰 Diameter Policy/Charging**: Gx (Policy), Gy (Online Charging), Cx (Auth), Sh (User Data), S13 (EIR)
- **☁️ 5G Service Based Architecture**: NRF registration/discovery, SBI client, OAuth2 security
- **📊 Observability First**: Structured logging, Prometheus metrics, OpenTelemetry traces, Loki logs
- **🏗️ Cloud-Native**: Kubernetes-ready, horizontal scaling via NATS, multi-homed SCTP

## 🏗️ Architecture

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

### Detailed Component View (sigma-sgw)

```mermaid
C4Component
    title Component Diagram - sigma-sgw
    
    Container_Boundary(sgw, "sigma-sgw") {
        Component(sctp_stack, "SCTP Stack", "Go", "ishidawataru/sctp wrapper, multi-homing")
        Component(m3ua_stack, "M3UA Stack", "Go", "ASP State Machine, Point Codes")
        Component(sccp_stack, "SCCP Stack", "Go", "GT Routing, SSN Routing")
        Component(tcap_stack, "TCAP Stack", "Go", "Dialog State Machine, Transactions")
        Component(asn1_codec, "ASN.1 BER Codec", "Go", "TLV Encoder/Decoder")
        Component(map_codec, "MAP Codec", "Go", "3GPP TS 29.002 Operations")
        
        Component(diameter_base, "Diameter Base", "Go", "RFC 6733 Protocol, CER/CEA, DWR/DWA")
        Component(diameter_gx, "Diameter Gx", "Go", "3GPP TS 29.212 Policy/Charging")
        Component(diameter_gy, "Diameter Gy", "Go", "3GPP TS 32.299 Online Charging")
        Component(diameter_cx, "Diameter Cx", "Go", "3GPP TS 29.272 Authentication")
        Component(diameter_sh, "Diameter Sh", "Go", "3GPP TS 29.328 User Data")
        Component(diameter_s13, "Diameter S13", "Go", "3GPP TS 29.272 EIR (package swm)")
        
        Component(sba_http2, "HTTP/2 Client", "Go", "golang.org/x/net/http2, TLS")
        Component(sba_nrf, "NRF Client", "Go", "Registration, Discovery, Subscription")
        Component(sba_sbi, "SBI Client", "Go", "Generic Service Based Interface")
        Component(sba_oauth2, "OAuth2 Manager", "Go", "Client Credentials Flow")
        
        Component(router, "Unified Router", "Go", "SS7/Diameter/SBA Routing")
        Component(firewall, "Signaling Firewall", "Go", "Cross-protocol Rule Engine")
        Component(nats_pub, "NATS Publisher", "Go", "Event Publishing")
    }

    Rel(sctp_stack, m3ua_stack, "SCTP", "Transport")
    Rel(m3ua_stack, sccp_stack, "M3UA", "Signaling")
    Rel(sccp_stack, tcap_stack, "SCCP", "Connectionless")
    Rel(tcap_stack, asn1_codec, "BER", "Encoding")
    Rel(tcap_stack, map_codec, "MAP", "Operations")
    
    Rel(sctp_stack, diameter_base, "SCTP/TCP", "Transport")
    Rel(diameter_base, diameter_gx, "Diameter", "Application")
    Rel(diameter_base, diameter_gy, "Diameter", "Application")
    Rel(diameter_base, diameter_cx, "Diameter", "Application")
    Rel(diameter_base, diameter_sh, "Diameter", "Application")
    Rel(diameter_base, diameter_s13, "Diameter", "Application")
    
    Rel(sba_http2, sba_nrf, "HTTPS", "NRF API")
    Rel(sba_http2, sba_sbi, "HTTPS", "SBI Calls")
    Rel(sba_oauth2, sba_http2, "Tokens", "Authorization")
    
    Rel(tcap_stack, router, "MAP Ops", "Routing")
    Rel(diameter_gx, router, "Gx Ops", "Routing")
    Rel(diameter_cx, router, "Cx Ops", "Routing")
    Rel(sba_sbi, router, "SBI Ops", "Routing")
    
    Rel(router, firewall, "All Traffic", "Inspection")
    Rel(firewall, nats_pub, "Allowed", "Publishing")
```

## 🚀 Quick Start

### Prerequisites

- Go 1.26+
- Docker & Docker Compose
- Make

### Start Lab Environment

```bash
# Start SS7 lab (osmo-stp, NATS, Redis, PostgreSQL)
make lab-up

# Start Diameter lab (freeDiameter)
make diameter-lab-up

# Start 5G SBA lab (NRF)
make sba-lab-up

# Or start everything
make full-lab-up
```

### Build & Run

```bash
# Build all components
make build-all

# Run SGW with debug logging
make run-debug

# Or run directly
./build/sigma-sgw -config config.yaml -log-level debug
```

### Verify SS7 Connection

```bash
# Check osmo-stp VTY
docker exec -it sigma-osmo-stp vty

# In VTY:
# show cs7 instance 0 as
# show cs7 instance 0 asp
```

## 📦 Project Structure

```
sigma/
├── cmd/
│   ├── sigma-sgw/          # Signaling Interworking Gateway
│   ├── sigma-ussd/         # USSD Gateway (SSN 147) + Webhook/LLM
│   ├── sigma-smsc/         # SMSC (SSN 8) + OMEGA + Diameter Gx/Gy
│   ├── sigma-mmsc/         # MMSC (MM1/MM7 + Transcoder)
│   ├── sigma-hlr/          # HLR/IoT (SSN 6) + Diameter Cx/Sh
│   ├── sigma-eir/          # EIR (SSN 9) + Diameter S13
│   └── sigma-5g/           # 5G SBA Client (N11/N16/N20/N26)
├── pkg/
│   └── sigma-core/         # Shared Multi-layer SDK
│       ├── sctp/           # SCTP wrapper (ishidawataru/sctp)
│       ├── m3ua/           # M3UA ASP State Machine
│       ├── sccp/           # SCCP GT Routing & SSN
│       ├── tcap/           # TCAP Transaction Management
│       ├── asn1/           # ASN.1 BER Codec
│       ├── map3gpp/        # 3GPP MAP (USSD, SMS, HLR, EIR)
│       ├── diameter/       # Diameter Protocol Stack
│       │   ├── avp/        # AVP Codec
│       │   ├── base/       # Base Protocol (RFC 6733)
│       │   ├── gx/         # 3GPP Gx (Policy/Charging)
│       │   ├── gy/         # 3GPP Gy (Online Charging)
│       │   ├── cx/         # 3GPP Cx (HSS/UE Auth)
│       │   ├── sh/         # 3GPP Sh (User Data)
│       │   └── swm/        # 3GPP S13 (EIR, historical package name)
│       └── sba/            # 5G Service Based Architecture
│           ├── http2/      # HTTP/2 Client with TLS
│           ├── nrf/        # NRF Service Discovery
│           ├── sbi/        # Service Based Interfaces
│           ├── json/       # 3GPP TS 29.571 JSON Codec
│           └── oauth2/     # OAuth2 Client Credentials
├── internal/
│   ├── app/                # Process lifecycle helpers
│   ├── auth/               # Authentication vector derivation
│   ├── bus/                # NATS event-bus wrapper
│   ├── cdr/                # CDR recorder and pipeline
│   ├── config/             # Shared YAML configuration
│   ├── diameterapp/        # Diameter application dispatcher
│   ├── eir/                # EIR business logic (REST/NATS/S13)
│   ├── firewall/           # Unified Signaling Firewall
│   ├── hlr/                # HLR business logic (REST/NATS/Cx/Sh)
│   ├── httpx/              # HTTP helpers and middleware
│   ├── mmsc/               # MMSC business logic (MM1/MM7)
│   ├── observability/      # Metrics registry and health server
│   ├── proto/              # Shared event envelope and payload types
│   ├── sigma5g/            # 5G SBA gateway logic
│   ├── smpp/               # SMPP v3.4 server
│   ├── smsc/               # SMSC business logic (SMPP/REST/NATS)
│   └── storage/            # In-memory and Redis repositories
├── deploy/
│   ├── docker-compose.yml  # Full lab environment
│   ├── osmocom/            # osmo-stp config
│   ├── freediameter/       # freeDiameter config
│   └── nrf/                # NRF config
├── go.mod
├── go.sum
├── SPEC.md                 # Full specification
├── config.yaml             # Example configuration
└── Makefile
```

## 🔧 Configuration

### SGW Configuration (config.yaml)

```yaml
sctp:
  local_ip: "0.0.0.0"
  local_port: 2905
  remote_ip: "osmo-stp"
  remote_port: 2905
  opc: 2
  dpc: 1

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

nats:
  urls: ["nats://nats:4222"]
```

## 🧪 Testing

```bash
# Run all tests
make test

# Run with coverage
make test-coverage

# Run integration tests (requires lab running)
make test-integration
```

## 📊 Observability

| Component | Port | Description |
|-----------|------|-------------|
| Prometheus | 9090 | Metrics collection |
| Grafana | 3000 | Dashboards (admin/admin) |
| NATS Monitor | 8222 | NATS server metrics |
| Loki | 3100 | Log aggregation |

## 📚 Key Specifications

### SS7/SIGTRAN
- **ITU-T Q.701-Q.704** - MTP Level 3
- **RFC 4666** - M3UA
- **ITU-T Q.713/Q.714** - SCCP
- **ITU-T Q.771-Q.775** - TCAP
- **3GPP TS 29.002** - MAP

### Diameter
- **RFC 6733** - Diameter Base Protocol
- **RFC 4006** - Credit-Control Application
- **3GPP TS 29.212** - Gx (Policy/Charging)
- **3GPP TS 32.299** - Gy (Online Charging)
- **3GPP TS 29.272** - Cx/Dx (Authentication)
- **3GPP TS 29.328** - Sh (User Data)
- **3GPP TS 29.272** - S13 (EIR equipment identity check)

### 5G SBA
- **3GPP TS 29.500** - SBA Principles
- **3GPP TS 29.510** - NRF Services
- **3GPP TS 29.571** - Common Data Types
- **3GPP TS 29.501-29.599** - Service APIs

## 🛣️ Roadmap

### Phase 0: Specifications ✅
- [x] Complete spec suite in `docs/specs/`
- [x] Architecture, API, deployment and testing docs
- [x] Mermaid diagrams throughout

### Phase 1: SS7 Foundation ✅
- [x] SCTP/M3UA/SCCP/TCAP stack
- [x] ASN.1 BER codec
- [x] osmo-stp integration
- [x] MAP layer (`map3gpp`)

### Phase 2: Diameter Stack ✅
- [x] Base protocol (RFC 6733)
- [x] AVP codec
- [x] Gx application
- [x] Gy, Cx, Sh, S13 applications
- [x] Diameter application dispatcher

### Phase 3: 5G SBA Foundation ✅
- [x] HTTP/2 client with TLS
- [x] NRF registration/discovery
- [x] OAuth2 client credentials
- [x] Generic SBI client
- [x] JSON Patch and TS 29.571 data types

### Phase 4: Vertical Nodes ✅
- [x] sigma-ussd (USSD + Webhooks)
- [x] sigma-smsc (SMS + SMPP + HLR lookup)
- [x] sigma-hlr (HLR + Cx/Sh)
- [x] sigma-eir (EIR + S13)
- [x] sigma-mmsc (MM1/MM7 + fallback)
- [x] sigma-5g (N11/N16/N20/N26 gateway)

### Phase 5: Advanced Features ✅
- [x] Unified Signaling Firewall
- [x] Cross-protocol correlation
- [x] Rate limiting & anomaly detection
- [x] Quarantine and honeypot
- [x] Prometheus-text metrics and health endpoints
- [x] CDR pipeline
- [ ] Kubernetes operator

## 🤝 Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Follow spec-driven development (update SPEC.md first)
4. Write tests for new functionality
5. Run `make fmt vet lint test`
6. Submit a Pull Request

## 📄 License

PolyForm Noncommercial License 1.0.0 - see [LICENSE](LICENSE) for details.

## 🙏 Acknowledgments

- [ishidawataru/sctp](https://github.com/ishidawataru/sctp) - Go SCTP implementation
- [Osmocom](https://osmocom.org/) - Open source mobile communications
- [freeDiameter](https://www.freediameter.net/) - Diameter protocol implementation
- [Open5GS](https://open5gs.org/) - 5G core network
- [NATS](https://nats.io/) - Messaging system

---

**SIGMA** — Bridging generations of telecom signaling 🌉