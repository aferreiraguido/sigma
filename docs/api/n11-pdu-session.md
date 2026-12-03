# N11 PDU Session API

**Service:** `Nsmf_PDUSession`  
**Reference:** 3GPP TS 29.502  
**Package:** `pkg/sigma-core/sba/n11`

---

## 1. Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| POST | `/nsmf-pdusession/v1/sm-contexts` | Create SM context |
| POST | `/nsmf-pdusession/v1/sm-contexts/{pduSessionId}/modify` | Modify SM context |
| POST | `/nsmf-pdusession/v1/sm-contexts/{pduSessionId}/release` | Release SM context |
| POST | `/nsmf-pdusession/v1/sm-contexts/{pduSessionId}/status-notify` | Status notification |

## 2. Create

```http
POST /nsmf-pdusession/v1/sm-contexts
Content-Type: application/json
```

```json
{
  "supi": "imsi-001010000000001",
  "pduSessionId": 7,
  "dnn": "internet",
  "sNssai": { "sst": 1, "sd": "010203" },
  "requestType": "INITIAL_REQUEST",
  "servingNfId": "amf-1"
}
```

Response:

```json
{
  "pduSessionId": 7,
  "cause": "OK",
  "smContextStatusUri": "https://smf.example.com/nsmf-pdusession/v1/sm-contexts/7"
}
```

## 3. Modify

```json
{
  "cause": "PDU_SESSION_MODIFICATION",
  "dnn": "internet"
}
```

## 4. Release

```json
{
  "cause": "RELEASE_AND_REDIRECT"
}
```

A successful release returns `200 OK` with the released session id.

## 5. Status Notify

Used by the SMF to notify the AMF that the SM context changed state:

```json
{
  "status": "SM_CONTEXT_RELEASED"
}
```

## 6. Errors

| Cause | Meaning |
|-------|---------|
| `USER_AUTHENTICATION_FAILED` | Credentials rejected |
| `DNN_NOT_SUPPORTED` | Unknown data network |
| `SNSSAI_NOT_SUPPORTED` | Slice not served |
| `INSUFFICIENT_RESOURCES` | SMF overloaded |

## 7. Flow

```mermaid
sequenceDiagram
  participant AMF
  participant SMF
  participant UPF
  AMF->>SMF: POST /sm-contexts
  SMF->>UPF: N4 Session Establishment
  UPF-->>SMF: N4 Session Report
  SMF-->>AMF: 201 Created
  AMF->>SMF: POST /sm-contexts/7/release
  SMF-->>AMF: 200 OK
```

## 8. SIGMA Usage

`sigma-5g` discovers an SMF through the NRF, then calls `CreatePDUSession` or
`ReleasePDUSession`. The HTTP API exposes the same operations at
`POST /n11/pdu-sessions` and `DELETE /n11/pdu-sessions/{id}`.
