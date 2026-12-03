# SIGMA Project Overview

**Phase:** 0  
**Status:** Complete  
**Last Updated:** 2026-12-01

---

## 1. Purpose

SIGMA (Signaling Interworking Gateway for Multi-generation Applications) is a
pure-Go platform that connects three generations of telecom signaling:

| Generation | Protocols | Primary Use |
|------------|-----------|-------------|
| 2G/3G | SCTP, M3UA, SCCP, TCAP, MAP | USSD, SMS, HLR, EIR |
| 4G | Diameter Gx, Gy, Cx, Sh, S13 | Policy, charging, authentication, equipment identity |
| 5G | HTTP/2 SBA, NRF, SBI, N11/N16/N20/N26 | Session management, subscriber data, policy, slicing |

The platform exposes modern REST, NATS and webhook interfaces so that value
added services do not need to speak telecom protocols directly.

## 2. Goals

- **Interwork, do not replace.** SIGMA sits between legacy cores and modern
  applications, translating signaling rather than owning subscriber state.
- **One shared core.** Every protocol stack lives in `pkg/sigma-core` and is
  reused by all node binaries.
- **Spec-first.** Each phase has a written specification before code.
- **Minimal dependencies.** Pure Go except for the SCTP transport
  (`github.com/ishidawataru/sctp`).
- **Operable by default.** Structured logs, Prometheus-text metrics, health and
  readiness endpoints, graceful shutdown and CDRs.
- **Testable.** Deterministic unit tests; fake NRF, SMF and HTTP peers in
  integration tests.

## 3. Non-Goals

- Full subscriber provisioning (AUC/HLR database replacement).
- Media transcoding as a hard dependency (optional, pluggable).
- A Kubernetes operator (tracked separately).
- Carrier-grade high availability in the lab profile.

## 4. System Context

```mermaid
C4Context
  title SIGMA system context
  Person(vas, "VAS / Webhook", "USSD, SMS and MMS applications")
  System_Ext(ss7net, "SS7 / SIGTRAN network", "MSC, VLR, STP")
  System_Ext(dianet, "Diameter network", "PCRF, OCS, HSS, EIR")
  System_Ext(sbanet, "5G core", "NRF, SMF, UDM, UDR, PCF, NSSF")
  System(sigma, "SIGMA", "Signaling interworking gateway and vertical nodes")
  System_Ext(nats, "NATS", "Internal event bus")
  System_Ext(redis, "Redis", "Session and subscriber cache")

  Rel(ss7net, sigma, "M3UA/SCCP/TCAP/MAP")
  Rel(dianet, sigma, "Diameter Gx/Gy/Cx/Sh/S13")
  Rel(sbanet, sigma, "HTTP/2 SBI")
  Rel(vas, sigma, "REST, SMPP, MM1/MM7, webhooks")
  Rel(sigma, nats, "Events and requests")
  Rel(sigma, redis, "State")
```

## 5. Containers

```mermaid
flowchart LR
  subgraph Edge
    SGW[sigma-sgw]
    USSD[sigma-ussd]
    SMSC[sigma-smsc]
    MMSC[sigma-mmsc]
  end
  subgraph Core
    HLR[sigma-hlr]
    EIR[sigma-eir]
    G5[sigma-5g]
  end
  subgraph Shared
    BUS[(NATS)]
    DB[(Redis)]
    CORE[pkg/sigma-core]
  end
  SS7[SS7 network] --> SGW
  DIAM[Diameter network] --> SGW
  SBA[5G core] <--> G5
  SGW <--> BUS
  USSD <--> BUS
  SMSC <--> BUS
  MMSC <--> BUS
  HLR <--> BUS
  EIR <--> BUS
  G5 <--> BUS
  HLR --> DB
  EIR --> DB
  SGW --> CORE
  USSD --> CORE
  SMSC --> CORE
  HLR --> CORE
  EIR --> CORE
  G5 --> CORE
```

| Container | Responsibility | Default ports |
|-----------|----------------|---------------|
| `sigma-sgw` | SS7/Diameter border gateway, firewall, Gx/Gy | 3868, 2905, 9090 |
| `sigma-ussd` | USSD session state, backend webhooks | 9095 |
| `sigma-smsc` | SMPP server, MO/MT SMS, delivery reports | 2775, 8082 |
| `sigma-mmsc` | MM1/MM7 submission, media store, SMS fallback | 8085, 8086 |
| `sigma-hlr` | Subscriber data, Cx/Sh, SRI-SM, auth vectors | 8080, 3868 |
| `sigma-eir` | IMEI check, S13, black/grey/white lists | 8081, 3869 |
| `sigma-5g` | NRF registration, discovery, N11/N16/N20/N26 | 8090 |

## 6. Design Principles

1. **Protocol-normalized inspection.** The firewall converts every message into
   an `InspectionContext` before evaluating rules.
2. **Adapters at the edge.** Node business logic lives in `internal/<node>` and
   is reused by REST, NATS and Diameter adapters.
3. **Store interfaces.** Every repository has an in-memory and a Redis-backed
   implementation; nodes choose one at startup.
4. **Explicit envelopes.** Internal events use `proto.Envelope` with type,
   source, timestamp and JSON payload.
5. **Metrics without frameworks.** A small registry renders Prometheus text.

## 7. Phase Map

| Phase | Deliverable | Spec |
|-------|-------------|------|
| 0 | Vision, architecture, glossary | `00-project-overview.md` |
| 1 | SS7/SIGTRAN and ASN.1 BER | `01-ss7-sigtran-stack.md` |
| 2 | MAP layer | `02-map-layer-spec.md` |
| 3 | Vertical nodes | `03-vertical-nodes-spec.md` |
| 4 | Diameter applications | `04-diameter-applications-spec.md` |
| 5 | 5G SBA | `05-5g-sba-spec.md` |
| 6 | Messaging and CDR | `06-messaging-core-spec.md` |
| 7 | Unified firewall | `07-unified-firewall-spec.md` |

## 8. Glossary

| Term | Meaning |
|------|---------|
| SCCP | Signaling Connection Control Part |
| TCAP | Transaction Capabilities Application Part |
| MAP | Mobile Application Part |
| CAP | CAMEL Application Part (future) |
| AVP | Diameter Attribute-Value Pair |
| SBI | Service Based Interface |
| NRF | Network Repository Function |
| SUPI | Subscription Permanent Identifier |
| S-NSSAI | Single Network Slice Selection Assistance Information |
| CDR | Call Detail Record |

## 9. Acceptance Criteria

- [x] Every phase has an English specification under `docs/specs`.
- [x] Every protocol package has unit tests.
- [x] All node binaries build with `go build ./...`.
- [x] All tests pass with `go test ./...`.
- [x] Only `README.md` exists at the repository root.
