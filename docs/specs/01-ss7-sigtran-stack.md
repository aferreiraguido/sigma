# SS7 / SIGTRAN Stack Specification

**Phase:** 1  
**Status:** Complete  
**Packages:** `pkg/sigma-core/sctp`, `m3ua`, `sccp`, `tcap`, `asn1`

---

## 1. Scope

This specification defines the SS7 transport and transaction stack used by
`sigma-sgw` and `sigma-ussd`:

- SCTP association management.
- M3UA ASP/AS state machine.
- SCCP connectionless routing and subsystem numbers.
- TCAP transaction and dialog management.
- ASN.1 BER encoding and decoding.

## 2. Layer Model

```mermaid
flowchart TB
  MAP[MAP / CAP application] --> TCAP[TCAP]
  TCAP --> SCCP[SCCP]
  SCCP --> M3UA[M3UA]
  M3UA --> SCTP[SCTP]
  SCTP --> IP[IP network]
  MAP --> BER[ASN.1 BER codec]
  TCAP --> BER
```

## 3. SCTP

The SCTP wrapper uses `github.com/ishidawataru/sctp` on Linux. Configuration:

```yaml
sctp:
  local_ip: "0.0.0.0"
  local_port: 2905
  remote_ip: "osmo-stp"
  remote_port: 2905
  opc: 2
  dpc: 1
  multi_homing:
    - "10.0.0.1"
    - "10.0.0.2"
```

| Field | Description |
|-------|-------------|
| `local_ip` / `local_port` | Local SCTP endpoint |
| `remote_ip` / `remote_port` | Peer endpoint |
| `opc` / `dpc` | Originating / destination point code |
| `multi_homing` | Additional local addresses |

The association is message oriented; M3UA owns stream selection and
fragmentation.

## 4. M3UA

M3UA carries SCCP user messages between an ASP and an SGP.

### 4.1 Message Types

| Type | Code | Purpose |
|------|------|---------|
| ASPUP | 1 | ASP up |
| ASPUP-ACK | 2 | ASP up acknowledgement |
| ASPDN | 3 | ASP down |
| ASPDN-ACK | 4 | ASP down acknowledgement |
| BEAT | 5 | Heartbeat |
| BEAT-ACK | 6 | Heartbeat acknowledgement |
| ASPAC | 7 | ASP active |
| ASPAC-ACK | 8 | ASP active acknowledgement |
| ASPIA | 9 | ASP inactive |
| ASPIA-ACK | 10 | ASP inactive acknowledgement |
| ERR | 11 | Error |
| NTFY | 12 | Notify |
| DATA | 16 | Payload data |

### 4.2 ASP State Machine

```mermaid
stateDiagram-v2
  [*] --> Down
  Down --> Up: ASPUP
  Up --> Active: ASPAC
  Active --> Up: ASPIA
  Active --> Down: ASPDN
  Up --> Down: ASPDN
  Up --> Up: BEAT
  Active --> Active: BEAT
```

Heartbeat defaults to 30 seconds. Missing heartbeats transition the peer to
`Down` and emit an error event.

## 5. SCCP

SCCP provides addressing and connectionless transfer.

```go
type Address struct {
    PC      uint32
    SSN     uint8
    GT      string
    GTFormat uint8
    NatureOfAddress uint8
    NumberingPlan   uint8
}
```

Subsystem numbers used by SIGMA:

| Node | SSN |
|------|-----|
| HLR | 6 |
| SMSC | 8 |
| EIR | 9 |
| USSD | 147 |
| Management | 0 |

Routing rules:

1. Prefer Global Title routing when a GT is present.
2. Fall back to point code plus SSN.
3. Reject messages with neither GT nor point code.

## 6. TCAP

TCAP manages transactions and dialogs.

### 6.1 Message Types

| Type | Code | Purpose |
|------|------|---------|
| BEGIN | 0x62 | Start transaction |
| CONTINUE | 0x65 | Continue transaction |
| END | 0x64 | End transaction |
| ABORT | 0x67 | Abort transaction |

### 6.2 Dialog State Machine

```mermaid
stateDiagram-v2
  [*] --> Idle
  Idle --> Active: BEGIN
  Active --> Active: CONTINUE
  Active --> Ended: END
  Active --> Aborted: ABORT
  Active --> Ended: timeout
  Ended --> [*]
  Aborted --> [*]
```

Each dialog has a TTL (`DialogTTL`, default 180 seconds). Expired dialogs are
removed by the timeout loop and a CDR may be emitted.

## 7. ASN.1 BER

`pkg/sigma-core/asn1` implements the subset of BER required by MAP:

| Type | Tag | Notes |
|------|-----|-------|
| BOOLEAN | 0x01 | One octet |
| INTEGER | 0x02 | Minimal two's complement |
| OCTET STRING | 0x04 | Raw bytes |
| NULL | 0x05 | Empty |
| ENUMERATED | 0x0A | Integer |
| SEQUENCE | 0x30 | Constructed |
| SET | 0x31 | Constructed |
| Context tag | 0x80+n | Primitive |
| Context tag | 0xA0+n | Constructed |

MAP arguments are encoded as a SEQUENCE wrapped by an explicit context tag:

```go
// SendRoutingInfoForSM argument is context tag [0] wrapping a SEQUENCE.
func (l *MAPLayer) EncodeSRIForSM(arg *SRIForSMArg) ([]byte, error)
```

Decoders unwrap the context tag via `argumentElement` before decoding fields.

## 8. Error Handling

| Condition | Behaviour |
|-----------|-----------|
| Invalid BER | Return `asn1: ...` error, do not panic |
| Unknown MAP opcode | Return error code and diagnostic |
| TCAP timeout | End dialog, emit event |
| SCTP disconnect | Reconnect with backoff, mark M3UA down |
| M3UA heartbeat loss | Transition to `Down`, emit error |

## 9. Acceptance Criteria

- [x] SCTP association can be created from configuration.
- [x] M3UA ASPUP/ASPAC/BEAT flows are encoded and decoded.
- [x] SCCP messages route by GT or point code plus SSN.
- [x] TCAP dialogs support BEGIN/CONTINUE/END/ABORT and timeout.
- [x] MAP USSD request/response round-trips through BER.
- [x] Unit tests cover BER edge cases and MAP encoders.
