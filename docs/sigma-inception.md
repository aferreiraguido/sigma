# SIGMA Technical Inception

**Status:** Historical inception document  
**Superseded by:** `docs/specs/00-project-overview.md` and `docs/SPEC.md`

This document records the original technical inception of SIGMA. It is kept
for traceability; the normative specifications live under `docs/specs/`.

---

## 1. Vision

Telecom value-added services are still locked behind SS7/SIGTRAN and Diameter
interfaces. SIGMA provides a single pure-Go platform that:

- terminates legacy signaling,
- normalizes it into modern JSON events,
- and exposes it through REST, NATS and webhooks.

The same platform also speaks 5G SBA, so an application can serve 2G, 3G, 4G and
5G subscribers with one integration.

## 2. Monorepo Layout

```text
sigma/
├── cmd/                 # Node binaries
├── internal/            # Node business logic and shared runtime
├── pkg/sigma-core/      # Reusable protocol stacks
├── docs/                # Specifications and operations guides
├── deploy/              # Lab and deployment assets
└── config.yaml          # Unified node configuration
```

## 3. Core Contracts

### 3.1 Protocol layers

```go
type Association interface {
    Send(data []byte) error
    Receive() ([]byte, error)
    Close() error
}

type MAPLayer struct{ /* ... */ }

func (m *MAPLayer) EncodeUSSDRequest(invokeID int, ussd string, dcs byte) ([]byte, error)
func (m *MAPLayer) DecodeUSSDRequest(data []byte) (*USSDArg, error)
```

### 3.2 Node services

Each node package exposes a `Service` with:

- `Handler() http.Handler` for REST,
- `RegisterNATS(*bus.Bus) error` for events and requests,
- protocol adapters such as `NewCxAdapter` or the S13 adapter in `internal/eir`,
- metrics and CDR hooks.

## 4. Signaling Flow

```mermaid
sequenceDiagram
  participant MS as Mobile station
  participant MSC as MSC/VLR
  participant SGW as sigma-sgw
  participant BUS as NATS
  participant USSD as sigma-ussd
  participant APP as Backend

  MS->>MSC: *123#
  MSC->>SGW: TCAP BEGIN + MAP ProcessUnstructuredSS-Request
  SGW->>BUS: sigma.ussd.begin
  BUS->>USSD: envelope
  USSD->>APP: POST /ussd
  APP-->>USSD: menu
  USSD->>BUS: sigma.sgw.continue
  BUS->>SGW: continuation
  SGW-->>MSC: TCAP CONTINUE + MAP response
  MSC-->>MS: menu
```

## 5. Modern Capabilities

- REST APIs for subscriber, equipment, SMS and MMS management.
- Webhook-driven USSD menus.
- Diameter policy and charging integration.
- NRF registration and SBI calls for 5G.
- Unified firewall with cross-protocol correlation.
- CDR emission on every significant operation.

## 6. Delivery Roadmap

| Phase | Focus | Output |
|-------|-------|--------|
| 0 | Inception | Architecture and specs |
| 1 | SS7/SIGTRAN | SCTP, M3UA, SCCP, TCAP, BER |
| 2 | MAP | USSD, SMS, HLR, EIR operations |
| 3 | Vertical nodes | HLR, EIR, SMSC, MMSC, USSD, 5G |
| 4 | Diameter | Gx, Gy, Cx, Sh, S13 |
| 5 | 5G SBA | NRF, SBI, N11/N16/N20/N26 |
| 6 | Messaging | SMPP, MM1/MM7, CDR |
| 7 | Firewall | Rules, rate limits, anomaly, correlation |

## 7. Status

All phases are implemented. See `docs/specs/README.md` for the current status
matrix and `README.md` for build and run instructions.
