# SMPP Interface (OMEGA)

**Role:** SMSC server (`sigma-smsc`)  
**Reference:** SMPP v3.4  
**Package:** `internal/smpp`

---

## 1. Listener

```yaml
smsc:
  smpp:
    enabled: true
    addr: ":2775"
    system_id: "sigma-smsc"
    password: "secret"
    system_type: "SMPP"
    max_sessions: 1000
```

The server accepts `bind_transceiver`, `bind_transmitter` and `bind_receiver`
requests. Credentials are checked against `system_id` and `password`.

## 2. Supported PDUs

| PDU | Direction | Notes |
|-----|-----------|-------|
| `bind_*` | Client → SMSC | Authentication |
| `bind_*_resp` | SMSC → Client | `ESME_ROK` or auth error |
| `submit_sm` | Client → SMSC | Mobile-originated submission |
| `submit_sm_resp` | SMSC → Client | Message id |
| `deliver_sm` | SMSC → Client | Mobile-terminated delivery / DLR |
| `deliver_sm_resp` | Client → SMSC | Acknowledges delivery |
| `enquire_link` | Both | Keepalive |
| `enquire_link_resp` | Both | Keepalive answer |
| `unbind` | Both | Graceful close |
| `unbind_resp` | Both | Close acknowledgement |
| `generic_nack` | Both | Protocol error |

## 3. submit_sm

Relevant body fields:

| Field | Meaning |
|-------|---------|
| `source_addr_ton` / `npi` / `source_addr` | Sender |
| `dest_addr_ton` / `npi` / `destination_addr` | Recipient |
| `esm_class` | Messaging mode |
| `data_coding` | GSM 7-bit (0), UCS-2 (8) |
| `sm_default_msg_id` | Unused |
| `short_message` | Encoded payload |
| `registered_delivery` | Request DLR |
| `sequence_number` | Correlation |

Optional TLVs:

| TLV | Code | Purpose |
|-----|------|---------|
| `message_payload` | 0x0424 | Long message payload |
| `receipted_message_id` | 0x001E | DLR correlation |
| `message_state` | 0x0427 | DLR state |
| `network_error_code` | 0x0423 | DLR error |

## 4. Data Coding

| Value | Encoding |
|-------|----------|
| 0 | GSM 7-bit default alphabet |
| 8 | UCS-2 / UTF-16BE |

`internal/sms` implements the GSM 7-bit pack/unpack and concatenation UDH.

## 5. Delivery Reports

A DLR is a `deliver_sm` with `esm_class = 0x04`. SIGMA maps the `stat` text to
an internal status:

| `stat` | Internal |
|--------|----------|
| `DELIVRD` | `delivered` |
| `EXPIRED` | `expired` |
| `UNDELIV` | `undeliverable` |
| `REJECTD` | `rejected` |

## 6. Flow

```mermaid
sequenceDiagram
  participant ESME
  participant SMSC as sigma-smsc
  participant HLR
  participant SGW as sigma-sgw
  ESME->>SMSC: bind_transceiver
  SMSC-->>ESME: bind_transceiver_resp (ESME_ROK)
  ESME->>SMSC: submit_sm
  SMSC->>HLR: SRI-SM (NATS)
  HLR-->>SMSC: IMSI + MSC GT
  SMSC->>SGW: MT-ForwardSM (NATS)
  SMSC-->>ESME: submit_sm_resp (message id)
  SGW-->>SMSC: delivery report
  SMSC->>ESME: deliver_sm (DLR)
```

## 7. Error Codes

| Code | Meaning |
|------|---------|
| `ESME_ROK` | Success |
| `ESME_RINVPASWD` | Invalid password |
| `ESME_RINVSYSID` | Invalid system id |
| `ESME_RMSGQFUL` | Queue full |
| `ESME_RINVDSTADR` | Invalid destination |
| `ESME_RTHROTTLED` | Rate limited |

## 8. Limits

- Default maximum sessions: 1000.
- Message size: 140 octets for `short_message`; use `message_payload` for more.
- Idle sessions are closed by `enquire_link` timeout.
