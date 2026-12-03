# SIGMA System Architecture

## System Context Diagram

```mermaid
C4Context
    title System Context Diagram for SIGMA

    Person(subscriber, "Mobile Subscriber", "Uses USSD, SMS, MMS services")
    Person(operator, "Network Operator", "Manages subscriber data, policies")

    System_Boundary(sigma, "SIGMA Platform") {
        System(sgw, "sigma-sgw", "Signaling Interworking Gateway")
        System(ussd, "sigma-ussd", "USSD Gateway")
        System(smsc, "sigma-smsc", "SMSC Gateway")
        System(mmsc, "sigma-mmsc", "MMSC Gateway")
        System(hlr, "sigma-hlr", "Home Location Register")
        System(eir, "sigma-eir", "Equipment Identity Register")
        System(sba, "sigma-5g", "5G SBA Client")
    }

    System_Ext(osmocom, "Osmocom/STP", "SS7/SIGTRAN Network Simulator")
    System_Ext(pcrf, "PCRF/PCF", "Policy & Charging Rules Function")
    System_Ext(hss, "HSS/UDM", "Home Subscriber Server / Unified Data Management")
    System_Ext(eir_ext, "EIR", "Equipment Identity Register")
    System_Ext(nrf, "NRF", "Network Repository Function")
    System_Ext(amf, "AMF/SMF", "Access & Session Management")
    System_Ext(omega, "OMEGA", "Omnichannel Messaging Gateway")
    System_Ext(backend, "Backend Services", "LLM, Fintech, Web3 APIs")
    System_Ext(redis, "Redis Cluster", "Session Store & Cache")
    System_Ext(pg, "PostgreSQL/ScyllaDB", "Persistent Storage")
    System_Ext(minio, "MinIO/S3", "Object Storage")
    System_Ext(kafka, "Kafka", "Event Streaming")
    System_Ext(nats, "NATS", "Internal Event Bus")

    Rel(subscriber, osmocom, "SS7/SIGTRAN", "Voice, SMS, USSD")
    Rel(operator, sgw, "Management API", "Configuration, Monitoring")
    
    Rel(osmocom, sgw, "SCTP/M3UA/SCCP/TCAP/MAP", "SS7 Signaling")
    Rel(pcrf, sgw, "Diameter Gx/Gy", "Policy/Charging")
    Rel(hss, sgw, "Diameter Cx/Sh", "Authentication/User Data")
    Rel(eir_ext, sgw, "Diameter S13", "Equipment Identity Check")
    Rel(nrf, sgw, "HTTP/2 + JSON (SBI)", "Service Discovery")
    Rel(amf, sgw, "HTTP/2 + JSON (N11/N16)", "5G Signaling")
    
    Rel(sgw, nats, "NATS/gRPC", "Internal Event Fabric")
    Rel(nats, ussd, "NATS", "USSD Events")
    Rel(nats, smsc, "NATS", "SMS Events")
    Rel(nats, mmsc, "NATS", "MMS Events")
    Rel(nats, hlr, "NATS", "HLR Events")
    Rel(nats, eir, "NATS", "EIR Events")
    Rel(nats, sba, "NATS", "5G SBA Events")

    Rel(ussd, backend, "HTTP/Webhook", "AI/LLM Integration")
    Rel(smsc, omega, "SMPP/gRPC", "Outbound SMS")
    Rel(mmsc, minio, "S3 API", "Media Storage")
    Rel(hlr, pg, "SQL", "Subscriber Profiles")
    Rel(eir, pg, "SQL", "IMEI Database")
    Rel(sba, nrf, "HTTPS", "Service Discovery")

    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="2")
```

---

## Container Diagram

```mermaid
C4Container
    title Container Diagram for SIGMA Platform

    Container_Boundary(sigma, "SIGMA Platform") {
        Container(sgw, "sigma-sgw", "Go", "Signaling Interworking Gateway - Protocol translation, routing, firewall")
        Container(ussd, "sigma-ussd", "Go", "USSD Gateway - SSN 147, Webhook/LLM connector")
        Container(smsc, "sigma-smsc", "Go", "SMSC Gateway - SSN 8, SMPP/Diameter Gx/Gy")
        Container(mmsc, "sigma-mmsc", "Go", "MMSC Gateway - MM1/MM7, Media transcoding")
        Container(hlr, "sigma-hlr", "Go", "HLR - SSN 6, Diameter Cx/Sh")
        Container(eir, "sigma-eir", "Go", "EIR - SSN 9, Diameter S13")
        Container(sba, "sigma-5g", "Go", "5G SBA Client - NRF, SBI Client")

        ContainerDb(redis, "Redis Cluster", "Redis 7", "Sessions, Cache, Rate Limiting")
        ContainerDb(pg, "PostgreSQL", "PostgreSQL 16", "HLR/EIR Profiles, CDRs")
        ContainerDb(minio, "MinIO", "MinIO", "MMS Media Storage")
        ContainerDb(kafka, "Kafka", "Kafka", "CDR Pipeline, Event Streaming")
        
        ContainerQueue(nats, "NATS", "NATS Server", "Internal Event Bus")
    }

    Container_Ext(osmocom, "osmo-stp", "Osmocom", "SS7/SIGTRAN STP")
    Container_Ext(freediameter, "freeDiameter", "freeDiameter", "Diameter Server (PCRF/HSS/EIR)")
    Container_Ext(nrf, "NRF", "Open5GS", "5G Network Repository Function")
    Container_Ext(prometheus, "Prometheus", "Prometheus", "Metrics Collection")
    Container_Ext(grafana, "Grafana", "Grafana", "Visualization")
    Container_Ext(loki, "Loki", "Grafana Loki", "Log Aggregation")

    Rel(osmocom, sgw, "SCTP/M3UA", "SS7 Signaling")
    Rel(freediameter, sgw, "TCP/SCTP + Diameter", "Diameter Signaling")
    Rel(nrf, sgw, "HTTPS/2 + JSON", "5G SBI")
    
    Rel(sgw, nats, "NATS", "Event Publishing")
    Rel(nats, ussd, "NATS", "Subscription")
    Rel(nats, smsc, "NATS", "Subscription")
    Rel(nats, mmsc, "NATS", "Subscription")
    Rel(nats, hlr, "NATS", "Subscription")
    Rel(nats, eir, "NATS", "Subscription")
    Rel(nats, sba, "NATS", "Subscription")

    Rel(ussd, redis, "Redis", "Session State")
    Rel(smsc, redis, "Redis", "Session State")
    Rel(hlr, pg, "SQL", "Subscriber Data")
    Rel(eir, pg, "SQL", "Equipment Data")
    Rel(mmsc, minio, "S3", "Media Files")
    Rel(sgw, prometheus, "HTTP", "Metrics Export")
    Rel(prometheus, grafana, "HTTP", "Metrics Query")
    Rel(sgw, loki, "HTTP", "Log Shipping")

    UpdateLayoutConfig($c4ShapeInRow="4", $c4BoundaryInRow="1")
```

---

## Component Diagram - sigma-sgw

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
        Component(diameter_swm, "Diameter S13", "Go", "3GPP TS 29.272 EIR (package swm)")
        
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
    Rel(diameter_base, diameter_swm, "Diameter", "Application")
    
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

---

## Sequence Diagram - USSD Flow

```mermaid
sequenceDiagram
    autonumber
    actor Mobile as Mobile/MS
    participant MSC as MSC/VLR
    participant STP as osmo-stp
    participant SGW as sigma-sgw
    participant NATS as NATS Bus
    participant USSD as sigma-ussd
    participant Backend as Backend/LLM

    Mobile->>MSC: USSD Request (*123#)
    MSC->>STP: MAP ProcessUnstructuredSS-Request (TCAP Begin)
    STP->>SGW: SCTP/M3UA/SCCP/TCAP
    
    SGW->>SGW: SCTP Receive
    SGW->>SGW: M3UA Transfer
    SGW->>SGW: SCCP Routing (SSN 147)
    SGW->>SGW: TCAP Dialog Begin
    SGW->>SGW: MAP Decode (OpCode 59)
    SGW->>SGW: Firewall Inspection
    
    alt Firewall Block
        SGW->>STP: TCAP Abort / MAP Error
        STP->>MSC: Error Response
        MSC->>Mobile: USSD Error
    else Firewall Allow
        SGW->>NATS: Publish: sigma.ussd.begin
        NATS->>USSD: Deliver: sigma.ussd.begin
        
        USSD->>Redis: Create Dialog State (TTL 180s)
        USSD->>Backend: POST /webhook {ussd: "*123#", session_id}
        Backend-->>USSD: Response: "1. Balance\n2. AI Assistant"
        
        USSD->>NATS: Publish: sigma.sgw.continue
        NATS->>SGW: Deliver: sigma.sgw.continue
        
        SGW->>STP: MAP USSD-Request (TCAP Continue)
        STP->>MSC: Forward
        MSC->>Mobile: USSD Prompt
        
        Mobile->>MSC: USSD Response ("2")
        MSC->>STP: MAP USSD-Response (TCAP Continue)
        STP->>SGW: Forward
        
        SGW->>NATS: Publish: sigma.ussd.continue
        NATS->>USSD: Deliver
        
        USSD->>Backend: POST /webhook {ussd: "2", session_id}
        Backend-->>USSD: Final Response
        
        USSD->>NATS: Publish: sigma.sgw.end
        NATS->>SGW: Deliver
        
        SGW->>STP: MAP ProcessUnstructuredSS-Response (TCAP End)
        STP->>MSC: Forward
        MSC->>Mobile: Final USSD Response
        
        USSD->>Redis: Delete Dialog State
    end
```

---

## Sequence Diagram - SMS Delivery Flow

```mermaid
sequenceDiagram
    autonumber
    participant OMEGA
    participant SGW as sigma-sgw
    participant NATS as NATS Bus
    participant SMSC as sigma-smsc
    participant HLR as sigma-hlr
    participant MSC as MSC/VLR
    
    OMEGA->>SMSC: SubmitSM (SMPP)
    SMSC->>NATS: Publish: sigma.smsc.submit
    NATS->>SGW: Deliver
    
    SGW->>SMSC: Route to sigma-smsc (SSN 8)
    SMSC->>HLR: MAP SendRoutingInfoForSM (TCAP Begin)
    HLR->>NATS: Publish: sigma.hlr.sri_sm
    NATS->>SGW: Deliver
    SGW->>STP: Forward to HLR (SSN 6)
    
    alt HLR Lookup Success
        HLR-->>SGW: SRI-SM Response (IMSI + MSC GT)
        SGW-->>SMSC: Return Response
        
        SMSC->>MSC: MAP MT-ForwardSM (TCAP Begin)
        MSC-->>SMSC: MT-ForwardSM Ack (TCAP End)
        
        SMSC->>OMEGA: DeliveryReceipt (SMPP)
        SMSC->>NATS: Publish: sigma.smsc.delivered
    else HLR Lookup Failed
        HLR-->>SGW: MAP Error (Unknown Subscriber)
        SGW-->>SMSC: Return Error
        SMSC->>OMEGA: DeliveryReceipt (Failed)
    end
```

---

## Sequence Diagram - Diameter Gx Flow

```mermaid
sequenceDiagram
    autonumber
    participant UE
    participant PCF as PCF/PCRF
    participant SGW as sigma-sgw
    participant NATS as NATS Bus
    participant SMSC as sigma-smsc
    
    UE->>PCF: HTTP/2 N7 (Policy Authorization)
    PCF->>SGW: Diameter CCR (Initial) - Gx
    SGW->>SGW: Diameter Decode (CmdCode 272)
    SGW->>SGW: Firewall Inspection (Gx)
    
    alt Overload/Rate Limit
        SGW-->>PCF: Diameter CCA (ResultCode 5014)
    else Allow
        SGW->>NATS: Publish: sigma.diameter.gx.ccr
        NATS->>SMSC: Deliver
        
        SMSC->>PCF: Policy Lookup / Quota Check
        SMSC-->>SGW: Policy Decision
        
        SGW-->>PCF: Diameter CCA (Charging-Rule-Install)
        
        PCF->>UE: Policy Applied
        
        loop Usage Reporting
            UE->>PCF: Usage Report (HTTP/2)
            PCF->>SGW: Diameter CCR (Update)
            SGW->>NATS: Publish: sigma.diameter.gx.ccr
            NATS->>SMSC: Deliver
            SMSC->>PCF: Quota Update
            SMSC-->>SGW: Updated Rules
            SGW-->>PCF: Diameter CCA (Update)
        end
        
        PCF->>SGW: Diameter CCR (Terminate)
        SGW->>NATS: Publish: sigma.diameter.gx.ccr
        NATS->>SMSC: Deliver
        SMSC-->>SGW: Session Cleanup
        SGW-->>PCF: Diameter CCA (Success)
    end
```

---

## Sequence Diagram - 5G SBA Registration & Discovery

```mermaid
sequenceDiagram
    autonumber
    participant NF as Network Function (e.g., SMF)
    participant SGW as sigma-sgw
    participant NRF as NRF
    participant AMF as AMF
    participant UDM as UDM
    
    NF->>SGW: HTTP/2 NFRegister (Nnrf_NFManagement)
    SGW->>SGW: OAuth2 Token (Client Credentials)
    SGW->>NRF: PUT /nnrf-nfm/v1/nf-instances/{id}
    NRF-->>SGW: 201 Created
    SGW-->>NF: 201 Created
    
    NF->>SGW: HTTP/2 Nsmf_PDUSession_Create (N11)
    SGW->>NRF: GET /nnrf-disc/v1/nf-instances?target-nf-type=AMF
    NRF-->>SGW: AMF Profile (N11 Service URL)
    
    SGW->>AMF: POST /namf-comm/v1/ue-contexts (N11)
    AMF-->>SGW: N11 Response
    
    SGW->>NRF: GET /nnrf-disc/v1/nf-instances?target-nf-type=UDM
    NRF-->>SGW: UDM Profile (N8/N10 Service URL)
    
    SGW->>UDM: GET /nudm-sdm/v1/{supi}/subscription-data (N8)
    UDM-->>SGW: Subscription Data
    
    SGW-->>NF: N11 Response + Subscription Data
```

---

## Data Flow Diagram

```mermaid
flowchart TD
    subgraph External["External Networks"]
        SS7["SS7/SIGTRAN\n(MNOs, Osmocom)"]
        Diameter["Diameter\n(PCRF, HSS, EIR)"]
        SBA["5G SBA\n(NRF, AMF, SMF, UDM)"]
    end
    
    subgraph SGW["sigma-sgw"]
        SCTP["SCTP Stack"]
        M3UA["M3UA Stack"]
        SCCP["SCCP Router"]
        TCAP["TCAP State Machine"]
        MAP["MAP Codec"]
        DiaBase["Diameter Base"]
        DiaGx["Diameter Gx"]
        DiaGy["Diameter Gy"]
        DiaCx["Diameter Cx"]
        DiaSh["Diameter Sh"]
        DiaS13["Diameter S13"]
        SBAHttp2["HTTP/2 Client"]
        SBANRF["NRF Client"]
        SBASbi["SBI Client"]
        Router["Unified Router"]
        FW["Signaling Firewall"]
        NATSPub["NATS Publisher"]
    end
    
    subgraph Bus["Internal Event Bus"]
        NATS["NATS Cluster"]
    end
    
    subgraph Vertical["Vertical Nodes"]
        USSD["sigma-ussd\n(SSN 147)"]
        SMSC["sigma-smsc\n(SSN 8)"]
        MMSC["sigma-mmsc\n(MM1/MM7)"]
        HLR["sigma-hlr\n(SSN 6)"]
        EIR["sigma-eir\n(SSN 9)"]
        SBA5G["sigma-5g\n(SBI Client)"]
    end
    
    subgraph Storage["Storage Layer"]
        Redis[("Redis Cluster\nSessions, Cache")]
        PG[("PostgreSQL\nProfiles, CDRs")]
        MinIO[("MinIO/S3\nMedia Files")]
        Kafka[("Kafka\nEvent Streaming")]
    end
    
    SS7 --> SCTP
    SCTP --> M3UA
    M3UA --> SCCP
    SCCP --> TCAP
    TCAP --> MAP
    
    Diameter --> DiaBase
    DiaBase --> DiaGx
    DiaBase --> DiaGy
    DiaBase --> DiaCx
    DiaBase --> DiaSh
    DiaBase --> DiaS13
    
    SBA --> SBAHttp2
    SBAHttp2 --> SBANRF
    SBAHttp2 --> SBASbi
    
    MAP --> Router
    DiaGx --> Router
    DiaCx --> Router
    SBASbi --> Router
    
    Router --> FW
    FW --> NATSPub
    NATSPub --> NATS
    
    NATS --> USSD
    NATS --> SMSC
    NATS --> MMSC
    NATS --> HLR
    NATS --> EIR
    NATS --> SBA5G
    
    USSD --> Redis
    SMSC --> Redis
    HLR --> PG
    EIR --> PG
    MMSC --> MinIO
    SGW --> Kafka
```

---

## Deployment Diagram

```mermaid
C4Deployment
    title Deployment Diagram for SIGMA Lab Environment

    Deployment_Node(docker, "Docker Host", "Linux") {
        Container(osmo_stp, "osmo-stp", "Osmocom STP", "Port 2905 (SCTP), 4249 (VTY)")
        Container(freediameter, "freeDiameter", "Diameter Server", "Port 3868 (TCP), 3869 (TLS), 5868 (SCTP)")
        Container(nrf, "NRF", "Open5GS NRF", "Port 8000 (HTTP/2), 9091 (Metrics)")
        Container(nats, "NATS", "NATS Server", "Port 4222 (Client), 8222 (HTTP), 6222 (Cluster)")
        Container(redis, "Redis", "Redis 7", "Port 6379")
        Container(postgres, "PostgreSQL", "PostgreSQL 16", "Port 5432")
        Container(minio, "MinIO", "MinIO", "Port 9000 (API), 9001 (Console)")
        Container(kafka, "Kafka", "Confluent Kafka", "Port 9092")
        Container(zookeeper, "ZooKeeper", "Confluent ZK", "Port 2181")
        Container(prometheus, "Prometheus", "Prometheus", "Port 9090")
        Container(grafana, "Grafana", "Grafana", "Port 3000")
        Container(loki, "Loki", "Grafana Loki", "Port 3100")
        Container(promtail, "Promtail", "Log Collector", "")
        Container(sigma_sgw, "sigma-sgw", "Go Binary", "Port 9090 (Metrics)")
    }

    Rel(osmo_stp, sigma_sgw, "SCTP 2905", "SS7 Signaling")
    Rel(freediameter, sigma_sgw, "TCP 3868", "Diameter Signaling")
    Rel(nrf, sigma_sgw, "HTTPS 8000", "5G SBI")
    Rel(sigma_sgw, nats, "NATS 4222", "Event Bus")
    Rel(sigma_sgw, redis, "Redis 6379", "Sessions")
    Rel(sigma_sgw, postgres, "PG 5432", "Profiles")
    Rel(sigma_sgw, minio, "S3 9000", "Media")
    Rel(sigma_sgw, kafka, "Kafka 9092", "CDR Pipeline")
    Rel(sigma_sgw, prometheus, "HTTP 9090", "Metrics")
    Rel(promtail, loki, "HTTP 3100", "Logs")
    Rel(prometheus, grafana, "HTTP 9090", "Metrics")
```

---

## Network Topology

```mermaid
graph TB
    subgraph "Management Network"
        MGMT[("Management Switch")]
        MGMT --> SGW_MGMT
        MGMT --> MONITORING
    end
    
    subgraph "Signaling Network - SS7"
        STP[("osmo-stp\nSTP")]
        STP <-->|SCTP/M3UA| SGW_SS7
    end
    
    subgraph "Signaling Network - Diameter"
        PCRF[("PCRF")]
        HSS[("HSS")]
        EIR[("EIR")]
        PCRF <-->|Diameter TCP/TLS| SGW_DIA
        HSS <-->|Diameter TCP/TLS| SGW_DIA
        EIR <-->|Diameter TCP/TLS| SGW_DIA
    end
    
    subgraph "5G SBA Network"
        NRF[("NRF")]
        AMF[("AMF")]
        SMF[("SMF")]
        UDM[("UDM")]
        NRF <-->|HTTPS/2| SGW_SBA
        AMF <-->|HTTPS/2| SGW_SBA
        SMF <-->|HTTPS/2| SGW_SBA
        UDM <-->|HTTPS/2| SGW_SBA
    end
    
    subgraph "Internal Network"
        NATS[("NATS Cluster")]
        REDIS[("Redis Cluster")]
        PG[("PostgreSQL")]
        MINIO[("MinIO")]
        KAFKA[("Kafka")]
        SGW_SS7 -.->|Event Publish| NATS
        SGW_DIA -.->|Event Publish| NATS
        SGW_SBA -.->|Event Publish| NATS
        NATS -.->|Event Consume| VERTICALS
    end
    
    subgraph "Observability"
        PROM[("Prometheus")]
        GRAFANA[("Grafana")]
        LOKI[("Loki")]
        PROMTAIL[("Promtail")]
        SGW_SS7 -.->|Metrics| PROM
        SGW_DIA -.->|Metrics| PROM
        SGW_SBA -.->|Metrics| PROM
        VERTICALS -.->|Metrics| PROM
        PROMTAIL -.->|Logs| LOKI
    end
    
    SGW_MGMT[sigma-sgm Management]
    SGW_SS7[sigma-sgw SS7 Stack]
    SGW_DIA[sigma-sgw Diameter Stack]
    SGW_SBA[sigma-sgw SBA Stack]
    VERTICALS[Vertical Nodes]
    MONITORING[Prometheus + Grafana + Loki]
```

---

## State Machine - M3UA ASP

```mermaid
stateDiagram-v2
    [*] --> DOWN: Start
    DOWN --> UP: Send ASP-UP
    UP --> DOWN: Send ASP-DOWN / Recv ASP-DOWN
    UP --> ACTIVE: Send ASP-ACTIVE / Recv ASP-UP-ACK(Active)
    ACTIVE --> UP: Send ASP-INACTIVE / Recv ASP-ACTIVE-ACK(Inactive)
    ACTIVE --> DOWN: Link Failure / Recv ASP-DOWN
    INACTIVE --> UP: Send ASP-ACTIVE
    INACTIVE --> DOWN: Send ASP-DOWN
    INACTIVE --> ACTIVE: Recv ASP-ACTIVE-ACK
    
    note right of UP
        ASP-UP sent
        Waiting for ASP-UP-ACK
    end note
    
    note right of ACTIVE
        Traffic flowing
        Heartbeat active
    end note
    
    note right of DOWN
        SCTP association down
        or explicitly shutdown
    end note
```

---

## State Machine - TCAP Dialog

```mermaid
stateDiagram-v2
    [*] --> IDLE
    
    IDLE --> BEGIN_SENT: Send Begin (Outgoing)
    IDLE --> BEGIN_RECEIVED: Recv Begin (Incoming)
    
    BEGIN_SENT --> ACTIVE: Recv Continue
    BEGIN_SENT --> ABORTED: Recv Abort / Timeout
    BEGIN_SENT --> END_SENT: Send End (Local terminate)
    
    BEGIN_RECEIVED --> ACTIVE: Send Continue
    BEGIN_RECEIVED --> ABORTED: Recv Abort / Send Abort
    BEGIN_RECEIVED --> END_RECEIVED: Recv End
    
    ACTIVE --> ACTIVE: Send/Recv Continue
    ACTIVE --> END_SENT: Send End
    ACTIVE --> END_RECEIVED: Recv End
    ACTIVE --> ABORTED: Send/Recv Abort
    
    END_SENT --> IDLE: Recv End / Timeout
    END_RECEIVED --> IDLE: Send End / Timeout
    ABORTED --> IDLE: Cleanup
    
    note right of ACTIVE
        Dialog active
        Guard timer running
        Redis persistence
    end note
    
    note right of ABORTED
        Abnormal termination
        Immediate cleanup
    end note
```

---

*All diagrams use Mermaid syntax for version-controlled documentation.*