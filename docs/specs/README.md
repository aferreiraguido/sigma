# SIGMA Specifications Index

**Project:** SIGMA — Signaling Interworking Gateway for Multi-generation Applications  
**Version:** 1.0.0  
**Status:** Active Development  
**Last Updated:** 2026-11-28

---

## Specification Overview

This directory contains the complete specification suite for SIGMA, organized by implementation phase. Each phase builds upon the previous ones following spec-driven development methodology.

### Phase Structure

| Phase | Specification | Status | Description |
|-------|--------------|--------|-------------|
| **0** | [00-project-overview.md](00-project-overview.md) | ✅ Complete | Project vision, principles, and high-level architecture |
| **1** | [01-ss7-sigtran-stack.md](01-ss7-sigtran-stack.md) | ✅ Complete | SCTP, M3UA, SCCP, TCAP, ASN.1 BER foundations |
| **2** | [02-map-layer-spec.md](02-map-layer-spec.md) | ✅ Complete | MAP operations (USSD, SMS, HLR, EIR) |
| **3** | [03-vertical-nodes-spec.md](03-vertical-nodes-spec.md) | ✅ Complete | sigma-ussd, sigma-smsc, sigma-hlr, sigma-eir, sigma-mmsc, sigma-5g |
| **4** | [04-diameter-applications-spec.md](04-diameter-applications-spec.md) | ✅ Complete | Gy, Cx/Dx, Sh, S13 applications |
| **5** | [05-5g-sba-spec.md](05-5g-sba-spec.md) | ✅ Complete | NRF, SBI, OAuth2, N11/N16/N20/N26 |
| **6** | [06-messaging-core-spec.md](06-messaging-core-spec.md) | ✅ Complete | OMEGA integration, CDR pipeline |
| **7** | [07-unified-firewall-spec.md](07-unified-firewall-spec.md) | ✅ Complete | Cross-protocol firewall, correlation |

---

## Architecture Diagrams

| Diagram | Location | Description |
|---------|----------|-------------|
| System Context | [architecture/system-overview.md](../architecture/system-overview.md) | C4 Context Diagram |
| Container Diagram | [architecture/system-overview.md](../architecture/system-overview.md) | C4 Container Diagram |
| Component Diagram (SGW) | [architecture/system-overview.md](../architecture/system-overview.md) | sigma-sgw internals |
| Sequence: USSD Flow | [architecture/system-overview.md](../architecture/system-overview.md) | End-to-end USSD |
| Sequence: SMS Delivery | [architecture/system-overview.md](../architecture/system-overview.md) | SMS MT/MO |
| Sequence: Diameter Gx | [architecture/system-overview.md](../architecture/system-overview.md) | Policy/Charging |
| Sequence: 5G SBA | [architecture/system-overview.md](../architecture/system-overview.md) | NRF/Discovery/SBI |
| Data Flow | [architecture/system-overview.md](../architecture/system-overview.md) | Complete data flow |
| Deployment | [architecture/system-overview.md](../architecture/system-overview.md) | Docker deployment |
| Network Topology | [architecture/system-overview.md](../architecture/system-overview.md) | Network zones |
| State Machine: M3UA | [architecture/system-overview.md](../architecture/system-overview.md) | ASP State Machine |
| State Machine: TCAP | [architecture/system-overview.md](../architecture/system-overview.md) | Dialog States |

---

## API Specifications

| API | Location | Description |
|-----|----------|-------------|
| NRF Management | [api/nrf-management.md](../api/nrf-management.md) | NF Register/Deregister/Discover |
| NRF Discovery | [api/nrf-discovery.md](../api/nrf-discovery.md) | Service Discovery API |
| SBI Generic | [api/sbi-generic.md](../api/sbi-generic.md) | Generic SBI Client |
| N11 PDU Session | [api/n11-pdu-session.md](../api/n11-pdu-session.md) | Nsmf_PDUSession API |
| N11 Communication | [api/n11-communication.md](../api/n11-communication.md) | Namf_Communication API |
| N16 UDM | [api/n16-udm.md](../api/n16-udm.md) | Nudm_SDM/UEAU API |
| N20 UDR | [api/n20-udr.md](../api/n20-udr.md) | Nudr_DataRepository API |
| N26 PCF/NSSF | [api/n26-pcf-nssf.md](../api/n26-pcf-nssf.md) | Policy/NS Selection API |
| SMPP (OMEGA) | [api/smpp-omega.md](../api/smpp-omega.md) | SMPP v3.4 Interface |
| MM7 (OMEGA) | [api/mm7-omega.md](../api/mm7-omega.md) | MM7 SOAP Interface |
| HLR REST | [api/hlr-rest.md](../api/hlr-rest.md) | Subscriber Management API |
| EIR REST | [api/eir-rest.md](../api/eir-rest.md) | Equipment Management API |

---

## Deployment Specifications

| Specification | Location | Description |
|--------------|----------|-------------|
| Docker Compose | [deployment/docker-compose.md](../deployment/docker-compose.md) | Full lab environment |
| Kubernetes | [deployment/kubernetes.md](../deployment/kubernetes.md) | K8s manifests and Helm charts |
| Configuration | [deployment/configuration.md](../deployment/configuration.md) | Config schemas and examples |
| TLS Certificates | [deployment/tls.md](../deployment/tls.md) | Certificate management |
| Monitoring | [deployment/monitoring.md](../deployment/monitoring.md) | Prometheus/Grafana/Loki |

---

## Testing Specifications

| Specification | Location | Description |
|--------------|----------|-------------|
| Unit Testing | [testing/unit-testing.md](../testing/unit-testing.md) | Unit test standards |
| Integration Testing | [testing/integration-testing.md](../testing/integration-testing.md) | Integration test scenarios |
| Load Testing | [testing/load-testing.md](../testing/load-testing.md) | Performance benchmarks |
| Chaos Testing | [testing/chaos-testing.md](../testing/chaos-testing.md) | Resilience testing |
| Contract Testing | [testing/contract-testing.md](../testing/contract-testing.md) | API contract validation |

---

## Reference Data

| Reference | Location | Description |
|-----------|----------|-------------|
| MAP OpCodes | [reference/map-opcodes.md](../reference/map-opcodes.md) | Complete MAP operation codes |
| Diameter AVPs | [reference/diameter-avps.md](../reference/diameter-avps.md) | Standard and 3GPP AVPs |
| Diameter Commands | [reference/diameter-commands.md](../reference/diameter-commands.md) | Command codes and flows |
| 5G SBA Types | [reference/5g-sba-types.md](../reference/5g-sba-types.md) | TS 29.571 data types |
| SS7 Parameters | [reference/ss7-parameters.md](../reference/ss7-parameters.md) | Point codes, SSNs, GT formats |
| Error Codes | [reference/error-codes.md](../reference/error-codes.md) | Standard error codes |

---

## Implementation Tracking

### Phase Completion Checklist

| Phase | Spec | Implementation | Tests | Docs | Status |
|-------|------|----------------|-------|------|--------|
| 0 | ✅ | ✅ | ✅ | ✅ | Complete |
| 1 | ✅ | ✅ | ✅ | ✅ | Complete |
| 2 | ✅ | ✅ | ✅ | ✅ | Complete |
| 3 | ✅ | ✅ | ✅ | ✅ | Complete |
| 4 | ✅ | ✅ | ✅ | ✅ | Complete |
| 5 | ✅ | ✅ | ✅ | ✅ | Complete |
| 6 | ✅ | ✅ | ✅ | ✅ | Complete |
| 7 | ✅ | ✅ | ✅ | ✅ | Complete |

**Legend:** ✅ Complete | 🔄 In Progress | 📋 Draft | ⬜ Not Started

---

## Contributing to Specifications

1. **Spec-First**: All implementation must have a spec first
2. **Version Control**: Specs are versioned with the code
3. **Review Required**: Spec changes require architecture review
4. **Diagrams as Code**: All diagrams in Mermaid format
5. **Examples Required**: Every API must have request/response examples

---

## Quick Links

- [Main README](../../README.md)
- [Project Specification (SPEC.md)](../SPEC.md)
- [Makefile Commands](../../Makefile)
- [Configuration Example](../../config.yaml)

---

*Generated as part of SIGMA spec-driven development process*