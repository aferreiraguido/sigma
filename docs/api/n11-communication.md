# N11 Communication API

**Service:** `Namf_Communication`  
**Reference:** 3GPP TS 29.518  
**Package:** `pkg/sigma-core/sba/n11`

---

## 1. Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| POST | `/namf-comm/v1/non-ue-n2-messages/transfer` | Transfer a non-UE N2 message |
| POST | `/namf-comm/v1/ue-contexts` | Create a UE context |
| POST | `/namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages` | Transfer N1/N2 messages |
| DELETE | `/namf-comm/v1/ue-contexts/{ueContextId}` | Release a UE context |

## 2. Non-UE N2 Transfer

```json
{
  "n2InfoContainer": {
    "n2InformationClass": "SM",
    "smInfo": {
      "pduSessionId": 7,
      "n2InfoContent": {
        "ngapIeType": "PDU_RES_SETUP_REQ",
        "ngapData": { "contentId": "ngap-1" }
      }
    }
  },
  "pei": "imei-356938035643809"
}
```

## 3. UE Context

```json
{
  "supi": "imsi-001010000000001",
  "pei": "imei-356938035643809",
  "servingNfId": "amf-1",
  "guami": {
    "plmnId": { "mcc": "001", "mnc": "01" },
    "amfId": "000001"
  }
}
```

Response:

```json
{
  "ueContextId": "ue-ctx-1",
  "location": {
    "nrLocation": {
      "tai": { "plmnId": { "mcc": "001", "mnc": "01" }, "tac": "000001" },
      "ncgi": { "plmnId": { "mcc": "001", "mnc": "01" }, "nrCellId": "000000001" }
    }
  }
}
```

## 4. N1/N2 Message Transfer

```json
{
  "n1MessageContainer": {
    "n1MessageClass": "SM",
    "n1MessageContent": { "contentId": "n1-1" }
  },
  "n2InfoContainer": {
    "n2InformationClass": "SM",
    "smInfo": { "pduSessionId": 7 }
  }
}
```

## 5. Errors

| Status | Cause |
|--------|-------|
| 400 | `MANDATORY_IE_MISSING` |
| 403 | `UE_CONTEXT_NOT_FOUND` |
| 404 | `PDU_SESSION_NOT_FOUND` |
| 504 | `NF_CONGESTION` |

## 6. Flow

```mermaid
sequenceDiagram
  participant AMF
  participant SMF
  participant RAN
  AMF->>SMF: POST /ue-contexts
  SMF-->>AMF: 201 Created
  SMF->>AMF: POST /n1-n2-messages
  AMF->>RAN: N2 PDU Session Resource Setup
  RAN-->>AMF: Response
  AMF->>SMF: POST /n1-n2-messages (result)
```
